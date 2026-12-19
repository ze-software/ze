// Design: docs/architecture/api/architecture.md -- declared dissemination ownership over compiled bus filters
// Related: dissemination.go -- withListFixes
package bgpconfig

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: a bus list that keeps from the selected-route owner a message its
// dissemination role needs is refused with the block that holds the list and the
// editor lines that mend it, whichever side the list is on. The editor accepts
// each line and the configuration then loads.
// PREVENTS: a fix that widens the endpoint's allow list when another list is at
// fault, so that the operator enters it and is refused again.
func TestDisseminationRefusalNamesTheListAtFault(t *testing.T) {
	const (
		destination = `participant "edge1" endpoint "bgp-rib" has incomplete destination grants for dissemination role "bgp-selected-output"`
		source      = `participant "edge1" endpoint "bgp-rib" has incomplete source grants for dissemination role "bgp-selected-output"`
		peerBlock   = "(narrowed by /bgp/peer/edge1 > bus)"
		ribBlock    = "(narrowed by bus > endpoint bgp-rib)"
	)
	for _, test := range []struct {
		name      string
		endpoints string
		edge1Bus  string
		problem   string
		narrowed  string
		fix       string
	}{
		{name: "peer sends one message to none",
			edge1Bus: "bus { send { message bgp:update { to none; } } }",
			problem:  destination, narrowed: peerBlock,
			fix: "delete bgp peer edge1 bus send message bgp:update to none\n" +
				"set bgp peer edge1 bus send message bgp:update to /bus/endpoint/bgp-rib"},
		{name: "peer allows state alone",
			edge1Bus: "bus { send { allow [ bgp:state ]; } }",
			problem:  destination, narrowed: peerBlock,
			fix: "set bgp peer edge1 bus send allow bgp:refresh\n" +
				"set bgp peer edge1 bus send allow bgp:update"},
		{name: "endpoint omits the peer",
			endpoints: "endpoint bgp-rib { internal bgp-rib; receive { from [ /bgp/peer/edge2 ]; } }",
			problem:   destination, narrowed: ribBlock,
			fix: "set bus endpoint bgp-rib receive from /bgp/peer/edge1"},
		{name: "endpoint allows no UPDATE",
			endpoints: "endpoint bgp-rib { internal bgp-rib; receive { allow [ bgp:state bgp:refresh ]; } }",
			problem:   destination, narrowed: ribBlock,
			fix: "set bus endpoint bgp-rib receive allow bgp:update"},
		{name: "source of an endpoint that sends nothing",
			endpoints: "endpoint bgp-rib { internal bgp-rib; send { allow none; } }",
			edge1Bus:  "bus { send { message bgp:state { to none; } } }",
			problem:   source, narrowed: peerBlock,
			fix: "delete bgp peer edge1 bus send message bgp:state to none\n" +
				"set bgp peer edge1 bus send message bgp:state to /bus/endpoint/bgp-rib"},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg := replayStoreConfig(test.endpoints, replayExternalSession, test.edge1Bus)
			_, err := config.LoadConfig(cfg, "", nil)
			require.Error(t, err)
			var refusal *opererr.Error
			require.ErrorAs(t, err, &refusal)
			require.Equal(t, test.problem, refusal.Problem())
			require.Contains(t, refusal.Why(), test.narrowed)
			require.Equal(t, test.fix, refusal.Fix())
			requireReplayFixLoads(t, cfg, err)
		})
	}
}
