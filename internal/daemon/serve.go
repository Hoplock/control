// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/hoplock/control/ext"
	"github.com/hoplock/control/internal/audit"
	"github.com/hoplock/control/internal/config"
	"github.com/hoplock/control/internal/contract"
	"github.com/hoplock/control/internal/decision"
	"github.com/hoplock/control/internal/fleet"
	"github.com/hoplock/control/internal/httpapi/north"
	"github.com/hoplock/control/internal/httpapi/south"
	"github.com/hoplock/control/internal/identity"
	"github.com/hoplock/control/internal/provision"
	"github.com/hoplock/control/internal/revoke"
	"github.com/hoplock/control/internal/standing"
	"github.com/hoplock/control/internal/store"
	"github.com/hoplock/control/internal/tlsconf"
)

// shutdownGrace is how long an in-flight request has to finish once the
// process has been asked to stop.
//
// It is longer than the south-bound request timeout on purpose: a request that
// was already inside its own deadline should be allowed to answer, because an
// answer the proxy can classify beats a closed connection it cannot.
const shutdownGrace = 15 * time.Second

// serve binds both listeners and blocks until ctx is done.
//
// THE TWO SURFACES SHARE NO PORT, NO CHAIN AND NO CREDENTIAL (M2) — and they do
// share a bring-up, because a process that starts one and not the other is a
// deployment where half the product is up. The north-bound listener arrives here
// with 0011 rather than 0019 because this phase is what M2 was waiting for: the
// credential model. 0019 adds routes to a listener that already authenticates.
func serve(ctx context.Context, cfg *config.Config, st *store.Store, extensions *ext.Extensions, h Host, wire listenerWire, log *slog.Logger) error {
	// The event broker is built FIRST, because the fleet registry reads it:
	// a cache hint is only issued to a proxy holding a live subscription
	// (M9, PLAN §5.4), and that read is [fleet.SubscriptionState]. Before
	// this phase there was no subscription source, so the gate answered no
	// on both responses that carry a hint — correctly, since there was no
	// stream a withdrawal could travel over. Wiring it here is what turns
	// hints on, through the gate they already went through.
	//
	// The stream is the same whichever node a proxy reaches (0027): its log
	// and the deployment's subscriptions are in the store, and the cluster
	// coordinator — Control's single node, or a host's clustered one — wakes
	// the other nodes when this one logs an event. There is one path, and a
	// single node takes it too.
	bus, err := buildBus(ctx, cfg, st, extensions, log)
	if err != nil {
		return err
	}
	bus.Start(ctx)

	registry := fleet.New(st,
		fleet.WithSubscriptionState(bus),
		// Configuration delivery reuses the stream (proxy D18): a publish
		// announces each moved proxy's composed document on it.
		fleet.WithConfigPublisher(busConfigPublisher{bus}),
		fleet.WithLiveness(fleet.Liveness{
			HeartbeatTTL:         cfg.Fleet.HeartbeatTTL,
			RelayRegistrationTTL: cfg.Fleet.RelayRegistrationTTL,
			TargetCapabilityTTL:  cfg.Fleet.TargetCapabilityTTL,
			ReportAfter:          cfg.Fleet.CapabilityReportAfter,
		}),
		fleet.WithRegistryMaxHops(cfg.Fleet.MaxHops),
		fleet.WithLogger(log),
		fleet.WithMaxCacheTTL(cfg.Decision.MaxCacheTTL),
		fleet.WithHostKeyCacheTTL(cfg.Fleet.HostKeyCacheTTL),
		fleet.WithUIDAllocation(fleet.UIDAllocation{
			RangeMin:     cfg.UIDs.RangeMin,
			RangeMax:     cfg.UIDs.RangeMax,
			BlockSize:    cfg.UIDs.BlockSize,
			MaxBlockSize: cfg.UIDs.MaxBlockSize,
			Term:         cfg.UIDs.LeaseTerm,
		}),
	)

	// The scripted provider is registered because it is the only one this
	// build has (0011 lands a real one). It is not a second factor: a
	// subject enrolled with it has one that answers the way its row says it
	// will, which is why every challenge names its provider in the log.
	auth := identity.NewService(identity.NewStoreDirectory(st),
		identity.WithMFAProvider(identity.ScriptedMFA{}),
		identity.WithChallengeTTL(cfg.MFA.ChallengeTTL),
		identity.WithPollAfter(cfg.MFA.PollAfter),
		identity.WithMaxPolls(cfg.MFA.MaxPolls),
	)

	// External access context's probe path (0013, M16): the providers the
	// sealed registry holds, asked on the authorize call inside their share
	// of the budget. Built before the decision service, which holds it.
	contextProviders, prober, err := buildProber(cfg, st, extensions, log)
	if err != nil {
		return err
	}

	// The composition root for `/v1/authorize` (0008). It holds the
	// compiled policy and the fleet graph in memory rather than reloading
	// either per request: a proxy is holding a user's handshake open while
	// this answers (M5).
	decisions, err := decision.New(decision.Options{
		Store:    st,
		Fleet:    registry,
		Subjects: identity.NewStoreDirectory(st),
		Logger:   log,
		Refresh:  cfg.Decision.Refresh,
		Budget:   cfg.Decision.Budget,
		External: prober,
	})
	if err != nil {
		return err
	}

	// The feed to a registered archive (0025), nil with none. It is built
	// before the ingester, which tells it each tenant a record is written in
	// — a map insert, never a wait (M5) — and it starts once everything is
	// built, just before the listeners open.
	feed, err := buildArchiveFeed(cfg, st, extensions, log)
	if err != nil {
		return err
	}
	// Delivery to every registered sink (0026), nil with none, built and
	// told of tenants the way the archive's feed is.
	sinks, err := buildSinkDelivery(cfg, st, extensions, log)
	if err != nil {
		return err
	}
	var trackers []func(store.Tenant)
	if feed != nil {
		trackers = append(trackers, feed.Track)
	}
	if sinks != nil {
		trackers = append(trackers, sinks.Track)
	}
	var trackFeeds func(store.Tenant)
	if len(trackers) > 0 {
		trackFeeds = func(t store.Tenant) {
			for _, track := range trackers {
				track(t)
			}
		}
		trackFeeds(store.Tenant(cfg.Tenant))
	}

	// The audit ingester. It is built with the store directly and holds no
	// buffer: the priority ack means DURABLE (PLAN §4), so there is nothing
	// between the request and the commit on either log path (M8).
	ingest, err := audit.New(audit.Options{
		Store:  st,
		Logger: log,
		Limits: audit.Limits{
			MaxBatchRecords: cfg.Audit.MaxBatchRecords,
			MaxRecordBytes:  cfg.Audit.MaxRecordBytes,
			MaxCaptureBytes: cfg.Audit.MaxCaptureBytes,
		},
		Track: trackFeeds,
	})
	if err != nil {
		return err
	}

	// The audit ingester also carries THIS SERVER'S OWN records — an
	// authentication outcome, and the break-glass login M7 requires be
	// flagged in one. They go through the same ingest path a proxy's records
	// take, on a chain of their own (`audit.StreamControl`): the chain, the
	// redaction and the idempotency are the parts that must not have a second
	// implementation.
	//
	// Retention is signed by the deployment's key store (0024), and refused
	// without one: a marker nothing signed is one a writer of the database
	// could have written.
	//
	// The key store is resolved ONCE, here, and the same value is handed to
	// the certificate authority below (0062): one deployment, one place its
	// keys live.
	keys, err := buildKeyStore(cfg, st, extensions)
	if err != nil {
		return err
	}
	if keys.store == nil {
		log.Warn("this deployment has no key store, so audit retention is refused",
			"event", "retention_key_not_configured",
			"note", noKeyStoreNote,
		)
	}
	// With an archive registered, retention never deletes what it has not
	// confirmed (0025); with none, retention is what it always was.
	emitter, err := audit.NewEmitter(ingest,
		audit.WithRetentionSigner(audit.NewRetentionKeys(keys.store)), audit.WithArchive(feed != nil))
	if err != nil {
		return err
	}

	// Operator notifications and just-in-time grants (0012). The notifier is
	// started before anything can produce a notification and closed after
	// every listener has stopped, so an act a request completed is announced
	// rather than lost to the order of shutdown.
	//
	// The grant service is built BEFORE the south-bound listener because
	// that listener reports to it (0016): a proxy opening its event
	// subscription tells the workflow poller its tenant. It depends on the
	// bus, the notifier and the emitter, none of which depend on the
	// listener.
	notifier, err := buildNotifier(cfg, extensions, log)
	if err != nil {
		return err
	}
	notifier.Start()
	grants, err := buildGrants(cfg, st, emitter, bus, notifier, extensions, log)
	if err != nil {
		return err
	}

	// A claim mapping reaches every directory subject by itself (0043): the
	// recalculation is built whether or not an identity sync is registered,
	// because a lapsed sync must not freeze an older mapping's groups in
	// place. It walks the tenants this process has seen, which it is told of
	// as the grant poller is: the configured one here, each a proxy
	// subscribes in, each whose mapping is written or read, and each the
	// sync writes in.
	revocations := revoke.NewOperator(bus, registry)
	recalc, err := provision.NewRecalculator(provision.RecalculatorOptions{
		Store: st, Revoker: revocations, Recorder: emitter, Logger: log,
	})
	if err != nil {
		return err
	}
	recalc.Track(store.Tenant(cfg.Tenant))

	// The deployment's own identity and health (0046, M19), over a pool of
	// its own so that however often it is asked it never holds a
	// connection the decision path needs (M5).
	self, stopSelf, err := buildInstance(ctx, cfg, bus, extensions, log)
	if err != nil {
		return err
	}
	defer stopSelf()
	self.Tenants().Touch(ctx, store.Tenant(cfg.Tenant))

	trackTenant := func(t store.Tenant) {
		recalc.Track(t)
		if trackFeeds != nil {
			trackFeeds(t)
		}
		go self.Tenants().Touch(context.WithoutCancel(ctx), t)
	}

	// The certificate authority (0011) serves both listeners: the north-bound
	// surface manages it, and the south-bound one mints the per-session
	// certificates `brokered-certificate` routes ask for (Hoplock/proxy#68).
	// Its keys live in the key store resolved above, the retention keys' own
	// (0062). Nil when there is none; both listeners answer for that.
	ca, err := buildCA(cfg, st, keys, log)
	if err != nil {
		return err
	}

	handler, err := south.New(south.Options{
		CA:              ca,
		Identity:        auth,
		Fleet:           registry,
		Decision:        decisions,
		Events:          trackSubscriptions(bus, grants, registry, trackTenant),
		Logs:            ingest,
		Logger:          log,
		MaxBodyBytes:    cfg.South.MaxBodyBytes,
		MaxLogBodyBytes: cfg.South.MaxLogBodyBytes,
		RequestTimeout:  cfg.South.RequestTimeout,
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:    cfg.Listeners.South,
		Handler: handler,
		// ReadHeaderTimeout bounds a caller that opens a connection and
		// sends nothing. Without it, a handful of such connections is a
		// listener that has stopped accepting.
		ReadHeaderTimeout: cfg.South.RequestTimeout,
		// The south-bound listener's own TLS, or nil for plaintext (M29).
		TLSConfig: wire.south,
	}

	// The posture is on this one line, so "is this listener post-quantum on
	// the wire?" is answered without reading anything else (M29).
	log.Info("south-bound listener starting", append([]any{
		"address", cfg.Listeners.South,
		"routes", handler.Routes(),
		"heartbeat_interval_seconds", bus.AdvertisedHeartbeatSeconds(),
	}, tlsconf.PostureOf(cfg.South.TLS).LogAttrs()...)...)

	// Requests pending in a registered workflow are asked about on a clock.
	// Without a workflow nothing is ever pending, and Watch returns at once.
	pollCtx, stopPolling := context.WithCancel(ctx)
	defer stopPolling()
	go grants.Watch(pollCtx, cfg.Grants.WorkflowPollInterval)

	// Owed configuration announcements are retried until the stream takes
	// them — once now, for a publish a crash interrupted between its commit
	// and its announcement, and then on a timer (proxy D18).
	registry.TrackConfigTenant(store.Tenant(cfg.Tenant))
	go registry.WatchAnnouncements(pollCtx, fleet.DefaultAnnounceInterval)

	// Stale directory subjects are recalculated onto their tenant's active
	// mapping: once now, for a mapping written while no node ran or a run a
	// stop interrupted, and then on a timer, for a mapping written by
	// `identity mapping-put` straight to the database (0043). It is stopped
	// before the listeners drain.
	recalcCtx, stopRecalc := context.WithCancel(ctx)
	defer stopRecalc()
	recalcDone := make(chan struct{})
	go func() {
		defer close(recalcDone)
		recalc.Run(recalcCtx, provision.DefaultRecalculateInterval)
	}()

	// The push receiver (0013): an admitted window becomes a grant through
	// the grant service, and whether a scope is privileged is the active
	// policy's to say, which the decision service already holds.
	pushes, err := buildPushReceiver(cfg, st, grants, emitter, contextProviders, decisions, log)
	if err != nil {
		return err
	}

	// The subject lock and the target quarantine (0039, M28): placed and
	// lifted here by an operator, and by a registered action handler through
	// the same service. Its second publication waits one authorize call's
	// budget, as a grant's revocation does.
	denials, err := standing.New(standing.Options{
		Store: st, Recorder: emitter, Revoker: bus, Logger: log, Settle: cfg.Decision.Budget + settleMargin,
	})
	if err != nil {
		return err
	}

	// The inbound action channel (0039): with a handler registered, the
	// executor it acts through and the lifecycle that starts it. Nil with none.
	actions, err := buildActionRunner(cfg, st, extensions, denials, grants, revocations, emitter, log)
	if err != nil {
		return err
	}

	// Identity provisioning (0040): with a sync registered, the sink it
	// applies what it learns through and the lifecycle that starts it. Nil
	// with none.
	syncer, err := buildIdentitySync(cfg, st, extensions, grants, revocations, emitter, recalc.Track, log)
	if err != nil {
		return err
	}

	deps := northDeps{
		st: st, ca: ca, emitter: emitter, grants: grants, pushes: pushes,
		fleet: registry, revocations: revocations, standing: denials, extensions: extensions,
		recalc: recalc, instance: self,
	}
	if actions != nil {
		deps.actions = actions
	}
	if syncer != nil {
		deps.sync = syncer
	}
	if feed != nil {
		deps.archive = feed
	}
	if sinks != nil {
		deps.sinks = sinks
	}
	northSrv, northHandler, err := buildNorth(ctx, cfg, deps, h, log)
	if err != nil {
		return err
	}

	// The registered action handler starts after the registry was sealed and
	// before either listener opens, for the server's lifetime. A Start that
	// fails does not stop Control: access must not depend on somebody else's
	// automation (M11), so the failure is logged, the extension listing says
	// "registered, not started", and Control serves. It is stopped before the
	// listeners drain on the way out, and on every early way out of here.
	if actions != nil {
		actions.Start(ctx)
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
			defer cancel()
			if err := actions.Stop(stopCtx); err != nil {
				log.Warn("the action handler did not stop cleanly", "provider", actions.Provider(), "error", err)
			}
		}()
	}

	// The registered identity sync starts the same way and for the same
	// reason (0040): after the registry was sealed, before either listener
	// opens, for the server's lifetime, and a Start that fails leaves Control
	// serving with identities arriving at login.
	if syncer != nil {
		syncer.Start(ctx)
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
			defer cancel()
			if err := syncer.Stop(stopCtx); err != nil {
				log.Warn("the identity sync did not stop cleanly", "provider", syncer.Provider(), "error", err)
			}
		}()
	}

	// The archive feed and sink delivery start after the registry was sealed
	// and before the listeners open, for the server's lifetime, and stop
	// before the store closes on every way out of here, bounded by the
	// shutdown grace.
	if feed != nil {
		feed.Start(ctx)
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
			defer cancel()
			if err := feed.Stop(stopCtx); err != nil {
				log.Warn("the archive feed did not stop inside the shutdown grace", "error", err)
			}
		}()
	}
	if sinks != nil {
		sinks.Start(ctx)
		defer func() {
			stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
			defer cancel()
			if err := sinks.Stop(stopCtx); err != nil {
				log.Warn("sink delivery did not stop inside the shutdown grace", "error", err)
			}
		}()
	}

	// The host's start-up call (0076), once, after everything above has
	// started and before either listener opens. Its context is the server's
	// lifetime, cancelled when this returns, and carries the deployment-wide
	// read of the fleet's size: the host's own code, so nothing is filtered.
	// A Started that panics or does not return in time is logged, and Control
	// serves regardless.
	if h.Started != nil {
		startedCtx, stopStarted := context.WithCancel(ctx)
		defer stopStarted()
		callStarted(north.WithDeploymentFleetSize(startedCtx, self), h.Provider, h.Started, log)
	}

	errs := make(chan error, 2)
	southLn, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	self.SetListener("south", true)
	go func() {
		err := serveListener(srv, southLn)
		self.SetListener("south", false)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errs <- err
	}()

	log.Info("north-bound listener starting", append([]any{
		"address", cfg.Listeners.North,
		"routes", len(northHandler.Routes()),
	}, tlsconf.PostureOf(cfg.North.TLS).LogAttrs()...)...)
	for _, route := range northHandler.Routes() {
		// A host's routes are logged at Info rather than Debug: an operator
		// must be able to see, without turning anything on, which routes on
		// this listener are not Control's (M15).
		level := slog.LevelDebug
		if route.Provider != "" {
			level = slog.LevelInfo
		}
		log.Log(ctx, level, "north-bound route",
			"method", route.Method, "pattern", route.Pattern,
			"access", route.Access, "permission", string(route.Permission),
			"provider", route.Provider)
	}
	northLn, err := net.Listen("tcp", northSrv.Addr)
	if err != nil {
		return err
	}
	self.SetListener("north", true)
	northSrv.TLSConfig = wire.north
	go func() {
		err := serveListener(northSrv, northLn)
		self.SetListener("north", false)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errs <- err
	}()

	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
	defer cancel()

	// The action handler stops first of all, before the listeners drain: it
	// is the one thing that can still be handing Control work, and an Execute
	// that arrives once this has begun is KindUnavailable.
	if actions != nil {
		if err := actions.Stop(shutdownCtx); err != nil {
			log.Warn("the action handler did not stop inside the shutdown grace", "provider", actions.Provider(), "error", err)
		}
	}
	// So does the identity sync: a sink call that arrives once this has begun
	// is KindUnavailable.
	if syncer != nil {
		if err := syncer.Stop(shutdownCtx); err != nil {
			log.Warn("the identity sync did not stop inside the shutdown grace", "provider", syncer.Provider(), "error", err)
		}
	}

	// The recalculation stops before the listeners drain: a batch in flight
	// rolls back or commits whole, and what it did not reach is still stale
	// for the next node or start to find.
	stopRecalc()
	select {
	case <-recalcDone:
	case <-shutdownCtx.Done():
		log.Warn("the claim mapping recalculation did not stop inside the shutdown grace")
	}

	// THE ORDER MATTERS. The listeners stop accepting first, so nothing new
	// arrives; then the broker drains, so every subscription hands over what
	// it already holds and ends its response normally. Dropping them instead
	// would cut a line mid-write and leave a gap the proxy could only
	// discover on reconnect — a deploy is a reconnect, not a fleet-wide
	// cache flush.
	if err := northSrv.Shutdown(shutdownCtx); err != nil {
		log.Warn("the north-bound listener did not shut down cleanly", "error", err)
	}
	stopPolling()
	// A batch the archive or a sink has not confirmed by now is offered
	// again at the next start; a call that has not returned is abandoned.
	if feed != nil {
		if err := feed.Stop(shutdownCtx); err != nil {
			log.Warn("the archive feed did not stop inside the shutdown grace", "error", err)
		}
	}
	if sinks != nil {
		if err := sinks.Stop(shutdownCtx); err != nil {
			log.Warn("sink delivery did not stop inside the shutdown grace", "error", err)
		}
	}
	if err := notifier.Close(shutdownCtx); err != nil {
		log.Warn("operator notifications were still queued at shutdown", "error", err)
	}
	if err := bus.Close(shutdownCtx); err != nil {
		log.Warn("the revocation broker did not drain inside the shutdown grace", "error", err)
	}
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	return <-errs
}

