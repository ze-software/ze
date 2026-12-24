// Design: docs/architecture/doctor-and-health-checks.md -- bgp-gr-capability beside bgp-gr-runtime, and the wording of a sent OPEN.
// Related: doctor.go -- checkGRCapabilityConfig leaves out what the runtime check reports.
// Related: doctor_runtime.go -- collected omissions and openDecodeFailureMessage.

package gr

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: bgp-gr-capability reports an omitted family when ze doctor reads
// the configuration alone, and leaves it to bgp-gr-runtime when the daemon
// checks its own configuration (AC-48).
// PREVENTS: one omitted family drawing two rows under one code in show doctor.
func TestDoctorGRCapabilityConfigLeavesOmissionsToTheDaemon(t *testing.T) {
	registerRIBLessFamily(t)
	tree, err := config.ParseTreeWithYANG(`
bgp {
	router-id 1.2.3.4;
	session { asn { local 65000 } }
	peer p1 {
		connection { remote { ip 10.0.0.1 } local { ip 10.0.0.2 } }
		session {
			asn { remote 65001 }
			family { ipv4/unicast; ipv4/rib-less; }
			capability { graceful-restart { short-lived { restart-time 120; } } }
		}
	}
}
`, nil)
	require.NoError(t, err)

	offline := checkGRCapabilityConfig(registry.DoctorCheckContext{Tree: tree})
	require.Len(t, offline, 1)
	assert.Contains(t, offline[0].Message, ribLessFamily)
	assert.Empty(t, checkGRCapabilityConfig(registry.DoctorCheckContext{Tree: tree, DaemonConfig: true}))
}

// VALIDATES: what the config check leaves out in the daemon is exactly what the
// runtime check collects, one entry for one entry, and every clamp stays.
// PREVENTS: a clamped timer reported by neither check in the daemon.
func TestDoctorGRCapabilityConfigKeepsWhatTheRuntimeCheckLacks(t *testing.T) {
	registerRIBLessFamily(t)
	const section = `{"bgp":{"peer":{"p1":{
		"connection":{"remote":{"ip":"192.0.2.10"}},
		"session":{
			"family":{"ipv4/unicast":{},"unknown/safi":{},"ipv4/rib-less":{}},
			"capability":{"graceful-restart":{
				"short-lived":{"restart-time":5000},
				"long-lived":{"family":{
					"ipv4/rib-less":{"stale-time":300},
					"ipv4/unicast":{"stale-time":16777216},
					"ipv6/unicast":{"stale-time":-1},
					"unknown/safi":{"stale-time":300}}}
			}}
		}
	}}}}`
	bgp, ok := configjson.ParseBGPSubtree(section)
	require.True(t, ok)

	all := walkGRCapabilityIssues(bgp, true)
	kept := walkGRCapabilityIssues(bgp, false)
	require.Len(t, kept, 3)
	assert.Contains(t, kept[0], "restart-time 5000 exceeds 12-bit max 4095")
	assert.Contains(t, kept[1], "stale-time 16777216 exceeds 24-bit max 16777215")
	assert.Contains(t, kept[2], "negative stale-time -1")
	require.Len(t, collectGRCapabilityOmissions(section), 4)
	assert.Len(t, all, len(kept)+4)

	many := make([]string, 0, grFamilyMax+1)
	for range grFamilyMax + 1 {
		many = append(many, "ipv4/unicast")
	}
	assert.Len(t, shortLivedCapabilityIssues("192.0.2.10", map[string]any{}, many, true), 1)
	assert.Empty(t, shortLivedCapabilityIssues("192.0.2.10", map[string]any{}, many, false))
}

// VALIDATES: an unreadable capability in the OPEN Ze sent is reported as Ze's
// own OPEN, with the loss of long-lived retention that follows from it.
// PREVENTS: a finding that blames the peer for an OPEN the peer did not send.
func TestDoctorGRSentCapabilityNamesZeAsTheSender(t *testing.T) {
	gp, _, _ := newDoctorTestGRPlugin(t)
	source, err := newGRSource("192.0.2.50", 500, 1)
	require.NoError(t, err)

	gp.handleSentOpenEvent(source, map[string]any{"open": map[string]any{"capabilities": []any{
		map[string]any{"code": float64(llgrCapabilityCode), "value": "not hex"},
	}}})

	findings := gp.runtimeDoctorCheck()
	require.Len(t, findings, 1)
	assert.Equal(t, codeDoctorBGPGRCapabilityDecode, findings[0].Code)
	assert.Contains(t, findings[0].Message, "the OPEN Ze sent to peer 192.0.2.50")
	assert.Contains(t, findings[0].Message, "long-lived retention is not applied")
	assert.NotContains(t, findings[0].Message, "peer 192.0.2.50 sent")
	assert.NotContains(t, findings[0].Message, "helper mode")
}
