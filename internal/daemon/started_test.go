// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package daemon

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/hoplock/control/internal/config/listentest"
	"github.com/hoplock/control/internal/store/storetest"
)

// A host's Started (0076) is called once by the daemon, and access does not
// depend on it: one that panics or does not return leaves both listeners
// serving, with one ERROR line naming the host.

const startedProvider = "test/started"

// startedConfig is a configuration over a fresh, migrated schema, carrying the
// host's section when hosted.
func startedConfig(t *testing.T, h Host, hosted bool) (path, south, north string) {
	t.Helper()
	dsn := storetest.DSN(t)
	dsn = storetest.DSNForSchema(dsn, storetest.NewSchema(t, dsn))
	south, north = listentest.Pair(t)
	doc := fmt.Sprintf("listeners:\n  south: %q\n  north: %q\ndatabase:\n  dsn: %q\n", south, north, dsn)
	if hosted {
		doc += "enterprise:\n  seats: 25\n"
	}
	path = filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(doc), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if err := Main(t.Context(), []string{"migrate", "--config", path}, &out, &errOut, h); err != nil {
		t.Fatalf("migrate: %v\n%s", err, errOut.String())
	}
	return path, south, north
}

// serveWith starts the daemon with h and waits until both listeners serve. It
// returns what the daemon logged.
func serveWith(t *testing.T, h Host, hosted bool) *syncBuffer {
	t.Helper()
	path, south, north := startedConfig(t, h, hosted)
	ctx, cancel := context.WithCancel(context.Background())
	logs := &syncBuffer{}
	done := make(chan error, 1)
	go func() { done <- Main(ctx, []string{"--config", path}, io.Discard, logs, h) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Main: %v", err)
			}
		case <-time.After(30 * time.Second):
			t.Error("Main did not return after its context ended")
		}
	})

	deadline := time.Now().Add(60 * time.Second)
	for {
		select {
		case err := <-done:
			t.Fatalf("Main returned before serving: %v\n%s", err, logs.String())
		default:
		}
		southUp := false
		if c, err := net.DialTimeout("tcp", south, time.Second); err == nil {
			_ = c.Close()
			southUp = true
		}
		if resp, err := http.Get("http://" + north + "/api/v1/session/methods"); err == nil {
			_ = resp.Body.Close()
			if southUp && resp.StatusCode == http.StatusOK {
				return logs
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the daemon never served both listeners\n%s", logs.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// startedFailures returns the daemon's host_started_failed lines.
func startedFailures(t *testing.T, logs string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(logs, "\n") {
		if !strings.Contains(line, "host_started_failed") {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("a log line is not JSON: %q", line)
		}
		out = append(out, m)
	}
	return out
}

// sessionKey is a public key for `ca issue` to certify.
func sessionKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return wire
}

func hostWithStarted(started func(context.Context)) Host {
	return Host{
		Provider: startedProvider,
		Sections: []string{"enterprise"},
		Config:   func(string, []byte) error { return nil },
		Started:  started,
	}
}

func TestAStartedThatPanicsOrDoesNotReturnLeavesControlServing(t *testing.T) {
	saved := startedTimeout
	startedTimeout = 200 * time.Millisecond
	t.Cleanup(func() { startedTimeout = saved })

	for name, c := range map[string]struct {
		started func(context.Context)
		problem string
	}{
		"panics": {
			started: func(context.Context) { panic("the host fell over") },
			problem: "panicked",
		},
		// A host that keeps running on its own goroutines returns; this one
		// runs on the daemon's and returns only when the daemon stops.
		"does not return": {
			started: func(ctx context.Context) { <-ctx.Done() },
			problem: "not_returned",
		},
	} {
		t.Run(name, func(t *testing.T) {
			var calls atomic.Int64
			logs := serveWith(t, hostWithStarted(func(ctx context.Context) {
				calls.Add(1)
				c.started(ctx)
			}), true)

			if got := calls.Load(); got != 1 {
				t.Errorf("Started was called %d times, want once", got)
			}
			lines := startedFailures(t, logs.String())
			if len(lines) != 1 {
				t.Fatalf("%d host_started_failed lines, want one\n%s", len(lines), logs.String())
			}
			if l := lines[0]; l["level"] != "ERROR" || l["provider"] != startedProvider || l["problem"] != c.problem {
				t.Errorf("the line is %v, want an ERROR naming %s and %s", l, startedProvider, c.problem)
			}
		})
	}
}

// Control alone, and a host with no Started, start and serve as before: no
// call, no line.
func TestNoStartedIsNoCall(t *testing.T) {
	for name, h := range map[string]Host{
		"Control alone":       {},
		"a host with no call": hostWithStarted(nil),
	} {
		t.Run(name, func(t *testing.T) {
			logs := serveWith(t, h, h.Provider != "")
			if lines := startedFailures(t, logs.String()); len(lines) != 0 {
				t.Errorf("logged %v", lines)
			}
		})
	}
}

// A Started needs a Provider: the line that reports it must name the host.
func TestAStartedWithNoProviderIsRefused(t *testing.T) {
	h := Host{Started: func(context.Context) {}}
	if err := h.Validate(); err == nil || !strings.Contains(err.Error(), "Started") {
		t.Errorf("a Started with no Provider = %v, want a refusal naming it", err)
	}
}

// No subcommand calls Started — each that hands the host its sections, which
// is to say each that a host's code runs in, included. Each is run to where
// it has called HostConfig; the database it then opens is not there, which
// does not matter here.
func TestNoSubcommandCallsStarted(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	doc := "listeners:\n  south: 127.0.0.1:7001\n  north: 127.0.0.1:7002\n" +
		"database:\n  dsn: postgres://nobody@127.0.0.1:1/none?sslmode=disable&connect_timeout=1\n" +
		"enterprise:\n  seats: 25\n"
	connector := filepath.Join(dir, "connector.json")
	key := filepath.Join(dir, "session.pub")
	for name, body := range map[string]string{
		path:      doc,
		connector: `{"issuer":"https://idp.example.com","client_id":"control","redirect_uri":"https://control.example.com/cb"}`,
		key:       string(ssh.MarshalAuthorizedKey(sessionKey(t))),
	} {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, args := range [][]string{
		{"audit-verify"},
		{"audit-retention", "key"},
		{"audit-retention", "rotate-key"},
		{"ca", "show", "--tenant", "acme"},
		{"ca", "rotate", "--tenant", "acme"},
		{"ca", "issue", "--tenant", "acme", "--subject", "alice", "--principals", "deploy",
			"--target", "db-1.prod", "--public-key", key},
		{"ca", "certificates", "--tenant", "acme"},
		{"identity", "connector-put", "--name", "azure", "--kind", "oidc", "--file", connector,
			"--directory-claim", "oid", "--directory-source", "okta"},
	} {
		t.Run(strings.Join(args[:min(2, len(args))], " "), func(t *testing.T) {
			var configured, started atomic.Int64
			h := hostWithStarted(func(context.Context) { started.Add(1) })
			h.Config = func(string, []byte) error { configured.Add(1); return nil }
			var out, errOut bytes.Buffer
			err := Main(t.Context(), append(args, "--config", path), &out, &errOut, h)
			if configured.Load() == 0 {
				t.Fatalf("%v never reached HostConfig, so this proves nothing about it: %v %s", args, err, errOut.String())
			}
			if got := started.Load(); got != 0 {
				t.Errorf("%v called Started %d times", args, got)
			}
		})
	}
}
