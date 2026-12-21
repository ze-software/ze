// Design: docs/architecture/api/commands.md -- request bgp watchdog announce and withdraw grammar
// Overview: server.go -- handlePoolAction, which runs the request read here
// Related: yang/ze-watchdog-cmd.yang -- the leaves the words are bound to

package watchdog

import (
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The leaves of announce and withdraw beside medKeyword, as
// ze-watchdog-cmd.yang declares them.
const (
	watchdogLeafName     = "name"
	watchdogLeafPeer     = "peer"
	watchdogLeafIfExists = "if-exists"
)

// allPeers is the peer selector that names every peer.
const allPeers = "*"

// listedGroupsMax bounds the group names one refusal lists.
const listedGroupsMax = 10

// poolRequest is one announce or withdraw of a watchdog group. An empty peer
// leaves the peer the command was sent for, and a nil med each route's own.
type poolRequest struct {
	name     string
	peer     string
	med      *uint32
	ifExists bool
}

// watchdogCommandPath is the command an action is typed as.
func watchdogCommandPath(announce bool) string {
	if announce {
		return commandRequestWatchdogAnnounce
	}
	return commandRequestWatchdogWithdraw
}

// readPoolRequest reads the words typed after announce or withdraw. The engine
// sends them as typed, so they are bound here by the same model that judged
// them there: a value typed after its keyword is that leaf's, and the bare
// words are the name and then the peer. A word left over is refused.
func readPoolRequest(args []string, announce bool) (poolRequest, error) {
	path := watchdogCommandPath(announce)
	words, err := command.ValidateModelArgs(path, args, nil)
	if err != nil {
		return poolRequest{}, err
	}
	req := poolRequest{ifExists: words.Flag(watchdogLeafIfExists)}
	var named, onPeer bool
	req.name, named = words.Keyed(watchdogLeafName)
	req.peer, onPeer = words.Keyed(watchdogLeafPeer)
	for _, word := range words.PositionalTokens() {
		if !named {
			req.name, named = word, true
			continue
		}
		if !onPeer {
			req.peer, onPeer = word, true
			continue
		}
		return poolRequest{}, opererr.New(path+" does not take "+word,
			"the group and the peer are already given, and a word Ze ignored would hide a mistake",
			path+" "+req.name+" "+watchdogLeafPeer+" "+req.peer)
	}
	if med, given := words.Keyed(medKeyword); given {
		value, err := strconv.ParseUint(med, 10, 32)
		if err != nil {
			return poolRequest{}, opererr.Wrap(err, path+": invalid MED "+med,
				"a MED is a whole number from 0 to 4294967295", path+" "+req.name+" "+medKeyword+" 100")
		}
		override := uint32(value)
		req.med = &override
	}
	return req, nil
}

// answerNoGroup answers a request whose group the selected peers do not carry,
// whether or not another peer does. nothing is the answer that says no route
// moved: a success when the caller asked for one with if-exists. Without it
// the request is refused, a group a reload removed included.
func (s *watchdogServer) answerNoGroup(req *poolRequest, peer string, announce bool, nothing any) (string, any, error) {
	if req.ifExists {
		return statusDone, nothing, nil
	}
	return statusError, nil, s.unknownGroupError(req.name, peer, announce)
}

// unknownGroupError refuses a group that peer does not carry, or that no peer
// carries when peer is allPeers, and names the groups Ze knows.
func (s *watchdogServer) unknownGroupError(name, peer string, announce bool) error {
	path := watchdogCommandPath(announce)
	groups := s.groupNames()
	if peer != allPeers && slices.Contains(groups, name) {
		return opererr.Wrap(ErrWatchdogNotFound, "peer "+peer+" does not carry the watchdog group "+name,
			"another peer carries it, and without a peer the command acts on every peer that does",
			path+" "+name)
	}
	problem := "no watchdog group is named " + name
	if len(groups) == 0 {
		return opererr.Wrap(ErrWatchdogNotFound, problem,
			"no peer configures a group and no process gave one a route, so no route moved",
			"bgp { peer <peer> { update { watchdog { name "+name+"; } } } }")
	}
	fix := path + " <name>"
	if len(groups) == 1 {
		fix = path + " " + groups[0]
	}
	listed := groups[:min(len(groups), listedGroupsMax)]
	var why textbuf.Buffer
	why.Str("the groups are ").Str(textbuf.Join(listed, ", "))
	if len(groups) > len(listed) {
		why.Str(" and ").Int(int64(len(groups) - len(listed))).Str(" more")
	}
	why.Str(", so no route moved")
	return opererr.Wrap(ErrWatchdogNotFound, problem, why.String(), fix)
}

// groupNames answers the name of every group that holds a configured or a
// given route, sorted.
func (s *watchdogServer) groupNames() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var names []string
	for _, pools := range s.peerPools {
		names = append(names, pools.poolNames()...)
	}
	for name, routes := range s.given {
		if len(routes) != 0 {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
