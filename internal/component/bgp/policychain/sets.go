// Design: docs/architecture/core-design.md -- The in-process BGP chain, set fields with an action
// Related: chain.go -- the chain run that merges each member's sets
//
// A chain member answers what it changes as set fields of the route-policy
// vocabulary, each with an action, never as a rewritten UPDATE. The chain
// folds the members' sets in order, and the reactor turns the result into
// ModAccumulator operations, so one apply engine (buildModifiedPayload)
// writes every change.

package policychain

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// communitiesMax bounds the communities one Sets adds, and separately the
// ones it removes. A member that asks for more fails the route under its
// on-error rather than growing a per-route allocation.
const communitiesMax = 16

// ErrTooManyCommunities is answered by AddCommunity and RemoveCommunity past
// communitiesMax.
var ErrTooManyCommunities = errors.New("a filter may add or remove at most 16 communities per route")

// setKind is one settable field the Sets type can carry. The zero kind names
// none, so a kind is always one of the constants.
type setKind uint8

const (
	setKindUnspecified setKind = iota
	setKindLocalPreference
	setKindMED
	setKindCommunity
	setKindASPath // the AS-path intents: prepend and remove-private
	setKindPrefix // the NLRI subset intent
	setKindFamily // the family-strip intent
	setKindOrigin
	setKindNextHop
	setKindAIGP
	setKindLargeCommunity
	setKindExtendedCommunity
	setKindCount // the number of kinds plus one; never a kind
)

// setKindFields is the vocabulary field each kind writes. The chain compiles a
// member's declared sets into a mask over these kinds, so a run checks a
// member's writes against what it may set with one AND (D-9).
var setKindFields = [setKindCount]policy.Field{
	setKindLocalPreference:   policy.FieldLocalPreference,
	setKindMED:               policy.FieldMED,
	setKindCommunity:         policy.FieldCommunity,
	setKindASPath:            policy.FieldASPath,
	setKindPrefix:            policy.FieldPrefix,
	setKindFamily:            policy.FieldFamily,
	setKindOrigin:            policy.FieldOrigin,
	setKindNextHop:           policy.FieldNextHop,
	setKindAIGP:              policy.FieldAIGP,
	setKindLargeCommunity:    policy.FieldLargeCommunity,
	setKindExtendedCommunity: policy.FieldExtendedCommunity,
}

// intentsOfReads answers the per-route intents a member that reads fields may
// answer (D-5): an NLRI subset for a reader of prefix, a family strip for a
// reader of family. Each drops only what the member was shown, so it changes
// no field: neither needs a set declaration, nor the attachment to allow
// setting prefix or family.
func intentsOfReads(reads []policy.Field) setMask {
	var mask setMask
	for _, field := range reads {
		switch field {
		case policy.FieldPrefix:
			mask |= setKindPrefix.bit()
		case policy.FieldFamily:
			mask |= setKindFamily.bit()
		}
	}
	return mask
}

// SettableFields answers the vocabulary fields a chain member may set: every
// field a Sets kind writes, minus the per-route intents a member answers from
// what it reads (intentsOfReads), which change no field. It is the settable
// set of the BGP attachments (bgpconfig's init), so the attachment check and
// the chain's apply judge one list (spec-filter-wire-6-stage-filters D-9).
// Each call answers a new slice in kind order.
func SettableFields() []policy.Field {
	fields := make([]policy.Field, 0, setKindCount)
	for kind := setKindLocalPreference; kind < setKindCount; kind++ {
		field := setKindFields[kind]
		if intentsOfReads([]policy.Field{field}) != 0 {
			continue
		}
		fields = append(fields, field)
	}
	return fields
}

// setMask holds one bit per setKind.
type setMask uint16

func (k setKind) bit() setMask { return 1 << k }

// maskOf answers the kinds whose field is in fields. A field no kind carries
// adds nothing: it is a field this type cannot hold, so no member can write it
// through Sets.
func maskOf(fields []policy.Field) setMask {
	var mask setMask
	for kind := setKindLocalPreference; kind < setKindCount; kind++ {
		for _, field := range fields {
			if field == setKindFields[kind] {
				mask |= kind.bit()
			}
		}
	}
	return mask
}

// NumericAction is what a member does to a numeric attribute (D-5).
type NumericAction uint8

