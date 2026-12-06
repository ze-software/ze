// Design: docs/architecture/api/process-protocol.md -- launch-verified ExaBGP bridge AS_SET grant.
// Related: process.go -- Process.AllowsASSetOrigination, isVerifiedExaBGPPluginCommand.

package process

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/plugin"
)

// TestProcessAllowsASSetOrigination proves that only external processes whose
// configured run command is a verified direct `ze exabgp plugin` invocation
// receive the daemon-minted AS_SET origination grant.
//
// VALIDATES: verified `ze exabgp plugin` external processes receive the grant
// (including quoted script arguments containing shell metacharacters), while
// chained shell commands, command substitution, wrappers such as `sh -c`,
// arbitrary external plugins, internal plugins, separate-process compiled
// plugins, and a nil *Process all answer false.
// PREVENTS: arbitrary plugins or shell-injected launch strings acquiring the
// RFC 9774 Section 3 ExaBGP bridge AS_SET exemption.
func TestProcessAllowsASSetOrigination(t *testing.T) {
	const (
		validExaBGPRun     = "ze exabgp plugin /path/script.py"
		compiledSleepLabel = "sleep"
	)

	t.Run("nil process returns false", func(t *testing.T) {
		var proc *Process
		assert.False(t, proc.AllowsASSetOrigination())
	})

	cases := []struct {
		name string
		cfg  plugin.PluginConfig
		want bool
	}{
		{
			name: "direct ze exabgp plugin script",
			cfg: plugin.PluginConfig{
				Name: "exabgp-script",
				Run:  validExaBGPRun,
			},
			want: true,
		},
		{
			name: "ze exabgp plugin with flags and single-quoted shell metacharacters",
			cfg: plugin.PluginConfig{
				Name: "exabgp-flags",
				Run:  "ze exabgp plugin --encoder json --family ipv4/unicast /bin/sh -c 'a; b'",
			},
			want: true,
		},
		{
			name: "ze exabgp plugin with double-quoted path containing spaces",
			cfg: plugin.PluginConfig{
				Name: "exabgp-quoted",
				Run:  `ze exabgp plugin --family ipv4/unicast "/path/with spaces/script.py"`,
			},
			want: true,
		},
		{
			name: "standard install path /usr/local/bin/ze",
			cfg: plugin.PluginConfig{
				Name: "exabgp-usr-local",
				Run:  "/usr/local/bin/ze exabgp plugin --family ipv4/unicast /path/script.py",
			},
			want: true,
		},
		{
			name: "unquoted semicolon chaining rejected",
			cfg: plugin.PluginConfig{
				Name: "semi",
				Run:  "ze exabgp plugin foo; evil",
			},
			want: false,
		},
		{
			name: "unquoted logical AND rejected",
			cfg: plugin.PluginConfig{
				Name: "and",
				Run:  "ze exabgp plugin foo && evil",
			},
			want: false,
		},
		{
			name: "unquoted pipe rejected",
			cfg: plugin.PluginConfig{
				Name: "pipe",
				Run:  "ze exabgp plugin foo | evil",
			},
			want: false,
		},
		{
			name: "unquoted background operator rejected",
			cfg: plugin.PluginConfig{
				Name: "bg",
				Run:  "ze exabgp plugin foo &",
			},
			want: false,
		},
		{
			name: "unquoted redirection rejected",
			cfg: plugin.PluginConfig{
				Name: "redir-out",
				Run:  "ze exabgp plugin foo > /tmp/out",
			},
			want: false,
		},
		{
			name: "unquoted input redirection rejected",
			cfg: plugin.PluginConfig{
				Name: "redir-in",
				Run:  "ze exabgp plugin foo < /tmp/in",
			},
			want: false,
		},
		{
			name: "unquoted backtick substitution rejected",
			cfg: plugin.PluginConfig{
				Name: "backtick",
				Run:  "ze exabgp plugin `evil`",
			},
			want: false,
		},
		{
			name: "unquoted dollar-paren substitution rejected",
			cfg: plugin.PluginConfig{
				Name: "dollar-paren",
				Run:  "ze exabgp plugin $(evil)",
			},
			want: false,
		},
		{
			name: "double-quoted dollar-paren substitution rejected",
			cfg: plugin.PluginConfig{
				Name: "dq-dollar-paren",
				Run:  `ze exabgp plugin "$(evil)"`,
			},
			want: false,
		},
		{
			name: "double-quoted backtick substitution rejected",
			cfg: plugin.PluginConfig{
				Name: "dq-backtick",
				Run:  "ze exabgp plugin \"`evil`\"",
			},
			want: false,
		},
		{
			name: "newline command separator rejected",
			cfg: plugin.PluginConfig{
				Name: "newline",
				Run:  "ze exabgp plugin foo\nevil",
			},
			want: false,
		},
		{
			name: "shell wrapper sh -c rejected",
			cfg: plugin.PluginConfig{
				Name: "sh-c",
				Run:  "sh -c 'ze exabgp plugin foo'",
			},
			want: false,
		},
		{
			name: "leading environment assignment rejected",
			cfg: plugin.PluginConfig{
				Name: "env-prefix",
				Run:  "FOO=bar ze exabgp plugin /path/script.py",
			},
			want: false,
		},
		{
			name: "missing script argument rejected",
			cfg: plugin.PluginConfig{
				Name: "missing-script",
				Run:  "ze exabgp plugin",
			},
			want: false,
		},
		{
			name: "wrong subcommand rejected",
			cfg: plugin.PluginConfig{
				Name: "wrong-subcmd",
				Run:  "ze exabgp migrate /path/exabgp.conf",
			},
			want: false,
		},
		{
			name: "unclosed single quote rejected",
			cfg: plugin.PluginConfig{
				Name: "unclosed-sq",
				Run:  "ze exabgp plugin 'unclosed",
			},
			want: false,
		},
		{
			name: "unclosed double quote rejected",
			cfg: plugin.PluginConfig{
				Name: "unclosed-dq",
				Run:  `ze exabgp plugin "unclosed`,
			},
			want: false,
		},
		{
			name: "arbitrary external plugin rejected",
			cfg: plugin.PluginConfig{
				Name: "arbitrary",
				Run:  "/usr/local/bin/custom-plugin --flag",
			},
			want: false,
		},
		{
			name: "internal plugin without run rejected",
			cfg: plugin.PluginConfig{
				Name:     compiledSleepLabel,
				Internal: true,
			},
			want: false,
		},
		{
			name: "internal plugin carrying run string rejected",
			cfg: plugin.PluginConfig{
				Name:     compiledSleepLabel,
				Internal: true,
				Run:      validExaBGPRun,
			},
			want: false,
		},
		{
			name: "separate-process compiled plugin rejected",
			cfg: plugin.PluginConfig{
				Name:            compiledSleepLabel,
				CompiledPlugin:  compiledSleepLabel,
				SeparateProcess: true,
				Run:             validExaBGPRun,
			},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			proc := NewProcess(tc.cfg)
			assert.Equal(t, tc.want, proc.AllowsASSetOrigination(), "run=%q", tc.cfg.Run)
		})
	}
}

// TestVerifiedExaBGPPluginCommandBinaryPath checks explicit binary path
// verification against the running daemon binary.
//
// VALIDATES: an explicit path ending in `/ze` is accepted when it matches the
// running binary path or `/usr/local/bin/ze`, and rejected for an unrelated
// path or a non-`ze` binary basename.
// PREVENTS: an arbitrary executable named `ze` in another directory receiving
// the AS_SET origination grant.
func TestVerifiedExaBGPPluginCommandBinaryPath(t *testing.T) {
	const runningExe = "/opt/ze/bin/ze"

	assert.True(t, isVerifiedExaBGPPluginCommandWithPaths(
		"/opt/ze/bin/ze exabgp plugin /path/script.py", runningExe))
	assert.True(t, isVerifiedExaBGPPluginCommandWithPaths(
		"/usr/local/bin/ze exabgp plugin /path/script.py", runningExe))
	assert.False(t, isVerifiedExaBGPPluginCommandWithPaths(
		"/tmp/untrusted/ze exabgp plugin /path/script.py", runningExe))
	assert.False(t, isVerifiedExaBGPPluginCommandWithPaths(
		"/opt/ze/bin/other exabgp plugin /path/script.py", "/opt/ze/bin/other"))
}
