// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// nowForTest is a non-zero instant for arguments that refuse the zero value.
// Its value is irrelevant: every call below is expected to fail on the tenant
// before anything looks at a timestamp.
func nowForTest() time.Time { return time.Unix(1, 0).UTC() }

// repositoryInterfaces is every repository this package exposes. A new one is
// added here in the same commit that declares it; the test below is the reason
// the list is worth maintaining by hand rather than discovering.
var repositoryInterfaces = map[string]reflect.Type{
	"SubjectRepository":      reflect.TypeOf((*SubjectRepository)(nil)).Elem(),
	"TargetRepository":       reflect.TypeOf((*TargetRepository)(nil)).Elem(),
	"ProxyRepository":        reflect.TypeOf((*ProxyRepository)(nil)).Elem(),
	"PolicyBundleRepository": reflect.TypeOf((*PolicyBundleRepository)(nil)).Elem(),
	"DecisionRepository":     reflect.TypeOf((*DecisionRepository)(nil)).Elem(),
	"AuditRepository":        reflect.TypeOf((*AuditRepository)(nil)).Elem(),
	"GrantRepository":        reflect.TypeOf((*GrantRepository)(nil)).Elem(),
	"UIDCursorRepository":    reflect.TypeOf((*UIDCursorRepository)(nil)).Elem(),

	// Access grants (0012).
	"GrantRequestRepository": reflect.TypeOf((*GrantRequestRepository)(nil)).Elem(),

	// External access context (0013), and the ends that named no window
	// (0017).
	"AccessContextBindingRepository":   reflect.TypeOf((*AccessContextBindingRepository)(nil)).Elem(),
	"AccessContextWindowEndRepository": reflect.TypeOf((*AccessContextWindowEndRepository)(nil)).Elem(),

	// Identity, federation and credentials (0011). 0012 found these missing
	// from this list; every one of them already named its tenant, and now a
	// method added to them later has to as well.
	"GroupRepository":             reflect.TypeOf((*GroupRepository)(nil)).Elem(),
	"RoleBindingRepository":       reflect.TypeOf((*RoleBindingRepository)(nil)).Elem(),
	"ConnectorRepository":         reflect.TypeOf((*ConnectorRepository)(nil)).Elem(),
	"ClaimMappingRepository":      reflect.TypeOf((*ClaimMappingRepository)(nil)).Elem(),
	"FederatedIdentityRepository": reflect.TypeOf((*FederatedIdentityRepository)(nil)).Elem(),
	"FlowStateRepository":         reflect.TypeOf((*FlowStateRepository)(nil)).Elem(),
	"NorthPrincipalRepository":    reflect.TypeOf((*NorthPrincipalRepository)(nil)).Elem(),
	"CAKeyRepository":             reflect.TypeOf((*CAKeyRepository)(nil)).Elem(),
	"SSHCertificateRepository":    reflect.TypeOf((*SSHCertificateRepository)(nil)).Elem(),
	"SoftwareKeyRepository":       reflect.TypeOf((*SoftwareKeyRepository)(nil)).Elem(),

	// The fleet registry (0006).
	"ProxyEnrollmentRepository":   reflect.TypeOf((*ProxyEnrollmentRepository)(nil)).Elem(),
	"ProxyEdgeRepository":         reflect.TypeOf((*ProxyEdgeRepository)(nil)).Elem(),
	"RelayRegistrationRepository": reflect.TypeOf((*RelayRegistrationRepository)(nil)).Elem(),
	"ProxyConfigRepository":       reflect.TypeOf((*ProxyConfigRepository)(nil)).Elem(),
	"TargetCapabilityRepository":  reflect.TypeOf((*TargetCapabilityRepository)(nil)).Elem(),

	// What each build offers and each target negotiates (0019).
	"ProxyAlgorithmDeclarationRepository": reflect.TypeOf((*ProxyAlgorithmDeclarationRepository)(nil)).Elem(),
	"TargetKexObservationRepository":      reflect.TypeOf((*TargetKexObservationRepository)(nil)).Elem(),

	// The south-bound API (0007).
	"SubjectKeyRepository":      reflect.TypeOf((*SubjectKeyRepository)(nil)).Elem(),
	"SubjectPasswordRepository": reflect.TypeOf((*SubjectPasswordRepository)(nil)).Elem(),
	"MFARepository":             reflect.TypeOf((*MFARepository)(nil)).Elem(),
	"TargetHostKeyRepository":   reflect.TypeOf((*TargetHostKeyRepository)(nil)).Elem(),
	"UIDLeaseRepository":        reflect.TypeOf((*UIDLeaseRepository)(nil)).Elem(),
	"ProxyTokenRepository":      reflect.TypeOf((*ProxyTokenRepository)(nil)).Elem(),

	// The audit feed's positions (0025).
	"FeedRepository": reflect.TypeOf((*FeedRepository)(nil)).Elem(),

	// The shared event plane (0027).
	"EventLogRepository":          reflect.TypeOf((*EventLogRepository)(nil)).Elem(),
	"EventSubscriptionRepository": reflect.TypeOf((*EventSubscriptionRepository)(nil)).Elem(),

	// Standing denials and the inbound action ledger (0039).
	"SubjectLockRepository":      reflect.TypeOf((*SubjectLockRepository)(nil)).Elem(),
	"TargetQuarantineRepository": reflect.TypeOf((*TargetQuarantineRepository)(nil)).Elem(),
	"ActionExecutionRepository":  reflect.TypeOf((*ActionExecutionRepository)(nil)).Elem(),
	// Directory provisioning (0040).
	"DirectoryLinkRepository":  reflect.TypeOf((*DirectoryLinkRepository)(nil)).Elem(),
	"DirectoryGroupRepository": reflect.TypeOf((*DirectoryGroupRepository)(nil)).Elem(),
}

