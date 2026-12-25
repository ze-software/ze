// Design: docs/architecture/web-interface.md -- LG AS names fourth answer when no lookup zone is configured
// Related: as_names.go -- asNames.ask, ASNameNotConfigured

package lg

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/report"
)

// VALIDATES: spec-no-built-in-servers AC-22 -- when resolve cymru asn-name
// refuses because system asn-lookup zone is not set, looking glass pages show
// bare AS numbers with zero WARN logs, zero doctor-dns-resolver warnings, and
// stop dispatching additional AS numbers for that page part.
// PREVENTS: an unconfigured AS lookup raising false DNS resolver warnings on
// every looking glass page view.
func TestASNamesNotConfiguredShowsBareNumbersWithNoWarning(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)

	var logBuf bytes.Buffer
	var dispatches int
	srv := testServerWithDispatch(func(_ context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
		dispatches++
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "resolve cymru asn-name: " + ASNameNotConfigured + "\n  why: Ze contacts no AS name lookup service that the configuration does not name\n  fix: set system asn-lookup zone asn.cymru.com",
		}, nil
	})
	srv.logger = slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	peers := srv.extractPeers(t.Context(), map[string]any{"peers": []any{
		map[string]any{"peer-address": "10.0.0.1", "remote-as": "65001", "state": "established"},
		map[string]any{"peer-address": "10.0.0.2", "remote-as": "65002", "state": "established"},
	}})
	require.Len(t, peers, 2)
	for _, peer := range peers {
		assert.NotEmpty(t, peer.RemoteAS)
		assert.Empty(t, peer.RemoteASName)
	}
	assert.Equal(t, 1, dispatches, "once the daemon reports no zone is configured, remaining ASNs on the same page part need not re-dispatch")
	assert.Empty(t, logBuf.String(), "no WARN log must be emitted when system asn-lookup zone is unset")
	_, raised := asNameWarning()
	assert.False(t, raised, "no doctor-dns-resolver warning must be raised when system asn-lookup zone is unset")
}
