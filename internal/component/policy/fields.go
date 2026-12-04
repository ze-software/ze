// Design: docs/guide/route-policy.md -- the fields each attachment carries, and the check a chain passes
// Related: registry.go -- the filter instances a chain names
// Related: register.go -- the vocabulary registrations
//
// The route field vocabulary. A filter type registers the fields it reads and
// the fields it sets; an attachment point registers the fields its routes
// carry and the fields it lets a filter set. A chain is refused at load when a
// filter in it reads a field the attachment does not carry or sets one it does
// not allow, so a filter never silently matches a zero.

package policy

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	ribpolicy "github.com/ze-software/ze/internal/core/rib/policy"
)

// Field is one registered route field (prefix, tag, community, ...). Its zero
// value names no field and is never registered, so it cannot be mistaken for
// one.
type Field struct{ name string }

// String returns the field's config name, for messages.
func (f Field) String() string { return f.name }

// RouteView says how a field lives on the route view every engine-judged
// chain evaluates (ribpolicy.Route in, ribpolicy.Sets out). It is declared at
// the field's registration, so whether a route attachment can carry or set a
// field is derived from the view itself and never from a second list.
type RouteView struct {
	// Read answers the field's value on r. Nil means a ribpolicy.Route does
	// not carry the field, so no route attachment may declare it carried.
	Read func(r *ribpolicy.Route) any
	// Written answers whether s writes the field. Nil means ribpolicy.Sets
	// cannot set it, so no route attachment may declare it settable.
	Written func(s *ribpolicy.Sets) bool
}

// fieldUse is what a filter type or an attachment declares.
type fieldUse struct {
	owner  string  // an attachment: the plugin whose config holds the chain; a filter type: ""
	first  []Field // a filter type: fields read; an attachment: fields carried
	second []Field // a filter type: fields set; an attachment: fields settable
	// carriesOf and settableOf derive a MustRegisterDerivedAttachment's
	// fields each time a chain is checked, in place of first and second, so a
	// field whose owner registers it from an init() that runs after the
	// attachment's is still carried (spec-filter-wire-6-stage-filters D-9).
	carriesOf  func() []Field
	settableOf func() []Field
	// routeView marks an attachment whose chain judges a ribpolicy.Route
	// (MustRegisterRouteAttachment): only such a chain compiles as a RouteChain.
	routeView bool
}

// vocabulary holds the registered fields, filter types and attachments. The
// registrations run from init(), the checks at config load; the mutex makes
// it safe for concurrent use.
type vocabulary struct {
	mu          sync.RWMutex
	fields      map[string]Field
	views       map[string]RouteView
	filterTypes map[string]fieldUse
	attachments map[string]fieldUse
	// perInstance holds, for a filter type whose instances each use a subset
	// of its fields (match, modify), the function that reads one instance's
	// fields from its config. The type's own declaration stays the superset.
	perInstance map[string]InstanceFields
	// synonyms holds, per attachment, the field it names a fact by when a
	// filter reads that fact under another field's name (MustRegisterFieldSynonym).
	synonyms map[synonymKey]Field
}

// synonymKey is one attachment's field that the attachment names otherwise.
type synonymKey struct {
	attachment string
	field      Field
}

func newVocabulary() *vocabulary {
	return &vocabulary{
		fields:      make(map[string]Field),
		views:       make(map[string]RouteView),
		filterTypes: make(map[string]fieldUse),
		attachments: make(map[string]fieldUse),
		perInstance: make(map[string]InstanceFields),
		synonyms:    make(map[synonymKey]Field),
	}
}

// vocab is the process vocabulary every registration writes to.
var vocab = newVocabulary()

// MustRegisterField registers a route field and how the route view reads and
// sets it. A protocol or filter plugin that needs a new field registers it
// here; nothing enumerates fields elsewhere. A second registration of one name
// is a Ze defect and panics at init.
func MustRegisterField(name string, view RouteView) Field { return vocab.mustRegisterField(name, view) }

