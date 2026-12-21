package cmd

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
)

// TestMonitorTracerouteLeavesKeepTheLocalGrammar proves the leaves
// ze-traceroute-cmd.yang declares on `monitor traceroute` accept the target,
// max-hops and timeout in each spelling, that each value reaches the handler,
// and that the model refuses a value outside a declared range, and the probes
// and do-not-fragment words no round reads, before the handler runs.
//
// Method: each spelling goes through command.ValidateModelArgs and
// monitorTracerouteArgsOf, as on every route, and the parsed request is
// compared with the spelling.
func TestMonitorTracerouteLeavesKeepTheLocalGrammar(t *testing.T) {
	base := probeRoundArgs{maxHops: 30, wait: time.Second}
	with := func(edit func(*probeRoundArgs)) probeRoundArgs {
		req := base
		edit(&req)
		return req
	}
	cases := []struct {
		words []string
		want  probeRoundArgs
	}{
		{[]string{"127.0.0.1"}, base},
		{[]string{"127.0.0.1", "max-hops", "10"}, with(func(r *probeRoundArgs) { r.maxHops = 10 })},
		{[]string{"127.0.0.1", "timeout", "2s", "max-hops", "5"}, with(func(r *probeRoundArgs) { r.wait = 2 * time.Second; r.maxHops = 5 })},
		{[]string{"max-hops", "2", "127.0.0.1"}, with(func(r *probeRoundArgs) { r.maxHops = 2 })},
		{[]string{"destination", "::1", "max-hops", "64"}, with(func(r *probeRoundArgs) { r.maxHops = 64 })},
	}
	for _, tc := range cases {
		validated, err := command.ValidateModelArgs("monitor traceroute", tc.words, nil)
		require.NoError(t, err, "monitor traceroute %q", tc.words)
		got, err := monitorTracerouteArgsOf(validated)
		require.NoError(t, err, "monitor traceroute %q", tc.words)
		require.True(t, got.target.IsLoopback(), "monitor traceroute %q: target %v", tc.words, got.target)
		tc.want.target = got.target
		require.Equal(t, tc.want, got, "monitor traceroute %q", tc.words)
	}

	for _, words := range [][]string{
		{},
		{"127.0.0.1", "max-hops", "65"},
		{"127.0.0.1", "probes", "5"},
		{"127.0.0.1", "do-not-fragment", "honor-cache"},
		{"127.0.0.1", "timeout", "soon"},
	} {
		_, err := command.ValidateModelArgs("monitor traceroute", words, nil)
		require.Error(t, err, "monitor traceroute %q passed the model", words)
	}
}
