// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

//go:build e2e

package e2e

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hoplock/control/internal/identity"
)

// The directory scenarios (phase 0072): the test host's identity sync
// provisions and de-provisions people through the sink Control handed it, and
// the console's connectors federate to the topology's IdP (test/e2e/idp).

const (
	// idpOrigin is where the suite, the browser, reaches the IdP.
	idpOrigin = "http://127.0.0.1:18090"
	// directoryClaim is the claim the IdP carries each person's directory id
	// in, and the one the tied connectors name.
	directoryClaim = "ext_id"
	// syncActor is the principal every sync-caused record names.
	syncActor = "identity-sync:" + directoryProvider
	// textDeactivated is Control's words to the holder (0040), verbatim.
	textDeactivated = "Your account was deactivated by your organisation's directory."
)

// provisionGroup and provisionPerson are the directory, through the sink.
func provisionGroup(t *testing.T, source, externalID, name string) {
	t.Helper()
	mustFake(t, "upsert_group", map[string]any{"group": map[string]any{
		"source": source, "external_id": externalID, "name": name,
	}})
}

func provisionPerson(t *testing.T, source, externalID, username string, groups ...string) {
	t.Helper()
	mustFake(t, "upsert_subject", map[string]any{"subject": map[string]any{
		"source": source, "external_id": externalID, "username": username,
		"display_name": username + " (" + source + ")", "email": username + "@" + source + ".e2e.example",
		"groups": groups, "active": true,
	}})
}

func deactivate(t *testing.T, source, externalID, reasonCode string) {
	t.Helper()
	mustFake(t, "deactivate_subject", map[string]any{
		"ref": map[string]any{"source": source, "external_id": externalID}, "reason_code": reasonCode,
	})
}

// directorySubject is the subject one directory's id resolves to, as the
// north-bound subject read shows it.
func directorySubject(t *testing.T, source, externalID string) map[string]any {
	t.Helper()
	var found map[string]any
	waitFor(t, 30*time.Second, "the subject "+source+"/"+externalID, func() bool {
		var out struct {
			Subjects []map[string]any `json:"subjects"`
		}
		north(t, "/subjects?limit=500", &out)
		for _, s := range out.Subjects {
			if field(s, "directory.source") == source && field(s, "directory.external_id") == externalID {
				found = s
				return true
			}
		}
		return false
	})
	return found
}

func subjectByID(t *testing.T, id string) map[string]any {
	t.Helper()
	var s map[string]any
	north(t, "/subjects/"+url.PathEscape(id), &s)
	return s
}

// registerKey gives a provisioned subject the person's SSH key. NOTHING IN
// CONTROL DOES THIS: subject_keys has one writer, `seed`, which upserts the
// subject row as well and would overwrite what the directory provisioned. So
// the key is written the way seed writes it, straight into the store, as a
// fixture step (deploy/README.md, "What this topology cannot prove").
func registerKey(t *testing.T, who, subjectID string) {
	t.Helper()
	pub, err := os.ReadFile(filepath.Join(deployDir(), "keys", "user_"+who+".pub"))
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(pub))
	blob, err := base64.StdEncoding.DecodeString(fields[1])
	if err != nil {
		t.Fatal(err)
	}
	sql := fmt.Sprintf(`INSERT INTO subject_keys (tenant, fingerprint, subject_id, key_type, is_certificate)
		VALUES ('default', '%s', '%s', '%s', false)
		ON CONFLICT (tenant, fingerprint) DO UPDATE SET subject_id = EXCLUDED.subject_id`,
		identity.KeyFingerprint(blob), subjectID, fields[0])
	r := execIn(t, "postgres", "psql", "-U", "hoplock", "-d", "hoplock", "-v", "ON_ERROR_STOP=1", "-c", sql)
	wantExit(t, r, "registering "+who+"'s key", 0)
}

// putMapping writes and activates a claim mapping, and waits until the
// recalculation has reached every directory subject (0043): no subject is
// stale, with no directory call after the write.
func putMapping(t *testing.T, document string) {
	t.Helper()
	code, b, err := northDo(http.MethodPut, "/identity/claim-mapping", map[string]any{"document": document})
	if err != nil {
		t.Fatal(err)
	}
	if code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("PUT claim-mapping: %d %s", code, b)
	}
	waitFor(t, 90*time.Second, "stale_directory_subjects to reach zero", func() bool {
		var m map[string]any
		north(t, "/identity/claim-mapping", &m)
		n, ok := m["stale_directory_subjects"].(float64)
		return ok && n == 0
	})
}

