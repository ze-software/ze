// Design: docs/architecture/config/syntax.md -- an address belongs to one peer or to one dynamic group, never to both
// Related: resolve_left_out.go -- leftOutOfStart, peersInRangesOf
// Related: register_peer_in_range_doctor.go -- doctorCheckBGPPeerInDynamicRange

package bgpconfig

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
)

// peerInRangeConfig is a configuration with one healthy peer, one healthy
// dynamic group, the dynamic group ix over rangeText, and the text of peers.
// before is the text in front of the bgp block, and groupPrefix the text in
// front of ix, where `inactive: ` deactivates it.
func peerInRangeConfig(before, groupPrefix, rangeText, peers string) string {
	return before + `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer healthy {
		connection { remote { ip 10.0.0.10; } local { ip 10.0.0.1; } }
		session { asn { remote 65010; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	` + peers + `
	` + groupPrefix + `group ix {
		connection {
			remote { ip dynamic; connect false; range ` + rangeText + `; }
			local { ip 10.0.0.1; accept true; }
		}
		session { family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	group other-dyn {
		connection {
			remote { ip dynamic; connect false; range 10.2.0.0/24; }
			local { ip 10.0.0.1; accept true; }
		}
		session { family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
}
`
}

// customerPeer is a complete single peer named customer at 192.0.2.10.
const customerPeer = `peer customer {
		connection { remote { ip 192.0.2.10; } local { ip 10.0.0.1; } }
		session { asn { remote 65020; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}`

// TestPeerInDynamicRangeOnCommitReloadAndValidate runs each configuration
// through the three doors that judge a candidate: the commit check
// (validatePeersFromTree), `ze config validate` (policyAbsencesFromTree) and
// the reload (reloadPeersFromTree).
//
// VALIDATES: each door refuses the overlap with the same refusal and accepts
// the configuration without it; a deactivated peer or group does not count; a
// `network` block changes nothing, because BGP runs in the default instance.
// PREVENTS: a door that accepts what another refuses.
// Break: drop the RefuseBGPPeersInRanges call from refuseLeftOutPeersInTree and
// the commit and validate assertions go red; drop it from refuseIncompletePeers
// and the reload assertion does; drop PruneInactive from
// refuseLeftOutPeersInTree and the deactivated rows do.
func TestPeerInDynamicRangeOnCommitReloadAndValidate(t *testing.T) {
	const branches = `
policy {
	address-group branches { cidr [ 192.0.2.0/25 ]; }
}
`
	const instance = `
network {
	instance blue {
		table 1001;
	}
}
`
	tests := []struct {
		name    string
		cfg     string
		problem string // Empty when the configuration is accepted.
	}{
		{"inside", peerInRangeConfig("", "", "192.0.2.0/24", customerPeer), "bgp peer customer has the address 192.0.2.10, which is inside the range 192.0.2.0/24 of bgp group ix"},
		{"outside", peerInRangeConfig("", "", "198.51.100.0/24", customerPeer), ""},
		{"address group", peerInRangeConfig(branches, "", "[ @branches ]", customerPeer), "bgp peer customer has the address 192.0.2.10, which is inside the range 192.0.2.0/25 of bgp group ix"},
		{"grouped peer", peerInRangeConfig("", "", "192.0.2.0/24", "group transit { "+customerPeer+" }"), "bgp group transit peer customer has the address 192.0.2.10, which is inside the range 192.0.2.0/24 of bgp group ix"},
		{"grouped peer outside", peerInRangeConfig("", "", "198.51.100.0/24", "group transit { "+customerPeer+" }"), ""},
		{"deactivated peer", peerInRangeConfig("", "", "192.0.2.0/24", "inactive: "+customerPeer), ""},
		{"deactivated group", peerInRangeConfig("", "inactive: ", "192.0.2.0/24", customerPeer), ""},
		{"a network instance elsewhere", peerInRangeConfig(instance, "", "192.0.2.0/24", customerPeer), "bgp peer customer has the address 192.0.2.10, which is inside the range 192.0.2.0/24 of bgp group ix"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			commit := validatePeersFromTree(parsedTree(t, tt.cfg))
			_, validate := policyAbsencesFromTree(parsedTree(t, tt.cfg))
			_, _, _, reload := reloadPeersFromTree(parsedTree(t, tt.cfg), false)
			for door, err := range map[string]error{"commit": commit, "validate": validate, "reload": reload} {
				if tt.problem == "" {
					assert.NoError(t, err, door)
					continue
				}
				var refusal *opererr.Error
				if !assert.True(t, errors.As(err, &refusal), "%s answered %v", door, err) {
					continue
				}
				assert.Equal(t, tt.problem, refusal.Problem(), door)
				requireFixIsCommand(t, refusal.Fix())
			}
		})
	}
}

