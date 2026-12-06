// Design: docs/architecture/doctor-and-health-checks.md -- ze kernel module load local command
// Related: cmd_kernel_module.go -- command handler and structured ResponseData payload

package loader

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/registry"
	"github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/config/system/yang"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/kernelrelease"
)

func writeTempConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ze.conf")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// VALIDATES: `kernel` root handler and `kernel module load` `--config` flag are
// registered for CLI dispatch and Feeder 7 grammar/completion discovery.
// PREVENTS: unregistered flags failing `./le cli grammar` or missing `ze kernel`.
func TestKernelRootAndFlagsRegistered(t *testing.T) {
	assert.NotNil(t, registry.LookupRoot("kernel"), "kernel root handler must be registered")
	flags := registry.CommandFlags("kernel module load")
	require.Len(t, flags, 1)
	assert.Equal(t, "--config", flags[0].Name)
	assert.Equal(t, registry.FlagValueFile, flags[0].ValueHint)
}

// VALIDATES: AC-14 `ze kernel module load --config <file>` reads the config,
// prints one row per module with loaded/present/failed/timed-out/not-attempted
// statuses, and exits 0 even when a module fails to load.
// PREVENTS: a failed module load aborting ExecStartPre with non-zero instead of
// letting the daemon's capability gate emit the structured refusal.
func TestKernelModuleLoadCommandTextAndExitZeroOnFailure(t *testing.T) {
	cfgPath := writeTempConfigFile(t, "system { }\n")

	var stdout, stderr bytes.Buffer
	var receivedTree *config.Tree
	stubLoad := func(tree *config.Tree) *kernelcap.LoadRecord {
		receivedTree = tree
		return &kernelcap.LoadRecord{
			KernelRelease:  "6.12.48+deb13-amd64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyDebian),
			VendorID:       "debian",
			ModprobePath:   "/sbin/modprobe",
			Precondition:   kernelcap.PreconditionOK,
			Outcomes: []kernelcap.ModuleOutcome{
				{
					Module:     "act_police",
					Subsystems: []string{"traffic-ingress-policer"},
					ConfigLeaf: "l2tp/shaper",
					Status:     kernelcap.ModuleStatusLoaded,
				},
				{
					Module:     "nf_tables",
					Subsystems: []string{"firewall-nftables"},
					ConfigLeaf: "firewall",
					Status:     kernelcap.ModuleStatusPresent,
				},
				{
					Module:     "nft_flow_offload",
					Subsystems: []string{"firewall-flowtable"},
					ConfigLeaf: "firewall table flowtable",
					Status:     kernelcap.ModuleStatusFailed,
					Stderr:     "modprobe: FATAL: Module nft_flow_offload not found",
					Err:        "exit status 1",
				},
			},
		}
	}

	code := runKernel([]string{"module", "load", "--config", cfgPath}, &stdout, &stderr, stubLoad)
	assert.Equal(t, 0, code, "module load failure must still exit 0; stderr=%s", stderr.String())
	assert.NotNil(t, receivedTree, "loader must receive the parsed config tree")
	assert.Empty(t, stderr.String())

	out := stdout.String()
	assert.Contains(t, out, "release=6.12.48+deb13-amd64")
	assert.Contains(t, out, "identity=vendor")
	assert.Contains(t, out, "act_police\tloaded")
	assert.Contains(t, out, "nf_tables\tpresent")
	assert.Contains(t, out, "nft_flow_offload\tfailed")
	assert.Contains(t, out, "modprobe: FATAL: Module nft_flow_offload not found")
}

