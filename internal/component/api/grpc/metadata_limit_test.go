// Related: server.go -- NewGRPCServer, which sets the limit

package grpc

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/metadata"

	zepb "github.com/ze-software/ze/api/proto"
)

// TestCallMetadataIsBounded sends one call with 4 KiB of extra metadata, then
// one with 32 KiB. Both carry the right token.
//
// VALIDATES: a call has room for a long credential, and more than the limit is
// refused.
// PREVENTS: a client that has not logged in sending 16 MB of metadata a call.
func TestCallMetadataIsBounded(t *testing.T) {
	ze, _ := startTestServer(t, "secret")
	execute := func(octets int) error {
		ctx := metadata.AppendToOutgoingContext(t.Context(),
			"authorization", "Bearer secret", "x-extra", strings.Repeat("a", octets))
		_, err := ze.Execute(ctx, &zepb.CommandRequest{Command: "bgp summary"})
		return err
	}
	require.NoError(t, execute(4<<10))
	require.Error(t, execute(32<<10))
}