// buildBus builds the event stream over the store and the registered cluster
// coordinator, which the sealed registry always holds: Control registers its
// single-node one when no host registers another (M15).
func buildBus(ctx context.Context, cfg *config.Config, st *store.Store, extensions *ext.Extensions, log *slog.Logger) (*revoke.Bus, error) {
	coord, ok := extensions.ClusterCoordinator()
	if !ok {
		return nil, errors.New("daemon: no cluster coordinator is registered, and Control registers one by default")
	}
	node, err := coord.Node(ctx)
	if err != nil {
		return nil, fmt.Errorf("daemon: the cluster coordinator could not name this node: %w", err)
	}
	return revoke.New(revoke.Options{
		HeartbeatInterval: cfg.Events.HeartbeatInterval,
		ReplayBuffer:      cfg.Events.ReplayBuffer,
		SubscriberQueue:   cfg.Events.SubscriberQueue,
		SyncInterval:      cfg.Events.SyncInterval,
		Store:             st,
		Coordinator:       coord,
		Node:              string(node.ID),
		Logger:            log,
	})
}

// busConfigPublisher is the fleet registry's configuration publisher over the
// revocation bus: one `config_changed` to one proxy (proxy D18). The stream took
// it once it is logged, which is what the error says.
type busConfigPublisher struct{ bus *revoke.Bus }

func (p busConfigPublisher) PublishConfigChange(ctx context.Context, tenant store.Tenant, proxyID string, ev contract.ConfigChangedEvent) error {
	_, err := p.bus.ConfigChanged(ctx, tenant, proxyID, ev)
	return err
}
