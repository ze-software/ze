// Design: (none -- pprof build-tag gate for TinyGo compatibility)

//go:build !tinygo && ze_core

package main

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/network"
)

// TestIsLocalhostPprof verifies pprof address localhost validation.
//
// VALIDATES: Only loopback addresses are accepted for pprof.
// PREVENTS: Exposing pprof on public interfaces (CWE-200).
//
// It carries pprof.go's own build constraint. It lived in main_test.go, which
// carries `//go:build ze_core` and not `!tinygo`. So `-tags 'ze_core tinygo'`
// selected the test and dropped the function it calls: isLocalhostPprof is
// defined in pprof.go alone, which that build excludes. cmd/ze then failed to
// type-check, and no lint or vet pass read pprof_tinygo.go at all.
func TestIsLocalhostPprof(t *testing.T) {
	tests := []struct {
		name string
		addr string
		want bool
	}{
		{"localhost_ipv4", "127.0.0.1:6060", true},
		{"localhost_ipv6", "[::1]:6060", true},
		{"localhost_name", "localhost:6060", true},
		{"all_interfaces", "0.0.0.0:6060", false},
		{"empty_host", ":6060", false},
		{"public_ip", "192.168.1.1:6060", false},
		{"ipv6_all", "[::]:6060", false},
		{"no_port", "127.0.0.1", false},
		{"garbage", "not-an-address", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isLocalhostPprof(tt.addr)
			assert.Equal(t, tt.want, got, "isLocalhostPprof(%q)", tt.addr)
		})
	}
}

// TestListenPprofUsesSharedListener proves that pprof binds localhost:0 to
// 127.0.0.1 through Ze's shared listener while EnforceNoResolvConf is active,
// without consulting Go's default resolver.
//
// VALIDATES: spec-names-never-through-resolv-conf AC-33 -- --pprof localhost
// listens on 127.0.0.1 without invoking Go's resolver.
// PREVENTS: http.ListenAndServe("localhost:...", nil) calling net.DefaultResolver.
func TestListenPprofUsesSharedListener(t *testing.T) {
	restore := network.EnforceNoResolvConf()
	t.Cleanup(restore)

	ln, err := listenPprof(t.Context(), "localhost:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() }) //nolint:errcheck // test cleanup

	host, _, splitErr := net.SplitHostPort(ln.Addr().String())
	require.NoError(t, splitErr)
	assert.Equal(t, "127.0.0.1", host)
}
