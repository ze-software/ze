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
	diag := serviceNotStartedDiagnostic(excludedBlockReport(block, "ze.conf", hubFollowed{}))
	require.Equal(t, codeDoctorServiceNotStarted, diag.Code)
	require.Contains(t, diag.Message, "guard noc entry 10 has no match")
	require.Contains(t, diag.Message, "its broken entry denies every command"+keepsRunning)
	require.NotContains(t, diag.Message, "not started")
	require.NotContains(t, diag.Message, "left out")
	require.Equal(t, "set system guard noc entry 10 match <command>, then commit", diag.Fix)

	block.Cause = errors.New("a value is refused")
	diag = serviceNotStartedDiagnostic(excludedBlockReport(block, "ze.conf", hubFollowed{}))
	require.Contains(t, diag.Message, "a value is refused")
	require.Contains(t, diag.Fix, "`system guard noc`")
}

// TestKeptBlockReportOfAManagedDevice asks where the operator of a device that
// follows a hub is told to commit the correction of a block the start kept, or
// of a listener entry it left out.
//
// VALIDATES: the fix starts on the hub, in the file the hub holds for the
// device's first client block, and names fleet disable for a device that cannot
// connect to its hub, whether the cause is an operator error or plain.
// PREVENTS: a fix that ends in a commit on the device, which Ze refuses there
// because the hub owns the configuration.
// MUTATION: pass hubFollowed{} to excludedBlockReport; every case reads the
// local commit.
func TestKeptBlockReportOfAManagedDevice(t *testing.T) {
	const onDevice = ", then commit. If this device cannot connect to its hub, make the change on this device instead: " +
		"request fleet disable, then the change, then commit, then request fleet enable" +
		". The device then holds its own configuration until the hub adopts it: ze doctor on the device names the command"
	refusal := opererr.New("a problem", "a reason", "set bus hub client edge-01 source-address auto")
	for _, test := range []struct {
		name  string
		block zeconfig.ExcludedBlock
		fix   string
	}{
		{
			"kept block, operator error",
			zeconfig.ExcludedBlock{
				Service: "hub client edge-01", Path: "bus/hub/client[edge-01]/source-address",
				KeptEffect: "the device does not connect to its hub", Cause: refusal,
			},
			"on the hub: ze config edit client-edge-01.conf, then set bus hub client edge-01 source-address auto" + onDevice,
		},
		{
			"kept block, plain cause",
			zeconfig.ExcludedBlock{
				Service: "guard noc", Path: "system/guard[noc]",
				KeptEffect: "its broken entry denies every command", Cause: errors.New("a value is refused"),
			},
			"on the hub: ze config edit client-edge-01.conf, then correct `system guard noc` as `ze config validate ze.conf` reports on this device" + onDevice,
		},
		{
			"listener entry, operator error",
			zeconfig.ExcludedBlock{
				Service: "SSH server listener oob", Path: blockPathSSH + "/server[oob]", ListenerOf: blockPathSSH, Cause: refusal,
			},
			"on the hub: ze config edit client-edge-01.conf, then set bus hub client edge-01 source-address auto" + onDevice,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			down := excludedBlockReport(test.block, "ze.conf", hubFollowed{managed: true, client: "edge-01"})
			require.Equal(t, test.fix, down.problem.Fix())
			require.True(t, down.clearedByReload)
		})
	}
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
	}, "ze.conf", hubFollowed{}))
	reportServiceNotStarted(log, io.Discard, excludedBlockReport(zeconfig.ExcludedBlock{
		Service: "web server",
		Path:    "environment/web",
		Cause:   errors.New("dropped block"),
	}, "ze.conf", hubFollowed{}))
	reportServiceNotStarted(log, io.Discard, excludedBlockReport(zeconfig.ExcludedBlock{
		Service:    "prefix-list bad",
		Path:       "policy/prefix-list[bad]",
		Definition: true,
		Key:        "bad",
		Cause:      errors.New("bad definition"),
	}, "ze.conf", hubFollowed{}))
	reportServiceNotStarted(log, io.Discard, notStarted("MCP server", opererr.New("cannot start", "bad port", "fix port")))

	clearKeptServicesNotStarted(log)

	remaining := servicesNotStartedSnapshot()
	require.Len(t, remaining, 3)
	require.Equal(t, "web server", remaining[0].service)
	require.Equal(t, "prefix-list bad", remaining[1].service)
	require.Equal(t, "MCP server", remaining[2].service)
}