const (
	NumericActionUnspecified NumericAction = iota
	NumericActionSet
	NumericActionIncrement
	NumericActionDecrement
)

// numericSet is the folded change to one numeric attribute: replace it with
// base when replace is set, then add delta. Folding keeps a later member's set
// overriding an earlier increment, and an increment after a set adding to it.
type numericSet struct {
	replace bool
	base    uint32
	delta   int64
	// remove takes the attribute off the route (MED only, RemoveMED), and
	// absent makes an increment or decrement that followed a removal in the
	// same member start from the absent attribute.
	remove, absent bool
	// metric is AIGP's replacement value, which is eight octets wide
	// (resolveAIGP); the four-octet fields use base.
	metric uint64
}

// fold applies one more action on top of what the earlier members asked.
func (n *numericSet) fold(action NumericAction, value uint32) error {
	if n.remove {
		n.remove, n.absent = false, true
	}
	switch action {
	case NumericActionSet:
		n.replace, n.base, n.delta = true, value, 0
		return nil
	case NumericActionIncrement:
		n.delta += int64(value)
		return nil
	case NumericActionDecrement:
		n.delta -= int64(value)
		return nil
	case NumericActionUnspecified:
	}
	return fmt.Errorf("BUG: policychain: numeric action %d is not one of set, increment, decrement", action)
}

// resolve answers the attribute's new value. current is the route's value and
// present whether it carries one; absentBase is the configured base an
// arithmetic action on an absent attribute starts from (bgp defaults
// attribute), with hasBase false when none is configured. The result is
// clamped to the attribute's range: a decrement never wraps to 4294967295.
func (n numericSet) resolve(current uint32, present bool, absentBase uint32, hasBase bool) (uint32, error) {
	start := current
	switch {
	case n.replace:
		start = n.base
	case present && !n.absent:
	case hasBase:
		start = absentBase
	default:
		return 0, errors.New("an increment or decrement of an absent attribute needs a base: set bgp defaults attribute")
	}
	result := int64(start) + n.delta
	if result < 0 {
		return 0, nil
	}
	if result > math.MaxUint32 {
		return math.MaxUint32, nil
	}
	return uint32(result), nil
}

// Sets is the change one member, or the folded chain, asks of a route.
// The zero Sets asks nothing. NOT safe for concurrent use: one chain run
// writes it.
type Sets struct {
	written         setMask
	localPreference numericSet
	med             numericSet
	communityAdd    [communitiesMax]uint32
	communityRemove [communitiesMax]uint32
	communityAddN   uint8
	communityRemN   uint8
	intents         intents
	// The attribute fields (sets_attributes.go).
	origin  attribute.Origin
	nextHop NextHopIntent
	// nextHopAfterRaw records that an explicit built-in next-hop:* step sat
	// after a whole-UPDATE raw override in the export chain, so its intent
	// supersedes the raw override's next-hop bytes (D-3 last-write-wins).
	nextHopAfterRaw bool
	aigp            numericSet
	large           valueList[attribute.LargeCommunity]
	extended        valueList[attribute.ExtendedCommunity]
	// The route metadata sets (sets_metadata.go).
	meta  [metadataSetsMax]metadataSet
	metaN uint8
	// The owner-registered attribute number sets (sets_attribute_numbers.go).
	numbers  [policyview.AttributeNumbersMax]attributeNumberSet
	numbersN uint8
	// The forwarding treatments, one policyview.Treatment.Bit each
	// (sets_treatment.go).
	treatments uint8
	// matchRoute is the route a match judges, held here rather than on the
	// evaluator's stack so a check's pointer to it allocates nothing
	// (match.go). It is scratch: no reader of the sets sees it.
	matchRoute MatchRoute
	// display is set for a member judged in a display-only run
	// (Chain.Trace), so a match's conditions neither count nor log a route
	// they refuse (MatchRoute.Reports). It is scratch, as matchRoute is.
	display bool
	// route is the run's session (RunSets.SetRoute), which a match's
	// decision line names. Nil when the member is judged outside a chain run.
	// It is scratch, as matchRoute is.
	route *ExternalRoute
}