// Tenancy is unforgeable at the repository boundary (M18).
//
// The isolation tests elsewhere in this package prove that the queries filter
// on the tenant. This one proves something they cannot: that there is no
// method able to express a cross-tenant read in the first place. A signature
// that cannot say "every tenant" is worth far more than a convention a
// reviewer has to notice, and the failure mode it forecloses — a method added
// later that reads the tenant from a server-wide value — is exactly the
// retrofit M12 set out to avoid, one layer up.
func TestRepositoryMethodsTakeATenant(t *testing.T) {
	t.Parallel()

	ctxType := reflect.TypeOf((*context.Context)(nil)).Elem()
	tenantType := reflect.TypeOf(Tenant(""))

	for name, iface := range repositoryInterfaces {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			if iface.NumMethod() == 0 {
				t.Fatalf("%s declares no methods", name)
			}
			for i := range iface.NumMethod() {
				m := iface.Method(i)
				sig := m.Type

				if sig.NumIn() < 2 {
					t.Errorf("%s.%s takes %d parameters, want at least a context and a tenant",
						name, m.Name, sig.NumIn())
					continue
				}
				if got := sig.In(0); got != ctxType {
					t.Errorf("%s.%s first parameter is %v, want context.Context",
						name, m.Name, got)
				}
				if got := sig.In(1); got != tenantType {
					t.Errorf("%s.%s second parameter is %v, want store.Tenant: "+
						"a repository method that does not name its tenant can read across tenants (M18)",
						name, m.Name, got)
				}
			}
		})
	}
}

// Every repository the Store hands out satisfies its declared interface. The
// accessors return unexported types, so this is what keeps the two in step.
func TestStoreExposesEveryRepository(t *testing.T) {
	t.Parallel()

	s := &Store{}
	got := map[string]any{
		"SubjectRepository":      s.Subjects(),
		"TargetRepository":       s.Targets(),
		"ProxyRepository":        s.Proxies(),
		"PolicyBundleRepository": s.PolicyBundles(),
		"DecisionRepository":     s.Decisions(),
		"AuditRepository":        s.Audit(),
		"GrantRepository":        s.Grants(),
		"UIDCursorRepository":    s.UIDCursors(),
		"GrantRequestRepository": s.GrantRequests(),

		"AccessContextBindingRepository":   s.AccessContextBindings(),
		"AccessContextWindowEndRepository": s.AccessContextWindowEnds(),

		"GroupRepository":             s.Groups(),
		"RoleBindingRepository":       s.RoleBindings(),
		"ConnectorRepository":         s.Connectors(),
		"ClaimMappingRepository":      s.ClaimMappings(),
		"FederatedIdentityRepository": s.FederatedIdentities(),
		"FlowStateRepository":         s.FlowStates(),
		"NorthPrincipalRepository":    s.NorthPrincipals(),
		"CAKeyRepository":             s.CAKeys(),
		"SSHCertificateRepository":    s.SSHCertificates(),
		"SoftwareKeyRepository":       s.SoftwareKeys(),

		"ProxyEnrollmentRepository":           s.ProxyEnrollments(),
		"ProxyEdgeRepository":                 s.ProxyEdges(),
		"RelayRegistrationRepository":         s.RelayRegistrations(),
		"ProxyConfigRepository":               s.ProxyConfigs(),
		"TargetCapabilityRepository":          s.TargetCapabilities(),
		"ProxyAlgorithmDeclarationRepository": s.ProxyAlgorithmDeclarations(),
		"TargetKexObservationRepository":      s.TargetKexObservations(),

		"SubjectKeyRepository":      s.SubjectKeys(),
		"SubjectPasswordRepository": s.SubjectPasswords(),
		"MFARepository":             s.MFA(),
		"TargetHostKeyRepository":   s.TargetHostKeys(),
		"UIDLeaseRepository":        s.UIDLeases(),
		"ProxyTokenRepository":      s.ProxyTokens(),

		"FeedRepository": s.Feed(),

		"EventLogRepository":          s.EventLog(),
		"EventSubscriptionRepository": s.EventSubscriptions(),

		"SubjectLockRepository":      s.SubjectLocks(),
		"TargetQuarantineRepository": s.TargetQuarantines(),
		"ActionExecutionRepository":  s.ActionExecutions(),

		"DirectoryLinkRepository":  s.DirectoryLinks(),
		"DirectoryGroupRepository": s.DirectoryGroups(),
	}

	if len(got) != len(repositoryInterfaces) {
		t.Fatalf("Store exposes %d repositories, repositoryInterfaces lists %d",
			len(got), len(repositoryInterfaces))
	}
	for name, repo := range got {
		iface, ok := repositoryInterfaces[name]
		if !ok {
			t.Errorf("Store exposes %s, which repositoryInterfaces does not list", name)
			continue
		}
		if !reflect.TypeOf(repo).Implements(iface) {
			t.Errorf("%T does not implement %s", repo, name)
		}
	}
}