// MustRegisterFilterType declares the fields a filter type reads and sets.
func MustRegisterFilterType(typeName string, reads, sets []Field) {
	vocab.mustRegisterFilterType(typeName, reads, sets)
}

// InstanceFields answers the fields one instance of a filter type reads and
// sets, from the instance's own config subtree. It MUST answer a subset of
// the type's MustRegisterFilterType declaration and MUST NOT change any state:
// a refused verify and a CLI validate run it.
type InstanceFields func(instance map[string]any) (reads, sets []Field)

// MustRegisterInstanceFields declares that the instances of typeName each use
// only the fields their own config names, so an instance of a broad type (a
// `match` naming only prefix-list and tag) attaches wherever those fields are
// carried. typeName MUST already be declared with MustRegisterFilterType. A
// second registration is a Ze defect and panics.
func MustRegisterInstanceFields(typeName string, fields InstanceFields) {
	vocab.mustRegisterInstanceFields(typeName, fields)
}

// MustRegisterAttachment declares the fields an attachment point's routes
// carry and the fields a filter there may set. owner is the registration name
// of the plugin whose config holds the chain: it MUST list PluginName in its
// Dependencies, which a test derives from AttachmentOwners. name is how the
// operator reads the attachment in an error ("isis import", "rib import").
// The fields are fixed at registration; an attachment whose fields come from
// a registry other packages fill is MustRegisterDerivedAttachment.
func MustRegisterAttachment(owner, name string, carries, settable []Field) {
	vocab.mustRegisterAttachment(owner, name, carries, settable, false)
}

// MustRegisterDerivedAttachment is MustRegisterAttachment for an attachment
// whose fields are derived from registries their owners fill from init(), as
// BGP's are from the route view's readers and the chain's sets. carries and
// settable are called each time a chain at name is checked, never once at
// registration, so the attachment carries a field whatever order the
// packages initialize in: a field the role or gr plugin registers from its
// own init() is carried although bgpconfig imports neither. Both MUST be
// non-nil, MUST answer only registered fields, and MUST NOT call into this
// package's vocabulary.
func MustRegisterDerivedAttachment(owner, name string, carries, settable func() []Field) {
	vocab.mustRegisterDerivedAttachment(owner, name, carries, settable)
}

// MustRegisterRouteAttachment is MustRegisterAttachment for an attachment
// whose chain judges a ribpolicy.Route through CompileRouteChain: a Loc-RIB import, a redistribute import, an IGP export. Every carried field MUST have
// a RouteView.Read and every settable one a RouteView.Written, or the
// registration panics at init: a field the view cannot hold would make a
// filter match a zero and reject every route.
func MustRegisterRouteAttachment(owner, name string, carries, settable []Field) {
	vocab.mustRegisterAttachment(owner, name, carries, settable, true)
}

// MustRegisterFieldSynonym declares that attachment carries the fact field
// names under the field named instead, one name per fact (BGP carries the
// metric only as med). field MUST NOT be carried there and named MUST be. A
// chain at attachment reading field is still refused, and the refusal names
// named, so the operator learns the field to use. attachment MUST already be
// registered. A second synonym for one field is a Ze defect and panics.
func MustRegisterFieldSynonym(attachment string, field, named Field) {
	vocab.mustRegisterFieldSynonym(attachment, field, named)
}

// AttachmentOwners answers, sorted and once each, the plugins that registered
// an attachment point.
func AttachmentOwners() []string { return vocab.attachmentOwners() }

// DeclaredFilterTypes answers, sorted, the filter types that declared the
// route fields they read and set. A ze:filter list missing from it cannot be
// checked against an attachment, so a test derives the list from the schema
// and compares.
func DeclaredFilterTypes() []string { return vocab.declaredFilterTypes() }

