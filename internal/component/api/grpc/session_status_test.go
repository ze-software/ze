// Design: docs/architecture/api/architecture.md -- gRPC API transport

package grpc

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestSessionStatusErrorKeepsTheRefusalFix proves a config session refusal
// that already names its fix reaches the gRPC caller with that fix as its last
// line, and that a bare error still gains the session fix. CI verify run
// 50661520603 failed the grpc-config-enum-refusal functional test because the
// set command correcting a bad enum value was followed by `fix: ze show sessions`.
//
// VALIDATES: an operator error passes through whole, its code still mapped.
// PREVENTS: a second, generic fix appended after the one that corrects the value.
func TestSessionStatusErrorKeepsTheRefusalFix(t *testing.T) {
	refusal := opererr.New(
		`ospf redistribute bogus: "bogus" is not an accepted value`,
		"source accepts only these values: connected static",
		"set ospf redistribute <connected|static> nssa-propagate true",
	)
	wrapped := fmt.Errorf("set: %w", refusal)

	got := status.Convert(sessionStatusError(wrapped))
	assert.Equal(t, codes.InvalidArgument, got.Code())
	assert.Equal(t, wrapped.Error(), got.Message(), "the refusal must pass through unchanged")
	assert.True(t, strings.HasSuffix(got.Message(), "fix: set ospf redistribute <connected|static> nssa-propagate true"))
	assert.NotContains(t, got.Message(), "ze show sessions")

	forbidden := fmt.Errorf("%w\nthe session belongs to another user\nfix: ze show sessions", api.ErrSessionForbidden)
	got = status.Convert(sessionStatusError(forbidden))
	assert.Equal(t, codes.PermissionDenied, got.Code())
	assert.Equal(t, forbidden.Error(), got.Message())

	bare := status.Convert(sessionStatusError(errors.New("session not found")))
	assert.Equal(t, codes.InvalidArgument, bare.Code())
	require.True(t, strings.HasSuffix(bare.Message(), "fix: ze show sessions"), bare.Message())
	assert.True(t, strings.HasPrefix(bare.Message(), "session not found\n"), bare.Message())
}
