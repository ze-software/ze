package fixture

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	lsVPNTestUp       = `{ "type": "state", "neighbor": { "state": "up" } }`
	lsVPNTestDown     = `{ "type": "state", "neighbor": { "state": "down" } }`
	lsVPNTestNodeHead = `{ "ls-nlri-type": "bgpls-node", "l3-routing-topology": 256, "protocol-id": 3, `
	lsVPNTestFirst    = lsVPNTestNodeHead + `"node-descriptors": [ { "autonomous-system": 65001 }, { "router-id": "192.0.2.9" } ], "route-distinguisher": "65001:7" }`
	lsVPNTestSecond   = lsVPNTestNodeHead + `"node-descriptors": { "autonomous-system": 65001, "router-id": "192.0.2.10" }, "rd": "65001:8" }`
)

// lsVPNTestUpdate answers an UPDATE event around one announce or withdraw block.
func lsVPNTestUpdate(block string) string {
	return `{ "type": "update", "neighbor": { "message": { "update": { ` + block + ` } } } }`
}

// lsVPNTestEvents is one whole accepted session, one event a line.
func lsVPNTestEvents() []string {
	return []string{
		lsVPNTestUp,
		lsVPNTestUpdate(`"announce": { "bgp-ls bgp-ls-vpn": { "127.0.0.4": [ ` + lsVPNTestFirst + ` ] } }`),
		lsVPNTestUpdate(`"announce": { "bgp-ls bgp-ls": { "2001:db8::fe": [ ` + lsVPNTestSecond + ` ] } }`),
		lsVPNTestUpdate(`"announce": { "ipv4 unicast": { "127.0.0.4": [ { "nlri": "10.88.0.0/24" } ] } }`),
		lsVPNTestUpdate(`"withdraw": { "bgp-ls bgp-ls-vpn": [ ` + lsVPNTestFirst + ` ] }`),
		lsVPNTestUpdate(`"announce": { "ipv4 unicast": { "127.0.0.4": [ "10.88.1.0/24" ] } }`),
	}
}

// TestLSVPNReader drives the helper over a fixed stream of ExaBGP events.
//
// VALIDATES: the verdict and the shutdown come only once every announcement, the
// withdrawal and both control routes were decoded, and the first node is
// confirmed once. Both shapes ExaBGP writes for a node and a route are read.
// PREVENTS: a session that ends early, a node under another next hop, route
// distinguisher or router, and an unreadable line passing as a decoded one.
func TestLSVPNReader(t *testing.T) {
	run := func(t *testing.T, events []string) (written, report, upFile string, err error) {
		t.Helper()
		var output, errorsOut bytes.Buffer
		path := filepath.Join(t.TempDir(), "exabgp.up")
		err = runLSVPNReader(t.Context(), path, strings.NewReader(strings.Join(events, "\n")+"\n"), &output, &errorsOut)
		return output.String(), errorsOut.String(), path, err
	}

	t.Run("complete", func(t *testing.T) {
		events := append([]string{"done", ""}, lsVPNTestEvents()...)
		// The first node again: it must not be confirmed twice. A down after the
		// shutdown is the shutdown.
		events = append(events[:4], append([]string{events[3]}, events[4:]...)...)
		events = append(events, lsVPNTestDown)
		written, report, upFile, err := run(t, events)
		require.NoError(t, err)
		assert.Equal(t, lsVPNConfirm+"\nshutdown\n", written)
		assert.Contains(t, report, "OK: exabgp decoded ls72 ipv4=127.0.0.4 ipv6=2001:db8::fe withdraw=65001:7 control=10.88.1.0/24\n")
		content, err := os.ReadFile(upFile)
		require.NoError(t, err)
		assert.Equal(t, "up\n", string(content))
	})

	for index, event := range lsVPNTestEvents() {
		if index == 0 {
			continue
		}
		t.Run("without "+event, func(t *testing.T) {
			events := lsVPNTestEvents()
			written, report, _, err := run(t, append(events[:index:index], events[index+1:]...))
			require.ErrorContains(t, err, "the events ended")
			assert.NotContains(t, report, "OK:")
			assert.NotContains(t, written, "shutdown")
		})
	}

	for _, tc := range []struct{ name, before, after string }{
		{"next hop of the first node", `"127.0.0.4": [ { "ls-nlri-type"`, `"127.0.0.1": [ { "ls-nlri-type"`},
		{"next hop of the second node", "2001:db8::fe", "2001:db8::ff"},
		{"route distinguisher", `"65001:8"`, `"65001:9"`},
		{"router", `"192.0.2.10"`, `"192.0.2.11"`},
		{"system", `"autonomous-system": 65001, "router-id": "192.0.2.10"`, `"autonomous-system": 65000, "router-id": "192.0.2.10"`},
		{"control route", `"10.88.1.0/24"`, `"10.88.2.0/24"`},
	} {
		t.Run("other "+tc.name, func(t *testing.T) {
			stream := strings.Join(lsVPNTestEvents(), "\n")
			require.Contains(t, stream, tc.before)
			_, _, _, err := run(t, strings.Split(strings.Replace(stream, tc.before, tc.after, 1), "\n"))
			require.ErrorContains(t, err, "the events ended")
		})
	}

	t.Run("session down", func(t *testing.T) {
		events := lsVPNTestEvents()
		_, _, _, err := run(t, append(events[:3:3], lsVPNTestDown))
		require.ErrorContains(t, err, "session went down")
	})
	t.Run("no JSON", func(t *testing.T) {
		_, _, _, err := run(t, []string{"neighbor up"})
		require.ErrorContains(t, err, "decode")
	})
	require.ErrorContains(t, lsVPNReaderDriver(t.Context(), nil), lsVPNReaderUsage)
}

