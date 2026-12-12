//go:build ze_ssh && ze_web && ze_bgp

// Design: docs/architecture/api/commands.md -- standalone SSH live-view admission

package hub

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/plugin"
	zessh "github.com/ze-software/ze/internal/component/ssh"
)

// VALIDATES: AC-46, the standalone session admits a live view as its user.
// PREVENTS: a missing dispatcher refusing every user, a missing session
// policy granting a probe, or the fix enabling a generic monitor factory.
// METHOD: type one line through the standalone factory with both profiles
// and with no policy. Count probe starts and inspect the accounting identity.
func TestStandaloneSSHLiveViewAdmission(t *testing.T) {
	const line = "monitor ping 192.0.2.1 | log"
	const remote = "192.0.2.25:1234"
	installMonitorProfiles(t, "monitor ping")
	for _, tc := range []struct {
		name, user string
		policy     plugin.Authorizer
		allowed    bool
	}{
		{"profile denies", "alice", liveAAABundleAuthorizer{}, false},
		{"missing policy", "bob", nil, false},
		{"profile allows", "bob", liveAAABundleAuthorizer{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, accounting := startedMonitorServer(t)
			srv, err := zessh.NewServer(zessh.Config{HostKeyPath: filepath.Join(t.TempDir(), "host-key")})
			require.NoError(t, err)
			factory := standaloneSSHSessionFactory(srv, &sshStandaloneInputs{
				APIServer: server, ConfigOwner: &configMutationOwner{},
			})
			_, generic := srv.MonitorFactoryForUser(tc.user, remote, tc.policy)
			require.False(t, generic)
			created, err := factory(t.Context(), tc.user, remote, tc.policy, zessh.SessionRequest{})
			require.NoError(t, err)
			model, ok := created.(cli.Model)
			require.True(t, ok)
			t.Cleanup(func() { assert.NoError(t, model.Close()) })
			probes := 0
			model.SetViewFactory(cli.ViewKeyPing, cli.PingFactory(func(context.Context, string, time.Duration, time.Duration, int, int) (<-chan map[string]any, context.CancelFunc, error) {
				probes++
				return make(chan map[string]any), func() {}, nil
			}))
			model = typeSessionLine(t, &model, line)
			require.Equal(t, []string{tc.user + "|" + remote + "|" + line}, accounting.starts)
			if tc.allowed {
				require.NoError(t, model.Error())
				assert.Equal(t, 1, probes)
				assert.Empty(t, accounting.stops)
				return
			}
			require.EqualError(t, model.Error(), plugin.UnauthorizedMessage)
			assert.Zero(t, probes)
			assert.Len(t, accounting.stops, 1)
		})
	}
}