// CheckChain refuses a chain at an attachment when any instance it names
// reads a field the attachment does not carry or sets one it does not allow.
// A name the registry does not hold is left to Registry.ValidateName.
func CheckChain(attachment string, reg *Registry, names []string) error {
	return vocab.checkChain(attachment, reg, names)
}

// InstanceSets answers the fields inst declares it sets: its own config's
// fields when its type registered MustRegisterInstanceFields, else the type's
// declaration. A chain that compiles its members checks each run's writes
// against it, so a member that sets a field it never declared fails its route
// rather than changing it (spec-filter-wire-0-umbrella, D-9). A type that
// declared no fields is refused.
func InstanceSets(inst Instance) ([]Field, error) {
	vocab.mu.RLock()
	defer vocab.mu.RUnlock()
	ft, ok := vocab.filterTypes[inst.Type]
	if !ok {
		return nil, fmt.Errorf("filter %q (%s): the filter type declares no route fields", inst.Name, inst.Type)
	}
	if fields, ok := vocab.perInstance[inst.Type]; ok {
		_, sets := fields(inst.Config)
		return sets, nil
	}
	return ft.second, nil
}

// InstanceReads answers the fields inst declares it reads: its own config's
// fields when its type registered MustRegisterInstanceFields, else the type's
// declaration. A BGP chain admits a member's NLRI-subset and family-strip
// intents from it. A type that declared no fields is refused.
func InstanceReads(inst Instance) ([]Field, error) {
	vocab.mu.RLock()
	defer vocab.mu.RUnlock()
	ft, ok := vocab.filterTypes[inst.Type]
	if !ok {
		return nil, fmt.Errorf("filter %q (%s): the filter type declares no route fields", inst.Name, inst.Type)
	}
	if fields, ok := vocab.perInstance[inst.Type]; ok {
		reads, _ := fields(inst.Config)
		return reads, nil
	}
	return ft.first, nil
}

func (v *vocabulary) mustRegisterField(name string, view RouteView) Field {
	v.mu.Lock()
	defer v.mu.Unlock()
	if name == "" {
		panic("BUG: policy: route field registered with an empty name")
	}
	if _, dup := v.fields[name]; dup {
		panic("BUG: policy: route field " + name + " registered twice")
	}
	f := Field{name: name}
	v.fields[name] = f
	v.views[name] = view
	return f
}

func (v *vocabulary) mustRegisterFilterType(typeName string, reads, sets []Field) {
	v.mustRegisterUse(v.filterTypes, "filter type", "", typeName, reads, sets)
}

// mustExtendFilterTypeReads adds reads to the fields typeName declares it
// reads, for a type whose readers register after it (a match condition from
// its own package). typeName MUST already be declared.
func (v *vocabulary) mustExtendFilterTypeReads(typeName string, reads []Field) {
	v.mu.Lock()
	defer v.mu.Unlock()
	ft, declared := v.filterTypes[typeName]
	if !declared {
		panic("BUG: policy: reads of " + typeName + " extended before its filter type was declared")
	}
	for _, f := range reads {
		if _, known := v.fields[f.name]; !known {
			panic("BUG: policy: filter type " + typeName + " extended with unregistered field " + f.name)
		}
		if !slices.Contains(ft.first, f) {
			ft.first = append(ft.first, f)
		}
	}
	v.filterTypes[typeName] = ft
}

// mustExtendFilterTypeSets adds sets to the fields typeName declares it sets,
// for a type whose settable fields are extended from another package (such as
// BGP extending statement's settable fields from policychain's init). typeName
// MUST already be declared.
func (v *vocabulary) mustExtendFilterTypeSets(typeName string, sets []Field) {
	v.mu.Lock()
	defer v.mu.Unlock()
	ft, declared := v.filterTypes[typeName]
	if !declared {
		panic("BUG: policy: sets of " + typeName + " extended before its filter type was declared")
	}
	for _, f := range sets {
		if _, known := v.fields[f.name]; !known {
			panic("BUG: policy: filter type " + typeName + " extended with unregistered field " + f.name)
		}
		if !slices.Contains(ft.second, f) {
			ft.second = append(ft.second, f)
		}
	}
	v.filterTypes[typeName] = ft
}

