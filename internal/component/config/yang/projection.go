// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: projection_walk.go -- resolve each instance in a configuration snapshot.

package yang

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
)

// ProjectionSource resolves all selected siblings together. The section is
// the read-only dependency in this snapshot, nil if absent. The answer MUST
// have one contribution per input in the same order.
type ProjectionSource func(section map[string]any, path string, ctx ReferenceContext) ([]ProjectionAnswer, error)

// ProjectionAnswer holds the fields a source supplies for one token.
// Family flags describe membership before inversion.
type ProjectionAnswer struct {
	Kind     string         `json:"kind"`
	IPv4     []netip.Prefix `json:"ipv4"`
	IPv6     []netip.Prefix `json:"ipv6"`
	Inverted bool           `json:"inverted"`
	HasIPv4  bool           `json:"has-ipv4"`
	HasIPv6  bool           `json:"has-ipv6"`
}

type projectionSource struct {
	read    string
	resolve ProjectionSource
}

// Written only during package initialization. A plan captures its functions.
var projectionSources = map[string]projectionSource{}

// RegisterProjectionSource associates a reference with a read dependency.
// The owning component MUST register it during init.
func RegisterProjectionSource(name, read string, resolve ProjectionSource) {
	switch {
	case name == "", read == "", resolve == nil:
		panic("BUG: incomplete projection registration for " + name)
	}
	if _, held := projectionSources[name]; held {
		panic("BUG: duplicate projection registration for " + name)
	}
	projectionSources[name] = projectionSource{read: read, resolve: resolve}
}

// ProjectionPlan belongs to one endpoint in one joined schema. Its zero
// value has no contracts. Safe for concurrent use with immutable snapshots.
type ProjectionPlan struct {
	validator *Validator
	sections  map[string][]projectionPath
}

type projectionPath struct {
	nodes     []Cursor
	qualified string
	name      string
	source    projectionSource
}

// WithProjections binds the external declarations to this generation of the
// linked graph. The caller MUST supply only the roots explicitly requested
// by their endpoints. A failed check leaves the original graph untouched.
func (r *Resolved) WithProjections(wants map[string][]string) (*Resolved, error) {
	modules := make(map[string][]string)
	for module, endpoint := range r.moduleEndpoints {
		modules[endpoint] = append(modules[endpoint], module)
	}
	joined := *r
	joined.projections = make(map[string]*ProjectionPlan, len(modules))
	for _, endpoint := range slices.Sorted(maps.Keys(modules)) {
		plan, err := NewProjectionPlan(&joined, modules[endpoint], wants[endpoint])
		if err != nil {
			return nil, fmt.Errorf("external plugin %q: %w", endpoint, err)
		}
		if len(plan.sections) != 0 {
			joined.projections[endpoint] = plan
		}
	}
	return &joined, nil
}

// Projection returns the endpoint's read-only plan, or nil if this schema
// has no projection for it. A transaction MUST use one schema throughout.
func (r *Resolved) Projection(endpoint string) *ProjectionPlan {
	return r.projections[endpoint]
}

// ProjectionEndpoints returns the external endpoints with projected sections.
func (r *Resolved) ProjectionEndpoints() []string {
	return slices.Sorted(maps.Keys(r.projections))
}

// ValidateProjections checks the supplied endpoints against the exact
// candidate and schema used for their reference checks. It runs no plugin.
func (v *Validator) ValidateProjections(endpoints []string, snapshot map[string]any) error {
	for _, endpoint := range endpoints {
		plan := v.schema.Projection(endpoint)
		if plan == nil {
			continue
		}
		for _, root := range plan.Roots() {
			if _, err := plan.Project(root, snapshot); err != nil {
				return fmt.Errorf("external plugin %q: %w", endpoint, err)
			}
		}
	}
	return nil
}

// Roots returns the requested sections that have a projection contract.
// It includes no inferred reads.
func (p *ProjectionPlan) Roots() []string {
	return slices.Sorted(maps.Keys(p.sections))
}