// VALIDATES: AC-14 `ze kernel module load --config <file> | json` returns
// structured ResponseData with lowercase kebab-case JSON keys and exits 0.
// PREVENTS: camelCase/snake_case JSON keys or bypassed pipe rendering.
func TestKernelModuleLoadCommandStructuredJSONPipe(t *testing.T) {
	cfgPath := writeTempConfigFile(t, "system { }\n")

	var stdout, stderr bytes.Buffer
	stubLoad := func(_ *config.Tree) *kernelcap.LoadRecord {
		return &kernelcap.LoadRecord{
			KernelRelease:  "5.14.0-427.el9.x86_64",
			KernelIdentity: kernelrelease.IdentityVendor,
			VendorFamily:   string(FamilyRHEL),
			VendorID:       "rocky",
			ModprobePath:   "/sbin/modprobe",
			Precondition:   kernelcap.PreconditionOK,
			Outcomes: []kernelcap.ModuleOutcome{
				{
					Module:     "act_police",
					Subsystems: []string{"traffic-ingress-policer"},
					ConfigLeaf: "l2tp/shaper",
					Status:     kernelcap.ModuleStatusLoaded,
				},
			},
		}
	}

	code := runKernel([]string{"module", "load", "--config", cfgPath, "|", "json"}, &stdout, &stderr, stubLoad)
	require.Equal(t, 0, code, "stderr=%s", stderr.String())

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &decoded), "stdout must be valid JSON: %s", stdout.String())
	assert.Equal(t, "5.14.0-427.el9.x86_64", decoded["kernel-release"])
	assert.Equal(t, "vendor", decoded["kernel-identity"])
	assert.Equal(t, "rhel", decoded["vendor-family"])
	assert.Equal(t, "rocky", decoded["vendor-id"])
	assert.Equal(t, "/sbin/modprobe", decoded["modprobe-path"])
	assert.Equal(t, "ok", decoded["precondition"])

	mods, ok := decoded["modules"].([]any)
	require.True(t, ok, "modules field must be a JSON array")
	require.Len(t, mods, 1)
	row, ok := mods[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "act_police", row["module"])
	assert.Equal(t, "loaded", row["status"])
	assert.Equal(t, "l2tp/shaper", row["config-leaf"])

	for _, pipeFormat := range []string{"yaml", "table"} {
		t.Run("pipe "+pipeFormat, func(t *testing.T) {
			var pOut, pErr bytes.Buffer
			pCode := runKernel([]string{"module", "load", "--config", cfgPath, "|", pipeFormat}, &pOut, &pErr, stubLoad)
			require.Equal(t, 0, pCode, "stderr=%s", pErr.String())
			assert.Contains(t, pOut.String(), "act_police")
			assert.Contains(t, pOut.String(), "loaded")
		})
	}
}

// VALIDATES: AC-14 exits non-zero on usage errors (unknown subcommand, unknown
// action, bad flag, extra argument) and on missing/invalid config files without
// invoking the module loader.
// PREVENTS: silent exit 0 hiding config or invocation errors.
func TestKernelModuleLoadCommandErrorsExitNonZero(t *testing.T) {
	called := false
	stubLoad := func(_ *config.Tree) *kernelcap.LoadRecord {
		called = true
		return &kernelcap.LoadRecord{}
	}

	cases := []struct {
		name string
		args []string
	}{
		{name: "no subcommand", args: nil},
		{name: "unknown subcommand", args: []string{"bogus"}},
		{name: "missing module action", args: []string{"module"}},
		{name: "unknown module action", args: []string{"module", "unload"}},
		{name: "unknown flag", args: []string{"module", "load", "--unknown"}},
		{name: "unexpected positional arg", args: []string{"module", "load", "extra"}},
		{name: "missing config file", args: []string{"module", "load", "--config", filepath.Join(t.TempDir(), "does-not-exist.conf")}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			var stdout, stderr bytes.Buffer
			code := runKernel(tc.args, &stdout, &stderr, stubLoad)
			assert.NotEqual(t, 0, code)
			assert.False(t, called, "loader must not run on error")
			assert.NotEmpty(t, stderr.String())
		})
	}

	t.Run("malformed config file", func(t *testing.T) {
		called = false
		badPath := writeTempConfigFile(t, "not-a-valid-top-level { bogus 123; }\n")
		var stdout, stderr bytes.Buffer
		code := runKernel([]string{"module", "load", "--config", badPath}, &stdout, &stderr, stubLoad)
		assert.NotEqual(t, 0, code)
		assert.False(t, called, "loader must not run on invalid config")
		assert.Contains(t, stderr.String(), "cannot parse configuration")
	})

	t.Run("help exits zero", func(t *testing.T) {
		called = false
		var stdout, stderr bytes.Buffer
		code := runKernel([]string{"module", "load", "--help"}, &stdout, &stderr, stubLoad)
		assert.Equal(t, 0, code)
		assert.False(t, called)
		assert.Contains(t, stdout.String(), "ze kernel module load")
	})
}