func (v *vocabulary) mustRegisterInstanceFields(typeName string, fields InstanceFields) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if fields == nil {
		panic("BUG: policy: instance fields of " + typeName + " registered with no function")
	}
	if _, declared := v.filterTypes[typeName]; !declared {
		panic("BUG: policy: instance fields of " + typeName + " registered before its filter type")
	}
	if _, dup := v.perInstance[typeName]; dup {
		panic("BUG: policy: instance fields of " + typeName + " registered twice")
	}
	v.perInstance[typeName] = fields
}

func (v *vocabulary) mustRegisterDerivedAttachment(owner, name string, carries, settable func() []Field) {
	if owner == "" {
		panic("BUG: policy: attachment " + name + " registered with no owner plugin")
	}
	if carries == nil {
		panic("BUG: policy: attachment " + name + " registered with no carried fields function")
	}
	if settable == nil {
		panic("BUG: policy: attachment " + name + " registered with no settable fields function")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, dup := v.attachments[name]; dup {
		panic("BUG: policy: attachment " + name + " registered twice")
	}
	v.attachments[name] = fieldUse{owner: owner, carriesOf: carries, settableOf: settable}
}

// attachmentUse answers what attachment carries and lets a filter set, a
// derived attachment's fields resolved now. A derived field the vocabulary
// does not hold is a Ze defect, answered as an error. Callers MUST hold v.mu.
func (v *vocabulary) attachmentUse(attachment string) (fieldUse, error) {
	at, ok := v.attachments[attachment]
	if !ok {
		return fieldUse{}, errors.New("policy: no attachment " + attachment + " is registered, so its chain cannot be checked")
	}
	if at.carriesOf == nil {
		return at, nil
	}
	at.first, at.second = at.carriesOf(), at.settableOf()
	for _, f := range slices.Concat(at.first, at.second) {
		if _, known := v.fields[f.name]; !known {
			return fieldUse{}, errors.New("BUG: policy: attachment " + attachment + " derives unregistered field " + f.name)
		}
	}
	return at, nil
}

func (v *vocabulary) mustRegisterAttachment(owner, name string, carries, settable []Field, routeView bool) {
	if owner == "" {
		panic("BUG: policy: attachment " + name + " registered with no owner plugin")
	}
	v.mustRegisterUse(v.attachments, "attachment", owner, name, carries, settable)
	if !routeView {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, f := range carries {
		if v.views[f.name].Read == nil {
			panic("BUG: policy: route attachment " + name + " carries " + f.name + ", which a ribpolicy.Route does not hold")
		}
	}
	for _, f := range settable {
		if v.views[f.name].Written == nil {
			panic("BUG: policy: route attachment " + name + " lets a filter set " + f.name + ", which ribpolicy.Sets cannot write")
		}
	}
	use := v.attachments[name]
	use.routeView = true
	v.attachments[name] = use
}

// isRouteAttachment reports whether name was registered with
// MustRegisterRouteAttachment.
func (v *vocabulary) mustRegisterFieldSynonym(attachment string, field, named Field) {
	v.mu.Lock()
	defer v.mu.Unlock()
	at, err := v.attachmentUse(attachment)
	if err != nil {
		panic("BUG: policy: field synonym: " + err.Error())
	}
	if slices.Contains(at.first, field) {
		panic("BUG: policy: " + attachment + " carries " + field.name + ", so it needs no synonym")
	}
	if !slices.Contains(at.first, named) {
		panic("BUG: policy: " + attachment + " does not carry " + named.name + ", the synonym of " + field.name)
	}
	key := synonymKey{attachment: attachment, field: field}
	if _, dup := v.synonyms[key]; dup {
		panic("BUG: policy: " + attachment + " registers two synonyms for " + field.name)
	}
	v.synonyms[key] = named
}

// synonymHint answers, for the fields of want an attachment does not carry
// but names otherwise, the clause that names the field to use instead. It
// runs only on the refusal path.
func (v *vocabulary) synonymHint(attachment string, want []Field) string {
	var hint strings.Builder
	for _, f := range want {
		named, ok := v.synonyms[synonymKey{attachment: attachment, field: f}]
		if !ok {
			continue
		}
		hint.WriteString("; " + attachment + " names the " + f.name + " fact " + named.name +
			", so judge it there through a filter that reads " + named.name)
	}
	return hint.String()
}

func (v *vocabulary) isRouteAttachment(name string) bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.attachments[name].routeView
}

func (v *vocabulary) attachmentOwners() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	owners := make([]string, 0, len(v.attachments))
	for _, use := range v.attachments {
		owners = append(owners, use.owner)
	}
	slices.Sort(owners)
	return slices.Compact(owners)
}

