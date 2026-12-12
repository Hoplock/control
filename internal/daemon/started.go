// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

package daemon

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// startedTimeout is how long the daemon waits for a host's Started before it
// serves regardless. A test shortens it.
var startedTimeout = 30 * time.Second

// callStarted hands a host its start-up call (server.Options.Started, 0076)
// and waits for it to return, at most startedTimeout. It follows the rule an
// extension's Start follows (0039, 0040): access must not depend on a host's
// start-up work, so a Started that panics or does not return in time is
// logged at ERROR and the daemon goes on to serve. One that returns later is
// left to run; ctx is cancelled when the daemon stops.
func callStarted(ctx context.Context, provider string, started func(context.Context), log *slog.Logger) {
	done := make(chan any, 1)
	go func() {
		defer func() {
			// done is buffered: a Started that returns after the wait has
			// ended leaves its answer there and nothing blocks.
			done <- recover()
		}()
		started(ctx)
	}()

	timer := time.NewTimer(startedTimeout)
	defer timer.Stop()
	select {
	case p := <-done:
		if p != nil {
			log.ErrorContext(ctx, "the host's Started panicked; Control serves regardless",
				"event", "host_started_failed", "provider", provider, "problem", "panicked", "panic", fmt.Sprint(p))
		}
	case <-timer.C:
		log.ErrorContext(ctx, "the host's Started has not returned; Control serves regardless",
			"event", "host_started_failed", "provider", provider, "problem", "not_returned",
			"waited_seconds", startedTimeout.Seconds())
	case <-ctx.Done():
	}
}