// NewProjectionPlan discovers every projected branch instantiated by modules,
// including augment children below another module's root. The caller MUST
// supply the endpoint's declared module names and explicit root requests.
func NewProjectionPlan(schema *Resolved, modules, roots []string) (*ProjectionPlan, error) {
	p := &ProjectionPlan{validator: NewValidator(schema), sections: make(map[string][]projectionPath)}
	for _, module := range modules {
		if _, found := schema.Module(module); !found {
			return nil, opererr.New("Module "+quoted(module)+" is missing from the joined schema",
				"Ze cannot identify the values this plugin needs",
				"declare module "+quoted(module)+" in the plugin's Stage 1 registration")
		}
	}
	for _, module := range schema.ConfModuleNames() {
		err := walkEntries(schema.ModuleRoot(module), func(leaf Cursor) error {
			if !isLeafNode(leaf) {
				return nil
			}
			// A grouping's source can differ from the module that used it.
			if !slices.Contains(modules, leaf.Node().Module) {
				return nil
			}
			if !representsConfig(leaf) {
				return nil
			}
			for _, name := range ReferenceSources(leaf.Node()) {
				source, held := projectionSources[name]
				if !held {
					continue
				}
				path := newProjectionPath(leaf, name, source)
				root := path.nodes[0].Node().Name
				p.sections[root] = append(p.sections[root], path)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, paths := range p.sections {
		slices.SortStableFunc(paths, func(a, b projectionPath) int {
			return strings.Compare(a.qualified, b.qualified)
		})
	}
	if err := p.CheckRoots(roots); err != nil {
		return nil, err
	}
	return p, nil
}

// CheckRoots checks both the original declaration and later Stage 1 requests
// against the projected paths in this generation.
func (p *ProjectionPlan) CheckRoots(roots []string) error {
	for _, root := range p.Roots() {
		if !slices.Contains(roots, root) {
			path := p.sections[root][0]
			leaf := path.nodes[len(path.nodes)-1]
			return opererr.New("Module "+quoted(leaf.Node().Module)+" declares "+path.qualified+" without requesting "+quoted(root),
				"Ze can send the resolved values only with the requested section",
				"add "+quoted(root)+" to wants-config in the plugin's Stage 1 registration")
		}
	}
	return nil
}

func newProjectionPath(leaf Cursor, name string, source projectionSource) projectionPath {
	path := projectionPath{name: name, source: source}
	for node := leaf; node.Node() != nil; node = dataParent(node) {
		path.nodes = append(path.nodes, node)
	}
	slices.Reverse(path.nodes)
	names := make([]string, len(path.nodes))
	for i, cursor := range path.nodes {
		node := cursor.Node()
		names[i] = node.Module + ":" + node.Name
	}
	path.qualified = strings.Join(names, "/")
	return path
}

// Reads returns the roots that can invalidate this section. A read grants
// no ownership and does not request delivery of that root.
func (p *ProjectionPlan) Reads(root string) []string {
	reads := make(map[string]struct{})
	for _, path := range p.sections[root] {
		reads[path.source.read] = struct{}{}
	}
	return slices.Sorted(maps.Keys(reads))
}

// Project returns the resolved JSON companion for one requested root.
// An empty string means no contract. An empty array clears previous answers.
// The caller MUST pass the whole active configuration in plugin map form.
func (p *ProjectionPlan) Project(root string, snapshot map[string]any) (string, error) {
	paths := p.sections[root]
	if len(paths) == 0 {
		return "", nil
	}
	walk := projectionWalk{validator: p.validator, records: make([]projectionRecord, 0)}
	for _, path := range paths {
		if err := walk.project(path, snapshot); err != nil {
			return "", err
		}
	}
	body, err := json.Marshal(walk.records)
	if err != nil {
		return "", err
	}
	return string(body), nil
}
