// Design: docs/architecture/resolve.md -- the daemon's lookup commands
// Related: resolve.go -- lookupWords and the lookup handlers

package cmd

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/resolve"
	"github.com/ze-software/ze/internal/component/resolve/cache"
	"github.com/ze-software/ze/internal/component/resolve/cymru"
	"github.com/ze-software/ze/internal/component/resolve/irr"

	_ "github.com/ze-software/ze/internal/plugins/resolve-cmd/yang" // The model the dispatcher judges the lines against.
)

// lookupDispatcher answers a dispatcher loaded the way the daemon loads its
// builtins, with r as the resolvers its handlers ask.
func lookupDispatcher(t *testing.T, r *resolve.Resolvers) *plugindispatch.Dispatcher {
	t.Helper()
	saved := resolvers
	SetResolvers(r)
	t.Cleanup(func() { SetResolvers(saved) })
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	d := plugindispatch.NewDispatcher()
	require.NoError(t, plugindispatch.LoadBuiltins(d, yang.WireMethodToPath(loader),
		yang.PathToDescription(loader), yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)))
	return d
}

// irrServer runs a whois server that knows AS-TEST alone and answers its
// address. Every other name is answered with D, "not found".
func irrServer(t *testing.T) string {
	t.Helper()
	var config net.ListenConfig
	listener, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, listener.Close()) })
	answers := map[string]string{
		"!iAS-TEST\n":  "A2\nAS65001 AS65002\nC\n",
		"!a4AS-TEST\n": "A1\n192.0.2.0/24\nC\n",
		"!a6AS-TEST\n": "A1\n2001:db8::/32\nC\n",
	}
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return // The test closed the listener.
			}
			query := make([]byte, 256)
			n, readErr := conn.Read(query)
			answer, known := answers[string(query[:n])]
			if !known {
				answer = "D\n"
			}
			if readErr == nil {
				_, _ = io.WriteString(conn, answer)
			}
			_ = conn.Close()
		}
	}()
	return listener.Addr().String()
}

// TestIRRLookupsTakeAnASSet dispatches both IRR lookups with the AS-SET typed
// bare and after its keyword, against a whois server that knows one AS-SET.
//
// VALIDATES: resolve irr expand and resolve irr prefix declare the AS-SET
// they need, and look up that name in both spellings.
// PREVENTS: the dispatcher refusing the name as a word the command does not
// take, and the keyword itself being looked up.
func TestIRRLookupsTakeAnASSet(t *testing.T) {
	client, err := irr.NewIRR(irrServer(t))
	require.NoError(t, err)
	client.SetSourceAddress("auto")
	d := lookupDispatcher(t, &resolve.Resolvers{IRR: client})
	for _, tc := range []struct {
		command, key string
		want         []string
	}{
		{"resolve irr expand", "members", []string{"65001", "65002"}},
		{"resolve irr prefix", "prefixes", []string{"192.0.2.0/24", "2001:db8::/32"}},
	} {
		for _, words := range []string{" AS-TEST", " as-set AS-TEST"} {
			t.Run(tc.command+words, func(t *testing.T) {
				resp, err := d.Dispatch(&plugindispatch.CommandContext{}, tc.command+words)
				require.NoError(t, err)
				require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
				data, isMap := resp.Data.(plugin.Map)
				require.True(t, isMap, "data is %T", resp.Data)
				assert.Equal(t, tc.want, data[tc.key])
			})
		}
		t.Run(tc.command+" bare", func(t *testing.T) {
			_, err := d.Dispatch(&plugindispatch.CommandContext{}, tc.command)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "as-set")
		})
	}
}

// TestCymruLookupTakesTheASNKeyword dispatches resolve cymru asn-name in both
// spellings and reads the name the DNS query asked for.
//
// VALIDATES: the value after the asn keyword is the AS number looked up.
// PREVENTS: the word asn being read as the AS number and refused.
func TestCymruLookupTakesTheASNKeyword(t *testing.T) {
	var asked []string
	txt := func(_ context.Context, name string) ([]string, error) {
		asked = append(asked, name)
		return nil, nil
	}
	client, err := cymru.New(cymru.KnownZone, txt, cache.New[string](time.Hour))
	require.NoError(t, err)
	d := lookupDispatcher(t, &resolve.Resolvers{Cymru: client})
	for _, line := range []string{"resolve cymru asn-name 65001", "resolve cymru asn-name asn 65001"} {
		resp, err := d.Dispatch(&plugindispatch.CommandContext{}, line)
		require.NoError(t, err, line)
		require.Equal(t, plugin.StatusDone, resp.Status, "%s: %s", line, resp.Error)
	}
	assert.Equal(t, []string{"AS65001.asn.cymru.com.", "AS65001.asn.cymru.com."}, asked)
}

// TestLookupWordsSkipTheKeyword judges each lookup's value in both spellings
// against the model, then reads it as the handlers do.
//
// VALIDATES: every lookup declares one leaf that lookupLeaves names.
// PREVENTS: a lookup whose keyword form asks for the keyword.
func TestLookupWordsSkipTheKeyword(t *testing.T) {
	for _, tc := range []struct{ path, leaf, value string }{
		{"resolve dns a", "hostname", "host.example"},
		{"resolve dns aaaa", "hostname", "host.example"},
		{"resolve dns txt", "hostname", "host.example"},
		{"resolve dns ptr", "ip-address", "192.0.2.1"},
		{"resolve cymru asn-name", "asn", "65001"},
		{"resolve peeringdb max-prefix", "asn", "65001"},
		{"resolve peeringdb as-set", "asn", "65001"},
		{"resolve irr expand", "as-set", "AS-TEST"},
		{"clear irr cache as-set", "as-set", "AS-TEST"},
		{"resolve irr prefix", "as-set", "AS-TEST"},
	} {
		for _, words := range [][]string{{tc.value}, {tc.leaf, tc.value}} {
			validated, err := command.ValidateModelArgs(tc.path, words, nil)
			require.NoError(t, err, "%s %q", tc.path, words)
			assert.Equal(t, []string{tc.value}, lookupWords(validated), "%s %q", tc.path, words)
		}
	}
}

// VALIDATES: the cache and resolver use the same record and type values.
// PREVENTS: looking up or removing the literal keyword hostname.
func TestDNSRecordWords(t *testing.T) {
	for _, path := range []string{"show dns lookup", "clear dns cache record"} {
		for _, words := range [][]string{{"host.example", "type", "AAAA"}, {"type", "AAAA", "hostname", "host.example"}} {
			validated, err := command.ValidateModelArgs(path, words, nil)
			require.NoError(t, err, "%s %q", path, words)
			assert.Equal(t, []string{"host.example", "type", "AAAA"}, recordWords(validated))
		}
	}
}
