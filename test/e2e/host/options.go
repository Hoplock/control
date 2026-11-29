// Copyright (c) 2026 Mauro Silva
// SPDX-License-Identifier: Apache-2.0

//go:build e2e

package main

import (
	"github.com/hoplock/control/ext"
	"github.com/hoplock/control/internal/daemon"
)

// host is what this binary hands Control: hoplock-control exactly, plus the
// two fakes the scenario suite drives (fakes.go), registered in the host's
// registry as a host registers its own extensions (M15). The registry is
// built afresh for each process: the server's Starts the fakes, and a
// subcommand that reads the registry (identity connector-put
// --directory-claim) sees an identity sync registered, as it would in a host
// that has one.
func host() (daemon.Host, error) {
	registry := ext.NewRegistry()
	if err := registerFakes(registry); err != nil {
		return daemon.Host{}, err
	}
	return daemon.Host{Registry: registry}, nil
}
