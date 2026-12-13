// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package north_test

import (
	"bytes"
	"io"
	"net/http"
	"slices"
	"strconv"
	"testing"

	"github.com/hoplock/control/internal/access"
	"github.com/hoplock/control/internal/httpapi/north"
	"github.com/hoplock/control/internal/identity"
	"github.com/hoplock/control/internal/store/storetest"
)

// The asker's groups on a grant request (0077), over the wire. The workflow is
// handed the groups Control holds for whoever raised a request, read from the
// store and never from the credential; a machine token has none. Only the
// workflow is handed them: no north-bound read of the request changes.
func TestTheAskersGroupsReachTheWorkflowAndNoNorthBoundRead(t *testing.T) {
	wf := &recordingWorkflow{}
	f := newServerWithGrants(t, access.Options{Workflow: wf, WorkflowProvider: "example/workflow"})
	const dana = "dana@example.com"
	if err := f.st.Subjects().Upsert(t.Context(), "tenant-a", storetest.Subject(dana, "dba", "sre")); err != nil {
		t.Fatalf("dana's subject row: %v", err)
	}
	admin, _ := f.session(t, dana, "oidc-corp", false, identity.RoleGrantAdmin)
	alice, _ := f.requester(t, "alice@example.com")

	// An administrator's create, by a session.
	if resp := f.do(t, "POST", grantsPath, admin, jsonBody(t, aGrant)); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create by a session: status %d: %+v", resp.StatusCode, decodeError(t, resp))
	}
	bySession := wf.last()
	if bySession.RequestedBy.ID != dana || !slices.Equal(bySession.RequestedBy.Groups, []string{"dba", "sre"}) {
		t.Errorf("a session's request: RequestedBy = %+v, want %s with [dba sre]", bySession.RequestedBy, dana)
	}

	// An administrator's create, by a machine token.
	token, principal := f.tokenFor(t, identity.RoleGrantAdmin)
	if resp := f.do(t, "POST", grantsPath, token, jsonBody(t, aGrant)); resp.StatusCode != http.StatusAccepted {
		t.Fatalf("create by a token: status %d", resp.StatusCode)
	}
	if sub := wf.last(); sub.RequestedBy.ID != principal || len(sub.RequestedBy.Groups) != 0 {
		t.Errorf("a token's request: RequestedBy = %+v, want %s with no groups", sub.RequestedBy, principal)
	}

	// Nothing north-bound moves. The session's request is approved first, so
	// a read applies nothing and every read of it is the same; then each read
	// at every served version is taken with the groups kept, and again with
	// them cleared, and the two answer byte for byte alike.
	id := bySession.RequestID
	wf.approve("wf-" + id)
	reads := map[string]string{
		"/api/v1/tenants/tenant-a/grant-requests/" + id: admin,
		ownPath + "/" + id: alice,
	}
	for path, cred := range reads {
		if resp := f.do(t, "GET", path, cred, nil); resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: %d", path, resp.StatusCode)
		}
	}
	readAll := func() map[string][]byte {
		t.Helper()
		out := map[string][]byte{}
		for path, cred := range reads {
			for v := north.MinAPIVersion; v <= north.APIVersion; v++ {
				out[path+" at "+strconv.Itoa(v)] = getAt(t, f, path, cred, v)
			}
		}
		return out
	}
	kept := readAll()
	if _, err := f.st.Pool().Exec(t.Context(),
		`UPDATE grant_requests SET requested_by_groups = '{}' WHERE tenant = 'tenant-a' AND request_id = $1`, id); err != nil {
		t.Fatalf("clear the groups: %v", err)
	}
	cleared := readAll()
	for key, body := range kept {
		if !bytes.Equal(body, cleared[key]) {
			t.Errorf("GET %s answers differently with the asker's groups kept:\n%s\nand cleared:\n%s", key, body, cleared[key])
		}
	}
}

// getAt reads a path declaring an API version, and answers its body.
func getAt(t *testing.T, f *serverFixture, path, cred string, version int) []byte {
	t.Helper()
	req, err := http.NewRequest("GET", f.http.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+cred)
	req.Header.Set(north.APIVersionHeader, strconv.Itoa(version))
	resp, err := f.http.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s at version %d: %d %s", path, version, resp.StatusCode, body)
	}
	return body
}
