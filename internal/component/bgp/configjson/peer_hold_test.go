// Design: docs/architecture/config/syntax.md -- a route one peer cannot run keeps that peer down, not the daemon
// Related: peer_hold.go -- the registry under test

package configjson

import (
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: RegisterPeerHolds refuses an empty name, a nil function and a
// second registration. PeerHolds keeps the first plugin's reason for a peer two
// plugins hold, and a plugin that cannot read the sections is named in the
// error while the others' holds stand. ReportPeerHold calls the log function
// of the plugin whose hold it is.
// PREVENTS: one unreadable plugin releasing the peers another plugin holds, and
// a hold logged under another plugin's code.
func TestPeerHolds(t *testing.T) {
	hold := func(reason string) PeerHoldFunc {
		return func([]sdk.ConfigSection) ([]PeerHold, error) {
			return []PeerHold{{Peer: "edge", Reason: reason}}, nil
		}
	}
	var reported []string
	report := func(plugin string) PeerHoldReport {
		return func(_ *slog.Logger, hold PeerHold) {
			reported = append(reported, plugin+" "+hold.Peer)
		}
	}
	require.Error(t, RegisterPeerHolds("", hold("x"), report("x")))
	require.Error(t, RegisterPeerHolds("test-a", nil, report("test-a")))
	require.Error(t, RegisterPeerHolds("test-a", hold("first"), nil))
	require.NoError(t, RegisterPeerHolds("test-a", hold("first"), report("test-a")))
	require.NoError(t, RegisterPeerHolds("test-b", hold("second"), report("test-b")))
	require.NoError(t, RegisterPeerHolds("test-c", func([]sdk.ConfigSection) ([]PeerHold, error) {
		return nil, errors.New("unreadable")
	}, report("test-c")))
	require.Error(t, RegisterPeerHolds("test-a", hold("again"), report("test-a")))

	held, err := PeerHolds(nil)
	require.ErrorContains(t, err, "test-c: unreadable")
	require.Len(t, held, 1)
	assert.Equal(t, "first", held["edge"].Reason)

	ReportPeerHold(slog.New(slog.NewTextHandler(io.Discard, nil)), held["edge"])
	assert.Equal(t, []string{"test-a edge"}, reported)
}
