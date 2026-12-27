// Design: docs/guide/logging.md -- syslog facility per subsystem
// Related: internal/core/slogutil/syslog.go -- facilityFor
// Related: system_log.go -- ExtractSystemLogConfig

package config

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestLogSyslogBlockReachesTheEnvKeys proves a system/log/syslog block
// written in a config file parses, and that ExtractSystemLogConfig +
// SystemLogEnvEntries hands slogutil the facility leaf and each subsystem name
// under the env keys facilityFor reads.
func TestLogSyslogBlockReachesTheEnvKeys(t *testing.T) {
	input := "system {\n" +
		"    log {\n" +
		"        level info;\n" +
		"        subsystem {\n" +
		"            bgp.server debug;\n" +
		"        }\n" +
		"        syslog {\n" +
		"            facility local3;\n" +
		"            subsystem {\n" +
		"                bgp local7;\n" +
		"            }\n" +
		"        }\n" +
		"    }\n" +
		"}\n"

	result, err := ReadConfig(input, "", nil)
	require.NoError(t, err)

	sysLog := ExtractSystemLogConfig(result.Tree)
	entries := slogutil.SystemLogEnvEntries(&sysLog)
	for _, want := range []string{
		"ze.log=info",
		"ze.log.bgp.server=debug",
		"ze.log.syslog.facility=local3",
		"ze.log.syslog.bgp=local7",
	} {
		assert.True(t, slices.Contains(entries, want), "entries %q lack %q", entries, want)
	}
}

// TestLogSyslogFacilityLeafRefusesAnUnknownWord proves the facility leaf is
// checked when the config parses, so a misspelled facility never boots.
func TestLogSyslogFacilityLeafRefusesAnUnknownWord(t *testing.T) {
	input := "system {\n    log {\n        syslog {\n            facility local9;\n        }\n    }\n}\n"

	_, err := ReadConfig(input, "", nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "local9")
}

// TestLogSyslogHostNetworkInstanceExtraction proves network-instance on
// system/log/syslog/host parses, normalizes default to empty string, keeps named
// VRFs verbatim, and rejects invalid network-instance names.
func TestLogSyslogHostNetworkInstanceExtraction(t *testing.T) {
	input := `system {
    log {
        syslog {
            enabled true;
            host 192.0.2.10 {
                source-address auto;
            }
            host 192.0.2.11 {
                source-address auto;
                network-instance default;
            }
            host 192.0.2.12 {
                port 5514;
                source-address 198.51.100.1;
                facility local4;
                network-instance mgmt;
            }
        }
    }
}`

	tree, err := ParseTreeForValidation(input)
	require.NoError(t, err)

	sysLog := ExtractSystemLogConfig(tree)
	require.True(t, sysLog.Syslog.Enabled)
	require.Len(t, sysLog.Syslog.Hosts, 3)

	byAddr := make(map[string]slogutil.SyslogHostConfig, len(sysLog.Syslog.Hosts))
	for _, h := range sysLog.Syslog.Hosts {
		byAddr[h.Address] = h
	}
	assert.Equal(t, "", byAddr["192.0.2.10"].NetworkInstance)
	assert.Equal(t, "", byAddr["192.0.2.11"].NetworkInstance)
	assert.Equal(t, slogutil.SyslogHostConfig{
		Address:         "192.0.2.12",
		Port:            5514,
		SourceAddress:   "198.51.100.1",
		Facility:        "local4",
		NetworkInstance: "mgmt",
	}, byAddr["192.0.2.12"])

	badInput := `system {
    log {
        syslog {
            host 192.0.2.12 {
                source-address auto;
                network-instance "bad name";
            }
        }
    }
}`
	_, err = ReadConfig(badInput, "", nil)
	require.Error(t, err)
}
