// Design: docs/architecture/bgp/filter-irr.md -- the immutable view the evaluator judges a route by
// Related: filter_irr.go -- handleFilterUpdate reads it
// Related: state.go -- publishLocked builds it
// Related: window.go -- the configurations it holds while a commit applies
// Related: members.go -- the members of listen ranges it holds
// Related: readmit.go -- the re-admission worker reads the lists of a session that holds prefixes

package filter_irr

import (
	"slices"
	"strings"
)

// irrSnapshot is what the filter evaluator reads: one immutable value per
// publish, swapped whole, so a route is judged by one set of configurations and
// one set of lists. The writers of the plugin's config and datasets publish it
// under mu (publishLocked); the evaluator takes no lock and never waits. Every
// method is safe on a nil snapshot, the plugin before its first configure: no
// session is known to it.
type irrSnapshot struct {
	// configs holds each configuration that judges a route, the running one first:
	// one, and more only while a commit applies (window.go).
	configs []configPolicies
	// datasets holds every list, for a listen range's member whose AS number
	// chooses its own.
	datasets map[datasetRef]snapshotList
	// members holds the listen ranges' members the filter follows, so a verdict on
	// one of them records nothing. A mark is the one thing here that is written after
	// the publish, and it is made for that (members.go).
	members map[session]*memberMark
}

// configPolicies is what one configuration enforces.
type configPolicies struct {
	// sessions holds each configured session with an IRR reference, by name.
	// Peer names are unique across the bgp block.
	sessions map[string]snapshotSession
	// groups holds the policies of each listen range's members, by group name.
	groups map[string][]snapshotPolicy
}

// snapshotSession is one configured session: the AS number its configuration
// states, which an UPDATE must carry, and its policies.
type snapshotSession struct {
	asn      uint32
	policies []snapshotPolicy
}

// snapshotPolicy is one reference of a session or a listen range.
type snapshotPolicy struct {
	reference string
	optedOut  bool
	// byMember says the member's AS number names the list
	// (irrSnapshot.datasets), so stored is not set.
	byMember bool
	// ref names the list, and is zero for an opt-out and with byMember.
	ref    datasetRef
	stored snapshotList
}

// snapshotList is a dataset as a verdict reads it.
type snapshotList struct {
	list   *irrPrefixList // nil while no list holds a prefix
	failed bool           // the last read could not use a stored value
}

// session identifies the BGP session a held prefix came from. A configured
// session is its name alone. A listen range's member has its group and the AS
// number of its OPEN too: one address can come back with another AS, and then
// it is another session, judged by another list.
type session struct {
	name  string
	group string
	asn   uint32
}

// newSession is the identity of the session an UPDATE came from, by the
// peer-name and peer-group fields and the AS number of the message header.
func newSession(name, group string, asn uint32) session {
	if !strings.HasPrefix(name, dynamicNamePrefix) {
		return session{name: name}
	}
	return session{name: name, group: group, asn: asn}
}

func (s session) dynamic() bool { return strings.HasPrefix(s.name, dynamicNamePrefix) }

// snapshotOf builds the snapshot of the configurations in judging, the running one
// first, over the lists and the members given. It keeps members, which the caller MUST
// NOT write after.
func snapshotOf(judging []*irrConfig, datasets map[datasetRef]*datasetState, members map[session]*memberMark) *irrSnapshot {
	snap := &irrSnapshot{
		configs:  make([]configPolicies, len(judging)),
		datasets: make(map[datasetRef]snapshotList, len(datasets)),
		members:  members,
	}
	for ref, st := range datasets {
		stored := snapshotList{failed: st.readErr != ""}
		if st.hasPrefixes() {
			stored.list = st.list
		}
		snap.datasets[ref] = stored
	}
	for i, cfg := range judging {
		snap.configs[i] = policiesOf(cfg, snap.datasets)
	}
	return snap
}

// policiesOf is what cfg enforces, over the lists given.
func policiesOf(cfg *irrConfig, datasets map[datasetRef]snapshotList) configPolicies {
	enforced := configPolicies{
		sessions: make(map[string]snapshotSession, len(cfg.Peers)),
		groups:   make(map[string][]snapshotPolicy, len(cfg.Groups)),
	}
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		policies := make([]snapshotPolicy, 0, len(peer.Policies))
		for _, policy := range peer.Policies {
			if !policy.enforced() {
				continue
			}
			entry := snapshotPolicy{reference: policy.reference, optedOut: policy.optedOut()}
			if !entry.optedOut {
				entry.ref = policy.dataset(peer.RemoteASN)
				entry.stored = datasets[entry.ref]
			}
			policies = append(policies, entry)
		}
		if len(policies) > 0 {
			enforced.sessions[peer.PeerAddr] = snapshotSession{asn: peer.RemoteASN, policies: policies}
		}
	}
	for i := range cfg.Groups {
		group := &cfg.Groups[i]
		policies := make([]snapshotPolicy, len(group.Policies))
		for j, policy := range group.Policies {
			ref := datasetRef{asSet: policy.asSet}
			policies[j] = snapshotPolicy{
				reference: policy.reference, optedOut: policy.optedOut(),
				byMember: policy.selected == selectionDiscovered,
				ref:      ref, stored: datasets[ref],
			}
		}
		enforced.groups[group.Name] = policies
	}
	return enforced
}

