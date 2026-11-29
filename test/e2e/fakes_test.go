// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// The scenarios that drive the test host's fakes (phase 0072): an
// ext.ActionHandler and an ext.IdentitySync registered in test/e2e/host's
// registry, each calling only what Control handed its Start. The suite drives
// them through a spool directory in the control container
// (test/e2e/host/fakes.go), by running the host binary's `e2e-fake` command
// there: no route on either listener this server binds.

const (
	// The fakes' providers, as every record they cause names them.
	soarProvider      = "hoplock/e2e-soar"
	directoryProvider = "hoplock/e2e-directory"
)

// runID keeps this run's action ids its own. An action id is idempotent per
// tenant for ever, so a second run against a topology left up would otherwise
// be handed the first run's results and kill nothing.
var runID = fmt.Sprintf("e2e-%d", time.Now().Unix())

// fakeAnswer is what the fakes report back: the executor's result, or the
// kind of the error Control returned.
type fakeAnswer struct {
	Result *struct {
		ActionID   string `json:"action_id"`
		Affected   int    `json:"affected"`
		ReasonCode string `json:"reason_code"`
	} `json:"result"`
	Kind  string `json:"error_kind"`
	Error string `json:"error"`
}

// fake sends one request to the fakes and returns their answer. A transport
// failure fails the scenario; an error Control returned is the caller's to
// judge.
func fake(t *testing.T, op string, payload any) fakeAnswer {
	t.Helper()
	body, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	r := run(t, string(body), "docker", "compose", "exec", "-T", "control", "hoplock-control", "e2e-fake", op)
	if r.code != 0 {
		t.Fatalf("e2e-fake %s: %s", op, r)
	}
	var a fakeAnswer
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.stdout)), &a); err != nil {
		t.Fatalf("e2e-fake %s answered %q: %v", op, r.stdout, err)
	}
	return a
}

// mustFake is fake when nothing but success will do.
func mustFake(t *testing.T, op string, payload any) fakeAnswer {
	t.Helper()
	a := fake(t, op, payload)
	if a.Kind != "" {
		t.Fatalf("e2e-fake %s %v: Control answered %s: %s", op, payload, a.Kind, a.Error)
	}
	return a
}

// execute has the action handler execute one action.
func execute(t *testing.T, action map[string]any) fakeAnswer {
	t.Helper()
	a := mustFake(t, "execute", map[string]any{"action": action})
	if a.Result == nil {
		t.Fatalf("execute %v: no result", action)
	}
	return a
}

// hold opens a session that stays open until something ends it, and returns
// its session id and a func that waits for its end.
func hold(t *testing.T, who, target string) (string, func() result) {
	t.Helper()
	previous := latestSession(t, who, target)
	wait := background(session{who: who, target: target, command: "echo live; sleep 120"})
	var sid string
	waitFor(t, 30*time.Second, "a held session of "+who+" on "+target, func() bool {
		sid = latestSession(t, who, target)
		return sid != "" && sid != previous
	})
	return sid, wait
}

// latestSession is the newest started session of who on target, or "".
func latestSession(t *testing.T, who, target string) string {
	t.Helper()
	var out struct {
		Records []record `json:"records"`
	}
	north(t, "/audit/records?kind=session_start&limit=1&login="+who+"&target="+target, &out)
	if len(out.Records) == 0 {
		return ""
	}
	return out.Records[0].SessionID
}

// wantEnded waits for a held session to end and wants the user told text, and
// never a crash: a non-zero exit with Control's words on the terminal.
func wantEnded(t *testing.T, wait func() result, what, text string) result {
	t.Helper()
	done := make(chan result, 1)
	go func() { done <- wait() }()
	select {
	case r := <-done:
		if r.code == 0 {
			t.Fatalf("%s: the session ended cleanly:\n%s", what, r)
		}
		wantContains(t, r, what, text)
		return r
	case <-time.After(60 * time.Second):
		t.Fatalf("%s: the session was still open a minute later", what)
	}
	return result{}
}

// explainStanding is the one standing denial explain names for a refused
// session.
func explainStanding(t *testing.T, sid string) map[string]any {
	t.Helper()
	ds := decisionsOf(t, sid)
	if len(ds) != 1 {
		t.Fatalf("explain %s: want one decision, got %d", sid, len(ds))
	}
	d := ds[0]
	if d.Effect != "deny" || d.Rule != "" {
		t.Fatalf("explain %s: effect %q rule %q, want a deny no rule decided", sid, d.Effect, d.Rule)
	}
	standing, _ := field(d.Inputs, "standing").([]any)
	if len(standing) != 1 {
		t.Fatalf("explain %s: want one standing denial in its inputs: %v", sid, d.Inputs["standing"])
	}
	entry, _ := standing[0].(map[string]any)
	if codes, _ := field(d.Explanation, "standing").([]any); len(codes) != 1 || codes[0] != entry["code"] {
		t.Fatalf("explain %s: the explanation names %v where the inputs hold %v", sid, d.Explanation["standing"], entry["code"])
	}
	return entry
}

// recordsByEvent is every stored record of one event, newest first.
func recordsByEvent(t *testing.T, event string) []record {
	t.Helper()
	var out struct {
		Records []record `json:"records"`
	}
	north(t, "/audit/records?limit=500&event="+url.QueryEscape(event), &out)
	return out.Records
}

