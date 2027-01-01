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
// line, and that a bare error still gains the session fix. CI verify runs
// 50661520603 and 50678394689 failed the grpc-config-enum-refusal functional
// test because the set command correcting a bad enum value was followed by
// `fix: ze show sessions`; in the second the set command was the indented last
// line of a config validation list, which an operator-error parse alone misses.
//
// VALIDATES: an operator error passes through whole, its code still mapped.
// PREVENTS: a second, generic fix appended after the one that corrects the value.
func TestSessionStatusErrorKeepsTheRefusalFix(t *testing.T) {
	// The shape the config session's commit validation answers: a heading,
	// each failure indented under it, each ending with its own indented fix.
	validation := errors.New("commit validation: config validation failed:\n" +
		"  ospf redistribute bogus: \"bogus\" is not an accepted value\n" +
		"  source accepts only these values:\n" +
		"    connected\n" +
		"    static\n" +
		"  fix: set ospf redistribute <connected|static> nssa-propagate true\n" +
		"  ospf interfaces interface eth0 cost: \"0\" is outside the accepted range\n" +
		"  cost accepts a value in 1..65535\n" +
		"  fix: set ospf interfaces interface eth0 cost <1..65535>")

	got := status.Convert(sessionStatusError(validation))
	assert.Equal(t, codes.InvalidArgument, got.Code())
	assert.Equal(t, validation.Error(), got.Message(), "each block keeps its two-space indentation, its own fix included")
	assert.NotContains(t, got.Message(), "ze show sessions")

	refusal := opererr.New(
		`ospf redistribute bogus: "bogus" is not an accepted value`,
		"source accepts only these values: connected static",
		"set ospf redistribute <connected|static> nssa-propagate true",
	)
	wrapped := fmt.Errorf("set: %w", refusal)
	got = status.Convert(sessionStatusError(wrapped))
	assert.Equal(t, wrapped.Error(), got.Message(), "a rendered operator error must pass through unchanged")

	forbidden := fmt.Errorf("%w\nthe session belongs to another user\nfix: ze show sessions", api.ErrSessionForbidden)
	got = status.Convert(sessionStatusError(forbidden))
	assert.Equal(t, codes.PermissionDenied, got.Code())
	assert.Equal(t, forbidden.Error(), got.Message())

	bare := status.Convert(sessionStatusError(errors.New("session not found")))
	assert.Equal(t, codes.InvalidArgument, bare.Code())
	require.True(t, strings.HasSuffix(bare.Message(), "fix: ze show sessions"), bare.Message())
	assert.True(t, strings.HasPrefix(bare.Message(), "session not found\n"), bare.Message())
}

// TestSessionStatusErrorKeepsOneFindingInItsBlock proves a config validation
// refusal with one finding reaches the gRPC caller byte for byte.
//
// VALIDATES: "each refusal as a block indented two spaces" ("Value refusals",
// docs/architecture/config/yang-config-design.md) for a single refusal.
// PREVENTS: the only fix moved to the left margin, out of its block.
func TestSessionStatusErrorKeepsOneFindingInItsBlock(t *testing.T) {
	validation := errors.New("commit validation: config validation failed:\n" +
		"  ospf interfaces interface eth0 cost: \"0\" is outside the accepted range\n" +
		"  cost accepts a value in 1..65535\n" +
		"  fix: set ospf interfaces interface eth0 cost <1..65535>")

	got := status.Convert(sessionStatusError(validation))

	assert.Equal(t, codes.InvalidArgument, got.Code())
	assert.Equal(t, validation.Error(), got.Message())
}
