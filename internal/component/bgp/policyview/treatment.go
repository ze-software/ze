// Design: docs/architecture/bgp/README.md -- Policy Filter Chain, "The BGP route view"
// Related: register.go -- preserve-opaque-attributes, the treatment the BGP forward path applies
// Related: attribute_numbers.go -- the sibling registry, with the same owner rule
// Related: metadata.go -- the route metadata fields, which an import filter sets

package policyview

import (
	"github.com/ze-software/ze/internal/component/policy"
)

// treatmentMax bounds the registered forwarding treatments, so a run's
// treatments fit one uint8 mask (Treatment.Bit). Raise it with the mask's
// width when an owner registers one past it: MustRegisterTreatment refuses
// it at init.
const treatmentMax = 8

// TreatmentOwnerAnyFilter is the owner of a treatment that any filter at bgp
// export may set. No plugin can carry this name.
const TreatmentOwnerAnyFilter = "*"

// Treatment is one registered forwarding treatment: a flag a filter at bgp
// export sets for one destination, which the forward path applies when it
// builds that destination's UPDATE. A treatment is no route attribute and no
// metadata: nothing reads it back, it carries no value beyond being set, and
// it is per destination, where the route's metadata map is shared by every
// destination (WithExportMetadata).
type Treatment struct {
	field policy.Field
	owner string
	slot  uint8
}

// Field answers the vocabulary field.
func (t Treatment) Field() policy.Field { return t.field }

// Bit answers the treatment's bit in a run's treatment mask.
func (t Treatment) Bit() uint8 { return 1 << t.slot }

// Owner answers the plugin that registered the treatment, or
// TreatmentOwnerAnyFilter.
func (t Treatment) Owner() string { return t.owner }

// SettableBy reports whether a filter of plugin may set the treatment: the
// treatment is open to any filter, or plugin owns it.
func (t Treatment) SettableBy(plugin string) bool {
	if t.owner == TreatmentOwnerAnyFilter {
		return true
	}
	return t.owner == plugin
}

// treatmentTable holds the registered treatments. It is written only from
// init() or package variable initialisation (MustRegisterTreatment,
// MustRegisterCommunityTreatment) and read afterwards, so it needs no lock.
var treatmentTable struct {
	byName map[string]Treatment
	fields []policy.Field
	// attaching holds the Bit of each treatment that attaches a community, and
	// community the wire value of each, by slot.
	attaching uint8
	community [treatmentMax][4]byte
}

// MustRegisterTreatment registers field as a forwarding treatment a filter
// at bgp export may set (spec-filter-wire-6-stage-filters D-12). owner is the
// one plugin whose filters may set it, or TreatmentOwnerAnyFilter. The forward
// path that applies the treatment keeps the answer, so it asks the run's mask
// for the treatment's Bit. An empty owner, a second registration, or one past
// treatmentMax is a Ze defect and panics.
func MustRegisterTreatment(field policy.Field, owner string) Treatment {
	if owner == "" {
		panic("BUG: policyview: treatment " + field.String() + " has no owner")
	}
	if treatmentTable.byName == nil {
		treatmentTable.byName = make(map[string]Treatment)
	}
	if _, dup := treatmentTable.byName[field.String()]; dup {
		panic("BUG: policyview: treatment " + field.String() + " registered twice")
	}
	if len(treatmentTable.fields) == treatmentMax {
		panic("BUG: policyview: more treatments than treatmentMax; raise it for " + field.String())
	}
	t := Treatment{field: field, owner: owner, slot: uint8(len(treatmentTable.fields))}
	treatmentTable.byName[field.String()] = t
	treatmentTable.fields = append(treatmentTable.fields, field)
	return t
}

// MustRegisterCommunityTreatment is MustRegisterTreatment for a treatment whose
// effect is one standard community: the forward path attaches community, a wire
// value, to the UPDATE of each destination the treatment is set for, whatever
// that destination's send-community setting drops. It is for a community a
// protocol obliges Ze to send, so its owner MUST be the plugin of that protocol.
func MustRegisterCommunityTreatment(field policy.Field, owner string, community [4]byte) Treatment {
	t := MustRegisterTreatment(field, owner)
	treatmentTable.attaching |= t.Bit()
	treatmentTable.community[t.slot] = community
	return t
}

// AttachingTreatments answers the mask of the registered treatments that attach
// a community.
func AttachingTreatments() uint8 { return treatmentTable.attaching }

// TreatmentCommunity answers the wire value of the community that the treatment
// at bit position slot attaches. slot MUST be the position of a bit
// AttachingTreatments answers. The slice is the registry's own, so it stays
// valid and costs no allocation; the caller MUST NOT modify it.
func TreatmentCommunity(slot int) []byte { return treatmentTable.community[slot][:] }

// TreatmentFields answers every registered treatment field, in registration
// order. The caller MUST NOT modify it.
func TreatmentFields() []policy.Field { return treatmentTable.fields }

// TreatmentNamed answers the treatment named name, and false for a name no
// owner registered as a treatment.
func TreatmentNamed(name string) (Treatment, bool) {
	t, ok := treatmentTable.byName[name]
	return t, ok
}
