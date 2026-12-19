// Design: docs/architecture/bgp/filter-irr.md -- the immutable view the evaluator judges a route by
// Related: filter_irr.go -- publishLocked builds it, handleFilterUpdate reads it
// Related: readmit.go -- the re-admission worker reads the lists of a session that holds prefixes

package filter_irr

import "strings"

// irrSnapshot is what the filter evaluator reads: one immutable value per
// publish, swapped whole, so a route is judged wholly by one config and one set
// of lists. The writers of the plugin's config and datasets publish it under mu
// (publishLocked); the evaluator takes no lock and never waits. Every method is
// safe on a nil snapshot, the plugin before its first configure: no session is
// known to it.
type irrSnapshot struct {
	// sessions holds each configured session with an IRR reference, by name.
	// Peer names are unique across the bgp block.
	sessions map[string]snapshotSession
	// groups holds the policies of each listen range's members, by group name.
	groups map[string][]snapshotPolicy
	// datasets holds every list, for a listen range's member whose AS number
	// chooses its own.
	datasets map[datasetRef]snapshotList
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
	stored   snapshotList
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

func snapshotOf(cfg *irrConfig, datasets map[datasetRef]*datasetState) *irrSnapshot {
	snap := &irrSnapshot{datasets: make(map[datasetRef]snapshotList, len(datasets))}
	for ref, st := range datasets {
		stored := snapshotList{failed: st.readErr != ""}
		if st.hasPrefixes() {
			stored.list = st.list
		}
		snap.datasets[ref] = stored
	}
	if cfg == nil {
		return snap
	}
	snap.sessions = make(map[string]snapshotSession, len(cfg.Peers))
	for i := range cfg.Peers {
		peer := &cfg.Peers[i]
		policies := make([]snapshotPolicy, 0, len(peer.Policies))
		for _, policy := range peer.Policies {
			if !policy.enforced() {
				continue
			}
			entry := snapshotPolicy{reference: policy.reference, optedOut: policy.optedOut()}
			if !entry.optedOut {
				entry.stored = snap.datasets[policy.dataset(peer.RemoteASN)]
			}
			policies = append(policies, entry)
		}
		if len(policies) > 0 {
			snap.sessions[peer.PeerAddr] = snapshotSession{asn: peer.RemoteASN, policies: policies}
		}
	}
	snap.groups = make(map[string][]snapshotPolicy, len(cfg.Groups))
	for i := range cfg.Groups {
		group := &cfg.Groups[i]
		policies := make([]snapshotPolicy, len(group.Policies))
		for j, policy := range group.Policies {
			policies[j] = snapshotPolicy{
				reference: policy.reference, optedOut: policy.optedOut(),
				byMember: policy.selected == selectionDiscovered,
				stored:   snap.datasets[datasetRef{asSet: policy.asSet}],
			}
		}
		snap.groups[group.Name] = policies
	}
	return snap
}

// policies answers what judges an UPDATE of s received with AS number asn:
// nothing for a session the config does not know, or one running with an AS
// number the config does not state for it. A configured peer missing from the
// snapshot never takes its group's policies: the group serves only the names
// configuration reserves for members.
func (snap *irrSnapshot) policies(s session, asn uint32) []snapshotPolicy {
	if snap == nil {
		return nil
	}
	if s.dynamic() {
		return snap.groups[s.group]
	}
	configured := snap.sessions[s.name]
	if configured.asn != asn {
		return nil
	}
	return configured.policies
}

// statedASN is the AS number the config states for s, zero for a session it
// does not know, which has no policies either.
func (snap *irrSnapshot) statedASN(s session) uint32 {
	if snap == nil {
		return 0
	}
	return snap.sessions[s.name].asn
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

// mayAdmit reports whether a list may still admit what s was refused under
// policies: one of them has a list the filter follows. Nothing would ever
// release a prefix held for any other session.
func (snap *irrSnapshot) mayAdmit(policies []snapshotPolicy, s session) bool {
	for i := range policies {
		if policies[i].optedOut {
			continue
		}
		if _, followed := snap.listOf(&policies[i], s); followed {
			return true
		}
	}
	return false
}

// lists answers the list of every reference s has now, each of which must admit
// a prefix before its peer is asked for it again. ready is false when s has no
// reference left, or one has no list yet. A session whose only reference is
// opted out is ready with no list: it admits everything.
func (snap *irrSnapshot) lists(s session) (lists []*irrPrefixList, ready bool) {
	// A held prefix outlives a commit that changes the peer's AS number, so the
	// AS number asked for is the one the config states now.
	policies := snap.policies(s, snap.statedASN(s))
	for i := range policies {
		if policies[i].optedOut {
			continue
		}
		stored, _ := snap.listOf(&policies[i], s)
		if stored.list == nil {
			return nil, false
		}
		lists = append(lists, stored.list)
	}
	return lists, len(policies) > 0
}