// An empty tenant is a caller bug, and a caller bug that reaches rows written
// under "" is the vulnerability class M18 exists to close. Every method must
// refuse it before it reaches SQL — which this test can assert without a
// database precisely because the refusal comes first.
func TestEmptyTenantIsRefusedBeforeAnyQuery(t *testing.T) {
	t.Parallel()

	// A Store with no connection at all: any method that got as far as SQL
	// would panic on the nil querier rather than return.
	s := &Store{}
	ctx := t.Context()

	calls := map[string]func() error{
		"Subjects.Get":            func() error { _, err := s.Subjects().Get(ctx, "", "s"); return err },
		"Subjects.GetByPrincipal": func() error { _, err := s.Subjects().GetByPrincipal(ctx, "", "p"); return err },
		"Subjects.Upsert":         func() error { return s.Subjects().Upsert(ctx, "", Subject{ID: "s"}) },
		"Subjects.Delete":         func() error { return s.Subjects().Delete(ctx, "", "s") },
		"Subjects.Page":           func() error { _, err := s.Subjects().Page(ctx, "", SubjectQuery{}, Page{Limit: 1}); return err },
		"Targets.Page":            func() error { _, err := s.Targets().Page(ctx, "", nil, Page{Limit: 1}); return err },
		"Targets.Get":             func() error { _, err := s.Targets().Get(ctx, "", "t"); return err },
		"Targets.GetByHostname":   func() error { _, err := s.Targets().GetByHostname(ctx, "", "h"); return err },
		"Targets.ListByLabels":    func() error { _, err := s.Targets().ListByLabels(ctx, "", nil); return err },
		"Targets.Upsert":          func() error { return s.Targets().Upsert(ctx, "", Target{ID: "t", Hostname: "h"}) },
		"Targets.Delete":          func() error { return s.Targets().Delete(ctx, "", "t") },
		"Proxies.Get":             func() error { _, err := s.Proxies().Get(ctx, "", "p"); return err },
		"Proxies.ListByZone":      func() error { _, err := s.Proxies().ListByZone(ctx, "", "z"); return err },
		"Proxies.Upsert": func() error {
			return s.Proxies().Upsert(ctx, "", Proxy{ID: "p", State: EnrollmentEnrolled})
		},
		"Proxies.List": func() error { _, err := s.Proxies().List(ctx, ""); return err },
		"Proxies.Page": func() error { _, err := s.Proxies().Page(ctx, "", Page{Limit: 1}); return err },
		"Proxies.RecordHealth": func() error {
			return s.Proxies().RecordHealth(ctx, "", ProxyHealthReport{ProxyID: "p", At: nowForTest()})
		},
		"Proxies.SetContractVersion": func() error {
			return s.Proxies().SetContractVersion(ctx, "", "p", 1)
		},
		"Proxies.Delete": func() error { return s.Proxies().Delete(ctx, "", "p") },
		"PolicyBundles.Insert": func() error {
			return s.PolicyBundles().Insert(ctx, "", PolicyBundle{Version: 1, Hash: "h"})
		},
		"PolicyBundles.Get":         func() error { _, err := s.PolicyBundles().Get(ctx, "", 1); return err },
		"PolicyBundles.GetActive":   func() error { _, err := s.PolicyBundles().GetActive(ctx, ""); return err },
		"PolicyBundles.Activate":    func() error { return s.PolicyBundles().Activate(ctx, "", 1) },
		"PolicyBundles.NextVersion": func() error { _, err := s.PolicyBundles().NextVersion(ctx, ""); return err },
		"PolicyBundles.Page":        func() error { _, err := s.PolicyBundles().Page(ctx, "", Page{Limit: 1}); return err },
		"PolicyBundles.GetByHash":   func() error { _, err := s.PolicyBundles().GetByHash(ctx, "", "h"); return err },
		"PolicyBundles.Lock":        func() error { return s.PolicyBundles().Lock(ctx, "") },
		"Targets.Lock":              func() error { return s.Targets().Lock(ctx, "") },
		"Targets.StandingByHostname": func() error {
			_, err := s.Targets().StandingByHostname(ctx, "", "h")
			return err
		},
		"Decisions.SessionExists": func() error {
			_, err := s.Decisions().SessionExists(ctx, "", "s")
			return err
		},
		"Decisions.SessionReach": func() error {
			_, err := s.Decisions().SessionReach(ctx, "", "s")
			return err
		},
		"Targets.ForShare": func() error {
			_, err := s.Targets().ForShare(ctx, "", []string{"t"})
			return err
		},
		"Targets.ForShareByHostnames": func() error {
			_, err := s.Targets().ForShareByHostnames(ctx, "", []string{"h"})
			return err
		},
		"Grants.GetForUpdate": func() error {
			_, err := s.Grants().GetForUpdate(ctx, "", "g")
			return err
		},
		"SubjectLocks.LiftIfPlacedBy": func() error {
			_, err := s.SubjectLocks().LiftIfPlacedBy(ctx, "", "s", "a", "p")
			return err
		},
		"Subjects.Standing": func() error { _, err := s.Subjects().Standing(ctx, "", "s"); return err },
		"Subjects.RecordMissing": func() error {
			_, err := s.Subjects().RecordMissing(ctx, "", Page{Limit: 1})
			return err
		},
		"SubjectLocks.Place": func() error {
			_, _, err := s.SubjectLocks().Place(ctx, "", SubjectLock{SubjectID: "s", LockedBy: StandingActor{Principal: "p"}})
			return err
		},
		"SubjectLocks.Lift": func() error { _, err := s.SubjectLocks().Lift(ctx, "", "s"); return err },
		"SubjectLocks.Get":  func() error { _, err := s.SubjectLocks().Get(ctx, "", "s"); return err },
		"SubjectLocks.For": func() error {
			_, err := s.SubjectLocks().For(ctx, "", []string{"s"})
			return err
		},
		"TargetQuarantines.Place": func() error {
			_, _, err := s.TargetQuarantines().Place(ctx, "", TargetQuarantine{TargetID: "t", QuarantinedBy: StandingActor{Principal: "p"}})
			return err
		},
		"TargetQuarantines.Lift": func() error { _, err := s.TargetQuarantines().Lift(ctx, "", "t"); return err },
		"TargetQuarantines.Get":  func() error { _, err := s.TargetQuarantines().Get(ctx, "", "t"); return err },
		"TargetQuarantines.For": func() error {
			_, err := s.TargetQuarantines().For(ctx, "", []string{"t"})
			return err
		},
		"ActionExecutions.Lock": func() error { return s.ActionExecutions().Lock(ctx, "", "a") },
		"ActionExecutions.Get":  func() error { _, err := s.ActionExecutions().Get(ctx, "", "a"); return err },
		"ActionExecutions.Insert": func() error {
			return s.ActionExecutions().Insert(ctx, "", ActionExecution{ActionID: "a", Kind: "k", Provider: "p"})
		},
		"ActionExecutions.MarkRecorded": func() error {
			return s.ActionExecutions().MarkRecorded(ctx, "", "a", nowForTest())
		},
		"Subjects.Lock":          func() error { return s.Subjects().Lock(ctx, "") },
		"Subjects.LockPrincipal": func() error { return s.Subjects().LockPrincipal(ctx, "", "alice") },
		"DirectoryLinks.Lock":    func() error { return s.DirectoryLinks().Lock(ctx, "", "src", "e") },
		"DirectoryLinks.Get":     func() error { _, err := s.DirectoryLinks().Get(ctx, "", "src", "e"); return err },
		"DirectoryLinks.BySubject": func() error {
			_, err := s.DirectoryLinks().BySubject(ctx, "", "s")
			return err
		},
		"DirectoryLinks.ByPrincipal": func() error {
			_, err := s.DirectoryLinks().ByPrincipal(ctx, "", "alice", "")
			return err
		},
		"DirectoryLinks.Put": func() error {
			return s.DirectoryLinks().Put(ctx, "", DirectoryLink{Source: "src", ExternalID: "e", SubjectID: "s", Provider: "p", LinkedAt: nowForTest()})
		},
		"DirectoryLinks.Settle":  func() error { return s.DirectoryLinks().Settle(ctx, "", "src", "e", true, true) },
		"DirectoryLinks.Members": func() error { _, err := s.DirectoryLinks().Members(ctx, "", "src", "g"); return err },
		"DirectoryLinks.For": func() error {
			_, err := s.DirectoryLinks().For(ctx, "", []string{"s"})
			return err
		},
		"DirectoryLinks.HasSource": func() error {
			_, err := s.DirectoryLinks().HasSource(ctx, "", "src")
			return err
		},
		"DirectoryLinks.Sources": func() error {
			_, err := s.DirectoryLinks().Sources(ctx, "")
			return err
		},
		"DirectoryLinks.SourcePage": func() error {
			_, err := s.DirectoryLinks().SourcePage(ctx, "", Page{Limit: 1})
			return err
		},
		"DirectoryLinks.Stale": func() error {
			_, err := s.DirectoryLinks().Stale(ctx, "", 1, "", 1)
			return err
		},
		"DirectoryLinks.StaleCount": func() error {
			_, err := s.DirectoryLinks().StaleCount(ctx, "", 1)
			return err
		},
		"DirectoryGroups.Lock":  func() error { return s.DirectoryGroups().Lock(ctx, "") },
		"DirectoryGroups.Share": func() error { return s.DirectoryGroups().Share(ctx, "") },
		"Subjects.PresentedByAnother": func() error {
			_, err := s.Subjects().PresentedByAnother(ctx, "", "alice", "s")
			return err
		},
		"DirectoryGroups.Get": func() error { _, err := s.DirectoryGroups().Get(ctx, "", "src", "g"); return err },
		"DirectoryGroups.Put": func() error {
			return s.DirectoryGroups().Put(ctx, "", DirectoryGroup{Source: "src", ExternalID: "g", Provider: "p"})
		},
		"DirectoryGroups.Names": func() error {
			_, err := s.DirectoryGroups().Names(ctx, "", "src", []string{"g"})
			return err
		},
		"NorthPrincipals.RevokeBySubject": func() error {
			_, err := s.NorthPrincipals().RevokeBySubject(ctx, "", "s", nowForTest())
			return err
		},
		"SSHCertificates.RevokeBySubject": func() error {
			_, err := s.SSHCertificates().RevokeBySubject(ctx, "", "s", nowForTest(), "r")
			return err
		},
		"ClaimMappings.Lock": func() error { return s.ClaimMappings().Lock(ctx, "") },
		"Decisions.Insert": func() error {
			return s.Decisions().Insert(ctx, "", Decision{ID: "d", InputsDigest: "x"})
		},
		"Decisions.Get":           func() error { _, err := s.Decisions().Get(ctx, "", "d"); return err },
		"Decisions.ListBySubject": func() error { _, err := s.Decisions().ListBySubject(ctx, "", "s", 1); return err },
		"Decisions.ListBySession": func() error { _, _, err := s.Decisions().ListBySession(ctx, "", "s", 1); return err },
		"Decisions.ListRange": func() error {
			_, _, err := s.Decisions().ListRange(ctx, "", nowForTest(), nowForTest(), 1)
			return err
		},
		"Audit.Append": func() error {
			return s.Audit().Append(ctx, "", AuditRecord{RecordID: "r", Stream: "s", ChainSeq: 1})
		},
		"Audit.Get":       func() error { _, err := s.Audit().Get(ctx, "", "r"); return err },
		"Audit.Chain":     func() error { _, err := s.Audit().Chain(ctx, "", "s", 0, 1); return err },
		"Audit.ChainHead": func() error { _, err := s.Audit().ChainHead(ctx, "", "s"); return err },
		"Audit.AppendChain": func() error {
			_, err := s.Audit().AppendChain(ctx, "", "s", []string{"r"},
				func(AuditRecord, []string) ([]AuditRecord, error) { return nil, nil })
			return err
		},
		"Audit.Streams":  func() error { _, err := s.Audit().Streams(ctx, ""); return err },
		"Audit.Query":    func() error { _, err := s.Audit().Query(ctx, "", AuditQuery{}); return err },
		"Audit.Page":     func() error { _, err := s.Audit().Page(ctx, "", AuditQuery{}, Page{Limit: 1}); return err },
		"Audit.Sessions": func() error { _, err := s.Audit().Sessions(ctx, "", AuditQuery{}, Page{Limit: 1}); return err },
		"Audit.BlockedCommands": func() error {
			_, err := s.Audit().BlockedCommands(ctx, "", BlockedCommandQuery{LabelName: "env"}, Page{Limit: 1})
			return err
		},
		"Audit.GapLoss":    func() error { _, err := s.Audit().GapLoss(ctx, "", "sess"); return err },
		"Audit.PutCapture": func() error { return s.Audit().PutCapture(ctx, "", "r", []byte("x")) },
		"Audit.Capture":    func() error { _, err := s.Audit().Capture(ctx, "", "r"); return err },
		"Audit.Retention":  func() error { _, err := s.Audit().Retention(ctx, "", "s"); return err },
		"Audit.RetainPrefix": func() error {
			_, _, err := s.Audit().RetainPrefix(ctx, "", "s", 1, RetainPrefixOptions{})
			return err
		},
		"Audit.ThroughSeqBefore": func() error {
			_, err := s.Audit().ThroughSeqBefore(ctx, "", "s", time.Now())
			return err
		},
		"Audit.RetainCaptures": func() error {
			_, err := s.Audit().RetainCaptures(ctx, "", time.Now(), RetainCapturesOptions{})
			return err
		},
		"Audit.CaptureRetention": func() error { _, err := s.Audit().CaptureRetention(ctx, ""); return err },
		"Grants.Insert": func() error {
			return s.Grants().Insert(ctx, "", Grant{ID: "g", Origin: GrantOriginManual, ExpiresAt: nowForTest()})
		},
		"Grants.Get":      func() error { _, err := s.Grants().Get(ctx, "", "g"); return err },
		"Grants.ListLive": func() error { _, err := s.Grants().ListLive(ctx, "", "s", nowForTest()); return err },
		"Grants.Revoke": func() error {
			_, err := s.Grants().Revoke(ctx, "", "g", GrantRevocation{At: nowForTest()})
			return err
		},
		"Grants.Page": func() error { _, err := s.Grants().Page(ctx, "", GrantQuery{}, Page{Limit: 1}); return err },
		"GrantRequests.Insert": func() error {
			return s.GrantRequests().Insert(ctx, "", GrantRequest{
				ID: "r", SubjectID: "s", NotBefore: nowForTest(), ExpiresAt: nowForTest().Add(time.Hour),
			})
		},
		"GrantRequests.Get":         func() error { _, err := s.GrantRequests().Get(ctx, "", "r"); return err },
		"GrantRequests.ListPending": func() error { _, err := s.GrantRequests().ListPending(ctx, "", 1); return err },
		"GrantRequests.Polled": func() error {
			return s.GrantRequests().Polled(ctx, "", "r", "ref", nowForTest())
		},
		"GrantRequests.Resolve": func() error {
			return s.GrantRequests().Resolve(ctx, "", "r", GrantRequestResolution{
				State: GrantRequestDenied, At: nowForTest(),
			})
		},
		"GrantRequests.GetForSubject": func() error {
			_, err := s.GrantRequests().GetForSubject(ctx, "", "s", "r")
			return err
		},
		"GrantRequests.PageForSubject": func() error {
			_, err := s.GrantRequests().PageForSubject(ctx, "", "s", GrantRequestQuery{}, Page{Limit: 1})
			return err
		},
		"Decisions.ListByGrant": func() error { _, _, err := s.Decisions().ListByGrant(ctx, "", "g", 1); return err },
		"Decisions.SessionsByGrant": func() error {
			_, _, err := s.Decisions().SessionsByGrant(ctx, "", "g", 1)
			return err
		},
		"UIDCursors.Get":     func() error { _, err := s.UIDCursors().Get(ctx, "", "t"); return err },
		"UIDCursors.Create":  func() error { return s.UIDCursors().Create(ctx, "", "t", 0, 10) },
		"UIDCursors.Advance": func() error { _, err := s.UIDCursors().Advance(ctx, "", "t", 1); return err },
		"UIDCursors.RaiseFloor": func() error {
			_, err := s.UIDCursors().RaiseFloor(ctx, "", "t", 1)
			return err
		},

		// The fleet registry (0006).
		"ProxyEnrollments.Create": func() error {
			return s.ProxyEnrollments().Create(ctx, "", ProxyEnrollment{ProxyID: "p", TokenHash: []byte("h")})
		},
		"ProxyEnrollments.Get": func() error { _, err := s.ProxyEnrollments().Get(ctx, "", "p"); return err },
		"ProxyEnrollments.Consume": func() error {
			return s.ProxyEnrollments().Consume(ctx, "", "p", nowForTest())
		},
		"ProxyEnrollments.Delete": func() error { return s.ProxyEnrollments().Delete(ctx, "", "p") },
		"ProxyEdges.List":         func() error { _, err := s.ProxyEdges().List(ctx, ""); return err },
		"ProxyEdges.ReplaceForProxy": func() error {
			return s.ProxyEdges().ReplaceForProxy(ctx, "", "p", nil)
		},
		"RelayRegistrations.List": func() error { _, err := s.RelayRegistrations().List(ctx, ""); return err },
		"RelayRegistrations.ForUpstreams": func() error {
			_, err := s.RelayRegistrations().ForUpstreams(ctx, "", []string{"p"})
			return err
		},
		"RelayRegistrations.ReplaceForUpstream": func() error {
			return s.RelayRegistrations().ReplaceForUpstream(ctx, "", "p", nil, nowForTest())
		},
		"ProxyConfigs.InsertVersion": func() error {
			return s.ProxyConfigs().InsertVersion(ctx, "", ProxyConfigVersion{
				Scope: ConfigScope{Kind: ConfigScopeZone, ID: "z"}, Version: 1,
				Document: []byte(`{}`), Hash: "h",
			})
		},
		"ProxyConfigs.GetVersion": func() error {
			_, err := s.ProxyConfigs().GetVersion(ctx, "", ConfigScope{Kind: ConfigScopeZone, ID: "z"}, 1)
			return err
		},
		"ProxyConfigs.NextVersion": func() error {
			_, err := s.ProxyConfigs().NextVersion(ctx, "", ConfigScope{Kind: ConfigScopeZone, ID: "z"})
			return err
		},
		"ProxyConfigs.SetDesired": func() error {
			return s.ProxyConfigs().SetDesired(ctx, "", ConfigScope{Kind: ConfigScopeZone, ID: "z"}, 1, "op", nowForTest())
		},
		"ProxyConfigs.GetDesired": func() error {
			_, err := s.ProxyConfigs().GetDesired(ctx, "", ConfigScope{Kind: ConfigScopeZone, ID: "z"})
			return err
		},
		"ProxyConfigs.PutState": func() error {
			return s.ProxyConfigs().PutState(ctx, "", ProxyConfigState{ProxyID: "p"})
		},
		"ProxyConfigs.GetState":   func() error { _, err := s.ProxyConfigs().GetState(ctx, "", "p"); return err },
		"ProxyConfigs.ListStates": func() error { _, err := s.ProxyConfigs().ListStates(ctx, ""); return err },
		"ProxyConfigs.StatesFor": func() error {
			_, err := s.ProxyConfigs().StatesFor(ctx, "", []string{"p"})
			return err
		},
		"ProxyConfigs.PageStates": func() error {
			_, err := s.ProxyConfigs().PageStates(ctx, "", true, Page{Limit: 1})
			return err
		},
		"ProxyConfigs.PutReport": func() error {
			return s.ProxyConfigs().PutReport(ctx, "", "p", ConfigReport{LastHeardAt: nowForTest()}, 1, "h")
		},
		"ProxyConfigs.TouchReport": func() error { return s.ProxyConfigs().TouchReport(ctx, "", "p", nowForTest()) },
		"ProxyConfigs.MarkAnnounced": func() error {
			return s.ProxyConfigs().MarkAnnounced(ctx, "", "p", "h", nowForTest())
		},
		"ProxyConfigs.LockState": func() error { _, err := s.ProxyConfigs().LockState(ctx, "", "p"); return err },
		"TargetCapabilities.Put": func() error {
			return s.TargetCapabilities().Put(ctx, "", TargetCapabilityRecord{Hostname: "h"})
		},
		"TargetCapabilities.Get": func() error {
			_, err := s.TargetCapabilities().Get(ctx, "", "h", 22, "linux")
			return err
		},
		"TargetCapabilities.List": func() error { _, err := s.TargetCapabilities().List(ctx, ""); return err },
		"TargetCapabilities.Page": func() error {
			_, err := s.TargetCapabilities().Page(ctx, "", Page{Limit: 1})
			return err
		},

		// What each build offers and each target negotiates (0019).
		"ProxyAlgorithmDeclarations.Put": func() error {
			_, err := s.ProxyAlgorithmDeclarations().Put(ctx, "", ProxyAlgorithmDeclaration{ProxyID: "p", Digest: "d"})
			return err
		},
		"ProxyAlgorithmDeclarations.List": func() error {
			_, err := s.ProxyAlgorithmDeclarations().List(ctx, "")
			return err
		},
		"ProxyAlgorithmDeclarations.Page": func() error {
			_, err := s.ProxyAlgorithmDeclarations().Page(ctx, "", Page{Limit: 1})
			return err
		},
		"TargetKexObservations.Put": func() error {
			return s.TargetKexObservations().Put(ctx, "", TargetKexObservation{Hostname: "h", FloorMet: "none", ObservedAt: nowForTest()})
		},
		"TargetKexObservations.Get": func() error {
			_, err := s.TargetKexObservations().Get(ctx, "", "h", 22)
			return err
		},
		"TargetKexObservations.List": func() error { _, err := s.TargetKexObservations().List(ctx, ""); return err },
		"TargetKexObservations.Page": func() error {
			_, err := s.TargetKexObservations().Page(ctx, "", Page{Limit: 1})
			return err
		},

		// The south-bound API (0007). These are the credential lookups, so
		// a method here that read across tenants would authenticate one
		// tenant's user against another's key.
		"Proxies.GetByKeyFingerprint": func() error {
			_, err := s.Proxies().GetByKeyFingerprint(ctx, "", "SHA256:x")
			return err
		},
		"SubjectKeys.GetByFingerprint": func() error {
			_, err := s.SubjectKeys().GetByFingerprint(ctx, "", "SHA256:x")
			return err
		},
		"SubjectKeys.ListBySubject": func() error {
			_, err := s.SubjectKeys().ListBySubject(ctx, "", "s")
			return err
		},
		"SubjectKeys.Put": func() error {
			return s.SubjectKeys().Put(ctx, "", SubjectKey{Fingerprint: "SHA256:x", SubjectID: "s"})
		},
		"SubjectKeys.Revoke": func() error {
			return s.SubjectKeys().Revoke(ctx, "", "SHA256:x", nowForTest())
		},
		"SubjectPasswords.Get": func() error { _, err := s.SubjectPasswords().Get(ctx, "", "s"); return err },
		"SubjectPasswords.Put": func() error {
			return s.SubjectPasswords().Put(ctx, "", PasswordDigest{
				SubjectID: "s", Algorithm: "pbkdf2-sha256", Iterations: 1,
				Salt: []byte("s"), Digest: []byte("d"),
			})
		},
		"SubjectPasswords.Delete": func() error { return s.SubjectPasswords().Delete(ctx, "", "s") },
		"MFA.GetEnrollment":       func() error { _, err := s.MFA().GetEnrollment(ctx, "", "s"); return err },
		"MFA.PutEnrollment": func() error {
			return s.MFA().PutEnrollment(ctx, "", MFAEnrollment{SubjectID: "s", Provider: "scripted"})
		},
		"MFA.CreateChallenge": func() error {
			return s.MFA().CreateChallenge(ctx, "", MFAChallenge{
				Token: "t", SubjectID: "s", IssuedAt: nowForTest(), ExpiresAt: nowForTest(),
			})
		},
		"MFA.GetChallenge": func() error { _, err := s.MFA().GetChallenge(ctx, "", "t"); return err },
		"MFA.PollChallenge": func() error {
			_, err := s.MFA().PollChallenge(ctx, "", "t", nowForTest())
			return err
		},
		"MFA.ResolveChallenge": func() error {
			return s.MFA().ResolveChallenge(ctx, "", "t", MFAChallengeApproved, nowForTest())
		},
		"TargetHostKeys.Record": func() error {
			_, _, err := s.TargetHostKeys().Record(ctx, "", TargetHostKey{
				Hostname: "h", Fingerprint: "SHA256:x", Decision: HostKeyAccepted,
			})
			return err
		},
		"TargetHostKeys.ListForTarget": func() error {
			_, err := s.TargetHostKeys().ListForTarget(ctx, "", "h", 22)
			return err
		},
		"UIDLeases.Record": func() error {
			return s.UIDLeases().Record(ctx, "", UIDLease{
				LeaseID: "l", TargetID: "h", ProxyID: "p", From: 1, To: 2,
			})
		},
		"UIDLeases.Get":           func() error { _, err := s.UIDLeases().Get(ctx, "", "l"); return err },
		"UIDLeases.ListForTarget": func() error { _, err := s.UIDLeases().ListForTarget(ctx, "", "h"); return err },
		"ProxyTokens.Insert": func() error {
			return s.ProxyTokens().Insert(ctx, "", ProxyAPIToken{TokenID: "t", TokenHash: []byte("h")})
		},
		"ProxyTokens.GetByHash": func() error {
			_, err := s.ProxyTokens().GetByHash(ctx, "", []byte("h"))
			return err
		},
		"ProxyTokens.Revoke": func() error { return s.ProxyTokens().Revoke(ctx, "", "t", nowForTest()) },
		"ProxyTokens.ListByProxy": func() error {
			_, err := s.ProxyTokens().ListByProxy(ctx, "", "p")
			return err
		},

		// External access context (0013).
		"Grants.GetByAssertion": func() error {
			_, err := s.Grants().GetByAssertion(ctx, "", "itsm", "a-1")
			return err
		},
		"AccessContextBindings.Put": func() error {
			return s.AccessContextBindings().Put(ctx, "", AccessContextBinding{
				Provider: "itsm", Mode: ExternalPush, Scope: "s", MaxWindow: time.Hour,
			})
		},
		"AccessContextBindings.Get": func() error {
			_, err := s.AccessContextBindings().Get(ctx, "", "itsm")
			return err
		},
		"AccessContextBindings.List": func() error {
			_, err := s.AccessContextBindings().List(ctx, "")
			return err
		},
		"AccessContextBindings.Delete": func() error {
			_, err := s.AccessContextBindings().Delete(ctx, "", "itsm")
			return err
		},

		// The ends that named no window (0017). Lock refuses the empty
		// tenant before it asks whether it is inside a transaction.
		"AccessContextWindowEnds.Lock": func() error {
			return s.AccessContextWindowEnds().Lock(ctx, "", "itsm", "a-1")
		},
		"AccessContextWindowEnds.Get": func() error {
			_, err := s.AccessContextWindowEnds().Get(ctx, "", "itsm", "a-1")
			return err
		},
		"AccessContextWindowEnds.Insert": func() error {
			return s.AccessContextWindowEnds().Insert(ctx, "", AccessContextWindowEnd{
				System: "itsm", AssertionID: "a-1", EndedAt: nowForTest(),
				EndedBy: GrantActor{Principal: "p"},
			})
		},

		// Identity, federation and credentials (0011).
		"Groups.Get":          func() error { _, err := s.Groups().Get(ctx, "", "g"); return err },
		"Groups.List":         func() error { _, err := s.Groups().List(ctx, ""); return err },
		"Groups.Upsert":       func() error { return s.Groups().Upsert(ctx, "", Group{ID: "g"}) },
		"Groups.Delete":       func() error { return s.Groups().Delete(ctx, "", "g") },
		"Groups.AddMember":    func() error { return s.Groups().AddMember(ctx, "", "g", "s") },
		"Groups.RemoveMember": func() error { return s.Groups().RemoveMember(ctx, "", "g", "s") },
		"Groups.GroupsOf":     func() error { _, err := s.Groups().GroupsOf(ctx, "", "s"); return err },
		"Groups.Page":         func() error { _, err := s.Groups().Page(ctx, "", Page{Limit: 1}); return err },
		"Groups.Summary":      func() error { _, err := s.Groups().Summary(ctx, "", "g"); return err },
		"RoleBindings.Page":   func() error { _, err := s.RoleBindings().Page(ctx, "", RoleBindingQuery{}, Page{Limit: 1}); return err },
		"RoleBindings.RolesFor": func() error {
			_, err := s.RoleBindings().RolesFor(ctx, "", "s", nil)
			return err
		},
		"RoleBindings.Bind":   func() error { return s.RoleBindings().Bind(ctx, "", RoleBinding{}) },
		"RoleBindings.Unbind": func() error { return s.RoleBindings().Unbind(ctx, "", RoleBinding{}) },
		"Connectors.Get":      func() error { _, err := s.Connectors().Get(ctx, "", "c"); return err },
		"Connectors.List":     func() error { _, err := s.Connectors().List(ctx, ""); return err },
		"Connectors.Upsert":   func() error { return s.Connectors().Upsert(ctx, "", Connector{}) },
		"Connectors.Delete":   func() error { return s.Connectors().Delete(ctx, "", "c") },
		"ClaimMappings.Active": func() error {
			_, err := s.ClaimMappings().Active(ctx, "")
			return err
		},
		"ClaimMappings.Get":  func() error { _, err := s.ClaimMappings().Get(ctx, "", 1); return err },
		"ClaimMappings.List": func() error { _, err := s.ClaimMappings().List(ctx, ""); return err },
		"ClaimMappings.Put": func() error {
			_, err := s.ClaimMappings().Put(ctx, "", "doc", "digest", "me")
			return err
		},
		"ClaimMappings.Activate": func() error { return s.ClaimMappings().Activate(ctx, "", 1) },
		"FederatedIdentities.Resolve": func() error {
			_, err := s.FederatedIdentities().Resolve(ctx, "", "c", "x")
			return err
		},
		"FederatedIdentities.Link": func() error {
			return s.FederatedIdentities().Link(ctx, "", FederatedIdentity{})
		},
		"FederatedIdentities.ListBySubject": func() error {
			_, err := s.FederatedIdentities().ListBySubject(ctx, "", "s")
			return err
		},
		"FlowStates.Begin": func() error { return s.FlowStates().Begin(ctx, "", FlowState{}) },
		"FlowStates.Consume": func() error {
			_, err := s.FlowStates().Consume(ctx, "", "st", nowForTest())
			return err
		},
		"FlowStates.DeleteExpired": func() error {
			_, err := s.FlowStates().DeleteExpired(ctx, "", nowForTest())
			return err
		},
		"NorthPrincipals.Get": func() error { _, err := s.NorthPrincipals().Get(ctx, "", "p"); return err },
		"NorthPrincipals.ByTokenDigest": func() error {
			_, err := s.NorthPrincipals().ByTokenDigest(ctx, "", "d")
			return err
		},
		"NorthPrincipals.BySessionDigest": func() error {
			_, err := s.NorthPrincipals().BySessionDigest(ctx, "", "d")
			return err
		},
		"NorthPrincipals.Put": func() error { return s.NorthPrincipals().Put(ctx, "", NorthPrincipal{}) },
		"NorthPrincipals.Touch": func() error {
			return s.NorthPrincipals().Touch(ctx, "", "p", nowForTest())
		},
		"NorthPrincipals.Revoke": func() error {
			return s.NorthPrincipals().Revoke(ctx, "", "p", nowForTest())
		},
		"NorthPrincipals.List": func() error { _, err := s.NorthPrincipals().List(ctx, ""); return err },
		"CAKeys.Active":        func() error { _, err := s.CAKeys().Active(ctx, ""); return err },
		"CAKeys.Get":           func() error { _, err := s.CAKeys().Get(ctx, "", "k"); return err },
		"CAKeys.List":          func() error { _, err := s.CAKeys().List(ctx, ""); return err },
		"CAKeys.Insert":        func() error { return s.CAKeys().Insert(ctx, "", CAKey{}) },
		"CAKeys.Rotate": func() error {
			return s.CAKeys().Rotate(ctx, "", CAKey{}, nowForTest(), nowForTest())
		},
		"SSHCertificates.NextSerial": func() error {
			_, err := s.SSHCertificates().NextSerial(ctx, "")
			return err
		},
		"SSHCertificates.Insert": func() error { return s.SSHCertificates().Insert(ctx, "", SSHCertificate{}) },
		"SSHCertificates.Get": func() error {
			_, err := s.SSHCertificates().Get(ctx, "", 1)
			return err
		},
		"SSHCertificates.OutstandingPage": func() error {
			_, err := s.SSHCertificates().OutstandingPage(ctx, "", nowForTest(), Page{Limit: 1})
			return err
		},
		"SSHCertificates.ListBySubject": func() error {
			_, err := s.SSHCertificates().ListBySubject(ctx, "", "s", 1)
			return err
		},
		"SSHCertificates.Revoke": func() error {
			return s.SSHCertificates().Revoke(ctx, "", 1, nowForTest(), "r")
		},
		"SSHCertificates.RevokeByCAKey": func() error {
			_, err := s.SSHCertificates().RevokeByCAKey(ctx, "", "k", nowForTest(), "r")
			return err
		},
		"SoftwareKeys.Get":    func() error { _, err := s.SoftwareKeys().Get(ctx, "", "k"); return err },
		"SoftwareKeys.Insert": func() error { return s.SoftwareKeys().Insert(ctx, "", SoftwareKey{}) },
		"SoftwareKeys.List":   func() error { _, err := s.SoftwareKeys().List(ctx, ""); return err },
		"SoftwareKeys.Delete": func() error { return s.SoftwareKeys().Delete(ctx, "", "k") },

		"Feed.Streams":  func() error { _, err := s.Feed().Streams(ctx, "", ArchiveConsumer); return err },
		"Feed.Position": func() error { _, err := s.Feed().Position(ctx, "", ArchiveConsumer, "s"); return err },
		"Feed.Claim": func() error {
			_, _, err := s.Feed().Claim(ctx, "", ArchiveConsumer, "s", "n", time.Second)
			return err
		},
		"Feed.Release": func() error { return s.Feed().Release(ctx, "", ArchiveConsumer, "s", "n") },
		"Feed.Confirm": func() error {
			_, err := s.Feed().Confirm(ctx, "", ArchiveConsumer, "s", 1, "h")
			return err
		},
		"Feed.Begin": func() error { return s.Feed().Begin(ctx, "", SinkConsumer("p"), "s") },
		"Feed.Skip": func() error {
			_, _, err := s.Feed().Skip(ctx, "", SinkConsumer("p"), "s")
			return err
		},
		"Feed.Fail": func() error {
			return s.Feed().Fail(ctx, "", ArchiveConsumer, "s", "n", time.Second)
		},
		"Feed.Recovered": func() error { return s.Feed().Recovered(ctx, "", ArchiveConsumer, "s") },
		"Feed.PendingCaptures": func() error {
			_, err := s.Feed().PendingCaptures(ctx, "", "s", 1, 1, 1)
			return err
		},
		"Feed.ConfirmCaptures": func() error { _, err := s.Feed().ConfirmCaptures(ctx, "", []string{"r"}); return err },
		"Feed.ArchivedThrough": func() error { _, err := s.Feed().ArchivedThrough(ctx, "", "s"); return err },
		"Feed.EarliestUnarchivedCapture": func() error {
			_, _, err := s.Feed().EarliestUnarchivedCapture(ctx, "")
			return err
		},
		"Feed.Lag": func() error { _, err := s.Feed().Lag(ctx, "", ArchiveConsumer); return err },

		"EventLog.Open": func() error { _, err := s.EventLog().Open(ctx, ""); return err },
		"EventLog.Append": func() error {
			_, _, err := s.EventLog().Append(ctx, "", EventLogEntry{AudienceAll: true, Body: []byte("{}"), PublishedAt: nowForTest()}, 1)
			return err
		},
		"EventLog.After": func() error { _, err := s.EventLog().After(ctx, "", 0, 0, 1); return err },
		"EventSubscriptions.Put": func() error {
			return s.EventSubscriptions().Put(ctx, "", "n", []EventSubscription{{ProxyID: "p", SeenAt: nowForTest()}})
		},
		"EventSubscriptions.Remove": func() error { return s.EventSubscriptions().Remove(ctx, "", "n", []string{"p"}) },
		"EventSubscriptions.List":   func() error { _, err := s.EventSubscriptions().List(ctx, ""); return err },
		"EventSubscriptions.Expire": func() error {
			_, err := s.EventSubscriptions().Expire(ctx, "", nowForTest())
			return err
		},
	}

	if got, want := len(calls), totalRepositoryMethods(); got != want {
		t.Fatalf("this test covers %d methods, the repositories declare %d: "+
			"a method added without a case here is one nobody proved refuses an empty tenant", got, want)
	}

	for name, call := range calls {
		if err := call(); !IsInvalid(err) {
			t.Errorf("%s with an empty tenant returned %v, want ErrInvalid", name, err)
		}
	}
}