// TestPeerInComplementRange judges the exclusion of an address group through
// the reload pipeline: `invert yes` over the peer's address leaves it out, and
// over another address leaves the peer in.
//
// VALIDATES: the check reads the resolved prefixes of the range, exclusions
// applied. other-dyn's range is inside the complement, which is allowed.
// PREVENTS: a range split around the peer being refused all the same.
// Break: in peersInRangesOf and ResolveBGPTree pass policygroup.Lookup{} in
// place of activePolicyLookup(tree); the refused row goes red.
func TestPeerInComplementRange(t *testing.T) {
	policyLeavingOut := func(addresses string) string {
		return "\npolicy { address-group all-but { cidr [ " + addresses + " ]; invert yes; } }\n"
	}
	left := peerInRangeConfig(policyLeavingOut("10.0.0.10 192.0.2.10"), "", "[ @all-but ]", customerPeer)
	require.NoError(t, validatePeersFromTree(parsedTree(t, left)))

	kept := peerInRangeConfig(policyLeavingOut("10.0.0.10 192.0.2.11"), "", "[ @all-but ]", customerPeer)
	err := validatePeersFromTree(parsedTree(t, kept))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bgp peer customer has the address 192.0.2.10")
}

// TestPeerInDynamicRangeStartAndDoctor builds the start's peers from a
// configuration holding the overlap.
//
// VALIDATES: neither the peer nor the group whose range holds it is built, so
// the group cannot admit the address; the healthy peer and group are; the log
// line and the readiness report name both with one code and a command; the
// resolved tree other readers get holds no key of this check.
// PREVENTS: the neighbor admitted by the group, without the peer's password
// and filters, because the peer alone was left out.
// Break: drop `left.groups[p.Group] = true` from leftOutOfStart and the dynamic
// group assertion goes red.
func TestPeerInDynamicRangeStartAndDoctor(t *testing.T) {
	cfg := peerInRangeConfig("", "", "192.0.2.0/24", customerPeer)

	var sink bytes.Buffer
	prev := configLogger
	configLogger = func() *slog.Logger {
		return slog.New(slog.NewTextHandler(&sink, &slog.HandlerOptions{Level: slog.LevelError}))
	}
	t.Cleanup(func() { configLogger = prev })

	peers, dynGroups, err := buildPeerPopulations(parsedTree(t, cfg))
	require.NoError(t, err)
	require.Len(t, peers, 1)
	assert.Equal(t, "healthy", peers[0].Name)
	require.Len(t, dynGroups, 1, "the group whose range holds the peer must not run")
	assert.Equal(t, "other-dyn", dynGroups[0].GroupName)

	logged := sink.String()
	assert.Contains(t, logged, "code="+CodeDoctorBGPPeerInDynamicRange)
	assert.Contains(t, logged, `peer="bgp peer customer"`)
	assert.Contains(t, logged, "address=192.0.2.10")
	assert.Contains(t, logged, `group="bgp group ix"`)
	assert.Contains(t, logged, "range=192.0.2.0/24")
	assert.Contains(t, logged, `fix="delete bgp peer customer"`)

	infraResolved, err := resolveBGPTreeForInfra(parsedTree(t, cfg))
	require.NoError(t, err)
	assert.NotContains(t, infraResolved, peersInRangesKey)

	findings := doctorCheckBGPPeerInDynamicRange(diagnosticContext(parsedTree(t, cfg)))
	require.Len(t, findings, 1)
	assert.Equal(t, CodeDoctorBGPPeerInDynamicRange, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityError, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "bgp peer customer has the address 192.0.2.10")
	assert.Contains(t, findings[0].Message, "`ze start` refuses the configuration")
	requireFixIsCommand(t, findings[0].Fix)
	assert.Empty(t, doctorCheckBGPPeerConfig(diagnosticContext(parsedTree(t, cfg))))
	assert.NotNil(t, diagnostic.Lookup(CodeDoctorBGPPeerInDynamicRange))

	fixed := peerInRangeConfig("", "", "198.51.100.0/24", customerPeer)
	assert.Empty(t, doctorCheckBGPPeerInDynamicRange(diagnosticContext(parsedTree(t, fixed))))
}
