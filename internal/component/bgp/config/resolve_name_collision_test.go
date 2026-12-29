// Design: docs/architecture/core-design.md -- 2026-12-01 BGP peer failure ruling and commit retry
// Related: resolve.go -- ResolveBGPTree, peerGroupNameCollisions, CheckRequiredFields, refuseIncompletePeers
// Related: name_collision_doctor.go -- CodeDoctorBGPPeerGroupNameCollision, doctorCheckBGPPeerGroupNameCollision

package bgpconfig

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// TestPeerGroupNameCollisionRefusedOnCommitReloadAndValidate verifies that
// every peer/group name collision shape (standalone peer vs group, peer inside
// same-named group, peer in one group colliding with a later group, and
// standalone peer vs dynamic group) is refused on commit (validatePeersFromTree
// and reloadPeersFromTree), reload (reloadPeersFromTree), and `ze config
// validate` (policyAbsencesFromTree), naming both the peer and the group.
//
// VALIDATES: AC-21b (journal row 2026-08-13 in gate-excludes-part-of-its-population.md).
// PREVENTS: a peer and a group sharing one key in per-peer plugin lookup maps.
func TestPeerGroupNameCollisionRefusedOnCommitReloadAndValidate(t *testing.T) {
	tests := []struct {
		name      string
		cfg       string
		wantPeer  string
		wantGroup string
	}{
		{
			name: "standalone peer collides with static group",
			cfg: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer ix {
		connection { remote { ip 10.0.0.2; } local { ip 10.0.0.1; } }
		session { asn { remote 65002; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	group ix {
		peer member1 {
			connection { remote { ip 10.0.0.3; } local { ip 10.0.0.1; } }
			session { asn { remote 65003; } family { ipv4/unicast { prefix { maximum 1000; } } } }
		}
	}
}
`,
			wantPeer:  "bgp peer ix",
			wantGroup: "bgp group ix",
		},
		{
			name: "grouped peer collides with its own group",
			cfg: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	group ix {
		peer ix {
			connection { remote { ip 10.0.0.2; } local { ip 10.0.0.1; } }
			session { asn { remote 65002; } family { ipv4/unicast { prefix { maximum 1000; } } } }
		}
	}
}
`,
			wantPeer:  "bgp group ix peer ix",
			wantGroup: "bgp group ix",
		},
		{
			name: "grouped peer collides with a group declared later",
			cfg: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	group transit {
		peer ix {
			connection { remote { ip 10.0.0.2; } local { ip 10.0.0.1; } }
			session { asn { remote 65002; } family { ipv4/unicast { prefix { maximum 1000; } } } }
		}
	}
	group ix {
		peer other {
			connection { remote { ip 10.0.0.3; } local { ip 10.0.0.1; } }
			session { asn { remote 65003; } family { ipv4/unicast { prefix { maximum 1000; } } } }
		}
	}
}
`,
			wantPeer:  "bgp group transit peer ix",
			wantGroup: "bgp group ix",
		},
		{
			name: "standalone peer collides with dynamic group",
			cfg: `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer ix {
		connection { remote { ip 10.0.0.2; } local { ip 10.0.0.1; } }
		session { asn { remote 65002; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	group ix {
		connection {
			remote { ip dynamic; connect false; range 10.1.0.0/24; }
			local { ip 10.0.0.1; accept true; }
		}
		session { family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
}
`,
			wantPeer:  "bgp peer ix",
			wantGroup: "bgp group ix",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validatePeersFromTree(parsedTree(t, tt.cfg))
			require.Error(t, err, "validatePeersFromTree must refuse peer/group name collision")
			assert.Contains(t, err.Error(), tt.wantPeer)
			assert.Contains(t, err.Error(), tt.wantGroup)

			_, err = policyAbsencesFromTree(parsedTree(t, tt.cfg))
			require.Error(t, err, "policyAbsencesFromTree (ze config validate) must refuse peer/group name collision")
			assert.Contains(t, err.Error(), tt.wantPeer)
			assert.Contains(t, err.Error(), tt.wantGroup)

			_, _, _, err = reloadPeersFromTree(parsedTree(t, tt.cfg), false)
			require.Error(t, err, "reloadPeersFromTree (commit/reload) must refuse peer/group name collision")
			assert.Contains(t, err.Error(), tt.wantPeer)
			assert.Contains(t, err.Error(), tt.wantGroup)
		})
	}
}

// TestPeerGroupNameCollisionStartupIsolationAndDoctor verifies the 2026-12-01
// BGP peer failure ruling: at `ze start`, a peer/group name collision leaves
// only the colliding peer and colliding dynamic group unstarted while non-
// colliding peers and groups remain in service, logs an Error carrying
// CodeDoctorBGPPeerGroupNameCollision, and reports a `ze doctor` finding under
// that same code without doctor-config-bgp-peer claiming boot refusal.
func TestPeerGroupNameCollisionStartupIsolationAndDoctor(t *testing.T) {
	const cfg = `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer healthy {
		connection { remote { ip 10.0.0.10; } local { ip 10.0.0.1; } }
		session { asn { remote 65010; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	peer ix {
		connection { remote { ip 10.0.0.20; } local { ip 10.0.0.1; } }
		session { asn { remote 65020; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	group ix {
		connection {
			remote { ip dynamic; connect false; range 10.1.0.0/24; }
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
	var sink bytes.Buffer
	prev := configLogger
	configLogger = func() *slog.Logger {
		return slog.New(slog.NewTextHandler(&sink, &slog.HandlerOptions{Level: slog.LevelError}))
	}
	t.Cleanup(func() { configLogger = prev })

	peers, dynGroups, err := buildPeerPopulations(parsedTree(t, cfg))
	require.NoError(t, err, "ze start must not fail on a peer/group name collision")

	require.Len(t, peers, 1, "only non-colliding peers should be built for startup")
	assert.Equal(t, "healthy", peers[0].Name)

	require.Len(t, dynGroups, 1, "only non-colliding dynamic groups should be built for startup")
	assert.Equal(t, "other-dyn", dynGroups[0].GroupName)

	logged := sink.String()
	assert.Contains(t, logged, "level=ERROR")
	assert.Contains(t, logged, "code="+CodeDoctorBGPPeerGroupNameCollision)
	assert.Contains(t, logged, `peer="bgp peer ix"`)
	assert.Contains(t, logged, `group="bgp group ix"`)
	assert.Contains(t, logged, `fix="delete bgp peer ix"`)

	// Infra resolver strips the internal collision carrier key so diff/dump never see it.
	infraResolved, err := resolveBGPTreeForInfra(parsedTree(t, cfg))
	require.NoError(t, err)
	assert.NotContains(t, infraResolved, nameCollisionsKey)

	// Doctor check reports the collision under CodeDoctorBGPPeerGroupNameCollision.
	findings := doctorCheckBGPPeerGroupNameCollision(diagnosticContext(parsedTree(t, cfg)))
	require.Len(t, findings, 1)
	assert.Equal(t, CodeDoctorBGPPeerGroupNameCollision, findings[0].Code)
	assert.Equal(t, diagnostic.SeverityError, findings[0].Severity)
	assert.Contains(t, findings[0].Message, "bgp peer ix")
	assert.Contains(t, findings[0].Message, "bgp group ix")
	requireFixIsCommand(t, findings[0].Fix)

	// bgp-peer-config must not report "daemon will not start on it" for this isolated fault.
	assert.Empty(t, doctorCheckBGPPeerConfig(diagnosticContext(parsedTree(t, cfg))))

	// Code is registered in the diagnostic registry.
	assert.NotNil(t, diagnostic.Lookup(CodeDoctorBGPPeerGroupNameCollision),
		"doctor code %s must be registered", CodeDoctorBGPPeerGroupNameCollision)
}

// TestPeerGroupNameCollisionCorrectiveCommitRetriesHeldPeer verifies that a
// reactor started with a colliding peer/group keeps only the healthy peer
// running, and an accepted corrective configuration renaming the colliding peer
// passes reloadPeersFromTree with both peers and clears the doctor finding.
func TestPeerGroupNameCollisionCorrectiveCommitRetriesHeldPeer(t *testing.T) {
	const collidingCfg = `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer healthy {
		connection { remote { ip 10.0.0.10; } local { ip 10.0.0.1; } }
		session { asn { remote 65010; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	peer ix {
		connection { remote { ip 10.0.0.20; } local { ip 10.0.0.1; } }
		session { asn { remote 65020; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	group ix {
		connection {
			remote { ip dynamic; connect false; range 10.1.0.0/24; }
			local { ip 10.0.0.1; accept true; }
		}
		session { family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
}
`
	const correctedCfg = `
bgp {
	router-id 1.2.3.4;
	session { asn { local 65001; } }
	peer healthy {
		connection { remote { ip 10.0.0.10; } local { ip 10.0.0.1; } }
		session { asn { remote 65010; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	peer ix-peer {
		connection { remote { ip 10.0.0.20; } local { ip 10.0.0.1; } }
		session { asn { remote 65020; } family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
	group ix {
		connection {
			remote { ip dynamic; connect false; range 10.1.0.0/24; }
			local { ip 10.0.0.1; accept true; }
		}
		session { family { ipv4/unicast { prefix { maximum 1000; } } } }
	}
}
`
	r, err := CreateReactorFromTree(parsedTree(t, collidingCfg), "", "", nil, nil, false)
	require.NoError(t, err, "CreateReactorFromTree must keep Ze in service when one peer/group collides")

	initialPeers := r.Peers()
	require.Len(t, initialPeers, 1, "only healthy peer should be installed at startup")
	assert.Equal(t, "healthy", initialPeers[0].Settings().Name)

	// Corrective commit passes strict reload and restores both peers and the dynamic group.
	reloadedPeers, _, reloadedGroups, err := reloadPeersFromTree(parsedTree(t, correctedCfg), false)
	require.NoError(t, err, "corrective commit renaming colliding peer must succeed")
	require.Len(t, reloadedPeers, 2)
	require.Len(t, reloadedGroups, 1)
	assert.Equal(t, "ix", reloadedGroups[0].GroupName)

	names := []string{reloadedPeers[0].Name, reloadedPeers[1].Name}
	assert.ElementsMatch(t, []string{"healthy", "ix-peer"}, names)
	assert.Empty(t, doctorCheckBGPPeerGroupNameCollision(diagnosticContext(parsedTree(t, correctedCfg))))
}
