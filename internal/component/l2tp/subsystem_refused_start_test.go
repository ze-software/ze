// Design: docs/guide/l2tp.md -- a reload after a start that L2TP refused
// Related: subsystem_reload.go -- reloadRefused, the code under test

package l2tp

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/ze"
)

// refusedSubsystem returns a subsystem whose Start was refused, because a
// socket of the test holds the one port it listens on, and the refusal. The
// kernel data plane is never reached: building a kernel worker fails the test.
func refusedSubsystem(t *testing.T) (*Subsystem, error) {
	t.Helper()
	held, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, held.Close()) })
	addr, err := netip.ParseAddrPort(held.LocalAddr().String())
	require.NoError(t, err)

	original := newSubsystemKernelWorkerFn
	t.Cleanup(func() { newSubsystemKernelWorkerFn = original })
	newSubsystemKernelWorkerFn = func(chan<- kernelSetupFailed, chan<- kernelSetupSucceeded, *slog.Logger, kernelBackendPreparation) (*kernelWorker, error) {
		t.Error("a refused bind reached the kernel data plane")
		return nil, errors.New("the test has no kernel data plane")
	}

	s := NewSubsystem(&Parameters{
		Enabled:     true,
		MRU:         DefaultMRU,
		ListenAddrs: []netip.AddrPort{addr},
		ListenNames: []string{"main"},
	})
	refusal := s.Start(context.Background(), nil, nil)
	require.ErrorContains(t, refusal, addr.String())
	return s, refusal
}

func l2tpServing(l2tpBlock map[string]any) *fakeConfigProvider {
	return &fakeConfigProvider{trees: map[string]map[string]any{
		"l2tp": l2tpBlock,
		"environment": {
			"l2tp": map[string]any{
				"server": map[string]any{
					"main": map[string]any{"ip": "127.0.0.1", "port": "1701"},
				},
			},
		},
	}}
}

// VALIDATES: a listen address that does not bind is refused with the command
// that removes that listener.
// PREVENTS: an operator told only to correct something.
func TestStartRefusedByBindNamesTheListener(t *testing.T) {
	s, refusal := refusedSubsystem(t)
	operatorError, ok := errors.AsType[*opererr.Error](refusal)
	require.True(t, ok, "refusal = %v, want an operator error", refusal)
	require.Equal(t, "delete environment l2tp server main", operatorError.Fix())
	require.NoError(t, s.Stop(context.Background()))
}

// VALIDATES: after a refused Start, a reload whose configuration serves L2TP
// answers that it waits for a restart, and one that cannot be read is refused.
// PREVENTS: every commit on a running ze being refused with "subsystem not
// started" because L2TP was left down.
// MUTATION: dropping the startRefused case of Reload turns this red.
func TestReloadAfterRefusedStartAwaitsRestart(t *testing.T) {
	s, _ := refusedSubsystem(t)
	ctx := context.Background()

	require.ErrorIs(t, s.Reload(ctx, l2tpServing(map[string]any{"enabled": "true"})), ze.ErrSubsystemAwaitsRestart)

	err := s.Reload(ctx, l2tpServing(map[string]any{"enabled": "true", "hello-interval": "0"}))
	require.ErrorIs(t, err, errHelloIntervalMustBe0)
	require.NotErrorIs(t, err, ze.ErrSubsystemAwaitsRestart)
	require.NoError(t, s.Stop(ctx))
}

// VALIDATES: after a refused Start, a reload that removes the l2tp block, or
// disables it, answers that L2TP is not configured, each time. A later one that
// serves L2TP again answers that it waits for a restart.
// PREVENTS: ze reporting L2TP as not started once the operator removed it, and
// ze saying nothing about an L2TP configured again that only a restart starts.
// MUTATION: marking the subsystem started on a removal turns this red.
func TestReloadAfterRefusedStartFollowsRemoval(t *testing.T) {
	s, _ := refusedSubsystem(t)
	ctx := context.Background()

	require.ErrorIs(t, s.Reload(ctx, &fakeConfigProvider{}), ze.ErrSubsystemNotConfigured)
	require.ErrorIs(t, s.Reload(ctx, l2tpServing(map[string]any{"enabled": "false"})), ze.ErrSubsystemNotConfigured)
	require.ErrorIs(t, s.Reload(ctx, l2tpServing(map[string]any{"enabled": "true"})), ze.ErrSubsystemAwaitsRestart)
	require.NoError(t, s.Stop(ctx))
}
