//go:build ze_ssh

package hub

import (
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- a commit typed in an SSH session reaches
// the registered checks with the address of this router that the session reached.
// PREVENTS: the session editor dropping what the SSH server found out from its socket.
// MUTATION: drop the origin.LocalAddr assignment in buildSessionModelFactory.
func TestSessionEditorCommitCarriesLocalAddr(t *testing.T) {
	var got sourceaccess.CommitOrigin
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "test-local-addr",
		Judge: func(origin sourceaccess.CommitOrigin, _, _ map[string]any) error { got = origin; return nil },
	}))
	server, err := zessh.NewServer(zessh.Config{HostKeyPath: filepath.Join(t.TempDir(), "host-key")})
	require.NoError(t, err)
	store := newTestStore(t)
	_, err = storage.RestoreConfig(store, "router.conf",
		[]byte("bgp {\n\trouter-id 10.0.0.1\n\tsession {\n\t\tasn {\n\t\t\tlocal 65000\n\t\t}\n\t}\n}\n"))
	require.NoError(t, err)
	factory := buildSessionModelFactory(server, infra.HookParams{ConfigPath: "router.conf", Store: store}, nil)
	ctx := sourceaccess.WithCommitOrigin(t.Context(),
		sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceSSH, "operator", "198.51.100.7:54321", false, true).WithLocalAddr("10.255.0.1:22"))
	created, err := factory(ctx, "operator", "198.51.100.7:54321",
		&infraBootAuthorizer{allow: true}, zessh.SessionRequest{Mode: "edit"})
	require.NoError(t, err)
	model, ok := created.(cli.Model)
	require.True(t, ok)
	t.Cleanup(func() { _ = model.Close() })

	model = typeSessionLine(t, &model, "set bgp router-id 10.0.0.2")
	_ = typeSessionLine(t, &model, "commit now")

	assert.Equal(t, netip.MustParseAddr("198.51.100.7"), got.RemoteAddr)
	assert.Equal(t, netip.MustParseAddr("10.255.0.1"), got.LocalAddr)
	assert.Equal(t, "operator", got.Account)
}
