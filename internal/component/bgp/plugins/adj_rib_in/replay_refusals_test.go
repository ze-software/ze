// Design: docs/architecture/plugin/rib-storage-design.md -- the refusals of request bgp adj-rib-in replay peer and replay path
// Related: rib_commands.go -- replayCommand, replayPeerRefusal
// Related: rib_replay_path.go -- replayPathCommand, replayPathRefusal
package adj_rib_in

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
)

// TestReplayPathRefusalsNameTheCommand checks every refusal of
// request bgp adj-rib-in replay path.
//
// VALIDATES: each refusal is an operator error whose problem names the
// command as it is typed now (`replay path`, the node path, never the retired
// `replay-path`) and the value refused, with a why and the command form as
// its fix.
// PREVENTS: a refusal naming a command the operator cannot type, or one that
// says what is wrong without why or how to fix it.
func TestReplayPathRefusalsNameTheCommand(t *testing.T) {
	const fix = "ze request bgp adj-rib-in replay path <destination> <source> <family> <prefix> <path-id> <peer-owner> <connection-id>"
	valid := func() []string {
		return []string{"10.0.0.99", "10.0.0.1", "ipv4/unicast", "10.0.1.0/24", "0", "11", "1"}
	}
	with := func(index int, value string) []string {
		args := valid()
		args[index] = value
		return args
	}
	cases := []struct {
		name    string
		args    []string
		problem string
	}{
		{"too few values", []string{"10.0.0.99"}, "request bgp adj-rib-in replay path: takes seven values, got 1"},
		{"destination", with(0, "not-an-ip"), `request bgp adj-rib-in replay path: invalid destination address "not-an-ip"`},
		{"source", with(1, "not-an-ip"), `request bgp adj-rib-in replay path: invalid source address "not-an-ip"`},
		{"family", with(2, "bogus/family"), `request bgp adj-rib-in replay path: unknown family "bogus/family"`},
		{"prefix", with(3, "not-a-prefix"), `request bgp adj-rib-in replay path: invalid prefix "not-a-prefix"`},
		{"path ID", with(4, "x"), `request bgp adj-rib-in replay path: invalid path ID "x"`},
		{"peer owner", with(5, "x"), `request bgp adj-rib-in replay path: invalid peer owner "x"`},
		{"connection ID", with(6, "x"), `request bgp adj-rib-in replay path: invalid connection ID "x"`},
		{"peer owner zero", with(5, "0"), `request bgp adj-rib-in replay path: peer owner names no source: "0"`},
		{"connection ID zero", with(6, "0"), `request bgp adj-rib-in replay path: connection ID names no connection: "0"`},
	}
	r := newTestManager(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, _, err := r.replayPathCommand(tc.args)
			assert.Equal(t, statusError, status)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator error, got %v", err)
			assert.Equal(t, tc.problem, refusal.Problem())
			assert.NotEmpty(t, refusal.Why())
			assert.Equal(t, fix, refusal.Fix())
		})
	}
}

// TestReplayPeerRefusalsNameTheCommand checks the value refusals of
// request bgp adj-rib-in replay peer.
//
// VALIDATES: a bad target, index or highest message ID is refused with an
// operator error whose problem names `replay peer` and the value refused,
// with a why and the command form as its fix.
// PREVENTS: a refusal that names the retired `adj-rib-in replay` spelling, or
// none at all, as `invalid from-index: x` did.
func TestReplayPeerRefusalsNameTheCommand(t *testing.T) {
	const fix = "ze request bgp adj-rib-in replay peer <peer> [<from-index> [<max-msg-id>]]"
	cases := []struct {
		name    string
		args    []string
		problem string
	}{
		{"target", []string{"not-an-ip"}, `request bgp adj-rib-in replay peer: invalid target peer address "not-an-ip"`},
		{"from-index", []string{"10.0.0.99", "x"}, `request bgp adj-rib-in replay peer: invalid from-index "x"`},
		{"max-msg-id", []string{"10.0.0.99", "0", "y"}, `request bgp adj-rib-in replay peer: invalid max-msg-id "y"`},
	}
	r := newTestManager(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, _, err := r.handleCommand("request bgp adj-rib-in replay peer", tc.args, "")
			assert.Equal(t, statusError, status)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "want an operator error, got %v", err)
			assert.Equal(t, tc.problem, refusal.Problem())
			assert.NotEmpty(t, refusal.Why())
			assert.Equal(t, fix, refusal.Fix())
		})
	}
}