// recordFor is the newest record of event whose attribute key is value.
func recordFor(t *testing.T, event, key, value string) record {
	t.Helper()
	var found record
	waitFor(t, 30*time.Second, event+" with "+key+"="+value, func() bool {
		for _, rec := range recordsByEvent(t, event) {
			if rec.Attributes[key] == value {
				found = rec
				return true
			}
		}
		return false
	})
	return found
}

// wantActor wants a record's actor to be principal: an extension acts as
// itself, never as a person (0039, 0040). A record's subject is what it acted
// on, not who acted.
func wantActor(t *testing.T, rec record, principal string) {
	t.Helper()
	if got := rec.Attributes["principal_id"]; got != principal {
		t.Fatalf("%s %s: actor %q, want %q:\n%s", rec.Event, rec.RecordID, got, principal, rec.Body)
	}
}

// testInboundAction: an external system's action, executed by the handler
// through the executor Control handed it, ends a real session with Control's
// reason on the user's terminal; a lock refuses the subject with the vague
// message, explain names the lock and who placed it, and it ends a session the
// subject still held; the unlock lets them back in; every act is recorded with
// the handler as actor (0039, M28). It uses carol, whom the seed holds for
// exactly this, so a lock gone wrong never strands alice.
func testInboundAction(t *testing.T) {
	const (
		who     = "carol"
		subject = "carol@e2e.example"
		target  = "appliance"
		text    = "e2e: the SOAR platform ended this session"
	)
	handler := "action-handler:" + soarProvider

	// kill_session with the handler's words, then with none: Control's own.
	sid, wait := hold(t, who, target)
	killed := execute(t, map[string]any{
		"kind": "kill_session", "action_id": runID + "-kill-text", "session_id": sid,
		"reason_code": "e2e.detection", "reason_text": text, "external_ref": "INC-0072-1",
	})
	if killed.Result.Affected != 1 {
		t.Fatalf("kill_session: affected %d, want the one kill published", killed.Result.Affected)
	}
	wantEnded(t, wait, "a session the handler killed, with its words", text)

	sid, wait = hold(t, who, target)
	execute(t, map[string]any{"kind": "kill_session", "action_id": runID + "-kill-plain", "session_id": sid})
	wantEnded(t, wait, "a session the handler killed with no words", "Your session was ended as part of a security response.")

	// lock_subject: the session carol still holds is ended, and a new one is
	// refused with the vague message.
	_, wait = hold(t, who, target)
	lockID := runID + "-lock"
	locked := execute(t, map[string]any{
		"kind": "lock_subject", "action_id": lockID, "subject_id": subject,
		"reason_code": "e2e.compromised", "external_ref": "INC-0072-2",
	})
	if locked.Result.Affected != 1 {
		t.Fatalf("lock_subject: affected %d reason %q, want the lock placed", locked.Result.Affected, locked.Result.ReasonCode)
	}
	wantEnded(t, wait, "the session carol held when she was locked", "Your access was suspended as part of a security response.")

	var refused result
	waitFor(t, 30*time.Second, "carol to be refused under the lock", func() bool {
		refused, _ = sshE(session{who: who, target: target, command: "true"})
		return strings.Contains(refused.output(), textDenied)
	})
	wantNotContains(t, refused, "a locked subject", textOutage)
	wantNotContains(t, refused, "a locked subject", "security response")
	entry := explainStanding(t, sessionIDOf(t, refused))
	if entry["code"] != "subject_locked" || field(entry, "placed_by.principal") != handler ||
		entry["action_id"] != lockID || entry["external_ref"] != "INC-0072-2" {
		t.Fatalf("explain names the lock as %v, want subject_locked placed by %s under %s for INC-0072-2", entry, handler, lockID)
	}
	if s := field(entry, "placed_by.subject"); s != "" && s != nil {
		t.Fatalf("the lock was placed by the person %v; a handler acts as no one", s)
	}

	// unlock_subject: carol connects again where policy permits.
	unlocked := execute(t, map[string]any{"kind": "unlock_subject", "action_id": runID + "-unlock", "subject_id": subject})
	if unlocked.Result.Affected != 1 {
		t.Fatalf("unlock_subject: affected %d reason %q, want the lock lifted", unlocked.Result.Affected, unlocked.Result.ReasonCode)
	}
	waitFor(t, 30*time.Second, "carol to connect again once unlocked", func() bool {
		r, _ := sshE(session{who: who, target: target, command: "id -un"})
		return r.code == 0 && strings.TrimSpace(r.stdout) == "netadmin"
	})

	// Each act's record, with the handler as actor and the action id.
	for _, want := range []struct{ event, action string }{
		{"operator.revocation.published", runID + "-kill-text"},
		{"operator.revocation.published", runID + "-kill-plain"},
		{"operator.subject.locked", lockID},
		{"operator.subject.unlocked", runID + "-unlock"},
	} {
		rec := recordFor(t, want.event, "action_id", want.action)
		wantActor(t, rec, handler)
	}
	if rec := recordFor(t, "operator.subject.locked", "action_id", lockID); rec.Attributes["external_ref"] != "INC-0072-2" {
		t.Fatalf("the lock's record carries external_ref %q", rec.Attributes["external_ref"])
	}
	testAuditVerify(t)
}

// whoAmI is GET /api/v1/session with a console session's cookie.
func whoAmI(t *testing.T, cookie *http.Cookie) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, northOrigin+"/api/v1/session", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(cookie)
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}
