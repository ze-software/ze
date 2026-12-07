// Design: docs/guide/config-editor.md -- offline and supplied set creates keyed list entries.
// Related: config_detached.go -- applyConfigSet.
// Related: cmd_set.go -- cmdSetImpl.

package cli

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
)

// TestCmdSetCreatesSingleKeyListEntry proves that `ze config set` and
// `show config supplied set` create keyed list entries directly and via the
// key-leaf form, and refuse invalid keys, omitted keys, and config-false lists.
//
// VALIDATES: `ze config set <file> service dhcp-server shared-network LAN subnet 192.168.3.0/24`,
// `ze config set <file> interface ethernet eth9`, `ze config set <file> ospf redistribute source connected`,
// `ze config set <file> bfd single-hop-session 203.0.113.9`, and
// `ze config set <file> bfd single-hop-session fe80::b interface eth0` persist their entries;
// invalid keys, omitted keys, and config-false lists fail with their expected refusals
// without modifying the file; `show config supplied set` returns the created entry and agrees on refusals.
// PREVENTS: drift between interactive `cmdSet` and offline/supplied `applyConfigSet`
// where `applyConfigSet` rejected list paths with `is not a leaf -- did you forget a value?`.
func TestCmdSetCreatesSingleKeyListEntry(t *testing.T) {
	t.Run("creates single-key and multi-key list entries", func(t *testing.T) {
		file := writeTestConfig(t, setSecretConfig)
		code, stderr := captureStderr(t, func() int {
			return cmdSet([]string{file, "service", "dhcp-server", "shared-network", "LAN", "subnet", "192.168.3.0/24"})
		})
		require.Equal(t, exitOK, code, "stderr: %s", stderr)

		code, stderr = captureStderr(t, func() int {
			return cmdSet([]string{file, "interface", "ethernet", "eth9"})
		})
		require.Equal(t, exitOK, code, "stderr: %s", stderr)

		code, stderr = captureStderr(t, func() int {
			return cmdSet([]string{file, "ospf", "redistribute", "source", "connected"})
		})
		require.Equal(t, exitOK, code, "stderr: %s", stderr)

		code, stderr = captureStderr(t, func() int {
			return cmdSet([]string{file, "bfd", "single-hop-session", "203.0.113.9"})
		})
		require.Equal(t, exitOK, code, "stderr: %s", stderr)

		code, stderr = captureStderr(t, func() int {
			return cmdSet([]string{file, "bfd", "single-hop-session", "fe80::b", "interface", "eth0"})
		})
		require.Equal(t, exitOK, code, "stderr: %s", stderr)

		data, err := os.ReadFile(file)
		require.NoError(t, err)
		schema, err := config.YANGSchema()
		require.NoError(t, err)
		tree, err := config.NewParser(schema).Parse(string(data))
		require.NoError(t, err)

		lan := tree.GetContainer("service").GetContainer("dhcp-server").GetList("shared-network")["LAN"]
		require.NotNil(t, lan)
		assert.Contains(t, lan.GetList("subnet"), "192.168.3.0/24")
		assert.Contains(t, tree.GetContainer("interface").GetList("ethernet"), "eth9")
		assert.Contains(t, tree.GetContainer("ospf").GetList("redistribute"), "connected")

		sessions := tree.GetContainer("bfd").GetList("single-hop-session")
		assert.Contains(t, sessions, "203.0.113.9")
		require.Contains(t, sessions, "fe80::b interface eth0")
		ifaceLeaf, ok := sessions["fe80::b interface eth0"].Get("interface")
		assert.True(t, ok)
		assert.Equal(t, "eth0", ifaceLeaf)
	})

	t.Run("refuses invalid single key with framed fix", func(t *testing.T) {
		file := writeTestConfig(t, setSecretConfig)
		before, err := os.ReadFile(file)
		require.NoError(t, err)

		code, stderr := captureStderr(t, func() int {
			return cmdSet([]string{file, "ospf", "redistribute", "bogus"})
		})
		require.Equal(t, exitError, code, "stderr: %s", stderr)
		assert.Contains(t, stderr, `error: ospf redistribute bogus: "bogus" is not an accepted value`)
		assert.True(t, strings.HasSuffix(stderr, "\nfix: set ospf redistribute <connected|static|kernel|bgp|isis>\n"), "stderr: %s", stderr)

		after, err := os.ReadFile(file)
		require.NoError(t, err)
		assert.True(t, bytes.Equal(before, after), "refusal must not change file")
	})

	t.Run("refuses omitted keys and config false lists", func(t *testing.T) {
		cases := []struct {
			args    []string
			wantErr string
		}{
			{
				args:    []string{"bgp", "peer", "description"},
				wantErr: "peer is not a leaf -- did you forget a value?",
			},
			{
				args:    []string{"bgp", "peer", "name"},
				wantErr: "peer is not a leaf -- did you forget a value?",
			},
			{
				args:    []string{"ospf", "redistribute", "source"},
				wantErr: "redistribute is not a leaf -- did you forget a value?",
			},
			{
				args:    []string{"bfd", "single-hop-session", "peer"},
				wantErr: "single-hop-session is not a leaf -- did you forget a value?",
			},
			{
				args:    []string{"service", "dhcp-server", "shared-network", "subnet", "192.168.3.0/24"},
				wantErr: "shared-network is a list — requires a key",
			},
			{
				args:    []string{"bgp", "rib", "adj-rib-in", "peer", "192.0.2.1"},
				wantErr: "read-only (config false)",
			},
		}
		for _, tc := range cases {
			t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
				file := writeTestConfig(t, setSecretConfig)
				before, err := os.ReadFile(file)
				require.NoError(t, err)

				code, stderr := captureStderr(t, func() int {
					return cmdSet(append([]string{file}, tc.args...))
				})
				require.Equal(t, exitError, code, "expected refusal for %v; stderr: %s", tc.args, stderr)
				assert.Contains(t, stderr, tc.wantErr)

				after, err := os.ReadFile(file)
				require.NoError(t, err)
				assert.True(t, bytes.Equal(before, after), "refusal must not change file")
			})
		}
	})

	t.Run("show config supplied set agrees", func(t *testing.T) {
		server := utilityServer(t)
		pair := suppliedConfigPair(t, setSecretConfig, "set interface ethernet eth9")
		response, err := utilityCall(t, server, t.Context(), "show config supplied set"+utilityContent(pair))
		require.NoError(t, err)
		body := utilityBlob(t, response)
		schema, err := config.YANGSchema()
		require.NoError(t, err)
		tree, err := config.NewParser(schema).Parse(string(body))
		require.NoError(t, err)
		iface := tree.GetContainer("interface")
		require.NotNil(t, iface)
		assert.Contains(t, iface.GetList("ethernet"), "eth9")

		badPair := suppliedConfigPair(t, setSecretConfig, "set ospf redistribute bogus")
		_, err = utilityCall(t, server, t.Context(), "show config supplied set"+utilityContent(badPair))
		require.Error(t, err)
		line, found := plugin.RefusalLine(err)
		require.True(t, found)
		assert.Contains(t, line, "fix: set ospf redistribute <connected|static|kernel|bgp|isis>")
	})
}
