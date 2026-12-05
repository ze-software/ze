package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// repeatedPeerConfig holds peer edge three times: an active peer (hold time
// 90), then two deactivated ones (30, then 60). The tree stores them under
// edge, edge#1 and edge#2, each written edge.
const repeatedPeerConfig = `bgp {
	router-id 1.2.3.4
	session {
		asn {
			local 65000
		}
	}
	peer edge {
		connection {
			remote {
				ip 192.0.2.1
			}
		}
		timer { receive-hold-time 90; }
	}
	inactive: peer edge {
		connection {
			remote {
				ip 192.0.2.1
			}
		}
		timer { receive-hold-time 30; }
	}
	inactive: peer edge {
		connection {
			remote {
				ip 192.0.2.1
			}
		}
		timer { receive-hold-time 60; }
	}
}
`

// peerHoldTimes answers the storage key and hold time of every bgp peer, in
// entry order, as stored.
func peerHoldTimes(t *testing.T, ed *Editor) [][2]string {
	t.Helper()
	bgp := ed.Tree().GetContainer("bgp")
	require.NotNil(t, bgp, "bgp")
	var peers [][2]string
	for _, entry := range bgp.GetListOrdered("peer") {
		hold := ""
		if timer := entry.Value.GetContainer("timer"); timer != nil {
			hold, _ = timer.Get("receive-hold-time")
		}
		peers = append(peers, [2]string{entry.Key, hold})
	}
	return peers
}

// TestDiscardPathRestoresARepeatUnderItsStorageKey checks `discard <path>`
// of one deleted repeat, in the editor without a session.
//
// VALIDATES: each discarded repeat goes back under the storage key it held,
// whatever the order of the discards, so discarding every deleted entry
// gives back the committed list.
// PREVENTS: a discarded repeat restored under the first free key of its
// written key: discarding edge#1 then edge lost the edge#1 peer, and
// discarding edge#2 with edge#1 still deleted put it under edge#1.
func TestDiscardPathRestoresARepeatUnderItsStorageKey(t *testing.T) {
	open := func(t *testing.T) *Editor {
		t.Helper()
		ed, err := NewLooseFileEditor(nil, writeTestConfig(t, repeatedPeerConfig))
		require.NoError(t, err)
		t.Cleanup(func() { ed.Close() }) //nolint:errcheck // test cleanup
		require.Equal(t, [][2]string{{"edge", "90"}, {"edge#1", "30"}, {"edge#2", "60"}}, peerHoldTimes(t, ed))
		return ed
	}
	remove := func(t *testing.T, ed *Editor, keys ...string) {
		t.Helper()
		for _, key := range keys {
			require.NotNil(t, ed.Tree().GetContainer("bgp").RemoveListEntry("peer", key), key)
		}
	}

	t.Run("the repeat first, then the entry written first", func(t *testing.T) {
		ed := open(t)
		remove(t, ed, "edge", "edge#1")
		require.NoError(t, ed.DiscardPath([]string{"bgp", "peer", "edge#1"}))
		require.NoError(t, ed.DiscardPath([]string{"bgp", "peer", "edge"}))
		assert.Equal(t, [][2]string{{"edge", "90"}, {"edge#1", "30"}, {"edge#2", "60"}}, peerHoldTimes(t, ed))
		assert.False(t, ed.Dirty(), "the committed list is back")
	})

	t.Run("the last repeat while the one before it stays deleted", func(t *testing.T) {
		ed := open(t)
		remove(t, ed, "edge#1", "edge#2")
		require.NoError(t, ed.DiscardPath([]string{"bgp", "peer", "edge#2"}))
		assert.Equal(t, [][2]string{{"edge", "90"}, {"edge#2", "60"}}, peerHoldTimes(t, ed))
		bgp := ed.Tree().GetContainer("bgp")
		assert.Equal(t, "edge", bgp.ListEntryKey("peer", "edge#2"))
	})
}

// repeatedSessionConfig holds the BFD session fe80::b on zbl1 twice, the
// first deactivated: stored under `fe80::b interface zbl1` and
// `fe80::b interface zbl1#1`.
const repeatedSessionConfig = `bfd {
	inactive: single-hop-session fe80::b {
		interface zbl1
	}
	single-hop-session fe80::b {
		interface zbl1
	}
}
`

// TestRenameAndCopyOfACompositeRepeatKeepItsKeyLeaves checks rename and copy
// of a repeat in a list keyed by peer and interface.
//
// VALIDATES: the interface carried over is the one the repeat was written
// under; a destination naming that interface is accepted; the moved entry is
// the active one, and its interface leaf is zbl1.
// PREVENTS: `#1` carried into the interface (`fe80::c interface zbl1#1`), and
// `to fe80::c interface zbl1` refused as a change of interface.
func TestRenameAndCopyOfACompositeRepeatKeepItsKeyLeaves(t *testing.T) {
	const repeat = "fe80::b interface zbl1#1"
	for _, verb := range []struct {
		name string
		run  func(ed *Editor, dst []string) error
	}{
		{"rename", func(ed *Editor, dst []string) error {
			return ed.RenameListEntry([]string{"bfd"}, "single-hop-session", repeat, dst)
		}},
		{"copy", func(ed *Editor, dst []string) error {
			return ed.CopyListEntry([]string{"bfd"}, "single-hop-session", repeat, dst)
		}},
	} {
		for _, dst := range [][]string{{"fe80::c"}, {"fe80::c", "interface", "zbl1"}} {
			t.Run(verb.name+" to "+dst[len(dst)-1], func(t *testing.T) {
				ed, err := NewLooseFileEditor(nil, writeTestConfig(t, repeatedSessionConfig))
				require.NoError(t, err)
				defer ed.Close() //nolint:errcheck // test cleanup
				require.Equal(t, []string{"fe80::b interface zbl1", repeat}, sessionKeys(t, ed))

				require.NoError(t, verb.run(ed, dst))
				moved := sessionEntry(t, ed, "fe80::c interface zbl1")
				assert.False(t, moved.IsInactive(), "the active repeat moved")
				value, _ := moved.Get("interface")
				assert.Equal(t, "zbl1", value)
				bfd := ed.Tree().GetContainer("bfd")
				assert.Equal(t, "fe80::c interface zbl1", bfd.ListEntryKey("single-hop-session", "fe80::c interface zbl1"))
			})
		}
	}

	t.Run("a destination changing the interface names the written one in its set line", func(t *testing.T) {
		ed, err := NewLooseFileEditor(nil, writeTestConfig(t, repeatedSessionConfig))
		require.NoError(t, err)
		defer ed.Close() //nolint:errcheck // test cleanup

		err = ed.RenameListEntry([]string{"bfd"}, "single-hop-session", repeat, []string{"fe80::c", "interface", "zbl2"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "interface is part of the key of single-hop-session")
		assert.Contains(t, err.Error(), "set bfd single-hop-session fe80::c interface zbl2")
		assert.Equal(t, []string{"fe80::b interface zbl1", repeat}, sessionKeys(t, ed))
	})

	t.Run("a rename onto the written key the original holds names that key", func(t *testing.T) {
		ed, err := NewLooseFileEditor(nil, writeTestConfig(t, repeatedSessionConfig))
		require.NoError(t, err)
		defer ed.Close() //nolint:errcheck // test cleanup

		err = ed.RenameListEntry([]string{"bfd"}, "single-hop-session", repeat, []string{"fe80::b"})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "fe80::b interface zbl1 already exists in single-hop-session")
	})
}
