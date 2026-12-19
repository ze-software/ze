// Design: docs/architecture/bgp/filter-irr.md -- test plugins and UPDATEs of named sessions
package filter_irr

import (
	"encoding/json"
	"net/netip"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// testPeerName is the configured peer of AS 65001 in irrConfigFor, irrSection
// and storedPlugin.
const testPeerName = "10.0.0.1"

// enrolledASN is the one list the peers of an AS number enforce in a test plugin
// built without a config, under the plugin named alone. asSet empty is a set
// PeeringDB has not been asked for.
type enrolledASN struct {
	asSet       string
	list        *irrPrefixList
	pointer     store.Pointer
	checkedAt   time.Time
	refreshedAt time.Time
	v4Count     int
	v6Count     int
	readErr     string
	peerAddrs   []string
	// unfiltered: the peers state asSet and no chain of theirs names the filter.
	unfiltered bool
}

// enforcing builds a plugin whose config and lists are the ones given, and
// publishes them as handleConfigure and apply do.
func enforcing(byASN map[uint32]enrolledASN) *irrPlugin {
	cfg := &irrConfig{}
	datasets := make(map[datasetRef]*datasetState)
	for number := range byASN {
		enrolled := byASN[number]
		policy := irrPolicy{reference: filterDefault, selected: selectionDiscovered}
		if enrolled.asSet != "" {
			policy = irrPolicy{reference: filterDefault, selected: selectionPeer, asSet: setRef(enrolled.asSet).asSet}
		}
		if enrolled.unfiltered {
			policy.reference = ""
		}
		names := enrolled.peerAddrs
		if len(names) == 0 {
			names = []string{testPeerOf(number)}
		}
		for _, name := range names {
			peer := peerIRRConfig{PeerAddr: name, RemoteASN: number, Policies: []irrPolicy{policy}}
			if address, err := netip.ParseAddr(name); err == nil {
				peer.RemoteIP = address
			}
			if name == testPeerName {
				peer.RemoteIP = netip.MustParseAddr(readmitTestPeer)
			}
			cfg.Peers = append(cfg.Peers, peer)
		}
		st := newDatasetState(policy.dataset(number))
		st.readErr = enrolled.readErr
		st.storedCopy = storedCopy{
			list: enrolled.list, pointer: enrolled.pointer,
			checkedAt: enrolled.checkedAt, refreshedAt: enrolled.refreshedAt,
			v4Count: enrolled.v4Count, v6Count: enrolled.v6Count,
		}
		datasets[st.ref] = st
	}
	plug := &irrPlugin{config: cfg, datasets: datasets}
	plug.publishLocked()
	return plug
}

func testPeerOf(number uint32) string {
	if number == boundASN {
		return testPeerName
	}
	return "peer-" + strconv.FormatUint(uint64(number), 10)
}

// firstPeerOf is the first configured peer of an AS number, nil when there is
// none.
func firstPeerOf(plug *irrPlugin, number uint32) *peerIRRConfig {
	if plug.config == nil {
		return nil
	}
	for i := range plug.config.Peers {
		if plug.config.Peers[i].RemoteASN == number {
			return &plug.config.Peers[i]
		}
	}
	return nil
}

// stateOf is the list the first peer of AS 65001 enforces under its first
// policy, nil when it has none. It takes no lock: some callers hold plug.mu.
func stateOf(plug *irrPlugin) *datasetState {
	peer := firstPeerOf(plug, boundASN)
	if peer == nil {
		return nil
	}
	if len(peer.Policies) == 0 {
		return nil
	}
	return plug.stateOfLocked(peer.Policies[0], boundASN)
}

// publishedFor is what the evaluator reads for the first peer of an AS number,
// and whether the snapshot knows the session at all.
func publishedFor(plug *irrPlugin, number uint32) (snapshotList, bool) {
	peer := firstPeerOf(plug, number)
	if peer == nil {
		return snapshotList{}, false
	}
	policies := plug.snapshot.Load().policies(session{name: peer.PeerAddr}, number)
	if len(policies) == 0 {
		return snapshotList{}, false
	}
	return policies[0].stored, true
}

// withSession puts the two session fields in front of an UPDATE's route fields,
// as the engine sends them. A peer in no group has no peer-group field.
func withSession(name, group string, fields []byte) []byte {
	quote := func(text string) []byte {
		quoted, err := json.Marshal(text)
		if err != nil {
			panic("BUG: a string always marshals: " + err.Error())
		}
		return quoted
	}
	out := append([]byte(`{"peer-name":`), quote(name)...)
	if group != "" {
		out = append(append(out, `,"peer-group":`...), quote(group)...)
	}
	if len(fields) <= len("{}") {
		return append(out, '}')
	}
	return append(append(out, ','), fields[1:]...)
}

// fromPeer is in as the engine sends it for the configured peer named, running
// with the AS number given.
func fromPeer(name string, number uint32, in sdk.FilterUpdateInput) *sdk.FilterUpdateInput {
	in.PeerAS = number
	in.Fields = withSession(name, "", in.Fields)
	return &in
}

// fromTestPeer is in as the engine sends it for the peer of AS 65001.
func fromTestPeer(in sdk.FilterUpdateInput) *sdk.FilterUpdateInput {
	return fromPeer(testPeerName, boundASN, in)
}

// verdictFor is the answer the plugin gives the session named, from the address
// and AS number given, for an UPDATE announcing prefix under filter.
func verdictFor(plug *irrPlugin, from session, address string, number uint32, filter, prefix string) sdk.FilterAction {
	return plug.handleFilterUpdate(&sdk.FilterUpdateInput{
		Filter: filter, Direction: "import", Peer: address, PeerAS: number,
		Fields: withSession(from.name, from.group, announceFields(prefix)),
	}).Action
}

// judgeNLRI decodes the route fields and judges them by list, the two steps
// handleFilterUpdate takes with the session lookup between them.
func judgeNLRI(fields []byte, list *irrPrefixList) (routeNLRI, error) {
	decoded, err := decodeFields(fields)
	if err != nil {
		return routeNLRI{}, err
	}
	return decoded.judge(list)
}
