// Design: docs/architecture/cli/error-surface.md -- the operator error
// Related: resolve.go -- refuseIncompletePeers, requiredFieldGap.fix

package bgpconfig

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestRefusedIncompletePeerHasItsCommand refuses a grouped peer with no remote AS in
// the default instance and in a named one.
//
// VALIDATES: the refusal is an operator error whose fix is typed from the root.
// PREVENTS: "incomplete peer definition: paris:session/asn/remote" and nothing to do.
func TestRefusedIncompletePeerHasItsCommand(t *testing.T) {
	tree := map[string]any{"peer": map[string]any{"paris": map[string]any{
		"group-name": "transit",
		"connection": map[string]any{"remote": map[string]any{"ip": "192.0.2.3"}},
		"session":    map[string]any{"asn": map[string]any{"local": "65000"}},
	}}}
	for instance, fix := range map[string]string{
		"":    "set bgp group transit peer paris session asn remote <value>",
		"red": "set network instance red bgp group transit peer paris session asn remote <value>",
	} {
		err := refuseIncompletePeers(testSchema(t), tree, config.BGPOperatorPath(instance))
		refusal, ok := errors.AsType[*opererr.Error](err)
		require.True(t, ok, "%v", err)
		assert.Contains(t, refusal.Problem(), "paris:session/asn/remote")
		assert.Equal(t, fix, refusal.Fix())
	}
}

// TestSkippedPeerLogNamesTheInstance starts with an incomplete peer in network
// instance red.
//
// VALIDATES: the command in the log starts from the instance.
// PREVENTS: a command that makes a peer in the default instance.
func TestSkippedPeerLogNamesTheInstance(t *testing.T) {
	var sink bytes.Buffer
	prev := configLogger
	configLogger = func() *slog.Logger { return slog.New(slog.NewTextHandler(&sink, nil)) }
	t.Cleanup(func() { configLogger = prev })

	_, _, _, err := buildPeerPopulationsCollectedInInstance(parsedTree(t, onePeerConfig("", "")), "red", nil)
	require.NoError(t, err)
	assert.Contains(t, sink.String(), `fix="set network instance red bgp peer peer1 session asn remote <value>"`)
}

// TestRunningConfigurationKeepsItsIncompletePeerDown loads a configuration with an
// incomplete peer beside a complete one, as a candidate and as one ze ran, through each
// loader of the reactor.
//
// VALIDATES: the candidate is refused, and the running one gives the complete peer.
// PREVENTS: `ze start` that ends, because the rebuild of the peers at startup refuses
// what the start left down.
func TestRunningConfigurationKeepsItsIncompletePeerDown(t *testing.T) {
	const rest = "connection { local ip 192.0.2.1; remote ip %s; } session { family { ipv4/unicast { prefix { maximum 1000; } } } }"
	text := "bgp { router-id 192.0.2.1; session { asn { local 65000; } } " +
		"peer paris { " + fmt.Sprintf(rest, "192.0.2.3") + " } " +
		"peer london { " + fmt.Sprintf(rest, "192.0.2.4") + " session { asn { remote 65020; } } } }"
	whole := parsedTree(t, text).ToRunningMap()
	bgp, ok := whole["bgp"].(map[string]any)
	require.True(t, ok)
	path := filepath.Join(t.TempDir(), "router.conf")
	require.NoError(t, os.WriteFile(path, []byte(text), 0o600))
	file := newReloadFileStore(t, path)
	for name, load := range map[string]func(ran func() bool) ([]*reactor.PeerSettings, error){
		"tree": func(ran func() bool) ([]*reactor.PeerSettings, error) {
			peers, _, _, err := createTreeReloadFunc(ran)(whole)
			return peers, err
		},
		"instance tree": func(ran func() bool) ([]*reactor.PeerSettings, error) {
			peers, _, _, _, err := createInstanceTreeReloadFunc(ran)("red", bgp, nil)
			return peers, err
		},
		"file": func(ran func() bool) ([]*reactor.PeerSettings, error) {
			peers, _, _, err := createReloadFunc(file, nil, ran)(path)
			return peers, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(aCandidate)
			require.ErrorContains(t, err, "incomplete peer definition")
			peers, err := load(func() bool { return true })
			require.NoError(t, err)
			require.Len(t, peers, 1)
			assert.Equal(t, "london", peers[0].Name)
		})
	}
}

// aCandidate says that ze never ran the configuration being loaded.
func aCandidate() bool { return false }
