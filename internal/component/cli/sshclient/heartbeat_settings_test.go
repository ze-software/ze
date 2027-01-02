//go:build ze_ssh

// Design: docs/architecture/config/environment.md -- option, then environment, then the operator's ze.conf
// Related: heartbeat_settings.go -- operatorHeartbeatSettings
// Related: heartbeat_server_test.go -- the SSH server these tests run against

package sshclient

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	_ "github.com/ze-software/ze/internal/component/ssh/yang" // registers system ssh heartbeat, which the gated SSH component owns
	"github.com/ze-software/ze/internal/core/env"
)

const (
	intervalKey  = "ze.system.ssh.heartbeat.interval"
	lossLimitKey = "ze.system.ssh.heartbeat.loss-limit"
)

// operatorHeartbeatOf builds the values a case expects; 0 is a value not set.
func operatorHeartbeatOf(t *testing.T, interval, lossLimit uint8) OperatorHeartbeat {
	t.Helper()
	var heartbeat OperatorHeartbeat
	var err error
	if interval != 0 {
		heartbeat, err = heartbeat.WithInterval(interval)
		require.NoError(t, err)
	}
	if lossLimit != 0 {
		heartbeat, err = heartbeat.WithLossLimit(lossLimit)
		require.NoError(t, err)
	}
	return heartbeat
}

// TestOperatorHeartbeatSettings reads the operator's values from each place.
//
// VALIDATES: AC-24, and the order option, environment, ze.conf for each value on
// its own. A value nobody set stays unset, never the YANG default. A ze.conf
// that is absent says nothing, and one that cannot be read or parsed, or a
// variable that Ze refuses, warns and names it.
// PREVENTS: a default sent as if the operator asked for it, and a broken local
// file that keeps an operator out of a router.
func TestOperatorHeartbeatSettings(t *testing.T) {
	const both = "system { ssh { heartbeat { interval 5; loss-limit 10; } } }"
	for _, tc := range []struct {
		name                string
		file                string
		env                 map[string]string
		cli                 map[string]string
		interval, lossLimit uint8
		warns               []string
	}{
		{name: "nothing set"},
		{name: "file", file: both, interval: 5, lossLimit: 10},
		{name: "file sets one", file: "system { ssh { heartbeat { interval 5; } } }", interval: 5},
		{name: "file of the set form", file: "set system ssh heartbeat loss-limit 20\n", lossLimit: 20},
		{name: "file with another setting", file: "system { host r1; }"},
		{name: "environment over file", file: both, env: map[string]string{intervalKey: "7"}, interval: 7, lossLimit: 10},
		{name: "shell spelling", env: map[string]string{"ZE_SYSTEM_SSH_HEARTBEAT_LOSS_LIMIT": "8"}, lossLimit: 8},
		{
			name: "option over environment", file: both,
			env: map[string]string{intervalKey: "7"}, cli: map[string]string{intervalKey: "9"},
			interval: 9, lossLimit: 10,
		},
		{
			name: "two spellings", env: map[string]string{intervalKey: "7", "ZE_SYSTEM_SSH_HEARTBEAT_INTERVAL": "8"},
			interval: 7, warns: []string{"two variables set the heartbeat interval"},
		},
		{
			name: "refused variable", env: map[string]string{intervalKey: "soon", lossLimitKey: "4"},
			lossLimit: 4, warns: []string{intervalKey + " has a value that Ze does not accept: Ze does not use it"},
		},
		{
			name: "refused variable over file", file: both, env: map[string]string{intervalKey: "61"},
			interval: 5, lossLimit: 10, warns: []string{"does not accept: Ze uses the value in your ze.conf"},
		},
		{
			name: "file that does not parse", file: "system { ssh {", env: map[string]string{intervalKey: "7"},
			interval: 7, warns: []string{"ze.conf is not a valid configuration: Ze uses no heartbeat setting from it"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, configDir := heartbeatTestEnvironment(t)
			if tc.file != "" {
				writeHostKeyTestFile(t, filepath.Join(configDir, "ze.conf"), tc.file)
			}
			for name, value := range tc.env {
				t.Setenv(name, value)
			}
			env.ResetCache()
			for name, value := range tc.cli {
				env.SetCLI(name, value)
			}
			heartbeat, warnings, err := operatorHeartbeatSettings()
			require.NoError(t, err)
			assert.Equal(t, operatorHeartbeatOf(t, tc.interval, tc.lossLimit), heartbeat)
			require.Len(t, warnings, len(tc.warns))
			for i, want := range tc.warns {
				assert.Contains(t, warnings[i].Problem(), want)
			}
		})
	}

	t.Run("file that cannot be read", func(t *testing.T) {
		_, configDir := heartbeatTestEnvironment(t)
		// A folder in its place fails the read for root too.
		path := filepath.Join(configDir, "ze.conf")
		require.NoError(t, os.MkdirAll(path, 0o700))
		heartbeat, warnings, err := operatorHeartbeatSettings()
		require.NoError(t, err)
		assert.Equal(t, OperatorHeartbeat{}, heartbeat)
		require.Len(t, warnings, 1)
		assert.Contains(t, warnings[0].Problem(), path+" cannot be read: Ze uses no heartbeat setting from it")

		var terminal bytes.Buffer
		require.NoError(t, writeHeartbeatWarnings(&terminal, warnings))
		assert.Contains(t, terminal.String(), "warning: "+path)
		assert.Contains(t, terminal.String(), "\nfix: mv '"+path+"' '"+path+".old'\n")
	})
}

