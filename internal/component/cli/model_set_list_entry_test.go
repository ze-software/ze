// Design: docs/guide/config-editor.md -- creating keyed list entries with set.
// Related: model_commands_edit.go -- cmdSet, createListEntry.
// Related: editor_commands.go -- ListEntryCreateTarget, ensureListEntry.

package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	configyang "github.com/ze-software/ze/internal/component/config/yang"

	_ "github.com/ze-software/ze/internal/component/bfd/yang"
	_ "github.com/ze-software/ze/internal/component/iface/yang"
	_ "github.com/ze-software/ze/internal/component/policy/yang"
	_ "github.com/ze-software/ze/internal/plugins/dhcpserver/yang"
	_ "github.com/ze-software/ze/internal/plugins/ospf/yang"
)

// TestSetSingleKeyListEntryCreatesEntry verifies that `set <list> <key>` creates
// entries in single-key and multi-key lists at root, inside an edit context,
// and in both file and session modes, while keeping the key-leaf form working
// (including when the entry name itself matches the key leaf name).
//
// VALIDATES: `set service dhcp-server shared-network LAN subnet 192.168.3.0/24`,
// `set subnet 192.168.4.0/24` inside `edit service dhcp-server shared-network LAN`,
// `set interface ethernet eth9`, `set service dhcp-server shared-network LAN subnet prefix 192.168.5.0/24`,
// `set bfd single-hop-session 203.0.113.9`, `set bfd single-hop-session fe80::b interface eth0`,
// `set bgp peer name my-peer`, and `set bgp peer name name` each create their
// entry and report `created <list> <address>`.
// PREVENTS: single-key and first-key-only multi-key list entries falling through
// to `validateTokenPath` and failing with `<list> is a list — requires a key`
// because `cmdSet` required multi-leaf key pairs (`len(entry.Address.Pairs) > 0`).
func TestSetSingleKeyListEntryCreatesEntry(t *testing.T) {
	for _, user := range []string{"", "alice"} {
		mode := "file"
		if user != "" {
			mode = "session"
		}
		t.Run(mode, func(t *testing.T) {
			m, _, _ := newCommitGrammarModel(t, user)

			res, err := m.dispatchCommand("set service dhcp-server shared-network LAN subnet 192.168.3.0/24")
			require.NoError(t, err)
			assert.Equal(t, "created subnet 192.168.3.0/24", res.statusMessage)

			res, err = m.dispatchCommand("set interface ethernet eth9")
			require.NoError(t, err)
			assert.Equal(t, "created ethernet eth9", res.statusMessage)

			res, err = m.dispatchCommand("set service dhcp-server shared-network LAN subnet prefix 192.168.5.0/24")
			require.NoError(t, err)
			assert.Equal(t, "created subnet 192.168.5.0/24", res.statusMessage)

			res, err = m.dispatchCommand("set bfd single-hop-session 203.0.113.9")
			require.NoError(t, err)
			assert.Equal(t, "created single-hop-session 203.0.113.9", res.statusMessage)

			res, err = m.dispatchCommand("set bfd single-hop-session fe80::b interface eth0")
			require.NoError(t, err)
			assert.Equal(t, "created single-hop-session fe80::b interface eth0", res.statusMessage)

			res, err = m.dispatchCommand("set bgp peer name my-peer")
			require.NoError(t, err)
			assert.Equal(t, "created peer my-peer", res.statusMessage)

			res, err = m.dispatchCommand("set bgp peer name name")
			require.NoError(t, err)
			assert.Equal(t, "created peer name", res.statusMessage)

			m.contextPath = []string{"service", "dhcp-server", "shared-network", "LAN"}
			res, err = m.dispatchCommand("set subnet 192.168.4.0/24")
			require.NoError(t, err)
			assert.Equal(t, "created subnet 192.168.4.0/24", res.statusMessage)

			m.contextPath = nil
			dhcp := m.editor.Tree().GetContainer("service").GetContainer("dhcp-server")
			require.NotNil(t, dhcp)
			lan := dhcp.GetList("shared-network")["LAN"]
			require.NotNil(t, lan)
			subnets := lan.GetList("subnet")
			assert.Contains(t, subnets, "192.168.3.0/24")
			assert.Contains(t, subnets, "192.168.4.0/24")
			assert.Contains(t, subnets, "192.168.5.0/24")

			iface := m.editor.Tree().GetContainer("interface")
			require.NotNil(t, iface)
			assert.Contains(t, iface.GetList("ethernet"), "eth9")

			bfd := m.editor.Tree().GetContainer("bfd")
			require.NotNil(t, bfd)
			sessions := bfd.GetList("single-hop-session")
			assert.Contains(t, sessions, "203.0.113.9")
			require.Contains(t, sessions, "fe80::b interface eth0")
			ifaceLeaf, ok := sessions["fe80::b interface eth0"].Get("interface")
			assert.True(t, ok)
			assert.Equal(t, "eth0", ifaceLeaf)

			bgp := m.editor.Tree().GetContainer("bgp")
			require.NotNil(t, bgp)
			peers := bgp.GetList("peer")
			assert.Contains(t, peers, "my-peer")
			assert.Contains(t, peers, "name")

			saved := m.editor.WorkingContent()
			assert.Contains(t, saved, "subnet 192.168.3.0/24")
			assert.Contains(t, saved, "subnet 192.168.4.0/24")
			assert.Contains(t, saved, "subnet 192.168.5.0/24")
			assert.Contains(t, saved, "ethernet eth9")
			assert.Contains(t, saved, "single-hop-session 203.0.113.9")
			assert.Contains(t, saved, "single-hop-session fe80::b")

			if user != "" {
				assert.NotEmpty(t, m.editor.PendingChanges(m.editor.session.ID))
			}
		})
	}
}

