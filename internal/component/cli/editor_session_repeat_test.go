package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// twinPeerConfig holds a deactivated peer and an active peer written under one
// name, the deactivated one first. The tree stores the active peer under the
// generated key `edge#1`, a spelling the peer name's pattern refuses.
const twinPeerConfig = `bgp {
  router-id 1.2.3.4;
  session {
    asn {
      local 65000
    }
  }
  inactive: peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 90; }
  }
  peer edge {
    connection {
      remote {
        ip 192.0.2.1
      }
    }
    session {
      asn {
        remote 65002
      }
    }
    timer { receive-hold-time 90; }
  }
}
`

// TestSessionSetReachesARepeatOnATypedKey edits, in a session, the active
// peer of a deactivated and active pair written under one name, then commits.
//
// VALIDATES: a session `set` addressed by the repeat's storage key is taken;
// the change file opens the entry with its record line and reads back for the
// next edit; the commit keeps both peers, each with its own activation and
// values, and the edit lands on the active one.
// PREVENTS: the edit refused because the peer name's pattern refuses the
// generated key; a change file the next edit cannot read; a commit that
// merges the two peers into one deactivated peer.
func TestSessionSetReachesARepeatOnATypedKey(t *testing.T) {
	configPath := writeTestConfig(t, twinPeerConfig)
	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup
	session := NewEditSession("thomas", "ssh")
	ed.SetSession(session)
	require.Equal(t, "edge", ed.tree.GetContainer("bgp").ListEntryKey("peer", "edge#1"),
		"the active peer is stored under a generated key")

	timer := []string{"bgp", "peer", "edge#1", "timer"}
	require.NoError(t, ed.SetValue(timer, "receive-hold-time", "180"))
	changeData, err := store.ReadFile(ChangePath(configPath, session.User))
	require.NoError(t, err)
	assert.Contains(t, string(changeData), "set bgp peer \"edge#1\" !list-key edge\n",
		"the change file opens the repeat with its record line:\n%s", changeData)

	// The second edit reads the change file the first one wrote.
	require.NoError(t, ed.SetValue(timer, "receive-hold-time", "240"))

	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)

	committed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer committed.Close() //nolint:errcheck,gosec // Best effort cleanup
	bgp := committed.tree.GetContainer("bgp")
	peers := bgp.GetListOrdered("peer")
	require.Len(t, peers, 2, "the commit keeps both peers")
	assert.Equal(t, "edge", bgp.ListEntryKey("peer", peers[0].Key))
	assert.Equal(t, "edge", bgp.ListEntryKey("peer", peers[1].Key))
	assert.True(t, peers[0].Value.IsInactive(), "the peer written first stays deactivated")
	assert.False(t, peers[1].Value.IsInactive(), "the peer written second stays active")

	deactivated := []string{"bgp", "peer", peers[0].Key}
	active := []string{"bgp", "peer", peers[1].Key}
	valueAt := func(entry []string, leaf ...string) string {
		return getValueAtPath(committed.tree, committed.schema, append(append([]string{}, entry...), leaf...))
	}
	assert.Equal(t, "65001", valueAt(deactivated, "session", "asn", "remote"))
	assert.Equal(t, "90", valueAt(deactivated, "timer", "receive-hold-time"), "the deactivated peer is unchanged")
	assert.Equal(t, "65002", valueAt(active, "session", "asn", "remote"))
	assert.Equal(t, "240", valueAt(active, "timer", "receive-hold-time"), "the edit lands on the active peer")
}
