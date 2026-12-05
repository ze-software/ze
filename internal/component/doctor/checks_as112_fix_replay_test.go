// Detail: checks_as112_coordination.go -- the fix lines of the AS112 checks

package doctor

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	// The doctor package walks the tree generically and imports no BGP schema
	// in production, so without this import the fixture below does not parse.
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
)

// as112RepeatedUpdates holds one peer with two update blocks written with no
// name, each announcing an AS112 covering prefix with no watchdog marker. The
// tree stores the second block under a generated key.
const as112RepeatedUpdates = `
bgp {
	router-id 10.0.0.1
	peer peer1 {
		connection {
			local {
				ip auto
			}
			remote {
				ip 127.0.0.1
			}
		}
		session {
			asn {
				local 65001
				remote 65002
			}
		}
		update {
			attribute {
				origin igp
			}
			nlri {
				ipv4/unicast add 192.175.48.0/24
			}
		}
		update {
			attribute {
				origin igp
			}
			nlri {
				ipv4/unicast add 192.31.196.0/24
			}
		}
	}
}
`

// TestAS112WatchdogFixReplaysOntoItsBlock replays the fix line the watchdog
// check gives for the second of two unnamed update blocks through the set
// parser, against the real schema.
//
// VALIDATES: the fix line parses after the set form of the config and sets
// the watchdog marker on the block it was given for, the second, leaving the
// first as it was; the check then reports the first block alone, with its
// own fix unchanged.
// PREVENTS: a fix asserted only as a string, which reads right and lands on
// another block or does not parse (the generated key of the second block is
// the only word that reaches it).
func TestAS112WatchdogFixReplaysOntoItsBlock(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	tree, err := config.NewParser(schema).Parse(as112RepeatedUpdates)
	require.NoError(t, err, "fixture config must parse")

	diags := checkAS112WatchdogWithdraw(tree)
	require.Len(t, diags, 2, "both blocks lack the marker")
	fix := diags[1].Fix
	require.True(t, strings.HasPrefix(fix, "set bgp peer peer1 update "), fix)

	text := config.SerializeSet(tree, schema) + fix + "\n"
	replayed, err := config.NewSetParser(schema).Parse(text)
	require.NoError(t, err, "the fix line does not parse:\n%s", text)

	peer := replayed.GetContainer("bgp").GetList("peer")["peer1"]
	require.NotNil(t, peer, "peer1:\n%s", text)
	updates := peer.GetListOrdered("update")
	require.Len(t, updates, 2, "the fix adds no block:\n%s", text)
	assert.False(t, updateHasWatchdogWithdraw(updates[0].Value), "the first block is unchanged")
	assert.True(t, updateHasWatchdogWithdraw(updates[1].Value), "the fix lands on the second block")

	remaining := checkAS112WatchdogWithdraw(replayed)
	require.Len(t, remaining, 1, "the first block still lacks the marker")
	assert.Equal(t, diags[0].Fix, remaining[0].Fix)
}
