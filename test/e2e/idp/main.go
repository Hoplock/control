// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

//go:build e2e

// Command idp is the end-to-end topology's identity provider (deploy/README.md):
// a minimal OpenID Connect provider the console's connectors federate to, so
// that the directory scenarios (phase 0072) sign a person in to the console
// the way an operator's browser does, through this server's real OIDC broker —
// discovery, the authorization code with PKCE, an ES256 ID token verified
// against the published key set.
//
// It is a container of its own (`idp`), never a route on this server, and it
// is built only under the e2e tag, by deploy/build.sh. It knows the people in
// its users file and nobody else; the suite names which one signs in with the
// login hint Control forwards from the start of the login. It is a test
// fixture, not an identity provider: it accepts any client id and redirect
// URI, keeps its codes in memory, and signs with a key it makes at start-up.
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// user is one person the IdP can sign in: its `sub` and the further claims
// its ID token carries.
type user struct {
	Sub    string         `json:"sub"`
	Claims map[string]any `json:"claims"`
}

// grant is one issued authorization code.
type grant struct {
	clientID, redirectURI, nonce, challenge string
	user                                    user
	expires                                 time.Time
}

type provider struct {
	issuer  string
	browser string
	users   map[string]user
	key     *ecdsa.PrivateKey
	kid     string

	mu    sync.Mutex
	codes map[string]grant
}

func main() {
	listen := flag.String("listen", ":8090", "address to serve on")
	issuer := flag.String("issuer", "http://idp:8090", "the issuer identifier: how Control reaches this IdP")
	browser := flag.String("browser-origin", "http://127.0.0.1:18090",
		"where a browser reaches this IdP: the authorization endpoint's origin")
	usersFile := flag.String("users", "/etc/idp/users.json", "the people this IdP signs in, keyed by login hint")
	flag.Parse()

	raw, err := os.ReadFile(*usersFile)
	if err != nil {
		log.Fatalf("idp: %v", err)
	}
	var doc struct {
		Users map[string]user `json:"users"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		log.Fatalf("idp: %s: %v", *usersFile, err)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		log.Fatalf("idp: %v", err)
	}
	p := &provider{
		issuer: strings.TrimRight(*issuer, "/"), browser: strings.TrimRight(*browser, "/"),
		users: doc.Users, key: key, kid: randomToken(8), codes: map[string]grant{},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /jwks", p.jwks)
	mux.HandleFunc("GET /authorize", p.authorize)
	mux.HandleFunc("POST /token", p.token)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	log.Printf("idp: issuer %s, authorization endpoint %s/authorize, %d users, listening on %s",
		p.issuer, p.browser, len(p.users), *listen)
	srv := &http.Server{Addr: *listen, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func (p *provider) discovery(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                p.issuer,
		"authorization_endpoint":                p.browser + "/authorize",
		"token_endpoint":                        p.issuer + "/token",
		"jwks_uri":                              p.issuer + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"ES256"},
		"code_challenge_methods_supported":      []string{"S256"},
	})
}

func (p *provider) jwks(w http.ResponseWriter, _ *http.Request) {
	// The uncompressed point: 0x04, then X and Y, 32 bytes each.
	point, err := p.key.PublicKey.Bytes()
	if err != nil || len(point) != 65 {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": []map[string]string{{
		"kty": "EC", "crv": "P-256", "use": "sig", "alg": "ES256", "kid": p.kid,
		"x": b64(point[1:33]), "y": b64(point[33:]),
	}}})
}

// authorize signs in the person the login hint names, at once: there is no
// page, because the suite is the browser. An unknown hint is the IdP refusing,
// as an `error` on the redirect, which is how a real one says no.
func (p *provider) authorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirect, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || redirect.Scheme == "" || q.Get("response_type") != "code" || q.Get("client_id") == "" {
		http.Error(w, "idp: a code flow needs response_type=code, a client_id and a redirect_uri", http.StatusBadRequest)
		return
	}
	if q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		http.Error(w, "idp: PKCE with S256 is required", http.StatusBadRequest)
		return
	}
	back := redirect.Query()
	back.Set("state", q.Get("state"))
	u, known := p.users[q.Get("login_hint")]
	if !known {
		back.Set("error", "access_denied")
		back.Set("error_description", "this IdP does not know "+q.Get("login_hint"))
	} else {
		code := randomToken(24)
		p.mu.Lock()
		p.codes[code] = grant{
			clientID: q.Get("client_id"), redirectURI: q.Get("redirect_uri"), nonce: q.Get("nonce"),
			challenge: q.Get("code_challenge"), user: u, expires: time.Now().Add(2 * time.Minute),
		}
		p.mu.Unlock()
		back.Set("code", code)
	}
	redirect.RawQuery = back.Encode()
	http.Redirect(w, r, redirect.String(), http.StatusFound)
}

// token redeems a code once, for the client and redirect it was issued to,
// with the PKCE verifier its challenge was made from.
func (p *provider) token(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	code := r.PostForm.Get("code")
	p.mu.Lock()
	g, ok := p.codes[code]
	delete(p.codes, code)
	p.mu.Unlock()
	clientID := r.PostForm.Get("client_id")
	if id, _, basic := r.BasicAuth(); basic {
		clientID = id
	}
	verifier := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	switch {
	case r.PostForm.Get("grant_type") != "authorization_code":
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
		return
	case !ok || time.Now().After(g.expires) || g.clientID != clientID || g.redirectURI != r.PostForm.Get("redirect_uri") ||
		b64(verifier[:]) != g.challenge:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}

	now := time.Now()
	claims := map[string]any{}
	for k, v := range g.user.Claims {
		claims[k] = v
	}
	claims["iss"] = p.issuer
	claims["sub"] = g.user.Sub
	claims["aud"] = g.clientID
	claims["iat"] = now.Unix()
	claims["exp"] = now.Add(5 * time.Minute).Unix()
	claims["nonce"] = g.nonce
	idToken, err := p.sign(claims)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "server_error"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": randomToken(24), "token_type": "Bearer", "expires_in": 300, "id_token": idToken,
	})
}

// sign is a compact JWS over claims with ES256: the signature is r||s, each
// 32 bytes (RFC 7518 §3.4).
func (p *provider) sign(claims map[string]any) (string, error) {
	header, err := json.Marshal(map[string]string{"alg": "ES256", "typ": "JWT", "kid": p.kid})
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signed := b64(header) + "." + b64(payload)
	digest := sha256.Sum256([]byte(signed))
	sr, ss, err := ecdsa.Sign(rand.Reader, p.key, digest[:])
	if err != nil {
		return "", err
	}
	return signed + "." + b64(append(pad32(sr), pad32(ss)...)), nil
}

func pad32(n *big.Int) []byte {
	out := make([]byte, 32)
	n.FillBytes(out)
	return out
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("idp: %v", err))
	}
	return b64(b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
