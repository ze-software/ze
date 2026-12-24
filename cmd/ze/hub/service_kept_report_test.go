// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Related: service_not_started.go -- excludedBlockReport, keptBlockRefusal

package hub

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestKeptBlockReportSaysWhatItDoes asks what the operator reads about a block
// the start kept although validation refuses it.
//
// VALIDATES: the finding carries the problem, the effect the block's owner
// registered and a fix that ends in a commit, and never says that something is
// not started or left out. A cause that is no operator error names the block to
// correct.
// PREVENTS: a report that says a block is left out while it denies commands.
// MUTATION: skip the KeptEffect branch of excludedBlockReport; the finding says
// the block is not started.
func TestKeptBlockReportSaysWhatItDoes(t *testing.T) {
	block := zeconfig.ExcludedBlock{
		Service:    "guard noc",
		Path:       "system/guard[noc]",
		KeptEffect: "its broken entry denies every command",
		Cause:      opererr.New("guard noc entry 10 has no match", "nothing can be compared with it", "set system guard noc entry 10 match <command>"),
	}
	diag := serviceNotStartedDiagnostic(excludedBlockReport(block, "ze.conf"))
	require.Equal(t, codeDoctorServiceNotStarted, diag.Code)
	require.Contains(t, diag.Message, "guard noc entry 10 has no match")
	require.Contains(t, diag.Message, "its broken entry denies every command"+keepsRunning)
	require.NotContains(t, diag.Message, "not started")
	require.NotContains(t, diag.Message, "left out")
	require.Equal(t, "set system guard noc entry 10 match <command>, then commit", diag.Fix)

	block.Cause = errors.New("a value is refused")
	diag = serviceNotStartedDiagnostic(excludedBlockReport(block, "ze.conf"))
	require.Contains(t, diag.Message, "a value is refused")
	require.Contains(t, diag.Fix, "`system guard noc`")
}

// TestClearKeptServicesNotStartedPreservesRestartRequired checks that an
// accepted strict reload clears startup records for kept/closed blocks while
// keeping records that still require a restart.
//
// VALIDATES: AC-15 of spec-ipsec-local-address-explicit — once the correcting
// commit reloads cleanly, doctor-service-not-started clears for held peers,
// while dropped blocks, left-out definitions, and notStarted services stay.
// PREVENTS: stale kept-block doctor reports remaining forever after reload, or
// clearing unrelated restart-required diagnostics.
func TestClearKeptServicesNotStartedPreservesRestartRequired(t *testing.T) {
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	reportServiceNotStarted(log, io.Discard, excludedBlockReport(zeconfig.ExcludedBlock{
		Service:    "IPsec VPN held-missing",
		Path:       "vpn/ipsec/site-to-site/peer[held-missing]",
		KeptEffect: "peer is kept in the configuration and not started",
		Cause:      opererr.New("local-address is not set", "Ze opens this connection", "set vpn ipsec site-to-site peer held-missing local-address auto"),
	}, "ze.conf"))
	reportServiceNotStarted(log, io.Discard, excludedBlockReport(zeconfig.ExcludedBlock{
		Service: "web server",
		Path:    "environment/web",
		Cause:   errors.New("dropped block"),
	}, "ze.conf"))
	reportServiceNotStarted(log, io.Discard, excludedBlockReport(zeconfig.ExcludedBlock{
		Service:    "prefix-list bad",
		Path:       "policy/prefix-list[bad]",
		Definition: true,
		Key:        "bad",
		Cause:      errors.New("bad definition"),
	}, "ze.conf"))
	reportServiceNotStarted(log, io.Discard, notStarted("MCP server", opererr.New("cannot start", "bad port", "fix port")))

	clearKeptServicesNotStarted(log)

	remaining := servicesNotStartedSnapshot()
	require.Len(t, remaining, 3)
	require.Equal(t, "web server", remaining[0].service)
	require.Equal(t, "prefix-list bad", remaining[1].service)
	require.Equal(t, "MCP server", remaining[2].service)
}
