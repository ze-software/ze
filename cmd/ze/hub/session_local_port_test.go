//go:build ze_ssh

// Design: docs/architecture/hub-architecture.md -- SSH session model factory, ze-cli SSH subsystem
// Related: session_factory.go -- buildSessionModelFactory, the editor of `ze ssh`
// Related: cli_subsystem_editor.go -- cliSubsystemEditor.Enter, the editor of `ze cli`
// Related: session_local_addr_test.go -- the same for the address

package hub

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	zessh "github.com/ze-software/ze/internal/component/ssh"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: a commit typed in a `ze ssh` session reaches the registered checks with the
// port of this router that the session is connected to.
// Method: the production factory with a session from port 54321 to port 22, and a registered
// check that keeps the origin.
// PREVENTS: a check that takes the session for one on any port, so a tunnel that carries BGP
// alone counts as one that has the session.
// MUTATION: drop the origin.LocalPort assignment in buildSessionModelFactoryWithHooks.
func TestSessionEditorCommitCarriesLocalPort(t *testing.T) {
	var got sourceaccess.CommitOrigin
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "test-local-port",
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

	assert.Equal(t, uint16(22), got.LocalPort)
	assert.Equal(t, uint16(54321), got.RemotePort)
}

// VALIDATES: a commit typed in `ze cli` carries the same port, through the SSH server's own
// context of the subsystem.
// Method: a real SSH session to the production server, and the origin that its commit gives to
// the reload.
// PREVENTS: as above, for the other editor.
// MUTATION: drop LocalPort from the SessionSubsystemContext that serveSessionSubsystem builds,
// or the origin.LocalPort assignment in cliSubsystemEditor.Enter.
func TestSubsystemEditorCommitCarriesLocalPort(t *testing.T) {
	f := newCLISubsystemTestFixture(t)
	sess := enterSubsystemEditor(t, f, "admin")
	execSubsystemLine(t, sess, "set system host port-known")
	execSubsystemLine(t, sess, "commit now")

	origins := f.commitOrigins()
	require.NotEmpty(t, origins)
	origin := origins[len(origins)-1]
	assert.Equal(t, f.port, strconv.Itoa(int(origin.LocalPort)))
	assert.NotZero(t, origin.RemotePort)
}
