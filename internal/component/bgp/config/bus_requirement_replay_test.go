// Design: docs/architecture/api/architecture.md -- peer-up replay requirement over compiled bus filters
// Related: bus_requirement_replay.go -- checkReplayStoreRequirements
package bgpconfig

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// replayStoreConfig is a route server with one client whose bus block is
// clientBus, and the endpoints written in endpoints.
func replayStoreConfig(endpoints, session, clientBus string) string {
	return replayStorePeers(endpoints, session, strings.ReplaceAll(session, "65001", "65002"), clientBus)
}

// replayStorePeers has two peers with a session of their own each. edge1Bus is
// the bus block of edge1.
func replayStorePeers(endpoints, edge1Session, edge2Session, edge1Bus string) string {
	return `
bus { ` + endpoints + ` }
bgp {
    router-id 10.0.0.1;
    session { asn { local 65000; } }
    peer edge1 {
        connection { remote { ip 10.0.0.2; } local { ip 10.0.0.1; } }
        session { ` + edge1Session + ` }
        ` + edge1Bus + `
    }
    peer edge2 {
        connection { remote { ip 10.0.0.3; } local { ip 10.0.0.1; } }
        session { ` + edge2Session + ` }
    }
}`
}

const (
	replayServerEndpoint    = "endpoint rs { internal bgp-rs; } "
	replayReflectorEndpoint = "endpoint rr { internal bgp-rr; } "
	replayStoreEndpoint     = "endpoint store { internal bgp-adj-rib-in; } "
	replayClientSession     = "asn { remote 65001; } rs-client true;"
	replayInternalSession   = "asn { remote 65000; } route-reflector-client true;"
	replayExternalSession   = "asn { remote 65001; }"

	replayClientLacks    = "a new client is not sent them: it comes up without them, or it waits two minutes and is sent no route at all"
	replayStoreKeepsDead = "so without it the store keeps the routes of a session that is down"
)

// replayStoreReceives is the store's endpoint with receive as its receive block.
func replayStoreReceives(receive string) string {
	return "endpoint store { internal bgp-adj-rib-in; receive { " + receive + " } } "
}