// totalRepositoryMethods counts the declared repository methods, so the test
// above cannot silently stop covering one.
func totalRepositoryMethods() int {
	var n int
	for _, iface := range repositoryInterfaces {
		n += iface.NumMethod()
	}
	return n
}

// storeTenantless is every exported method of *Store that is not a repository
// accessor, each with why it may name no tenant. A method added to *Store is
// added here, with its reason, in the same commit — and the test below is what
// makes that a decision rather than an accident: a method on *Store is outside
// repositoryInterfaces, so TestRepositoryMethodsTakeATenant cannot see it.
var storeTenantless = map[string]string{
	"Close":          "closes the pool; reads nothing",
	"Pool":           "the pool itself, for the event plane's LISTEN connection",
	"InTx":           "a transaction; every read inside it is through a repository that names its tenant",
	"Migrate":        "the schema, which no tenant owns",
	"PlanMigrations": "the schema, which no tenant owns",
	"SchemaVersion":  "the schema, which no tenant owns",
	// The one read of tenant-owned rows that names no tenant (0076): a
	// number per tenant, never a row, read only by internal/instance and
	// projected onto a request's tenants before a handler sees it (M18, M24).
	// architecture_test.go holds who may call it.
	"EnrolledProxiesByTenant": "a count of enrolled proxies per tenant, never a row",
}

