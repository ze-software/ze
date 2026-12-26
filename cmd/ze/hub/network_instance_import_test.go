// Design: docs/architecture/cli/command-namespacing.md -- a named network instance in an imported config
// Related: main_reload.go -- diskConfigLoaders, which reads and judges the imported config
// Related: network_instance_gnmi_test.go -- the same cases through a gNMI Set

package hub

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/commandtest"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	storagecli "github.com/ze-software/ze/internal/component/config/storage/cli"
	"github.com/ze-software/ze/internal/component/kernelcap"
	zePlugin "github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// instanceDoorCase is one network instance added to a running config. A case with
// no problem is accepted.
type instanceDoorCase struct {
	name string
	// running is the config before the change.
	running string
	// instance is the name of the added instance, whose table is 1001.
	instance string
	// member is its one interface, empty for none.
	member string

	problem, why, fix string
}

// text answers the config that the change leads to.
func (c *instanceDoorCase) text() string {
	members := ""
	if c.member != "" {
		members = "interface [ " + c.member + " ]; "
	}
	return c.running + ` network { instance ` + c.instance + ` { table 1001; ` + members + `} }`
}

// instanceDoorCases answers the three outcomes that each door of a config must
// give: an instance Linux runs, a wrong one, and one whose member a feature of
// the default instance uses.
func instanceDoorCases() []instanceDoorCase {
	const plain = `interface { backend kernel; ethernet eth0 { } }`
	return []instanceDoorCase{
		{name: "correct instance", running: plain, instance: "red"},
		{
			name: "reserved name", running: plain, instance: "all",
			problem: `network instance "all": the name is reserved`,
			why:     "all stands for every network instance in a command",
			fix:     "fix: delete network instance all",
		},
		{
			name:     "member a static route uses",
			running:  plain + ` static { table default { route 10.0.0.0/8 { next { interface eth0 { } } } } }`,
			instance: "red", member: "eth0",
			problem: `static table default route 10.0.0.0/8 next interface eth0: interface "eth0" belongs to network instance red`,
			why:     "a static route works in the default network instance only",
			fix:     "fix: delete network instance red interface eth0",
		},
	}
}

// judgeAsLinuxRouter makes the checks of t judge a config as a Linux host whose
// kernel has everything. Neither the system nor the kernel of this machine is the subject.
func judgeAsLinuxRouter(t *testing.T) {
	t.Helper()
	t.Cleanup(zeconfig.SetSchemaOSForTest("linux"))
	t.Cleanup(kernelcap.SnapshotForTest())
	kernelcap.ResetForTest()
}

// runningInstanceStore answers a store that holds running as its active config, and
// the loader of the daemon's reload over it.
func runningInstanceStore(t *testing.T, running string) (storage.Storage, string, func() error) {
	t.Helper()
	isolateBaseLogLevel(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "router.conf")
	store := newTestStore(t, dir)
	require.NoError(t, initializeConfigSource(store, path, []byte(running)))
	_, load := diskConfigLoaders(store, path, nil, nil, nil, defaultLocalCASourceForTest(t))
	return store, path, func() error {
		_, _, _, err := load()
		return err
	}
}

// TestConfigImportJudgesNetworkInstance imports a config with a network instance
// into a running daemon, with `update data config`, the command of `ze config
// import` and `ze data import`.
//
// VALIDATES: spec-vrf-3-linux-instances AC-10 and AC-17 at an import: a correct
// instance is accepted. A wrong one, and one whose member a feature of the default
// instance uses, are refused with their reason and their fix.
// PREVENTS: an import that makes active a config the daemon refuses at its next start.
// MUTATION: return nil before the ValidateInterfaceUses call in
// validateNetworkInstanceTree (internal/plugins/networkinstance), and the member
// case is accepted. Return an error at its end, and the correct case is refused.
//
// Method: the shipped command handler over the shipped reload loader. The apply that
// follows the loader is not run: a router would change its interfaces there. The
// caller is the local console, so the lockout check of a remote session is not asked.
func TestConfigImportJudgesNetworkInstance(t *testing.T) {
	cases := instanceDoorCases()
	for i := range cases {
		tc := &cases[i]
		t.Run(tc.name, func(t *testing.T) {
			judgeAsLinuxRouter(t)
			store, path, load := runningInstanceStore(t, tc.running)
			t.Cleanup(func() { storagecli.InstallDataRPC(nil) })
			loads := 0
			storagecli.InstallDataRPC(&storagecli.DataRPCTarget{
				Store:      store,
				ConfigPath: path,
				Reload: func(context.Context) error {
					loads++
					return load()
				},
			})

			response := importAsConsole(t, filepath.Base(path), tc.text())
			require.Equal(t, 1, loads, "the import reached the reload: %s", response.Error)
			if tc.problem == "" {
				assert.Equal(t, zePlugin.StatusDone, response.Status, response.Error)
				return
			}
			assert.Equal(t, zePlugin.StatusError, response.Status)
			assert.Contains(t, response.Error, tc.problem)
			assert.Contains(t, response.Error, tc.why)
			assert.Contains(t, response.Error, tc.fix)
		})
	}
}

// importAsConsole runs `update data config name <name> content <text>` as the local
// console does.
func importAsConsole(t *testing.T, name, text string) *zePlugin.Response {
	t.Helper()
	defs := []command.ArgDef{
		commandtest.Must(command.NewStringArg("name", nil, nil, command.ArgOptions{})),
		commandtest.Must(command.NewStringArg("content", nil, nil, command.ArgOptions{})),
	}
	validated, err := command.ValidateArgs([]string{"name", name, "content", base64.StdEncoding.EncodeToString([]byte(text))}, defs, nil)
	require.NoError(t, err)
	console := &plugindispatch.CommandContext{
		RequestContext: sourceaccess.WithCommitOrigin(t.Context(), sourceaccess.LocalCommitOrigin()),
	}
	for _, registration := range plugindispatch.AllBuiltinRPCs() {
		if registration.WireMethod == hubFreezeImportMethod {
			response, err := registration.Handler(console, validated)
			require.NoError(t, err)
			return response
		}
	}
	require.FailNow(t, "no handler is registered for "+hubFreezeImportMethod)
	return nil
}
