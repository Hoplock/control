// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

//go:build e2e

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hoplock/control/ext"
)

// The fakes the scenario suite drives (phase 0072): an ext.ActionHandler whose
// only job is to call the executor Start hands it, and an ext.IdentitySync
// whose only job is to call the sink Start hands it. Each is registered in the
// host's registry exactly as a host registers its own (M15), so every act they
// perform goes through the same executor and sink a real SOAR platform or
// directory would reach.
//
// HOW THE SUITE DRIVES THEM is a spool directory inside the control container,
// and nothing else. The suite runs `hoplock-control e2e-fake <op>` in that
// container through `docker compose exec` (runFakeClient, below): the command
// writes one request file into the spool and waits for the answer file the
// running server's fake writes beside it. That channel binds no port and adds
// no route to either listener this server serves (PROTOCOL §3's debug-endpoint
// rule, TestNoGoFileBindsADebugRoute), it is reachable only by whoever can
// exec into the container, which in this topology is the suite, and it exists
// only in this binary, which is built under the e2e tag by deploy/build.sh and
// never ships.

const (
	// providerSOAR and providerDirectory name the fakes in every record they
	// cause: `action-handler:hoplock/e2e-soar`, `identity-sync:hoplock/e2e-directory`.
	providerSOAR      = "hoplock/e2e-soar"
	providerDirectory = "hoplock/e2e-directory"

	// spoolEnv overrides the spool directory; the topology uses the default.
	spoolEnv     = "HOPLOCK_E2E_SPOOL"
	defaultSpool = "/var/lib/hoplock-e2e/spool"
	// tenantEnv names the tenant the fakes act in; the topology's is the
	// default (deploy/control/control.yaml).
	tenantEnv     = "HOPLOCK_E2E_TENANT"
	defaultTenant = "default"

	// pollEvery is how often the server's side looks for a request.
	pollEvery = 100 * time.Millisecond
	// fakeCallTimeout bounds one executor or sink call.
	fakeCallTimeout = 60 * time.Second
)

func spoolDir() string {
	if d := os.Getenv(spoolEnv); d != "" {
		return d
	}
	return defaultSpool
}

// --- the wire between the suite and the fakes ---

// fakeRequest is one request file.
type fakeRequest struct {
	Op string `json:"op"`
	// Action is for `execute`.
	Action *wireAction `json:"action,omitempty"`
	// Subject is for `upsert_subject`, Group for `upsert_group`.
	Subject *wireSubject `json:"subject,omitempty"`
	Group   *wireGroup   `json:"group,omitempty"`
	// Ref and ReasonCode are for `deactivate_subject` and `delete_group`.
	Ref        *wireRef `json:"ref,omitempty"`
	ReasonCode string   `json:"reason_code,omitempty"`
}

// fakeResponse is one answer file. Error is the ext.Error kind Control
// returned, or empty.
type fakeResponse struct {
	Result *wireResult `json:"result,omitempty"`
	Kind   string      `json:"error_kind,omitempty"`
	Error  string      `json:"error,omitempty"`
}

type wireAction struct {
	Kind        string `json:"kind"`
	ActionID    string `json:"action_id"`
	SubjectID   string `json:"subject_id,omitempty"`
	SessionID   string `json:"session_id,omitempty"`
	TargetID    string `json:"target_id,omitempty"`
	GrantID     string `json:"grant_id,omitempty"`
	IfPlacedBy  string `json:"if_placed_by,omitempty"`
	ReasonCode  string `json:"reason_code,omitempty"`
	ReasonText  string `json:"reason_text,omitempty"`
	ExternalRef string `json:"external_ref,omitempty"`
}

type wireResult struct {
	ActionID   string    `json:"action_id"`
	Affected   int       `json:"affected"`
	AppliedAt  time.Time `json:"applied_at"`
	ReasonCode string    `json:"reason_code,omitempty"`
}

type wireSubject struct {
	Source      string            `json:"source"`
	ExternalID  string            `json:"external_id"`
	Username    string            `json:"username"`
	DisplayName string            `json:"display_name,omitempty"`
	Email       string            `json:"email,omitempty"`
	Groups      []string          `json:"groups,omitempty"`
	Active      bool              `json:"active"`
	Attributes  map[string]string `json:"attributes,omitempty"`
}

type wireGroup struct {
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
	Name       string `json:"name"`
}

type wireRef struct {
	Source     string `json:"source"`
	ExternalID string `json:"external_id"`
}

