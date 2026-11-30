//go:build !ze_bgp

// Design: docs/architecture/cli/command-verbs.md -- action verbs and their selector.

package server

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang"
)

// TestBuiltinStartupAcceptsLinkedModelWithoutBGP covers the optional build:
// the registration check must not require the BGP census to exist at startup.
// PREVENTS: an always-on allow-list that makes a BGP-free server unstartable.
func TestBuiltinStartupAcceptsLinkedModelWithoutBGP(t *testing.T) {
	loader, err := yang.DefaultLoader()
	require.NoError(t, err)
	require.Empty(t, yang.WireMethodToPaths(loader)["ze-bgp:peer-delete"], "the BGP-free composition unexpectedly linked the peer command model")
	srv, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	require.Nil(t, srv.Dispatcher().Lookup("delete bgp peer"))
	require.NotNil(t, srv.Dispatcher().Lookup("request plugin restart"))
}
