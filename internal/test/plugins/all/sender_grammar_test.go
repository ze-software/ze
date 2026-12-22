// Design: docs/functional-tests.md -- test-only plugins declare the words their senders type
// Related: all.go -- the composition that links each test plugin's YANG

package all_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	_ "github.com/ze-software/ze/internal/component/config/yang" // Registers the model's argument definitions every route judges against.
)

// senderLine is one command line a functional fixture sends to a test-only
// plugin: the command the plugin registers, and the words typed after it.
type senderLine struct {
	path  string
	words []string
}

// fakeSenderLines holds one line of each shape the fixtures under
// internal/test/fixture send to fakeredist, fakel2tp, fakeas112 and fakefib.
var fakeSenderLines = []senderLine{
	{"request fakeredist emit", []string{"add", "ipv4/unicast", "10.0.0.1/32"}},
	{"request fakeredist emit", []string{"remove", "ipv4/unicast", "10.0.0.1/32"}},
	{"request fakeredist emit", []string{"add", "ipv4/unicast", "10.0.0.1/32", "192.0.2.1"}},
	{"request fakeredist emit", []string{"add", "ipv6/unicast", "2001:db8::1/128"}},
	{"request fakeredist emit-burst", []string{"500", "add", "ipv4/unicast", "10.0.0.0/32"}},
	{"request fakeredist consume", []string{"fakedest"}},
	{"show fakeredist consumed", []string{"fakeprobe"}},
	{"request fakel2tp emit", []string{"add", "ipv4/unicast", "10.0.0.1/32"}},
	{"request fakel2tp emit", []string{"remove", "ipv4/unicast", "10.0.0.1/32"}},
	{"request fakel2tp emit", []string{"add", "ipv4/multicast", "224.1.1.0/24"}},
	{"request fakel2tp pool address", []string{"id", "1", "pool", "default"}},
	{"request fakel2tp pool pppoe-address", []string{"id", "3", "pool", "gold"}},
	{"request fakel2tp pool prefix", []string{"id", "5", "pool", "gold6"}},
	{"request fakel2tp pool release", []string{"access", "pppoe", "id", "3"}},
	{"request fakel2tp pool release", []string{"access", "l2tp", "id", "3"}},
	{"request fakeas112 emit", []string{"add", "asn", "112"}},
	{"request fakeas112 emit", []string{"del", "asn", "112"}},
	{"request fakeas112 emit", []string{"add", "asn", "112", "community", "nopeer"}},
	{"request fakefib emit", []string{"add", "ipv6/unicast", "2001:db8:100::/48", "tableid", "254", "nexthop", "fc00::1", "srv6-sid", "2001:db8::1"}},
	{"request fakefib emit", []string{"withdraw", "ipv6/unicast", "2001:db8:100::/48", "tableid", "254"}},
	{"request fakefib emit", []string{"add", "ipv4/unicast", "10.0.0.0/24", "nexthop", "192.168.1.1", "tableid", "1001"}},
	{"request fakefib emit", []string{"add", "ipv4/unicast", "198.18.201.0/24", "tableid", "254", "routetype", "blackhole"}},
	{"request fakefib emit", []string{"add", "ipv4/unicast", "198.18.204.0/24", "tableid", "254", "nexthop", "192.0.2.1", "labels", "100,200"}},
}

// TestFakeSenderLinesValidateAtThePluginPath proves every line shape the
// fixtures send to a test-only plugin passes the judgment the dispatcher makes
// on the plugin route (route R9), at the command the plugin registers, and
// that the plugin is forwarded the words exactly as typed.
//
// VALIDATES: each fake's YANG declares, at the path its plugin registers, the
// leaves its handler reads, so no word a fixture types is left over.
// PREVENTS: a test plugin whose model sits at another path, or declares no
// leaf, so the dispatcher refuses every word its fixtures send.
func TestFakeSenderLinesValidateAtThePluginPath(t *testing.T) {
	for _, line := range fakeSenderLines {
		validated, err := command.ValidateModelArgs(line.path, line.words, nil)
		require.NoError(t, err, "%s %q", line.path, line.words)
		assert.Equal(t, line.words, validated.Tokens(), "%s %q", line.path, line.words)
	}
}

// TestFakeSenderLinesRefuseAStrayWord proves a word typed after a fake's
// declared grammar is refused, so the YANG of the fakes is not a pass-through.
//
// VALIDATES: one extra word after each sender line is refused.
// PREVENTS: a rest-of-line leaf or an open leaf that swallows any word, which
// would hide a misspelled fixture line until the plugin answered.
func TestFakeSenderLinesRefuseAStrayWord(t *testing.T) {
	for _, line := range fakeSenderLines {
		words := append(append([]string(nil), line.words...), "stray")
		_, err := command.ValidateModelArgs(line.path, words, nil)
		require.Error(t, err, "%s %q", line.path, words)
	}
}