// Reset forgets every change, so one Sets serves the next member or route.
// The NLRI drop lists keep their storage, so a reused Sets allocates only
// when a route drops more NLRI than any route before it.
func (s *Sets) Reset() {
	drops := s.intents.drops
	*s = Sets{}
	for section := range drops {
		s.intents.drops[section] = drops[section][:0]
	}
}

// copyFrom replaces s with src's fields while keeping s's NLRI drop slice
// backing storage so reuse allocates nothing.
func (s *Sets) copyFrom(src *Sets) {
	drops := s.intents.drops
	*s = *src
	for section := range drops {
		s.intents.drops[section] = append(drops[section][:0], src.intents.drops[section]...)
	}
}

// Empty reports that the Sets asks no change.
func (s *Sets) Empty() bool { return s.written == 0 && s.numbersN == 0 }

// Equal reports whether s and other ask for identical attribute, intent,
// treatment, attribute-number, and metadata edits. NLRI drops (setKindPrefix)
// and per-run scratch fields are excluded so multi-prefix UPDATE grouping can
// collapse prefixes with identical attribute deltas into one UPDATE.
func (s *Sets) Equal(other *Sets) bool {
	if s == other {
		return true
	}
	if s == nil {
		return false
	}
	if other == nil {
		return false
	}
	mask := ^setKindPrefix.bit()
	if s.written&mask != other.written&mask {
		return false
	}
	if s.written&setKindLocalPreference.bit() != 0 && s.localPreference != other.localPreference {
		return false
	}
	if s.written&setKindMED.bit() != 0 && s.med != other.med {
		return false
	}
	if s.communityAddN != other.communityAddN {
		return false
	}
	if s.communityRemN != other.communityRemN {
		return false
	}
	if !slices.Equal(s.communityAdd[:s.communityAddN], other.communityAdd[:other.communityAddN]) {
		return false
	}
	if !slices.Equal(s.communityRemove[:s.communityRemN], other.communityRemove[:other.communityRemN]) {
		return false
	}
	if s.intents.prepend != other.intents.prepend {
		return false
	}
	if s.intents.removePrivate != other.intents.removePrivate {
		return false
	}
	if s.intents.familiesN != other.intents.familiesN {
		return false
	}
	for _, fam := range s.intents.families[:s.intents.familiesN] {
		if !slices.Contains(other.intents.families[:other.intents.familiesN], fam) {
			return false
		}
	}
	if s.written&setKindOrigin.bit() != 0 && s.origin != other.origin {
		return false
	}
	if s.nextHop != other.nextHop {
		return false
	}
	if s.nextHopAfterRaw != other.nextHopAfterRaw {
		return false
	}
	if s.written&setKindAIGP.bit() != 0 && s.aigp != other.aigp {
		return false
	}
	if !s.large.equal(&other.large) {
		return false
	}
	if !s.extended.equal(&other.extended) {
		return false
	}
	if s.treatments != other.treatments {
		return false
	}
	if s.numbersN != other.numbersN {
		return false
	}
	for i := range s.numbersN {
		matched := false
		for j := range other.numbersN {
			if s.numbers[i].attr.Code() == other.numbers[j].attr.Code() && s.numbers[i].value == other.numbers[j].value {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	if s.metaN != other.metaN {
		return false
	}
	for i := range s.metaN {
		matched := false
		for j := range other.metaN {
			if s.meta[i].field.Field() == other.meta[j].field.Field() && s.meta[i].value == other.meta[j].value {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// allowsRawOverride reports whether a later member's whole-UPDATE raw override
// may safely run without discarding any wire change from earlier members.
// On export chains, next-hop intents (next-hop:self, next-hop:unchanged,
// next-hop:auto, or explicit next-hop <ip>) are resolved by the egress
// forwarder with D-3 provenance after the raw override, so they do not
// conflict with a subsequent raw answer. Import chains and all other
// attribute/NLRI/treatment sets would be silently discarded by a raw rewrite
// and remain refused.
func (s *Sets) allowsRawOverride(direction string) bool {
	if s.Empty() {
		return true
	}
	if direction == directionImport {
		return false
	}
	return s.numbersN == 0 && s.written == setKindNextHop.bit()
}

// LocalPreference records a LOCAL_PREF change (RFC 4271 Section 5.1.5).
func (s *Sets) LocalPreference(action NumericAction, value uint32) error {
	if err := s.localPreference.fold(action, value); err != nil {
		return err
	}
	s.written |= setKindLocalPreference.bit()
	return nil
}

// MED records a MULTI_EXIT_DISC change (RFC 4271 Section 5.1.4).
func (s *Sets) MED(action NumericAction, value uint32) error {
	if err := s.med.fold(action, value); err != nil {
		return err
	}
	s.written |= setKindMED.bit()
	return nil
}

// AddCommunity records one RFC 1997 community to add.
func (s *Sets) AddCommunity(community uint32) error {
	if int(s.communityAddN) == communitiesMax {
		return ErrTooManyCommunities
	}
	s.communityAdd[s.communityAddN] = community
	s.communityAddN++
	s.written |= setKindCommunity.bit()
	return nil
}

// RemoveCommunity records one RFC 1997 community to remove.
func (s *Sets) RemoveCommunity(community uint32) error {
	if int(s.communityRemN) == communitiesMax {
		return ErrTooManyCommunities
	}
	s.communityRemove[s.communityRemN] = community
	s.communityRemN++
	s.written |= setKindCommunity.bit()
	return nil
}

// merge folds a later member's sets onto s: numeric sets fold in order, and
// community additions and removals accumulate, a later remove canceling an
// earlier add. It MUST check every bounded list and intent before changing
// any field, so an error leaves all earlier members' sets intact.
func (s *Sets) merge(later *Sets) error {
	if err := s.canMerge(later); err != nil {
		return err
	}
	if later.written&setKindLocalPreference.bit() != 0 {
		s.localPreference = foldNumeric(s.localPreference, later.localPreference)
	}
	if later.written&setKindMED.bit() != 0 {
		s.med = foldNumeric(s.med, later.med)
	}
	for _, community := range later.communityRemove[:later.communityRemN] {
		// A later remove cancels an earlier add: the handler removes from the
		// source alone and appends every add, so the add would survive it.
		s.cancelCommunityAdd(community)
		s.communityRemove[s.communityRemN] = community
		s.communityRemN++
	}
	// The later member's own adds come after its removes, as the handler
	// applies one member's operations: a value it both removes and adds stays.
	for _, community := range later.communityAdd[:later.communityAddN] {
		s.communityAdd[s.communityAddN] = community
		s.communityAddN++
	}
	s.intents.merge(&later.intents)
	s.mergeAttributes(later)
	s.mergeAttributeNumbers(later)
	s.mergeTreatments(later)
	s.written |= later.written
	return nil
}

// canMerge checks the three community lists and the named intents without
// touching the folded arrays or drop slices a later member still depends on.
func (s *Sets) canMerge(later *Sets) error {
	if err := canMergeList(s.communityAdd[:s.communityAddN], later.communityAdd[:later.communityAddN],
		later.communityRemove[:later.communityRemN], int(s.communityRemN)); err != nil {
		return err
	}
	if err := canMergeList(s.large.add[:s.large.addN], later.large.add[:later.large.addN],
		later.large.remove[:later.large.removeN], int(s.large.removeN)); err != nil {
		return err
	}
	if err := canMergeList(s.extended.add[:s.extended.addN], later.extended.add[:later.extended.addN],
		later.extended.remove[:later.extended.removeN], int(s.extended.removeN)); err != nil {
		return err
	}
	return s.intents.canMerge(&later.intents)
}

// canMergeList counts additions after later removes cancel earlier adds.
// Lists have at most communitiesMax entries on either side.
func canMergeList[T comparable](earlierAdd, laterAdd, laterRemove []T, earlierRemN int) error {
	if len(laterAdd) == 0 {
		if len(laterRemove) == 0 {
			return nil
		}
	}
	if earlierRemN+len(laterRemove) > communitiesMax {
		return ErrTooManyCommunities
	}
	adds := len(laterAdd)
	for _, value := range earlierAdd {
		if !slices.Contains(laterRemove, value) {
			adds++
		}
	}
	if adds > communitiesMax {
		return ErrTooManyCommunities
	}
	return nil
}

// foldNumeric answers earlier followed by later.
func foldNumeric(earlier, later numericSet) numericSet {
	if later.replace || later.remove {
		return later
	}
	if earlier.remove {
		return numericSet{absent: true, delta: later.delta}
	}
	earlier.delta += later.delta
	return earlier
}

// Current is what ApplyTo needs to know about the route beyond the sets: the
// numeric attributes' present values and the configured absent bases.
type Current struct {
	LocalPreference, MED               uint32
	HasLocalPreference, HasMED         bool
	LocalPreferenceBase, MEDBase       uint32
	HasLocalPreferenceBase, HasMEDBase bool
	// AIGP is the route's AIGP metric, read only when the sets change it.
	AIGP    uint64
	HasAIGP bool
	// HasLegacyNLRI and HasMPFamily/MPFamily describe the route's announced
	// NLRI sections, read only when applying an explicit next-hop set so IPv4
	// targets attr 3 for legacy NLRI and MP_REACH_NLRI via MPNextHopProfile.
	HasLegacyNLRI bool
	MPFamily      family.Family
	HasMPFamily   bool
}

// ApplyTo writes the sets as ModAccumulator operations, one per attribute
// value, through the same handlers the text delta reaches
// (attrModHandlersWithDefaults): a numeric set replaces LOCAL_PREF or MED, a
// community add or remove names one 4-octet value. It allocates nothing: the
// values are copied into the accumulator's inline arena.
func (s *Sets) ApplyTo(acc *filterapi.ModAccumulator, current Current) error {
	var value [4]byte
	if s.written&setKindLocalPreference.bit() != 0 {
		v, err := s.localPreference.resolve(current.LocalPreference, current.HasLocalPreference,
			current.LocalPreferenceBase, current.HasLocalPreferenceBase)
		if err != nil {
			return fmt.Errorf("local-preference: %w", err)
		}
		// RFC 4271 Section 4.3: "LOCAL_PREF is a well-known attribute that is a four-octet unsigned integer."
		binary.BigEndian.PutUint32(value[:], v)
		acc.OpCopy(uint8(attribute.AttrLocalPref), filterapi.AttrModSet, value[:])
	}
	if s.written&setKindMED.bit() != 0 && s.med.remove {
		// RFC 4271 Section 5.1.4: "A BGP speaker MUST implement a mechanism (based on local configuration) that allows the MULTI_EXIT_DISC attribute to be removed from a route."
		// The run forgot a removal from a route with no MULTI_EXIT_DISC
		// (Chain.overlayMEDRemove), so one here has work.
		acc.OpCopy(uint8(attribute.AttrMED), filterapi.AttrModSuppress, nil)
	} else if s.written&setKindMED.bit() != 0 {
		v, err := s.med.resolve(current.MED, current.HasMED, current.MEDBase, current.HasMEDBase)
		if err != nil {
			return fmt.Errorf("med: %w", err)
		}
		// RFC 4271 Section 5.1.4: "The value of the MULTI_EXIT_DISC attribute is a four-octet unsigned number, called a metric."
		binary.BigEndian.PutUint32(value[:], v)
		acc.OpCopy(uint8(attribute.AttrMED), filterapi.AttrModSet, value[:])
	}
	for _, community := range s.communityAdd[:s.communityAddN] {
		binary.BigEndian.PutUint32(value[:], community)
		acc.OpCopy(uint8(attribute.AttrCommunity), filterapi.AttrModAdd, value[:])
	}
	for _, community := range s.communityRemove[:s.communityRemN] {
		binary.BigEndian.PutUint32(value[:], community)
		acc.OpCopy(uint8(attribute.AttrCommunity), filterapi.AttrModRemove, value[:])
	}
	s.applyAttributesTo(acc, current)
	s.applyAttributeNumbersTo(acc)
	return nil
}

// NextHopAfterRaw reports whether an explicit built-in next-hop:* step sat
// after a whole-UPDATE raw override in the export chain (D-3 last-write-wins).
func (s *Sets) NextHopAfterRaw() bool { return s.nextHopAfterRaw }

// removesCommunity reports whether s removes community.
func (s *Sets) removesCommunity(community uint32) bool {
	return slices.Contains(s.communityRemove[:s.communityRemN], community)
}

// cancelCommunityAdd forgets every add of community, keeping the others in
// order.
func (s *Sets) cancelCommunityAdd(community uint32) {
	kept := uint8(0)
	for _, added := range s.communityAdd[:s.communityAddN] {
		if added != community {
			s.communityAdd[kept] = added
			kept++
		}
	}
	s.communityAddN = kept
}