// TestSetSingleKeyListEntryRefusesInvalidKey verifies that an invalid key on
// `set <single-key-list> <bad-key>` is refused cleanly through FramedKeyRefusal
// with the expected fix line and creates nothing.
//
// VALIDATES: `set ospf redistribute bogus` (at root and inside `edit ospf`) and
// `set bgp aggregate not-a-cidr` return typed key refusals whose fix lines
// replace the bad key and leave the candidate untouched.
// PREVENTS: creating entries with invalid keys or returning raw `set failed` errors
// without framed corrections.
func TestSetSingleKeyListEntryRefusesInvalidKey(t *testing.T) {
	cases := []struct {
		name    string
		context string
		line    string
		prefix  string
		fix     string
	}{
		{
			name:   "ospf redistribute at root",
			line:   "set ospf redistribute bogus",
			prefix: `ospf redistribute bogus: "bogus" is not an accepted value`,
			fix:    "set ospf redistribute " + ospfSources,
		},
		{
			name:    "ospf redistribute in context",
			context: "edit ospf",
			line:    "set redistribute bogus",
			prefix:  `ospf redistribute bogus: "bogus" is not an accepted value`,
			fix:     "set redistribute " + ospfSources,
		},
		{
			name:   "aggregate prefix union at root",
			line:   "set bgp aggregate not-a-cidr",
			prefix: `bgp aggregate not-a-cidr: "not-a-cidr" is not an accepted value`,
			fix:    "set bgp aggregate <prefix-ipv4|prefix-ipv6>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := topTestModel(t)
			if tc.context != "" {
				m = enterLine(t, m, "set ospf redistribute source connected")
				require.NoError(t, m.err)
				m = enterLine(t, m, tc.context)
				require.NoError(t, m.err)
			}
			before := m.editor.WorkingContent()
			out, err := refusedLine(t, m, tc.line)
			refusal, ok := errors.AsType[*configyang.ValidationError](err)
			require.True(t, ok, "expected typed key refusal: %v", err)
			assert.Equal(t, configyang.ErrTypeEnum, refusal.Type)
			assert.True(t, strings.HasPrefix(err.Error(), tc.prefix), "got %q", err.Error())
			assert.Equal(t, "fix: "+tc.fix, lastLine(err.Error()))
			assert.NotContains(t, err.Error(), "set failed")
			assert.Equal(t, before, out.editor.WorkingContent(), "refused key must not mutate candidate")
		})
	}
}

