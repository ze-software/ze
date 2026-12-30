//go:build ze_ssh && ze_web && ze_mcp && ze_lg

// Design: docs/architecture/hub-architecture.md -- management listener resolution and default-listener bind conflicts
// Related: listener_resolve.go -- defaultListenerConflictProblem, the report this test reads
//
// The report finds the listeners through the YANG schema of each service, so
// this test needs the four services linked.

package hub

import (
	"bytes"
	"log/slog"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// VALIDATES: AC-25 at start -- when SSH or the web server fails to bind its
// default empty-list address because another configured listener holds it,
// reportStartBindFailure records a doctor-service-not-started finding and logs
// an error naming both listeners, stating the address came from an empty server
// list, and giving the fix, while the other service keeps serving.
// PREVENTS: a start-time default-listener bind conflict disappearing behind a
// plain warning with no doctor finding or fix.
func TestStartReportsDefaultListenerConflict(t *testing.T) {
	cases := []struct {
		name        string
		serviceName string
		servicePath string
		tree        func() *zeconfig.Tree
		wantAddr    string
		wantOther   string
	}{
		{
			name:        "ssh_default_conflicts_with_mcp",
			serviceName: serviceNameSSH,
			servicePath: sourcePathSSH,
			tree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				env := tree.GetOrCreateContainer("environment")
				env.GetOrCreateContainer("ssh").Set("enabled", "true")
				mcp := env.GetOrCreateContainer("mcp")
				mcp.Set("enabled", "true")
				clash := zeconfig.NewTree()
				clash.Set("ip", "127.0.0.1")
				clash.Set("port", "2222")
				mcp.AddListEntry("server", "clash", clash)
				return tree
			},
			wantAddr:  "127.0.0.1:2222",
			wantOther: "environment mcp server clash",
		},
		{
			name:        "web_default_conflicts_with_looking_glass",
			serviceName: serviceNameWeb,
			servicePath: sourcePathWeb,
			tree: func() *zeconfig.Tree {
				tree := zeconfig.NewTree()
				env := tree.GetOrCreateContainer("environment")
				env.GetOrCreateContainer("web").Set("enabled", "true")
				lg := env.GetOrCreateContainer("looking-glass")
				lg.Set("enabled", "true")
				clash := zeconfig.NewTree()
				clash.Set("ip", "0.0.0.0")
				clash.Set("port", "3443")
				lg.AddListEntry("server", "clash", clash)
				return tree
			},
			wantAddr:  "0.0.0.0:3443",
			wantOther: "environment looking-glass server clash",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetServicesNotStarted()
			t.Cleanup(resetServicesNotStarted)

			// Trigger a real OS bind failure so the wrapped error is authentic.
			var lc net.ListenConfig
			holder, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
			require.NoError(t, err)
			t.Cleanup(func() { _ = holder.Close() })
			_, bindErr := lc.Listen(t.Context(), "tcp", holder.Addr().String())
			require.Error(t, bindErr)

			var logBuf bytes.Buffer
			var consoleBuf bytes.Buffer
			log := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelError}))

			reportStartBindFailure(log, &consoleBuf, tc.serviceName, tc.servicePath, tc.tree(), bindErr)

			// The holder socket (simulating the other service) stays open and serving.
			var dialer net.Dialer
			conn, dialErr := dialer.DialContext(t.Context(), "tcp", holder.Addr().String())
			require.NoError(t, dialErr)
			_ = conn.Close()

			assert.Contains(t, logBuf.String(), codeDoctorServiceNotStarted)
			assert.Contains(t, logBuf.String(), tc.wantAddr)
			assert.Contains(t, logBuf.String(), tc.wantOther)
			assert.Contains(t, logBuf.String(), "from an empty server list")

			assert.Contains(t, consoleBuf.String(), tc.wantAddr)
			assert.Contains(t, consoleBuf.String(), tc.wantOther)
			assert.Contains(t, consoleBuf.String(), "from an empty server list")

			diags := checkServicesNotStarted(diagnostic.DoctorCheckContext{})
			require.Len(t, diags, 1)
			assert.Equal(t, codeDoctorServiceNotStarted, diags[0].Code)
			assert.Contains(t, diags[0].Message, tc.wantAddr)
			assert.Contains(t, diags[0].Message, tc.wantOther)
			assert.Contains(t, diags[0].Message, "from an empty server list")
			assert.Contains(t, diags[0].Fix, tc.servicePath)
		})
	}
}