// policies answers what one configuration enforces on an UPDATE of s received
// with AS number asn: nothing for a session it does not know, or one running with
// an AS number it does not state. A configured peer missing from the snapshot
// never takes its group's policies: the group serves only the names configuration
// reserves for members.
func (c *configPolicies) policies(s session, asn uint32) []snapshotPolicy {
	if s.dynamic() {
		return c.groups[s.group]
	}
	configured := c.sessions[s.name]
	if configured.asn != asn {
		return nil
	}
	return configured.policies
}

// policies is what the running configuration enforces on s.
func (snap *irrSnapshot) policies(s session, asn uint32) []snapshotPolicy {
	if snap == nil {
		return nil
	}
	if len(snap.configs) == 0 {
		return nil
	}
	return snap.configs[0].policies(s, asn)
}

// listOf answers the list policy enforces on s, and whether the filter follows
// that list at all: not yet for a member whose AS number no reader has read.
func (snap *irrSnapshot) listOf(policy *snapshotPolicy, s session) (snapshotList, bool) {
	if !policy.byMember {
		return policy.stored, true
	}
	stored, followed := snap.datasets[datasetRef{asn: s.asn}]
	return stored, followed
}

// policyNamed finds the policy of the filter the engine asks for. The engine
// sends the name as the operator spelled it, in either case.
func policyNamed(policies []snapshotPolicy, filter string) (*snapshotPolicy, bool) {
	for i := range policies {
		if strings.EqualFold(policies[i].reference, filter) {
			return &policies[i], true
		}
	}
	return nil, false
}

// ruling is what judges one UPDATE under one reference. Every configuration that
// has the reference for the session must accept a prefix, so one that has no list
// refuses for all of them, and one that opted the session out adds nothing.
type ruling struct {
	// known: some configuration has the reference for the session.
	known bool
	// judged: a list must accept the route. False with known true is an opt-out.
	judged bool
	// stored is the first list, or the missing one that refuses everything.
	stored snapshotList
	// also holds the further lists, nil unless a commit that changes this session's
	// list is applying.
	also []*irrPrefixList
}

// rulingOf finds what judges an UPDATE of s, received with AS number asn, under
// the filter named. It allocates nothing unless two configurations name two lists.
func (snap *irrSnapshot) rulingOf(s session, asn uint32, filter string) ruling {
	var r ruling
	if snap == nil {
		return r
	}
	for i := range snap.configs {
		policy, found := policyNamed(snap.configs[i].policies(s, asn), filter)
		if !found {
			continue
		}
		r.known = true
		if policy.optedOut {
			continue
		}
		stored, _ := snap.listOf(policy, s)
		r.add(stored)
	}
	return r
}

// add makes stored one of the lists that must accept.
func (r *ruling) add(stored snapshotList) {
	if !r.judged {
		r.judged, r.stored = true, stored
		return
	}
	if r.stored.list == nil {
		return
	}
	if stored.list == nil {
		r.stored, r.also = stored, nil
		return
	}
	if stored.list == r.stored.list {
		return
	}
	if !slices.Contains(r.also, stored.list) {
		r.also = append(r.also, stored.list)
	}
}

// mayAdmit reports whether a list may still admit what s, running with AS number
// asn, was refused: one of its references has a list the filter follows. Nothing
// would ever release a prefix held for any other session.
func (snap *irrSnapshot) mayAdmit(s session, asn uint32) bool {
	if snap == nil {
		return false
	}
	for i := range snap.configs {
		policies := snap.configs[i].policies(s, asn)
		for j := range policies {
			if policies[j].optedOut {
				continue
			}
			if _, followed := snap.listOf(&policies[j], s); followed {
				return true
			}
		}
	}
	return false
}

// markOf answers the mark of a member the filter follows, and nil for any other
// session.
func (snap *irrSnapshot) markOf(s session) *memberMark {
	if snap == nil {
		return nil
	}
	return snap.members[s]
}

// snapshotMember is what the snapshot knows of a listen range's member, followed or
// not.
type snapshotMember struct {
	// ranged: a configuration has the member's listen range.
	ranged bool
	// naming: the member's own AS number names one of its lists.
	naming bool
	// waits: naming, and the filter does not follow that list.
	waits bool
}

func (snap *irrSnapshot) memberOf(s session) snapshotMember {
	if snap == nil {
		return snapshotMember{}
	}
	if s.asn == 0 {
		return snapshotMember{} // no OPEN has named its AS number: not a member yet
	}
	var known snapshotMember
	for i := range snap.configs {
		policies, ranged := snap.configs[i].groups[s.group]
		known.ranged = known.ranged || ranged
		for j := range policies {
			known.naming = known.naming || policies[j].byMember
		}
	}
	if known.naming {
		_, followed := snap.datasets[datasetRef{asn: s.asn}]
		known.waits = !followed
	}
	return known
}

// lists answers the list of every reference s has now, in every configuration
// that judges a route, each of which must admit a prefix before its peer is asked
// for it again. ready is false when s has no reference left, or one has no list
// yet. A session whose only reference is opted out is ready with no list: it
// admits everything.
func (snap *irrSnapshot) lists(s session) (lists []*irrPrefixList, ready bool) {
	if snap == nil {
		return nil, false
	}
	for i := range snap.configs {
		config := &snap.configs[i]
		// A held prefix outlives a commit that changes the peer's AS number, so the
		// AS number asked for is the one each configuration states.
		policies := config.policies(s, config.sessions[s.name].asn)
		for j := range policies {
			ready = true
			if policies[j].optedOut {
				continue
			}
			stored, _ := snap.listOf(&policies[j], s)
			if stored.list == nil {
				return nil, false
			}
			lists = append(lists, stored.list)
		}
	}
	return lists, ready
}
