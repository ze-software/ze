//go:build !linux

// Design: docs/functional-tests.md -- non-Linux refusal for VPP v2 memfd statseg stub.
// Related: cmd_vpp_stub.go -- VPP binary API stub flags and lifecycle.
// Related: cmd_vpp_stub_stats_linux.go -- Linux VPP v2 memfd statseg server.

package vppstub

import (
	"context"
	"errors"
	"io"
)

func startVPPStubStats(_ context.Context, _ *vppStubStatsConfig, _ bool) (io.Closer, error) {
	return nil, errors.New("vpp stub: --stats-socket requires Linux memfd and Unix SOCK_SEQPACKET support")
}
