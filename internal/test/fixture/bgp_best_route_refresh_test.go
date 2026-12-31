// Design: docs/architecture/behavior/peer-lifecycle.md -- what the End-of-RIB marker orders, and what it does not.
// Related: bgp_best_route_refresh.go -- bgpBestRouteRefreshInitial, the reader under test.
// Related: bgp_best_route_retained_validation.go -- reads its later sessions through it.
package fixture

import (
	"net"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
)

// initialSnapshotConn answers a connection whose peer writes updates in order.
// The writer ends when every update is read, or when the cleanup closes the
// connection under it.
func initialSnapshotConn(t *testing.T, updates []*message.Update) net.Conn {
	t.Helper()
	reader, writer := net.Pipe()
	written := make(chan struct{})
	go func() {
		defer close(written)
		for _, update := range updates {
			if _, err := writer.Write(message.PackTo(update, nil)); err != nil {
				return // The reader refused an earlier update and the test is over.
			}
		}
	}()
	t.Cleanup(func() {
		_ = reader.Close() //nolint:errcheck // Ends a writer the reader left blocked.
		<-written
		_ = writer.Close() //nolint:errcheck // The test is over.
	})
	return reader
}

// TestBestRouteInitialSnapshot feeds the reader the UPDATEs a session can carry
// when it comes up with one route selected.
//
// VALIDATES: the selected route and then the End-of-RIB pass, and nothing else does.
// PREVENTS: a functional test that accepts a marker ahead of the route that bgp-rib
// owes the session, a retired route, a withdrawal or a missing half.
// MUTATION: delete the check of the first UPDATE with bgpInitialMarker. The cases
// that begin with the marker are then refused for another reason.
func TestBestRouteInitialSnapshot(t *testing.T) {
	selected, retired := []byte{24, 10, 252, 0}, []byte{24, 10, 254, 0}
	path := [6]byte{2, 2, 0xfd, 0xe8, 0xfd, 0xe9}
	otherPath := [6]byte{2, 2, 0xfd, 0xe8, 0xfd, 0xea}
	route := func(asPath [6]byte, nlri []byte) *message.Update {
		attrs := slices.Concat([]byte{0x40, 1, 1, 0, 0x40, 2, 6}, asPath[:], []byte{0x40, 3, 4, 192, 0, 2, 1})
		return &message.Update{PathAttributes: attrs, NLRI: nlri}
	}
	marker := &message.Update{}
	const (
		other    = "want only selected"
		early    = "came before the selected route"
		noMarker = "want the End-of-RIB"
	)
	for _, tc := range []struct {
		name    string
		updates []*message.Update
		refusal string // Empty when the reader must accept the pair.
	}{
		{name: "route then marker", updates: []*message.Update{route(path, selected), marker}},
		{name: "marker then route", updates: []*message.Update{marker, route(path, selected)}, refusal: early},
		{name: "marker then retired route", updates: []*message.Update{marker, route(path, retired)}, refusal: early},
		{name: "marker then withdrawal", updates: []*message.Update{marker, {WithdrawnRoutes: retired}}, refusal: early},
		{name: "no route", updates: []*message.Update{marker, marker}, refusal: early},
		{name: "retired route then marker", updates: []*message.Update{route(path, retired), marker}, refusal: other},
		{name: "retired route beside the selected one", updates: []*message.Update{route(path, slices.Concat(selected, retired)), marker}, refusal: other},
		{name: "withdrawal then marker", updates: []*message.Update{{WithdrawnRoutes: retired}, marker}, refusal: other},
		{name: "changed AS_PATH", updates: []*message.Update{route(otherPath, selected), marker}, refusal: "AS_PATH"},
		{name: "route then withdrawal", updates: []*message.Update{route(path, selected), {WithdrawnRoutes: retired}}, refusal: noMarker},
		{name: "no marker", updates: []*message.Update{route(path, selected), route(path, selected)}, refusal: noMarker},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := bgpBestRouteRefreshInitial(initialSnapshotConn(t, tc.updates), selected, path[:])
			if tc.refusal == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.refusal)
		})
	}
}