// TestPinnedRun pins which ExaBGP starts, and in which environment.
//
// VALIDATES: the installed program gets the tail of the fallback's argv, the
// fallback is taken only with none installed, and neither is a setup error that
// names both. Every ExaBGP setting is replaced and PYTHONPATH is gone.
// PREVENTS: an inherited port or path that starts ExaBGP against another test.
func TestPinnedRun(t *testing.T) {
	fallback := []string{"uv", "run", "--with", "exabgp @ git+https://x/exabgp@c", "exabgp", "server", "exabgp.conf"}
	call, err := parsePinnedRun(append([]string{"1790", "else"}, fallback...))
	require.NoError(t, err)
	assert.Equal(t, pinnedRunCall{port: "1790", fallback: fallback, installed: fallback[4:]}, call)

	for _, tc := range []struct {
		name    string
		onPath  []string
		program string
		argv    []string
	}{
		{"installed", []string{"exabgp", "uv"}, "/bin/exabgp", fallback[4:]},
		{"fetched", []string{"uv"}, "/bin/uv", fallback},
		{"neither", nil, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			program, argv, err := call.choose(func(file string) (string, error) {
				if slices.Contains(tc.onPath, file) {
					return "/bin/" + file, nil
				}
				return "", errors.New("no " + file)
			})
			if tc.program == "" {
				require.ErrorContains(t, err, "SETUP ERROR: install the pinned exabgp or uv")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.program, program)
			assert.Equal(t, tc.argv, argv)
		})
	}

	environ := pinnedRunEnvironment([]string{"HOME=/h", "PATH=/other", "PYTHONPATH=/p", "exabgp_tcp_port=1", "exabgp.api.ack=true"}, "1790")
	assert.ElementsMatch(t, []string{
		"HOME=/h", "PATH=/other", "exabgp_tcp_port=1790", "exabgp_api_cli=false", "exabgp_api_ack=false", "exabgp_api_terminate=true",
		"exabgp_debug_rotate=true", "exabgp_debug_configuration=true", "exabgp_api_socketname=exabgp-lsvpn-1790",
	}, environ)

	for _, tc := range []struct {
		name  string
		args  []string
		cause string
	}{
		{"no fallback", []string{"1790", "else"}, pinnedRunUsage},
		{"no else", []string{"1790", "uv", "exabgp"}, "want else after the port"},
		{"port", []string{"$PORT2", "else", "exabgp"}, "the port"},
		{"another program", []string{"1790", "else", "uv"}, "runs no exabgp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parsePinnedRun(tc.args)
			require.ErrorContains(t, err, tc.cause)
		})
	}
}