var actionKinds = map[string]ext.ActionKind{
	"kill_session":      ext.ActionKillSession,
	"lock_subject":      ext.ActionLockSubject,
	"unlock_subject":    ext.ActionUnlockSubject,
	"revoke_grant":      ext.ActionRevokeGrant,
	"quarantine_target": ext.ActionQuarantineTarget,
}

// --- the server's side ---

// driver holds what the two Starts handed over and answers the spool. One
// goroutine serves both fakes, so requests are applied in the order written.
type driver struct {
	tenant ext.Tenant
	dir    string

	mu   sync.Mutex
	exec ext.ActionExecutor
	sink ext.SyncSink
	once sync.Once
	stop context.CancelFunc
	done chan struct{}
}

func newDriver() *driver {
	tenant := os.Getenv(tenantEnv)
	if tenant == "" {
		tenant = defaultTenant
	}
	return &driver{tenant: ext.Tenant(tenant), dir: spoolDir(), done: make(chan struct{})}
}

// start begins answering the spool, once. ctx is the server's lifetime.
func (d *driver) start(ctx context.Context) error {
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		return ext.Errorf(ext.PointActionHandler, providerSOAR, "Start", ext.KindInternal, "spool: %v", err)
	}
	d.once.Do(func() {
		served, cancel := context.WithCancel(ctx)
		d.mu.Lock()
		d.stop = cancel
		d.mu.Unlock()
		go d.serve(served)
	})
	return nil
}

func (d *driver) halt(ctx context.Context) {
	d.mu.Lock()
	stop := d.stop
	d.mu.Unlock()
	if stop == nil {
		return
	}
	stop()
	select {
	case <-d.done:
	case <-ctx.Done():
	}
}

func (d *driver) serve(ctx context.Context) {
	defer close(d.done)
	tick := time.NewTicker(pollEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		pending, _ := filepath.Glob(filepath.Join(d.dir, "*.req"))
		sort.Strings(pending)
		for _, path := range pending {
			d.answer(ctx, path)
		}
	}
}

// answer applies one request file and writes its answer beside it.
func (d *driver) answer(ctx context.Context, path string) {
	var resp fakeResponse
	raw, err := os.ReadFile(path)
	if err == nil {
		var req fakeRequest
		if err = json.Unmarshal(raw, &req); err == nil {
			callCtx, cancel := context.WithTimeout(ctx, fakeCallTimeout)
			resp = d.apply(callCtx, req)
			cancel()
		}
	}
	if err != nil {
		resp = fakeResponse{Kind: "request", Error: err.Error()}
	}
	out, _ := json.Marshal(resp)
	base := strings.TrimSuffix(path, ".req")
	_ = os.WriteFile(base+".tmp", out, 0o600)
	_ = os.Rename(base+".tmp", base+".res")
	_ = os.Remove(path)
}

func (d *driver) apply(ctx context.Context, req fakeRequest) fakeResponse {
	d.mu.Lock()
	exec, sink := d.exec, d.sink
	d.mu.Unlock()

	var err error
	switch req.Op {
	case "execute":
		if exec == nil || req.Action == nil {
			return fakeResponse{Kind: "request", Error: "execute needs a started action handler and an action"}
		}
		kind, known := actionKinds[req.Action.Kind]
		if !known {
			return fakeResponse{Kind: "request", Error: "unknown action kind " + req.Action.Kind}
		}
		a := req.Action
		var res ext.ActionResult
		res, err = exec.Execute(ctx, ext.Action{
			Tenant: d.tenant, Kind: kind, ActionID: a.ActionID,
			SubjectID: a.SubjectID, SessionID: a.SessionID, TargetID: a.TargetID, GrantID: a.GrantID,
			IfPlacedBy: a.IfPlacedBy, ReasonCode: a.ReasonCode, ReasonText: a.ReasonText,
			ExternalRef: a.ExternalRef, RequestedAt: time.Now().UTC(),
		})
		if err == nil {
			return fakeResponse{Result: &wireResult{
				ActionID: res.ActionID, Affected: res.Affected, AppliedAt: res.AppliedAt, ReasonCode: res.ReasonCode,
			}}
		}
	case "upsert_subject", "upsert_group", "deactivate_subject", "delete_group":
		if sink == nil {
			return fakeResponse{Kind: "request", Error: req.Op + " needs a started identity sync"}
		}
		err = d.sinkCall(ctx, sink, req)
	default:
		return fakeResponse{Kind: "request", Error: "unknown op " + req.Op}
	}
	if err == nil {
		return fakeResponse{}
	}
	return fakeResponse{Kind: ext.KindOf(err).String(), Error: err.Error()}
}

