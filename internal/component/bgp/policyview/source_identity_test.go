// Design: docs/architecture/core-design.md -- read-only runtime identity of a route's source.
package policyview

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestSourceIdentityFacts proves the two source identity facts reach a filter
// exactly as the reactor captured them, through the view and through the fields
// object of a forked call, and answer absent wherever no source identity exists.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress D21 (the
// source-peer-owner and source-connection-id facts).
// PREVENTS: a filter that compares a rounded identity, reads the destination's
// identity as the source's, or reads a zero as an identity.
func TestSourceIdentityFacts(t *testing.T) {
	const (
		owner      uint64 = 1<<53 + 17
		connection uint64 = 1<<53 + 29
	)
	names := []string{FieldSourcePeerOwner.String(), FieldSourceConnectionID.String()}
	require.Equal(t, []string{"source-peer-owner", "source-connection-id"}, names)

	dest := sessionPeer()
	source := filterapi.PeerFilterInfo{PeerAS: 65007, PeerOwner: owner, ConnectionID: connection}
	withoutOwner, withoutConnection := source, source
	withoutOwner.PeerOwner = 0
	withoutConnection.ConnectionID = 0
	ownerJSON := strconv.FormatUint(owner, 10)
	connectionJSON := strconv.FormatUint(connection, 10)

	tests := []struct {
		name       string
		session    Session
		owner      uint64 // 0 when absent
		connection uint64 // 0 when absent
		want       string
	}{
		{
			name: "source with an identity", session: ExportSession(dest, source, true, filterapi.ExportExplicit),
			owner: owner, connection: connection,
			want: `{"source-peer-owner":` + ownerJSON + `,"source-connection-id":` + connectionJSON + `}`,
		},
		{
			name: "source with no owner", session: ExportSession(dest, withoutOwner, true, filterapi.ExportExplicit),
			connection: connection, want: `{"source-connection-id":` + connectionJSON + `}`,
		},
		{
			name: "source with no connection", session: ExportSession(dest, withoutConnection, true, filterapi.ExportExplicit),
			owner: owner, want: `{"source-peer-owner":` + ownerJSON + `}`,
		},
		{
			name: "source not known", session: ExportSession(dest, source, false, filterapi.ExportExplicit), want: `{}`,
		},
		{
			name: "received route", session: ImportSession(dest), want: `{}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var view View
			view.Reset(wireu.NewWireUpdate(fullUpdate(), fourOctet(t)), tt.session)
			for _, fact := range []struct {
				field policy.Field
				want  uint64
			}{{FieldSourcePeerOwner, tt.owner}, {FieldSourceConnectionID, tt.connection}} {
				reader, err := ReaderFor(fact.field)
				require.NoError(t, err)
				value, err := view.Read(reader)
				require.NoError(t, err)
				number, numbered := value.Number()
				require.Equal(t, fact.want, number, "%s", fact.field)
				require.Equal(t, fact.want != 0, numbered, "%s", fact.field)
				require.Equal(t, fact.want != 0, value.Present(), "%s", fact.field)
			}
			data, err := AppendFields(nil, &view, names)
			require.NoError(t, err)
			require.Equal(t, tt.want, string(data))
		})
	}

	t.Run("a filter that declares neither gets neither", func(t *testing.T) {
		var view View
		view.Reset(wireu.NewWireUpdate(fullUpdate(), fourOctet(t)), ExportSession(dest, source, true, filterapi.ExportExplicit))
		data, err := AppendFields(nil, &view, []string{FieldPeerOwner.String()})
		require.NoError(t, err)
		require.Equal(t, `{"peer-owner":17}`, string(data))
	})

	t.Run("no filter can set or condition on them", func(t *testing.T) {
		for _, name := range names {
			_, metadata := MetadataNamed(name)
			require.False(t, metadata, "%s must not be writable route metadata", name)
			_, treatment := TreatmentNamed(name)
			require.False(t, treatment, "%s must not be a forwarding treatment", name)
			holds, err := SessionConditionHolds([]rpc.FilterSessionFact{{Fact: name}}, source)
			require.ErrorContains(t, err, "not a registered peer fact")
			require.False(t, holds)
		}
	})
}
