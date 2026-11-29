// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

//go:build e2e

// Command gate is the end-to-end topology's broken event path
// (deploy/README.md): a reverse proxy in front of this server's south-bound
// listener that passes every call a proxy makes through, and refuses the one
// that opens the proxy's revocation stream. A proxy pointed at it decides,
// leases, reports and logs exactly as it would against Control, and can never
// hold a subscription, which is the state M9 is about: an event path that
// cannot carry a withdrawal, so this server must hint nothing (PLAN §5.4).
//
// It exists because nothing at the network level can break only the stream:
// the stream and every other call share one host, port and TLS session pool,
// so a fault below HTTP breaks all of them together. It terminates TLS with
// the listeners' own certificate (deploy/gen-material.sh names `control-gate`
// on it) and dials this server over TLS verified against the run's CA. It is
// built only under the e2e tag, by deploy/build.sh, and it is a container of
// its own, never a route on this server.
package main

import (
	"crypto/tls"
	"crypto/x509"
	"flag"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"
)

func main() {
	listen := flag.String("listen", ":8080", "address to serve on")
	upstream := flag.String("upstream", "https://control:8080", "this server's south-bound listener")
	cert := flag.String("cert", "/material/tls_control.pem", "the certificate to serve")
	key := flag.String("key", "/material/tls_control.key", "its key")
	ca := flag.String("ca", "/material/tls_ca.pem", "the CA the upstream's certificate is verified against")
	flag.Parse()

	target, err := url.Parse(*upstream)
	if err != nil {
		log.Fatalf("gate: %v", err)
	}
	pem, err := os.ReadFile(*ca)
	if err != nil {
		log.Fatalf("gate: %v", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pem) {
		log.Fatalf("gate: %s holds no certificate", *ca)
	}

	relay := httputil.NewSingleHostReverseProxy(target)
	relay.Transport = &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13},
		ForceAttemptHTTP2:   true,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
	}
	relay.FlushInterval = -1

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/proxies/") && strings.HasSuffix(r.URL.Path, "/events") {
			log.Printf("gate: refused the event stream %s %s", r.Method, r.URL.Path)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"unavailable","message":"the e2e gate carries no event stream"}` + "\n"))
			return
		}
		relay.ServeHTTP(w, r)
	})
	srv := &http.Server{
		Addr: *listen, Handler: handler, ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13},
	}
	log.Printf("gate: %s → %s, every call but the event stream", *listen, target)
	log.Fatal(srv.ListenAndServeTLS(*cert, *key))
}