// The store reads across tenants in one place only (M12, M18). Every exported
// method of *Store is a repository accessor — whose methods name their tenant,
// or the deployment's, which reads no tenant's rows — or one of
// storeTenantless, each with its reason.
func TestTheStoreReadsAcrossTenantsOnceOnly(t *testing.T) {
	t.Parallel()

	deployment := reflect.TypeOf((*DeploymentRepository)(nil)).Elem()
	typ := reflect.TypeOf(&Store{})
	seen := map[string]bool{}
	for i := range typ.NumMethod() {
		m := typ.Method(i)
		if m.Type.NumIn() == 1 && m.Type.NumOut() == 1 {
			out := m.Type.Out(0)
			if _, ok := repositoryInterfaces[out.Name()]; ok && out.PkgPath() == typ.Elem().PkgPath() {
				continue
			}
			if out == deployment {
				continue
			}
		}
		if _, ok := storeTenantless[m.Name]; !ok {
			t.Errorf("Store.%s is neither a repository accessor nor listed in storeTenantless: "+
				"a store method that names no tenant can read across tenants (M18). Put the read on a "+
				"repository that names its tenant, or list it with the reason it cannot", m.Name)
			continue
		}
		seen[m.Name] = true
	}
	for name := range storeTenantless {
		if !seen[name] {
			t.Errorf("storeTenantless lists %s, which Store does not have", name)
		}
	}
}
