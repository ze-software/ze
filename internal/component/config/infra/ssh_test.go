//go:build ze_ssh

package infra_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	_ "github.com/ze-software/ze/internal/component/plugin/all"
)

const sshTestBoilerplate = `
bgp {
    peer loopback {
        connection {
            remote { ip 127.0.0.1; }
            local { ip 127.0.0.1; }
        }
        session {
            asn { local 65533; remote 65533; }
        }
    }
}

environment {
    ssh {
        enabled true
        server main {
            ip 127.0.0.1
            port 2222
        }
    }
}
`

func TestExtractAuthUsersPublicKeys(t *testing.T) {
	input := sshTestBoilerplate + `
system {
    authentication {
        user alice {
            password "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234"
            public-keys laptop {
                type ssh-ed25519
                key AAAAC3NzaC1lZDI1NTE5AAAAIExampleKeyDataHere
            }
        }
    }
}
`
	tree, err := config.ParseTreeWithYANG(input, nil)
	require.NoError(t, err)

	users := infra.ExtractAuthUsers(tree.GetContainer("system").ToMap())
	require.Len(t, users, 1)

	alice := users[0]
	assert.Equal(t, "alice", alice.Name)
	assert.NotEmpty(t, alice.Hash)
	require.Len(t, alice.PublicKeys, 1)

	pk := alice.PublicKeys[0]
	assert.Equal(t, "laptop", pk.Name)
	assert.Equal(t, "ssh-ed25519", pk.Type)
	assert.Equal(t, "AAAAC3NzaC1lZDI1NTE5AAAAIExampleKeyDataHere", pk.Key)
}

func TestExtractAuthUsersPublicKeysMultiple(t *testing.T) {
	input := sshTestBoilerplate + `
system {
    authentication {
        user bob {
            public-keys workstation {
                type ssh-rsa
                key AAAAB3NzaC1yc2EAAAADAQABAAABgQExample
            }
            public-keys phone {
                type ssh-ed25519
                key AAAAC3NzaC1lZDI1NTE5AAAAISecondKey
            }
        }
    }
}
`
	tree, err := config.ParseTreeWithYANG(input, nil)
	require.NoError(t, err)

	users := infra.ExtractAuthUsers(tree.GetContainer("system").ToMap())
	require.Len(t, users, 1)

	bob := users[0]
	assert.Equal(t, "bob", bob.Name)
	assert.Empty(t, bob.Hash)
	require.Len(t, bob.PublicKeys, 2)

	keysByName := map[string]struct{ Type, Key string }{}
	for _, pk := range bob.PublicKeys {
		keysByName[pk.Name] = struct{ Type, Key string }{pk.Type, pk.Key}
	}

	ws, ok := keysByName["workstation"]
	require.True(t, ok, "workstation key should exist")
	assert.Equal(t, "ssh-rsa", ws.Type)
	assert.Equal(t, "AAAAB3NzaC1yc2EAAAADAQABAAABgQExample", ws.Key)

	ph, ok := keysByName["phone"]
	require.True(t, ok, "phone key should exist")
	assert.Equal(t, "ssh-ed25519", ph.Type)
	assert.Equal(t, "AAAAC3NzaC1lZDI1NTE5AAAAISecondKey", ph.Key)
}

func TestExtractAuthUsersPublicKeysEmpty(t *testing.T) {
	input := sshTestBoilerplate + `
system {
    authentication {
        user carol {
            password "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ01234"
        }
    }
}
`
	tree, err := config.ParseTreeWithYANG(input, nil)
	require.NoError(t, err)

	users := infra.ExtractAuthUsers(tree.GetContainer("system").ToMap())
	require.Len(t, users, 1)

	carol := users[0]
	assert.Equal(t, "carol", carol.Name)
	assert.NotEmpty(t, carol.Hash)
	assert.Empty(t, carol.PublicKeys)
}

// TestExtractSSHConfigEmptyLeafKeepsDefault verifies a present-but-EMPTY ip or
// port leaf falls back to the default, as extractServerList
// (internal/component/config/loader_extract.go) does for every other service.
//
// Without the emptiness test the port branch produced "127.0.0.1:", which the
// kernel binds on an ephemeral port while ze doctor probes 2222: the daemon and
// its readiness check disagreed about which endpoint exists.
//
// The tree is built directly rather than parsed, and that is deliberate: the file
// parser rejects `port ""` with "invalid uint16" before ExtractSSHConfig is
// reached, so no config FILE can drive this today. ExtractSSHConfig takes a
// *config.Tree, not a file, and the guard is what makes its contract hold for
// every tree rather than for the one shape today's parser happens to allow.
// VALIDATES: an empty leaf is "unset", not "bind whatever the kernel picks".
// PREVENTS: ssh listening on a port no operator asked for and no check probes.
func TestExtractSSHConfigEmptyLeafKeepsDefault(t *testing.T) {
	tree := config.NewTree()
	env := config.NewTree()
	ssh := config.NewTree()
	ssh.Set("enabled", "true")
	srv := config.NewTree()
	srv.Set("ip", "")
	srv.Set("port", "")
	ssh.AddListEntry("server", "main", srv)
	env.SetContainer("ssh", ssh)
	tree.SetContainer("environment", env)

	cfg := infra.ExtractSSHConfig(tree)
	require.True(t, cfg.HasConfig, "the ssh container is present, so extraction must report it")
	require.Len(t, cfg.Listeners, 1)
	assert.Equal(t, "0.0.0.0:2222", cfg.Listeners[0].String(),
		"an empty leaf must keep the default; a bare host:port with no port binds an ephemeral one")
	assert.Equal(t, "0.0.0.0:2222", cfg.Listen, "Listen is the first address and must agree with it")
}