func (v *vocabulary) declaredFilterTypes() []string {
	v.mu.RLock()
	defer v.mu.RUnlock()
	types := make([]string, 0, len(v.filterTypes))
	for name := range v.filterTypes {
		types = append(types, name)
	}
	slices.Sort(types)
	return types
}

func (v *vocabulary) mustRegisterUse(into map[string]fieldUse, kind, owner, name string, first, second []Field) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if _, dup := into[name]; dup {
		panic("BUG: policy: " + kind + " " + name + " registered twice")
	}
	for _, f := range slices.Concat(first, second) {
		if _, known := v.fields[f.name]; !known {
			panic("BUG: policy: " + kind + " " + name + " names unregistered field " + f.name)
		}
	}
	into[name] = fieldUse{owner: owner, first: slices.Clone(first), second: slices.Clone(second)}
}

func (v *vocabulary) checkChain(attachment string, reg *Registry, names []string) error {
	v.mu.RLock()
	defer v.mu.RUnlock()
	at, err := v.attachmentUse(attachment)
	if err != nil {
		return err
	}
	for _, name := range names {
		inst, ok := reg.Lookup(name)
		if !ok {
			continue
		}
		ft, ok := v.filterTypes[inst.Type]
		if !ok {
			return fmt.Errorf("%s filter %q (%s): the filter type declares no route fields, "+
				"so Ze cannot tell whether %s routes carry what it reads", attachment, name, inst.Type, attachment)
		}
		reads, sets := ft.first, ft.second
		if fields, ok := v.perInstance[inst.Type]; ok {
			reads, sets = fields(inst.Config)
			if extra := absent(slices.Concat(reads, sets), slices.Concat(ft.first, ft.second)); extra != "" {
				return fmt.Errorf("BUG: policy: %s instance %q names %s, which its filter type never declared", inst.Type, name, extra)
			}
		}
		if missing := absent(reads, at.first); missing != "" {
			return fmt.Errorf("%s filter %q (%s) reads %s, which %s routes do not carry%s; "+
				"remove it from this chain or use a filter that matches only %s",
				attachment, name, inst.Type, missing, attachment, v.synonymHint(attachment, reads), joinFields(at.first))
		}
		if missing := absent(sets, at.second); missing != "" {
			return fmt.Errorf("%s filter %q (%s) sets %s, which a filter at %s may not set; "+
				"remove it from this chain",
				attachment, name, inst.Type, missing, attachment)
		}
	}
	return nil
}

// absent returns, joined, the fields of want that have does not hold.
func absent(want, have []Field) string {
	var missing []string
	for _, f := range want {
		if !slices.Contains(have, f) {
			missing = append(missing, f.name)
		}
	}
	return strings.Join(missing, ", ")
}

func joinFields(fields []Field) string {
	names := make([]string, len(fields))
	for i, f := range fields {
		names[i] = f.name
	}
	return strings.Join(names, ", ")
}