// VALIDATES: AC-24, each edge of the range for both settings in each place. The
// option is judged by the two calls that the command line makes.
// PREVENTS: a place whose range differs from the one the router accepts.
func TestOperatorHeartbeatSettingsBounds(t *testing.T) {
	for _, leaf := range []struct {
		name, key string
		of        func(t *testing.T, value uint8) OperatorHeartbeat
	}{
		{"interval", intervalKey, func(t *testing.T, value uint8) OperatorHeartbeat { return operatorHeartbeatOf(t, value, 0) }},
		{"loss-limit", lossLimitKey, func(t *testing.T, value uint8) OperatorHeartbeat { return operatorHeartbeatOf(t, 0, value) }},
	} {
		for _, edge := range heartbeatBounds {
			text := strconv.Itoa(int(edge.value))
			judge := func(t *testing.T) {
				t.Helper()
				heartbeat, warnings, err := operatorHeartbeatSettings()
				require.NoError(t, err)
				if edge.valid {
					assert.Empty(t, warnings)
					assert.Equal(t, leaf.of(t, edge.value), heartbeat)
					return
				}
				assert.Len(t, warnings, 1)
				assert.Equal(t, OperatorHeartbeat{}, heartbeat)
			}
			t.Run(leaf.name+"/"+text+"/variable", func(t *testing.T) {
				heartbeatTestEnvironment(t)
				t.Setenv(leaf.key, text)
				env.ResetCache()
				judge(t)
			})
			t.Run(leaf.name+"/"+text+"/file", func(t *testing.T) {
				_, configDir := heartbeatTestEnvironment(t)
				writeHostKeyTestFile(t, filepath.Join(configDir, "ze.conf"),
					"system { ssh { heartbeat { "+leaf.name+" "+text+"; } } }")
				judge(t)
			})
			t.Run(leaf.name+"/"+text+"/option", func(t *testing.T) {
				heartbeatTestEnvironment(t)
				option := env.CLIFlagName(leaf.key)
				assert.Equal(t, "--system-ssh-heartbeat-"+leaf.name, option)
				flag, answer := zeconfig.LookupCLIConfigFlag(option)
				require.Equal(t, zeconfig.CLIOptionSettable, answer)
				require.Equal(t, leaf.key, flag.EnvKey)
				commandLine := zeconfig.ValidateCLIConfigFlagValue(flag.EnvKey, text)
				env.SetCLI(flag.EnvKey, text)
				_, _, err := operatorHeartbeatSettings()
				if edge.valid {
					require.NoError(t, commandLine)
					require.NoError(t, err)
					return
				}
				require.Error(t, commandLine)
				require.ErrorContains(t, err, option)
			})
		}
	}
}

// TestClientAnnouncesOperatorSettings carries the values to a real SSH server.
//
// VALIDATES: AC-23 and AC-24, the client's half. The router receives the values
// that the operator set, a refused variable opens the session with a warning,
// and a refused option ends before the client connects.
// PREVENTS: settings that the client reads and never sends.
func TestClientAnnouncesOperatorSettings(t *testing.T) {
	t.Run("both values", func(t *testing.T) {
		heartbeatTestEnvironment(t)
		t.Setenv(intervalKey, "5")
		env.ResetCache()
		env.SetCLI(lossLimitKey, "3")
		server := &heartbeatTestServer{}
		server.start(t)
		_, _, conn := server.openSession(t)
		_, announcement := conn.seen()
		heartbeat, err := ParseOperatorHeartbeat(announcement)
		require.NoError(t, err)
		assert.Equal(t, operatorHeartbeatOf(t, 5, 3), heartbeat)
	})
	t.Run("refused variable", func(t *testing.T) {
		heartbeatTestEnvironment(t)
		t.Setenv(intervalKey, "61")
		env.ResetCache()
		server := &heartbeatTestServer{}
		server.start(t)
		channel, _, conn := server.openSession(t)
		_, announcement := conn.seen()
		assert.Equal(t, OperatorHeartbeat{}.Payload(), announcement)
		assert.Len(t, channel.SettingsWarnings(), 1)
	})
	t.Run("refused option", func(t *testing.T) {
		heartbeatTestEnvironment(t)
		env.SetCLI(intervalKey, "61")
		server := &heartbeatTestServer{}
		server.start(t)
		_, _, err := OpenCLISubsystem(t.Context(), server.creds)
		require.ErrorContains(t, err, "--system-ssh-heartbeat-interval")
		require.ErrorContains(t, RunInteractive(server.creds, "", true), "--system-ssh-heartbeat-interval")
		connections, _ := server.counts()
		assert.Zero(t, connections, "the client connected before it refused the option")
	})
}