func (d *driver) sinkCall(ctx context.Context, sink ext.SyncSink, req fakeRequest) error {
	// The directory's own modification time orders its writes (SyncSink's
	// ORDER), so each call is stamped now: the suite's calls are in order.
	now := time.Now().UTC()
	switch req.Op {
	case "upsert_subject":
		if req.Subject == nil {
			return errors.New("upsert_subject needs a subject")
		}
		s := req.Subject
		return sink.UpsertSubject(ctx, ext.SyncedSubject{
			Tenant: d.tenant, Source: s.Source, ExternalID: s.ExternalID, Username: s.Username,
			DisplayName: s.DisplayName, Email: s.Email, Groups: s.Groups, Active: s.Active,
			Attributes: s.Attributes, UpdatedAt: now,
		})
	case "upsert_group":
		if req.Group == nil {
			return errors.New("upsert_group needs a group")
		}
		g := req.Group
		return sink.UpsertGroup(ctx, ext.SyncedGroup{
			Tenant: d.tenant, Source: g.Source, ExternalID: g.ExternalID, Name: g.Name, UpdatedAt: now,
		})
	}
	if req.Ref == nil {
		return errors.New(req.Op + " needs a ref")
	}
	ref := ext.DirectoryRef{Tenant: d.tenant, Source: req.Ref.Source, ExternalID: req.Ref.ExternalID}
	if req.Op == "deactivate_subject" {
		return sink.DeactivateSubject(ctx, ref, req.ReasonCode)
	}
	return sink.DeleteGroup(ctx, ref)
}

// actionFake is the ext.ActionHandler.
type actionFake struct{ d *driver }

func (f actionFake) Start(ctx context.Context, exec ext.ActionExecutor) error {
	f.d.mu.Lock()
	f.d.exec = exec
	f.d.mu.Unlock()
	return f.d.start(ctx)
}

func (f actionFake) Stop(ctx context.Context) error { f.d.halt(ctx); return nil }

// syncFake is the ext.IdentitySync.
type syncFake struct{ d *driver }

func (f syncFake) Start(ctx context.Context, sink ext.SyncSink) error {
	f.d.mu.Lock()
	f.d.sink = sink
	f.d.mu.Unlock()
	return f.d.start(ctx)
}

func (f syncFake) Stop(ctx context.Context) error { f.d.halt(ctx); return nil }

// registerFakes puts both fakes in registry, sharing one driver.
func registerFakes(registry *ext.Registry) error {
	d := newDriver()
	if err := registry.RegisterActionHandler(ext.Registration{Provider: providerSOAR}, actionFake{d}); err != nil {
		return err
	}
	return registry.RegisterIdentitySync(ext.Registration{Provider: providerDirectory}, syncFake{d})
}

// --- the suite's side ---

// fakeCommand is the subcommand the suite runs in the container.
const fakeCommand = "e2e-fake"

// runFakeClient is `hoplock-control e2e-fake <op>`: it reads the request's
// payload (JSON) from stdin, spools it, waits for the running server's answer
// and prints it. It exits non-zero only when it could not get an answer; an
// error Control returned is in the answer, for the suite to judge.
func runFakeClient(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: hoplock-control %s <execute|upsert_subject|upsert_group|deactivate_subject|delete_group> < payload.json", fakeCommand)
	}
	var payload map[string]json.RawMessage
	if err := json.NewDecoder(os.Stdin).Decode(&payload); err != nil {
		return fmt.Errorf("%s: the payload on stdin is not a JSON object: %w", fakeCommand, err)
	}
	if payload == nil {
		payload = map[string]json.RawMessage{}
	}
	op, _ := json.Marshal(args[0])
	payload["op"] = op
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	dir := spoolDir()
	base := filepath.Join(dir, fmt.Sprintf("%020d-%d", time.Now().UnixNano(), os.Getpid()))
	if err := os.WriteFile(base+".tmp", body, 0o600); err != nil {
		return fmt.Errorf("%s: %w (is the server running?)", fakeCommand, err)
	}
	if err := os.Rename(base+".tmp", base+".req"); err != nil {
		return err
	}
	deadline := time.Now().Add(fakeCallTimeout + 30*time.Second)
	for time.Now().Before(deadline) {
		answer, err := os.ReadFile(base + ".res")
		if err == nil {
			_ = os.Remove(base + ".res")
			_, err = os.Stdout.Write(append(answer, '\n'))
			return err
		}
		time.Sleep(pollEvery)
	}
	_ = os.Remove(base + ".req")
	return fmt.Errorf("%s: no answer from the server's fakes within %s", fakeCommand, fakeCallTimeout+30*time.Second)
}