// tieConnector writes an OIDC connector to the IdP tied to one directory
// source, with the CLI an operator uses (0040, 0042). Its document is
// deploy/control/connectors/<name>.json.
func tieConnector(t *testing.T, name, source string) {
	t.Helper()
	r := execIn(t, "control", "hoplock-control", "identity", "connector-put",
		"--config", "/etc/hoplock/control.yaml", "--name", name, "--kind", "oidc",
		"--display-name", "The "+source+" directory's sign-in",
		"--file", "/etc/hoplock/connectors/"+name+".json",
		"--directory-claim", directoryClaim, "--directory-source", source)
	wantExit(t, r, "identity connector-put "+name, 0)
}

// consoleLogin signs the IdP's person hint in to the console through
// connector, as a browser would: start the login, follow the IdP's redirect
// back to this server's callback, keep the session cookie. It returns the
// callback's status and answer, and the cookie when one was set.
func consoleLogin(t *testing.T, connector, hint string) (int, map[string]any, *http.Cookie) {
	t.Helper()
	code, b, err := northAnon(http.MethodPost, "/api/v1/session/federated/"+connector+"/start?login_hint="+url.QueryEscape(hint))
	if err != nil || code != http.StatusOK {
		t.Fatalf("start a login through %s: %d %s %v", connector, code, b, err)
	}
	var started struct {
		RedirectURL string `json:"redirect_url"`
	}
	if err := json.Unmarshal(b, &started); err != nil || !strings.HasPrefix(started.RedirectURL, idpOrigin+"/authorize?") {
		t.Fatalf("the login through %s redirects to %q, want the IdP's authorization endpoint", connector, started.RedirectURL)
	}
	browser := &http.Client{Timeout: 15 * time.Second, Transport: httpClient.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := browser.Get(started.RedirectURL)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	callback := resp.Header.Get("Location")
	if resp.StatusCode != http.StatusFound || !strings.HasPrefix(callback, northOrigin+"/api/v1/session/federated/"+connector+"/callback?") {
		t.Fatalf("the IdP answered %d, redirecting to %q", resp.StatusCode, callback)
	}
	resp, err = browser.Get(callback)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(body, &out)
	for _, c := range resp.Cookies() {
		if c.Name == "hoplock_session" && c.Value != "" {
			return resp.StatusCode, out, c
		}
	}
	return resp.StatusCode, out, nil
}

// northAnon is a north-bound request with no credential, for the routes that
// run before authentication.
func northAnon(method, path string) (int, []byte, error) {
	req, err := http.NewRequest(method, northOrigin+path, bytes.NewReader(nil))
	if err != nil {
		return 0, nil, err
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

// wantLoginRefused wants a console login refused with reason.
func wantLoginRefused(t *testing.T, connector, hint, reason string) {
	t.Helper()
	code, out, cookie := consoleLogin(t, connector, hint)
	if code != http.StatusUnauthorized || cookie != nil || field(out, "parameters.reason") != reason {
		t.Fatalf("a login through %s as %s: %d %v (cookie %v), want 401 refused %s", connector, hint, code, out, cookie != nil, reason)
	}
}

// testDirectoryDeprovisions: the directory provisions a person ahead of any
// login, they hold a real session through the real proxy and a console
// session through a connector tied to the directory; then the directory
// deactivates them. The proxy ends the session with Control's words and never
// the directory's code, a new connection is denied with the vague message and
// explain names `subject_deactivated` and the sync, the console session stops
// authenticating and a new console login is refused (0040, M28).
func testDirectoryDeprovisions(t *testing.T) {
	const (
		source = "corp"
		extID  = "00u-dave"
		reason = "e2e.terminated-in-hr"
	)
	provisionGroup(t, source, "grp-sre", "Site Reliability")
	provisionPerson(t, source, extID, "dave", "grp-sre")
	putMapping(t, mappingV1)

	dave := directorySubject(t, source, extID)
	id, _ := dave["id"].(string)
	if !strings.HasPrefix(id, "dir-") || dave["directory_managed"] != true {
		t.Fatalf("the provisioned subject: %v", dave)
	}
	if groups, _ := dave["groups"].([]any); len(groups) != 1 || groups[0] != "sre" {
		t.Fatalf("dave's groups %v, want the mapping's sre for the directory's Site Reliability", dave["groups"])
	}
	registerKey(t, "dave", id)

	// A real session, and a console session through the tied connector.
	sid, wait := hold(t, "dave", "appliance")
	tieConnector(t, "corp", source)
	code, out, cookie := consoleLogin(t, "corp", "dave")
	if code != http.StatusOK || cookie == nil || field(out, "session.subject") != id {
		t.Fatalf("dave's console login through the corp connector: %d %v, want a session for %s", code, out, id)
	}
	if code, who := whoAmI(t, cookie); code != http.StatusOK || who["subject"] != id {
		t.Fatalf("dave's console session: %d %v", code, who)
	}

	deactivate(t, source, extID, reason)
	ended := wantEnded(t, wait, "dave's session when the directory deactivated him", textDeactivated)
	wantNotContains(t, ended, "the deactivated holder's terminal", reason)

	var refused result
	waitFor(t, 30*time.Second, "dave to be refused once deactivated", func() bool {
		refused, _ = sshE(session{who: "dave", target: "appliance", command: "true"})
		return strings.Contains(refused.output(), textDenied)
	})
	wantNotContains(t, refused, "a deactivated subject's new connection", reason)
	wantNotContains(t, refused, "a deactivated subject's new connection", textOutage)
	entry := explainStanding(t, sessionIDOf(t, refused))
	if entry["code"] != "subject_deactivated" || field(entry, "placed_by.principal") != syncActor ||
		entry["source"] != source || entry["reason_code"] != reason {
		t.Fatalf("explain names the deactivation as %v, want subject_deactivated by %s from %s", entry, syncActor, source)
	}

	// The console session stops authenticating, and a new login through the
	// tied connector is refused.
	if code, _ := whoAmI(t, cookie); code != http.StatusUnauthorized {
		t.Fatalf("dave's console session after the deactivation: %d, want 401", code)
	}
	wantLoginRefused(t, "corp", "dave", identity.RejectFederationSubjectDeactivated)

	// The records: the deactivation carrying the source, and the revocations
	// it owed, each with the sync as actor.
	rec := recordFor(t, "identity_sync.subject_deactivated", "external_id", extID)
	wantActor(t, rec, syncActor)
	if rec.Attributes["source"] != source {
		t.Fatalf("identity_sync.subject_deactivated carries source %q, want %s", rec.Attributes["source"], source)
	}
	for _, kind := range []string{"cache_invalidate", "session_kill"} {
		waitFor(t, 30*time.Second, "the "+kind+" the deactivation published, by the sync", func() bool {
			for _, r := range recordsByEvent(t, "operator.revocation.published") {
				if r.Attributes["operator.type"] == kind && r.Attributes["principal_id"] == syncActor &&
					strings.Contains(r.Body, id) {
					return true
				}
			}
			return false
		})
	}
	if rec := recordsOf(t, sid); len(rec) == 0 {
		t.Fatalf("the ended session %s left no record", sid)
	}
	testAuditVerify(t)
}

// The claim mappings the directory scenarios write. Version 1: each
// directory's group mapped where it is named. Version 2 (two_directories)
// scopes the shared group to one directory and requires scoping.
const mappingV1 = `schema_version: 1
description: the end-to-end directories (phase 0072)
groups:
  claim: groups
  map:
    - external: Site Reliability
      directories: [corp]
      group: sre
    - external: admins
      directories: [corp]
      group: automation
    - external: admins
      directories: [lab]
      group: lab-admins
    - external: BigCorporationAdmins
      directories: [corp, lab]
      group: sre
`

const mappingV2 = `schema_version: 1
description: the end-to-end directories, the shared group scoped to the lab (phase 0072)
groups:
  claim: groups
  require_directories: true
  map:
    - external: Site Reliability
      directories: [corp]
      group: sre
    - external: admins
      directories: [corp]
      group: automation
    - external: admins
      directories: [lab]
      group: lab-admins
    - external: BigCorporationAdmins
      directories: [lab]
      group: sre
`

// testTwoDirectories: two directories feed one tenant (0042). Two people
// with one ExternalID in common are two subjects, each reached by a console
// login through its own source's connector; deactivating one ends that
// person's session and leaves the other's open and authorizing. Then the
// groups the directories share (0043): each subject gets its own directory's
// `admins` and both the shared group; a mapping that scopes the shared entry
// to one directory, with no directory call after it, takes the access away
// once the recalculation has reached every subject, through the real proxy.
func testTwoDirectories(t *testing.T) {
	const shared = "00u-shared"
	provisionGroup(t, "corp", "grp-admins", "admins")
	provisionGroup(t, "corp", "grp-bca", "BigCorporationAdmins")
	provisionGroup(t, "lab", "lab-admins-id", "admins")
	provisionGroup(t, "lab", "lab-bca-id", "BigCorporationAdmins")
	provisionPerson(t, "corp", shared, "erin", "grp-admins", "grp-bca")
	provisionPerson(t, "lab", shared, "frank", "lab-admins-id", "lab-bca-id")
	putMapping(t, mappingV1)

	erin, frank := directorySubject(t, "corp", shared), directorySubject(t, "lab", shared)
	erinID, _ := erin["id"].(string)
	frankID, _ := frank["id"].(string)
	if erinID == frankID || !strings.HasPrefix(erinID, "dir-") || !strings.HasPrefix(frankID, "dir-") {
		t.Fatalf("one ExternalID in two directories: subjects %q and %q, want two dir- subjects", erinID, frankID)
	}
	wantGroups(t, erin, "automation", "sre")
	wantGroups(t, frank, "lab-admins", "sre")
	registerKey(t, "erin", erinID)
	registerKey(t, "frank", frankID)

	// A console login through each tied connector, carrying the shared id,
	// reaches its own source's subject.
	tieConnector(t, "lab", "lab")
	for _, c := range []struct{ connector, want string }{{"corp", erinID}, {"lab", frankID}} {
		code, out, cookie := consoleLogin(t, c.connector, "shared")
		if code != http.StatusOK || cookie == nil || field(out, "session.subject") != c.want {
			t.Fatalf("a login through %s carrying %s: %d %v, want %s", c.connector, shared, code, out, c.want)
		}
	}

	// Deactivating one through its DirectoryRef ends that person's session
	// and leaves the other's open and authorizing.
	erinSID, erinWait := hold(t, "erin", "appliance")
	_, frankWait := hold(t, "frank", "appliance")
	deactivate(t, "lab", shared, "e2e.left-the-lab")
	wantEnded(t, frankWait, "frank's session when the lab deactivated him", textDeactivated)
	erinDone := make(chan result, 1)
	go func() { erinDone <- erinWait() }()
	select {
	case r := <-erinDone:
		t.Fatalf("erin's session ended when the lab deactivated frank:\n%s", r)
	case <-time.After(5 * time.Second):
	}
	still := ssh(t, session{who: "erin", target: "appliance", command: "id -un"})
	wantExit(t, still, "erin, after the other directory's deactivation", 0)
	if !deactivated(t, frankID) || deactivated(t, erinID) {
		t.Fatalf("after the lab's deactivation: frank deactivated %v, erin deactivated %v", deactivated(t, frankID), deactivated(t, erinID))
	}

	// Scope the shared entry to the lab and require scoping, with no
	// directory call after it: erin's sre came only from the shared group, so
	// once the recalculation has reached her the real proxy refuses her.
	before := len(recordsByEvent(t, "operator.claim_mapping.applied"))
	putMapping(t, mappingV2)
	wantGroups(t, subjectByID(t, erinID), "automation")
	var refused result
	waitFor(t, 30*time.Second, "erin to be refused once the shared group no longer maps for corp", func() bool {
		refused, _ = sshE(session{who: "erin", target: "appliance", command: "true"})
		return strings.Contains(refused.output(), textDenied)
	})
	wantNotContains(t, refused, "the access the mapping took away", textOutage)
	if after := recordsByEvent(t, "operator.claim_mapping.applied"); len(after) <= before {
		t.Fatalf("no operator.claim_mapping.applied after the scoped mapping (%d before, %d after)", before, len(after))
	}
	ds := decisionsOf(t, sessionIDOf(t, refused))
	if len(ds) != 1 || field(ds[0].Inputs, "subject.directory_source") != "corp" {
		t.Fatalf("the refused decision's subject: %v, want directory_source corp", ds)
	}
	// The mapping ended nothing (0043), so erin's first session is still
	// open; the handler ends it rather than the suite waiting it out.
	execute(t, map[string]any{"kind": "kill_session", "action_id": runID + "-erin-done", "session_id": erinSID})
	<-erinDone
	testAuditVerify(t)
}

func wantGroups(t *testing.T, subject map[string]any, want ...string) {
	t.Helper()
	got, _ := subject["groups"].([]any)
	if len(got) != len(want) {
		t.Fatalf("subject %v: groups %v, want %v", subject["id"], got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("subject %v: groups %v, want %v", subject["id"], got, want)
		}
	}
}

func deactivated(t *testing.T, id string) bool {
	t.Helper()
	return subjectByID(t, id)["deactivated"] == true
}
