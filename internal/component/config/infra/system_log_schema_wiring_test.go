// Design: docs/architecture/config/environment.md -- system log schema replaces environment log

package infra_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	_ "github.com/ze-software/ze/internal/component/plugin/all" // Link all compiled-in schemas.
)

// VALIDATES: AC-9, AC-10 -- system/log replaces environment/log, removes
// ze:allow-unknown-fields and default "stdout" from logging, validates valid
// multi-host syslog configs, refuses environment/log, and refuses misspelled
// subsystem names.
// PREVENTS: Regression to environment/log or silent typo acceptance in logging.
func TestSystemLogSchemaReplacesEnvironmentLogAndAllowUnknown(t *testing.T) {
	resolved, err := yang.DefaultLoader()
	require.NoError(t, err)

	assert.Nil(t, lookupConfNode(resolved, []string{"environment", "log"}),
		"environment/log must be removed from ze-hub-conf")

	logNode := lookupConfNode(resolved, []string{"system", "log"})
	require.NotNil(t, logNode, "system/log must be declared in ze-system-conf")

	allowUnknown := model.QualifiedName{Module: "ze-extensions", Local: "allow-unknown-fields"}
	assert.False(t, logNode.HasExtension(allowUnknown), "system/log must not use ze:allow-unknown-fields")

	syslogNode := lookupConfNode(resolved, []string{"system", "log", "syslog"})
	require.NotNil(t, syslogNode, "system/log/syslog must exist")
	assert.False(t, syslogNode.HasExtension(allowUnknown), "system/log/syslog must not use ze:allow-unknown-fields")

	checkDefault := func(path, want string) {
		t.Helper()
		node := lookupConfNode(resolved, strings.Split(path, "/"))
		require.NotNil(t, node, "missing node %s", path)
		got, ok := node.SingleDefaultValue()
		require.True(t, ok, "missing default on %s", path)
		assert.Equal(t, want, got, path)
	}

	checkDefault("system/log/level", "warn")
	checkDefault("system/log/relay", "warn")
	checkDefault("system/log/buffer/max-entries", "4096")
	checkDefault("system/log/buffer/max-memory", "8388608")
	checkDefault("system/log/stderr/enabled", "true")
	checkDefault("system/log/stderr/color", "auto")
	checkDefault("system/log/stdout/enabled", "false")
	checkDefault("system/log/stdout/color", "auto")
	checkDefault("system/log/kmsg/enabled", "false")
	checkDefault("system/log/syslog/enabled", "false")
	checkDefault("system/log/syslog/facility", "daemon")
	checkDefault("system/log/syslog/host/port", "514")

	srcNode := lookupConfNode(resolved, []string{"system", "log", "syslog", "host", "source-address"})
	require.NotNil(t, srcNode, "system/log/syslog/host/source-address must exist")
	assert.Equal(t, model.True, srcNode.Mandatory, "syslog host source-address must be mandatory")

	validCfg := `
system {
    log {
        level info;
        relay warn;
        buffer {
            max-entries 2048;
            max-memory 4194304;
        }
        subsystem {
            bgp info;
            bgp.peer debug;
        }
        stderr {
            enabled true;
            color false;
        }
        stdout {
            enabled false;
        }
        kmsg {
            enabled false;
        }
        syslog {
            enabled true;
            facility daemon;
            subsystem {
                bgp local7;
            }
            local;
            socket "/dev/log";
            host 192.0.2.100 {
                port 514;
                source-address 192.0.2.1;
            }
            host log.example.net {
                source-address auto;
                facility local6;
            }
        }
    }
}
`
	res, err := config.ReadConfig(validCfg, "system-log.conf", nil)
	require.NoError(t, err, "valid system/log config must parse and validate cleanly")

	extracted := config.ExtractSystemLogConfig(res.Tree)
	assert.True(t, extracted.Configured)
	assert.Equal(t, "info", extracted.Level)
	assert.Equal(t, "warn", extracted.Relay)
	assert.Equal(t, 2048, extracted.Buffer.MaxEntries)
	assert.Equal(t, uint64(4194304), extracted.Buffer.MaxMemory)
	assert.Equal(t, "debug", extracted.Subsystems["bgp.peer"])
	assert.True(t, extracted.Stderr.Enabled)
	assert.Equal(t, "false", string(extracted.Stderr.Color))
	assert.False(t, extracted.Stdout.Enabled)
	assert.True(t, extracted.Syslog.Enabled)
	assert.True(t, extracted.Syslog.Local)
	assert.Equal(t, []string{"/dev/log"}, extracted.Syslog.Sockets)
	assert.Equal(t, "local7", extracted.Syslog.Subsystems["bgp"])
	require.Len(t, extracted.Syslog.Hosts, 2)
	assert.Equal(t, "192.0.2.100", extracted.Syslog.Hosts[0].Address)
	assert.Equal(t, uint16(514), extracted.Syslog.Hosts[0].Port)
	assert.Equal(t, "192.0.2.1", extracted.Syslog.Hosts[0].SourceAddress)
	assert.Equal(t, "log.example.net", extracted.Syslog.Hosts[1].Address)
	assert.Equal(t, uint16(514), extracted.Syslog.Hosts[1].Port)
	assert.Equal(t, "auto", extracted.Syslog.Hosts[1].SourceAddress)
	assert.Equal(t, "local6", extracted.Syslog.Hosts[1].Facility)

	_, err = config.ReadConfig("environment { log { level info; } }\n", "old-env-log.conf", nil)
	require.Error(t, err, "environment/log must be refused")

	_, err = config.ReadConfig("system { log { subsystem { bgp.reator debug; } } }\n", "typo-subsystem.conf", nil)
	require.Error(t, err, "misspelled subsystem name bgp.reator must be refused by catalog validation")
	assert.Contains(t, err.Error(), "did you mean")

	_, err = config.ReadConfig("system { log { syslog { subsystem { bgp.reator local7; } } } }\n", "typo-syslog-subsystem.conf", nil)
	require.Error(t, err, "misspelled syslog subsystem name bgp.reator must be refused by catalog validation")
	assert.Contains(t, err.Error(), "did you mean")

	_, err = config.ReadConfig("system { log { subsystem { bgp.reactor.peer debug; } } }\n", "removed-reactor.conf", nil)
	require.Error(t, err, "removed bgp.reactor.peer subsystem name must be refused")
	assert.Contains(t, err.Error(), "bgp.peer")

	// Validator completion enumerates canonical registered subsystems.
	v := config.LogSubsystemValidator()
	require.NotNil(t, v.CompleteFn)
	completions := v.CompleteFn()
	assert.Contains(t, completions, "bgp")
	assert.Contains(t, completions, "bgp.peer")
	assert.NotContains(t, completions, "bgp.reactor")

	// Boundary checks for buffer/max-entries, buffer/max-memory, and syslog/host/port.
	for _, tc := range []struct {
		name  string
		cfg   string
		valid bool
	}{
		{"max-entries below min (63)", "system { log { buffer { max-entries 63; } } }\n", false},
		{"max-entries min valid (64)", "system { log { buffer { max-entries 64; } } }\n", true},
		{"max-entries max valid (1048576)", "system { log { buffer { max-entries 1048576; } } }\n", true},
		{"max-entries above max (1048577)", "system { log { buffer { max-entries 1048577; } } }\n", false},
		{"max-memory below min (65535)", "system { log { buffer { max-memory 65535; } } }\n", false},
		{"max-memory min valid (65536)", "system { log { buffer { max-memory 65536; } } }\n", true},
		{"max-memory max valid (268435456)", "system { log { buffer { max-memory 268435456; } } }\n", true},
		{"max-memory above max (268435457)", "system { log { buffer { max-memory 268435457; } } }\n", false},
		{"host port below min (0)", "system { log { syslog { host 192.0.2.100 { port 0; source-address auto; } } } }\n", false},
		{"host port min valid (1)", "system { log { syslog { host 192.0.2.100 { port 1; source-address auto; } } } }\n", true},
		{"host port max valid (65535)", "system { log { syslog { host 192.0.2.100 { port 65535; source-address auto; } } } }\n", true},
		{"host port above max (65536)", "system { log { syslog { host 192.0.2.100 { port 65536; source-address auto; } } } }\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, bErr := config.ReadConfig(tc.cfg, "boundary.conf", nil)
			if tc.valid {
				assert.NoError(t, bErr)
			} else {
				assert.Error(t, bErr)
			}
		})
	}
}