// TestExtractSSHConfigEnabledGate verifies ExtractSSHConfig gates HasConfig on
// environment/ssh/enabled == "true" per ze-ssh-conf.yang (default false),
// across absent, explicit false, explicit true, enabled enable, and omitted
// enabled with loopback and non-loopback endpoints.
// VALIDATES: only an explicit enabled true (or parser-normalized enable) sets
// HasConfig=true on ExtractSSHConfig.
// PREVENTS: set environment ssh enabled false or omitted enabled starting SSH
// on 127.0.0.1:2222 or a configured endpoint.
func TestExtractSSHConfigEnabledGate(t *testing.T) {
	t.Run("nil_tree", func(t *testing.T) {
		cfg := infra.ExtractSSHConfig(nil)
		assert.False(t, cfg.HasConfig)
		assert.Empty(t, cfg.Listen)
		assert.Empty(t, cfg.Listeners)
		_, ok := infra.ExtractSSHSettings(nil)
		assert.False(t, ok)
	})

	cases := []struct {
		name               string
		input              string
		wantConfig         bool
		wantPresent        bool
		wantListen         string
		wantAddrs          []string
		wantSettingsListen string
		wantAllow          []string
		wantDeny           []string
	}{
		{
			name:        "absent_ssh_block",
			input:       "environment { log { level info; } }\n",
			wantConfig:  false,
			wantPresent: false,
		},
		{
			name:        "explicit_false_bare",
			input:       "set environment ssh enabled false\n",
			wantConfig:  false,
			wantPresent: true,
		},
		{
			name: "explicit_false_with_loopback_endpoint",
			input: "set environment ssh enabled false\n" +
				"set environment ssh server main ip 127.0.0.1\n" +
				"set environment ssh server main port 2222\n" +
				"set environment ssh allow-from 192.0.2.0/24\n" +
				"set environment ssh deny-from 192.0.2.9/32\n",
			wantConfig:         false,
			wantPresent:        true,
			wantSettingsListen: "127.0.0.1:2222",
			wantAllow:          []string{"192.0.2.0/24"},
			wantDeny:           []string{"192.0.2.9/32"},
		},
		{
			name: "explicit_false_with_nonloopback_endpoint",
			input: "set environment ssh enabled false\n" +
				"set environment ssh server mgmt ip 192.0.2.1\n" +
				"set environment ssh server mgmt port 2222\n",
			wantConfig:         false,
			wantPresent:        true,
			wantSettingsListen: "192.0.2.1:2222",
		},
		{
			name: "omitted_enabled_with_loopback_endpoint",
			input: "set environment ssh server main ip 127.0.0.1\n" +
				"set environment ssh server main port 2222\n",
			wantConfig:         false,
			wantPresent:        true,
			wantSettingsListen: "127.0.0.1:2222",
		},
		{
			name: "omitted_enabled_with_nonloopback_endpoint",
			input: "set environment ssh server mgmt ip 192.0.2.1\n" +
				"set environment ssh server mgmt port 2222\n",
			wantConfig:         false,
			wantPresent:        true,
			wantSettingsListen: "192.0.2.1:2222",
		},
		{
			name:        "explicit_true_bare",
			input:       "set environment ssh enabled true\n",
			wantConfig:  true,
			wantPresent: true,
		},
		{
			name: "explicit_true_with_loopback_endpoint",
			input: "set environment ssh enabled true\n" +
				"set environment ssh server main ip 127.0.0.1\n" +
				"set environment ssh server main port 2222\n",
			wantConfig:         true,
			wantPresent:        true,
			wantListen:         "127.0.0.1:2222",
			wantAddrs:          []string{"127.0.0.1:2222"},
			wantSettingsListen: "127.0.0.1:2222",
		},
		{
			name: "explicit_true_with_nonloopback_endpoint",
			input: "set environment ssh enabled true\n" +
				"set environment ssh server mgmt ip 192.0.2.1\n" +
				"set environment ssh server mgmt port 2222\n",
			wantConfig:         true,
			wantPresent:        true,
			wantListen:         "192.0.2.1:2222",
			wantAddrs:          []string{"192.0.2.1:2222"},
			wantSettingsListen: "192.0.2.1:2222",
		},
		{
			name: "enabled_enable_normalized_by_parser",
			input: "set environment ssh enabled enable\n" +
				"set environment ssh server main ip 127.0.0.1\n" +
				"set environment ssh server main port 2222\n",
			wantConfig:         true,
			wantPresent:        true,
			wantListen:         "127.0.0.1:2222",
			wantAddrs:          []string{"127.0.0.1:2222"},
			wantSettingsListen: "127.0.0.1:2222",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.ParseTreeWithYANG(tc.input, nil)
			require.NoError(t, err)

			cfg := infra.ExtractSSHConfig(tree)
			assert.Equal(t, tc.wantConfig, cfg.HasConfig, "ExtractSSHConfig.HasConfig mismatch")
			assert.Equal(t, tc.wantListen, cfg.Listen)
			assert.Equal(t, tc.wantAddrs, endpointTexts(cfg.Listeners))

			settings, ok := infra.ExtractSSHSettings(tree)
			assert.Equal(t, tc.wantPresent, ok, "ExtractSSHSettings presence mismatch")
			assert.Equal(t, tc.wantSettingsListen, settings.Listen)
			assert.Equal(t, tc.wantAllow, settings.AllowFrom)
			assert.Equal(t, tc.wantDeny, settings.DenyFrom)
		})
	}
}