// TestCommitRefusesInvalidAddressMemberKey verifies that a malformed key of a
// list keyed by `policy:address-member` is refused by the commit. The type
// admits any member token at entry, because `@group` members are tokens, so
// the reference walk is what judges the spelling.
//
// VALIDATES: `set policy statement sample rule r1 when prefix not-a-cidr` is
// kept in the candidate, `commit now` is blocked naming the member and the
// delete that fixes it, and the stored configuration does not change, in file
// mode and in session mode.
// PREVENTS: a policy match key that is no address reaching the running config
// because entry no longer refuses it.
func TestCommitRefusesInvalidAddressMemberKey(t *testing.T) {
	for _, user := range []string{"", "alice"} {
		mode := "file"
		if user != "" {
			mode = "session"
		}
		t.Run(mode, func(t *testing.T) {
			m, store, configPath := newCommitGrammarModel(t, user)
			before, err := store.ReadFile(configPath)
			require.NoError(t, err)

			_, err = m.dispatchCommand("set policy statement sample rule r1 when prefix not-a-cidr")
			require.NoError(t, err)
			assert.Contains(t, m.editor.WorkingContent(), "not-a-cidr")

			res, err := m.dispatchCommand("commit now")
			require.NoError(t, err)
			assert.Contains(t, res.statusMessage, "commit blocked")
			assert.Contains(t, res.output, `when prefix member "not-a-cidr" is not an IPv4 or IPv6 address or prefix`)
			assert.Contains(t, res.output, "fix: delete policy statement sample rule r1 when prefix not-a-cidr")

			after, err := store.ReadFile(configPath)
			require.NoError(t, err)
			assert.Equal(t, string(before), string(after), "a blocked commit must not change the stored config")
		})
	}
}

// TestSetSingleKeyListEntryRefusesOmittedKeyAndReadOnly verifies that child leaf
// names, bare key-leaf keywords, missing ancestor list keys, and config-false
// lists are refused without creating entries.
//
// VALIDATES: `set bgp peer description`, `set bgp peer name`, `set ospf redistribute source`,
// `set service dhcp-server shared-network subnet 192.168.3.0/24`, and
// `set bgp rib adj-rib-in peer 192.0.2.1` are each refused and create no entry.
// PREVENTS: treating omitted keys or bare key-leaf keywords as list entry keys,
// materializing anonymous ancestor list entries, or writing to config-false lists.
func TestSetSingleKeyListEntryRefusesOmittedKeyAndReadOnly(t *testing.T) {
	cases := []struct {
		name    string
		line    string
		wantErr string
	}{
		{
			name:    "child leaf name with omitted key",
			line:    "set bgp peer description",
			wantErr: "peer is a list — requires a key",
		},
		{
			name:    "key leaf keyword with no value on peer",
			line:    "set bgp peer name",
			wantErr: "peer is a list — requires a key",
		},
		{
			name:    "key leaf keyword with no value on redistribute",
			line:    "set ospf redistribute source",
			wantErr: "redistribute is a list — requires a key",
		},
		{
			name:    "key leaf keyword with no value on multi-key list",
			line:    "set bfd single-hop-session peer",
			wantErr: "single-hop-session is a list — requires a key",
		},
		{
			name:    "omitted ancestor list key",
			line:    "set service dhcp-server shared-network subnet 192.168.3.0/24",
			wantErr: "shared-network is a list — requires a key",
		},
		{
			name:    "read-only config false list",
			line:    "set bgp rib adj-rib-in peer 192.0.2.1",
			wantErr: "read-only (config false)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := topTestModel(t)
			before := m.editor.WorkingContent()
			out, err := refusedLine(t, m, tc.line)
			assert.Contains(t, err.Error(), tc.wantErr)
			assert.Equal(t, before, out.editor.WorkingContent(), "refusal must create nothing")

			if bgp := out.editor.Tree().GetContainer("bgp"); bgp != nil {
				peers := bgp.GetList("peer")
				assert.NotContains(t, peers, "description")
				assert.NotContains(t, peers, "name")
			}
			if bfd := out.editor.Tree().GetContainer("bfd"); bfd != nil {
				assert.NotContains(t, bfd.GetList("single-hop-session"), "peer")
			}
			if svc := out.editor.Tree().GetContainer("service"); svc != nil {
				if dhcp := svc.GetContainer("dhcp-server"); dhcp != nil {
					assert.NotContains(t, dhcp.GetList("shared-network"), config.KeyDefault)
				}
			}
		})
	}
}