// VALIDATES: a bus filter that feeds a source to the owner of peer-up replay and
// keeps it from the store that replay reads is refused, whichever side narrows
// it and for either message, for each session whose UPDATEs the owner's replay
// needs. The refusal names the peer, what goes wrong for that message, and the
// editor lines that fix it and no other line. The editor accepts each line of
// every refusal, entered in the order they are printed, and the configuration
// then loads.
// PREVENTS: a configuration with which a new client is not sent the routes of a
// peer; a fix line that changes nothing, or that the editor or a commit refuses.
func TestReplayStoreRequirementRefuses(t *testing.T) {
	for _, test := range []struct {
		name string
		cfg  string
		why  string
		fix  string
	}{
		{name: "peer's list omits the store",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreEndpoint, replayClientSession, "bus { send { to [ /bus/endpoint/rs ]; } }"),
			why: replayClientLacks,
			fix: "set bgp peer edge1 bus send to /bus/endpoint/store"},
		{name: "peer's list in two statements omits a store loaded as a dependency",
			cfg: replayStoreConfig(replayServerEndpoint, replayClientSession, "bus { send { to /bus/endpoint/rs; to /bus/endpoint/bgp-rib; } }"),
			why: replayClientLacks,
			fix: "set bgp peer edge1 bus send to /bus/endpoint/bgp-adj-rib-in"},
		{name: "list of one message",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreEndpoint, replayClientSession, "bus { send { message bgp:update { to [ /bus/endpoint/rs ]; } } }"),
			why: replayClientLacks,
			fix: "set bgp peer edge1 bus send message bgp:update to /bus/endpoint/store"},
		{name: "state alone",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreEndpoint, replayClientSession, "bus { send { message bgp:state { to [ /bus/endpoint/rs ]; } } }"),
			why: replayStoreKeepsDead,
			fix: "set bgp peer edge1 bus send message bgp:state to /bus/endpoint/store"},
		{name: "store's list omits the peer",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreReceives("from [ /bgp/peer/edge2 ];"), replayClientSession, ""),
			why: replayClientLacks,
			fix: "set bus endpoint store receive from /bgp/peer/edge1"},
		{name: "store's list omits a peer whose own list names the store",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreReceives("from [ /bgp/peer/edge2 ];"), replayClientSession,
				"bus { send { to [ /bus/endpoint/rs /bus/endpoint/store ]; } }"),
			why: replayClientLacks,
			fix: "set bus endpoint store receive from /bgp/peer/edge1"},
		{name: "the peer's own block and the one under bus hold the same list",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreEndpoint+"participant /bgp/peer/edge1 { send { to [ /bus/endpoint/rs ]; } } ",
				replayClientSession, "bus { send { to [ /bus/endpoint/rs ]; } }"),
			why: replayClientLacks,
			fix: "set bgp peer edge1 bus send to /bus/endpoint/store\n" +
				"set bus participant /bgp/peer/edge1 send to /bus/endpoint/store"},
		{name: "store receives no UPDATE",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreReceives("allow [ bgp:state ];"), replayClientSession, ""),
			why: replayClientLacks,
			fix: "set bus endpoint store receive allow bgp:update"},
		{name: "store receives from none",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreReceives("from none;"), replayClientSession, ""),
			why: replayClientLacks,
			fix: "delete bus endpoint store receive from none\n" +
				"set bus endpoint store receive from /bgp/peer/edge1"},
		{name: "store allows none",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreReceives("allow none;"), replayClientSession, ""),
			why: replayClientLacks,
			fix: "delete bus endpoint store receive allow none\n" +
				"set bus endpoint store receive allow bgp:update\n" +
				"set bus endpoint store receive allow bgp:state"},
		{name: "peer's list holds the store deactivated",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreEndpoint, replayClientSession,
				"bus { send { to [ /bus/endpoint/rs inactive:/bus/endpoint/store ]; } }"),
			why: replayClientLacks,
			fix: "activate bgp peer edge1 bus send to /bus/endpoint/store"},
		{name: "list of one message holds the store deactivated",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreEndpoint, replayClientSession,
				"bus { send { message bgp:update { to [ /bus/endpoint/rs inactive:/bus/endpoint/store ]; } } }"),
			why: replayClientLacks,
			fix: "activate bgp peer edge1 bus send message bgp:update to /bus/endpoint/store"},
		{name: "store's list holds UPDATE deactivated, which cuts both peers",
			cfg: replayStoreConfig(replayServerEndpoint+replayStoreReceives("allow [ bgp:state inactive:bgp:update ];"), replayClientSession, ""),
			why: replayClientLacks,
			fix: "activate bus endpoint store receive allow bgp:update"},
		{name: "route reflector",
			cfg: replayStoreConfig(replayReflectorEndpoint, replayInternalSession, "bus { send { to [ /bus/endpoint/rr /bus/endpoint/bgp-rib ]; } }"),
			why: replayClientLacks,
			fix: "set bgp peer edge1 bus send to /bus/endpoint/bgp-adj-rib-in"},
		{name: "external source of a route reflector",
			cfg: replayStorePeers(replayReflectorEndpoint, replayExternalSession, replayInternalSession,
				"bus { send { to [ /bus/endpoint/rr /bus/endpoint/bgp-rib ]; } }"),
			why: replayClientLacks,
			fix: "set bgp peer edge1 bus send to /bus/endpoint/bgp-adj-rib-in"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := config.LoadConfig(test.cfg, "", nil)
			require.Error(t, err)
			var refusal *opererr.Error
			require.ErrorAs(t, err, &refusal)
			require.Contains(t, err.Error(), `feature peer-up replay: peer "edge1" (/bgp/peer/edge1) delivers bgp:update to`)
			require.Contains(t, refusal.Why(), test.why)
			require.Equal(t, test.fix, refusal.Fix())
			requireReplayFixLoads(t, test.cfg, err)
		})
	}
}

