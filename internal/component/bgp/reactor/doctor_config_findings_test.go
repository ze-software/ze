// Design: docs/architecture/doctor-and-health-checks.md -- BGP problems the configuration alone shows
// Related: doctor_config_findings.go -- the findings and walks under test

package reactor

import (
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: a dynamic group that cannot build a member logs the refusal at
// Error under doctor-bgp-dynamic-peer-refused with the command that lets it
// build the member, and counts it with its cause (AC-21).
// PREVENTS: the defect of journal row dropped-error-logged-below-warn: the
// connection was dropped with a Debug line only, so nothing an operator reads
// said why a member never appeared.
// MUTATION: the accept path logs at Debug again, or stops recording.
func TestDynamicPeerRefusalLoggedAtError(t *testing.T) {
	sink := captureReactorLog(t)
	r := newTestReactor(t)
	dg := newTestDynamicGroup("ix", []string{"185.1.69.0/24"}, 1)
	dg.Settings.Connection = ConnectionPassive
	dg.ActivePeers.Store(1)
	r.dynamicGroups = []*DynamicGroupConfig{dg}

	peer := r.tryCreateDynamicPeer(netip.MustParseAddr("185.1.69.3"))
	require.Nil(t, peer, "a group at max-peers builds no member")

	line := sink.String()
	assert.Contains(t, line, "level=ERROR")
	assert.Contains(t, line, "code="+CodeDoctorBGPDynamicPeerRefused)
	assert.Contains(t, line, `fix="set bgp group ix connection remote max-peers <n>"`)
	assert.Equal(t, uint64(1), dg.Refusals.Count())
	cause, at, ok := dg.Refusals.Last()
	require.True(t, ok)
	assert.Equal(t, ErrDynamicMaxPeers.Error(), cause)
	assert.False(t, at.IsZero())
}

// VALIDATES: a dynamic group whose members resolve no router-id is a finding
// under doctor-bgp-dynamic-peer-refused naming the group, with the set of the
// global router-id as fix; a group with one is not (AC-21, AC-61).
// MUTATION: DynamicGroupRefusalFinding answers false whatever the router-id.
func TestDynamicGroupRefusalFindingNamesTheRouterID(t *testing.T) {
	dg := newTestDynamicGroup("ix", []string{"185.1.69.0/24"}, 10)
	dg.Settings.RouterID = 0
	finding, refused := DynamicGroupRefusalFinding(dg)
	require.True(t, refused)
	assert.Equal(t, CodeDoctorBGPDynamicPeerRefused, finding.Code)
	assert.Equal(t, "bgp group ix", finding.Subject)
	assert.Contains(t, finding.Message, "router-id")
	assert.Equal(t, "set bgp router-id <address>", finding.Fix)

	dg.Settings.RouterID = 0x01020304
	_, refused = DynamicGroupRefusalFinding(dg)
	assert.False(t, refused)
}

// VALIDATES: the prefix-stale finding uses the daemon's own staleness verdict
// at its 180-day boundary, per family, with the refresh command as fix (AC-18).
// MUTATION: PrefixStaleFindings ignores isPrefixDataStale.
func TestPrefixStaleFindingsAtTheBoundary(t *testing.T) {
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	ps := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01020304)
	ps.Name = "edge"
	ps.PrefixUpdated = map[string]string{
		"ipv4/unicast": now.Add(-stalenessThreshold).Format(time.DateOnly),
		"ipv6/unicast": now.Add(-stalenessThreshold - 24*time.Hour).Format(time.DateOnly),
	}
	findings := PrefixStaleFindings(ps, now)
	require.Len(t, findings, 1, "180 days is fresh, 181 is stale")
	assert.Equal(t, CodeDoctorBGPPrefixStale, findings[0].Code)
	assert.Equal(t, "bgp peer edge", findings[0].Subject)
	assert.Contains(t, findings[0].Message, "ipv6/unicast")
	assert.Equal(t, "update bgp peer 192.0.2.1 prefix", findings[0].Fix)
}

// VALIDATES: the route-server grant walks split from the live peer answer a
// nil graph as "no grant", so a peer with no compiled graph is reported, and
// the two findings name the bus grant that fixes each (AC-25).
// MUTATION: RSRelayGrantFindings skips the receive or the send walk.
func TestRSRelayGrantFindingsWithNoGraph(t *testing.T) {
	ps := NewPeerSettings(netip.MustParseAddr("192.0.2.1"), 65000, 65001, 0x01020304)
	ps.Name = "client"
	ps.RSFastPath = true
	self := func(process string) string { return process }
	findings := RSRelayGrantFindings(nil, "192.0.2.1", ps, self)
	require.Len(t, findings, 2)
	for _, finding := range findings {
		assert.Equal(t, CodeDoctorBGPRouteServerNotAttached, finding.Code)
		assert.True(t, strings.HasPrefix(finding.Fix, "set bgp peer client bus "), finding.Fix)
	}
	assert.Contains(t, findings[0].Fix, " send to /bus/endpoint/")
	assert.Contains(t, findings[1].Fix, " receive from /bus/endpoint/")

	ps.RSFastPath = false
	assert.Empty(t, RSRelayGrantFindings(nil, "192.0.2.1", ps, self), "a peer off the fast path is not judged")
}
