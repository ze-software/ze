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

	"github.com/ze-software/ze/internal/core/networkinstance"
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

// anyEntry stands for every entry of a list in a declared root, and alone for
// every root.
const anyEntry = "*"

// instanceList is the path of the list of network instances.
var instanceList = []string{networkinstance.ConfigRoot, networkinstance.InstanceListKey}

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
	nodes           []Cursor
	addressablePath string
	// entryPath is the whole path with "*" after each list, as a declared root
	// that crosses a list writes it.
	entryPath string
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
// including augment children below another module's root. Each projected path
// attaches to the most specific requested root in roots that covers it. The
// caller MUST supply the endpoint's declared module names and explicit root
// requests.
func NewProjectionPlan(schema *Resolved, modules, roots []string) (*ProjectionPlan, error) {
	p := &ProjectionPlan{validator: NewValidator(schema), sections: make(map[string][]projectionPath)}
	for _, module := range modules {
		if _, found := schema.Module(module); !found {
			return nil, opererr.New("Module "+quoted(module)+" is missing from the joined schema",
				"Ze cannot identify the values this plugin needs",
				"declare module "+quoted(module)+" in the plugin's Stage 1 registration")
		}
	}
	var discovered []projectionPath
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
				discovered = append(discovered, newProjectionPath(leaf, name, source))
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(discovered, func(a, b projectionPath) int {
		return strings.Compare(a.qualified, b.qualified)
	})
	for _, path := range discovered {
		root, ok := matchProjectionRoot(path, roots)
		if !ok {
			return nil, missingRootError(path, neededProjectionRoot(path))
		}
		p.sections[root] = append(p.sections[root], path)
	}
	return p, nil
}

// CheckRoots checks later Stage 1 root requests against the projected sections
// bound in this generation.
func (p *ProjectionPlan) CheckRoots(roots []string) error {
	for _, root := range p.Roots() {
		if !slices.Contains(roots, root) {
			return missingRootError(p.sections[root][0], root)
		}
	}
	return nil
}

func missingRootError(path projectionPath, needed string) error {
	leaf := path.nodes[len(path.nodes)-1]
	return opererr.New("Module "+quoted(leaf.Node().Module)+" declares "+path.qualified+" without requesting "+quoted(needed),
		"Ze can send the resolved values only with the requested section",
		"add "+quoted(needed)+" to wants-config in the plugin's Stage 1 registration")
}

// matchProjectionRoot answers the most specific root that covers path. A root
// that crosses a list compares with the path that names its entries.
func matchProjectionRoot(path projectionPath, roots []string) (string, bool) {
	bestRoot := ""
	bestScore := -1
	for _, root := range roots {
		target := path.addressablePath
		if strings.Contains(root, "/"+anyEntry+"/") {
			target = path.entryPath
		}
		score, ok := rootMatchSpecificity(root, target)
		if !ok {
			continue
		}
		if score > bestScore {
			bestRoot = root
			bestScore = score
		}
	}
	if bestScore < 0 {
		return "", false
	}
	return bestRoot, true
}

func rootMatchSpecificity(root, addressablePath string) (int, bool) {
	if root == anyEntry {
		return 0, addressablePath != ""
	}
	norm := strings.Trim(root, "/")
	if norm == "" {
		return 0, false
	}
	if addressablePath == norm {
		return len(norm), true
	}
	if !strings.HasPrefix(addressablePath, norm) {
		return 0, false
	}
	if addressablePath[len(norm)] == '/' {
		return len(norm), true
	}
	return 0, false
}

// addressableNodes returns the longest prefix of nodes that extractVisibleSubtree
// can address without traversing past a YANG list key map. It stops at and
// includes the first list node, or returns all nodes when no list is present.
func addressableNodes(nodes []Cursor) []Cursor {
	for i, cursor := range nodes {
		if cursor.Node().IsList() {
			return nodes[:i+1]
		}
	}
	return nodes
}

func neededProjectionRoot(path projectionPath) string {
	leaf := path.nodes[len(path.nodes)-1]
	leafModule := leaf.Node().Module
	if root, inInstance := instanceBlockRoot(path); inInstance {
		return root
	}
	addressable := addressableNodes(path.nodes)
	limit := min(len(addressable), len(path.nodes)-1)
	for i := range limit {
		if addressable[i].Node().Module == leafModule {
			return joinNodeNames(addressable[:i+1])
		}
	}
	if limit > 0 {
		return joinNodeNames(addressable[:limit])
	}
	return leaf.Node().Name
}

// instanceBlockRoot answers the root of the block of a network instance that
// path is in. A plugin gets such a block for each instance, and never the whole
// list, which holds the blocks of other features.
func instanceBlockRoot(path projectionPath) (string, bool) {
	block := len(instanceList)
	if len(path.nodes) <= block+1 {
		return "", false
	}
	for i, name := range instanceList {
		if path.nodes[i].Node().Name != name {
			return "", false
		}
	}
	return joinEntryNames(path.nodes[:block+1]), true
}

func joinNodeNames(nodes []Cursor) string {
	names := make([]string, len(nodes))
	for i, cursor := range nodes {
		names[i] = cursor.Node().Name
	}
	return strings.Join(names, "/")
}

// joinEntryNames writes nodes as a declared root does: "*" stands for the entry
// of each list on the way.
func joinEntryNames(nodes []Cursor) string {
	names := make([]string, 0, 2*len(nodes))
	for i, cursor := range nodes {
		names = append(names, cursor.Node().Name)
		if i == len(nodes)-1 {
			break
		}
		if cursor.Node().IsList() {
			names = append(names, anyEntry)
		}
	}
	return strings.Join(names, "/")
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
	path.addressablePath = joinNodeNames(addressableNodes(path.nodes))
	path.entryPath = joinEntryNames(path.nodes)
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