// requireReplayFixLoads opens cfg in the config editor, enters every editor line
// of refused in the order they are printed, and requires the editor to accept
// each one and the result to load. A refusal names one peer, so a list that cuts
// both peers prints the lines of two refusals. So does a list of one message that
// names the route server alone: it cuts the store and the selected-route owner.
func requireReplayFixLoads(t *testing.T, cfg string, refused error) {
	t.Helper()
	editor, err := cli.NewEditorFromContent([]byte(cfg), "-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, editor.Close()) })
	entered := 0
	for line := range strings.SplitSeq(refused.Error(), "\n") {
		verb, words, _ := strings.Cut(strings.TrimPrefix(line, "fix: "), " ")
		if !slices.Contains([]string{"set", "delete", "activate"}, verb) {
			continue // What went wrong and why.
		}
		path, err := config.ParseEditPath(words)
		require.NoError(t, err, line)
		require.Greater(t, len(path), 2, line)
		switch verb {
		case "set":
			value, leaf := len(path)-1, len(path)-2
			require.NoError(t, editor.SetValue(path[:leaf], path[leaf], path[value]), line)
		case "delete":
			require.NoError(t, editor.DeleteByPath(path), line)
		case "activate":
			_, err = editor.ApplyActivation(path, true)
			require.NoError(t, err, line)
		}
		entered++
	}
	require.Positive(t, entered, "the refusal prints no editor line: %v", refused)
	_, err = config.LoadConfig(editor.WorkingContent(), "", nil)
	require.NoError(t, err, editor.WorkingContent())
}

// VALIDATES: a source fed to the store as well, or whose UPDATEs reach neither,
// or whose UPDATEs no owner's replay needs, loads. So does one whose owner
// replays to no configured session: a route reflector with external peers alone
// has no client to replay to. bgp-rs claims the bgp config root, so it is a participant of
// each configuration here. A route-server client has to feed bgp-rs its
// bgp:state, because bgp-rs serves a step of its export chain, so the row that
// feeds neither keeps the UPDATEs alone from both.
// PREVENTS: the requirement refusing a configuration that works.
func TestReplayStoreRequirementAccepts(t *testing.T) {
	for _, test := range []struct{ name, cfg string }{
		{name: "nothing narrowed", cfg: replayStoreConfig(replayServerEndpoint, replayClientSession, "")},
		{name: "list holds both", cfg: replayStoreConfig(replayServerEndpoint+replayStoreEndpoint, replayClientSession,
			"bus { send { to [ /bus/endpoint/rs /bus/endpoint/store ]; } }")},
		{name: "fix applied to a store loaded as a dependency", cfg: replayStoreConfig(replayServerEndpoint, replayClientSession,
			"bus { send { to [ /bus/endpoint/rs /bus/endpoint/bgp-rib /bus/endpoint/bgp-adj-rib-in ]; } }")},
		{name: "UPDATEs fed to neither", cfg: replayStoreConfig(replayServerEndpoint+replayStoreEndpoint, replayClientSession,
			"bus { send { to [ /bus/endpoint/rs /bus/endpoint/bgp-rib ]; message bgp:update { to [ /bus/endpoint/bgp-rib ]; } } }")},
		{name: "not a client of the route server", cfg: replayStorePeers(replayServerEndpoint+replayStoreEndpoint,
			replayExternalSession, strings.ReplaceAll(replayClientSession, "65001", "65002"), "bus { send { to [ /bus/endpoint/rs ]; } }")},
		{name: "route reflector with no internal peer", cfg: replayStoreConfig(replayReflectorEndpoint, replayExternalSession,
			"bus { send { to [ /bus/endpoint/rr /bus/endpoint/bgp-rib ]; } }")},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := config.LoadConfig(test.cfg, "", nil)
			require.NoError(t, err)
		})
	}
}
