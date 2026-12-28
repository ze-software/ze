// Design: docs/architecture/cli/command-namespacing.md -- `network { instance <name> { ... } }`
// Related: registry.go -- the Registry a parsed config builds
// Related: validate.go -- the checks a parsed instance passes

package networkinstance

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// ConfigRoot is the top-level YANG container that holds network instances.
	ConfigRoot = "network"
	// InstanceListKey is the YANG list under ConfigRoot, keyed by name.
	InstanceListKey = "instance"
	// TableLeaf is the leaf of an instance that holds its kernel table ID.
	TableLeaf = "table"
	// InterfaceLeaf is the leaf-list of an instance that names its interfaces.
	InterfaceLeaf = "interface"
)

// ParseConfig reads the JSON the plugin protocol delivers for ConfigRoot. See
// ParseMap for the shape and the refusals.
func ParseConfig(jsonData string) (*Registry, error) {
	var root map[string]any
	if err := json.Unmarshal([]byte(jsonData), &root); err != nil {
		return nil, fmt.Errorf("unmarshal network config: %w", err)
	}
	return ParseMap(root)
}

// ParseMap reads the network instances of a configuration in Tree.ToPluginMap
// form:
//
//	{"network": {"instance": {"<name>": {"table": "1001", "interface": ["eth0"]}}}}
//
// A configuration with no `network` block, or with an empty one, answers a
// Registry with no named instance. ParseMap refuses a value of another shape,
// an instance with no table, and everything NewRegistry refuses. It changes no
// state.
func ParseMap(root map[string]any) (*Registry, error) {
	network, err := childMap(root, ConfigRoot, ConfigRoot)
	if err != nil {
		return nil, err
	}
	entries, err := childMap(network, InstanceListKey, ConfigRoot+" "+InstanceListKey)
	if err != nil {
		return nil, err
	}
	instances := make([]Instance, 0, len(entries))
	for _, storageKey := range slices.Sorted(maps.Keys(entries)) {
		instance, err := parseInstance(storageKey, entries[storageKey])
		if err != nil {
			return nil, err
		}
		instances = append(instances, instance)
	}
	return NewRegistry(instances)
}

// childMap returns the map parent holds under key, an empty map when it holds
// none, and an error when the value is no map. path names the value in the
// error.
func childMap(parent map[string]any, key, path string) (map[string]any, error) {
	value, present := parent[key]
	// refuse-by-default: guards NewRegistry -- a config with no network block, or no instance in it, declares no named instance.
	if !present {
		return map[string]any{}, nil
	}
	child, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s config: expected object, got %T", path, value)
	}
	return child, nil
}

func parseInstance(storageKey string, value any) (Instance, error) {
	entry, ok := value.(map[string]any)
	if !ok {
		return Instance{}, fmt.Errorf("network instance %q config: expected object, got %T", storageKey, value)
	}
	name, err := configvalue.EntryKey(storageKey, entry)
	if err != nil {
		return Instance{}, fmt.Errorf("network instance: %w", err)
	}
	// The name comes first: every later refusal repeats it.
	if err := ValidateName(name); err != nil {
		return Instance{}, err
	}
	table, ok := configvalue.Int(entry[TableLeaf])
	if !ok {
		return Instance{}, missingTableRefusal(name)
	}
	if table < 0 {
		return Instance{}, tableRefusal(name, table)
	}
	if table > math.MaxUint32 {
		return Instance{}, tableRefusal(name, table)
	}
	return Instance{
		Name:       name,
		TableID:    uint32(table),
		Interfaces: configvalue.LeafList(entry[InterfaceLeaf]),
	}, nil
}

func missingTableRefusal(name string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": no usable table ID is set")
	why.Str("each network instance keeps its routes in a kernel table of its own, from ")
	writeTableRange(&why)
	writeSetTableFix(&fix, name)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// RemovedOrTableChangedInstances returns the named instances in running that
// candidate removes or moves to a different kernel table, sorted by instance
// name. The returned Instance entries carry running's TableID and Interfaces so
// pre-teardown callers see the departing resources. The built-in default
// instance is never included.
func RemovedOrTableChangedInstances(running, candidate map[string]any) ([]Instance, error) {
	runReg, err := ParseMap(running)
	if err != nil {
		return nil, err
	}
	candReg, err := ParseMap(candidate)
	if err != nil {
		return nil, err
	}
	runNamed := runReg.Named()
	if len(runNamed) == 0 {
		return nil, nil
	}
	candNamed := candReg.Named()
	candTables := make(map[string]uint32, len(candNamed))
	for _, inst := range candNamed {
		candTables[inst.Name] = inst.TableID
	}
	var removed []Instance
	for _, inst := range runNamed {
		if inst.Name == "" {
			continue
		}
		if inst.Name == DefaultName {
			continue
		}
		candTable, ok := candTables[inst.Name]
		if !ok {
			removed = append(removed, inst)
			continue
		}
		if candTable != inst.TableID {
			removed = append(removed, inst)
		}
	}
	return removed, nil
}

// InstanceNames returns the instance names from instances in order.
func InstanceNames(instances []Instance) []string {
	if len(instances) == 0 {
		return nil
	}
	names := make([]string, len(instances))
	for i, inst := range instances {
		names[i] = inst.Name
	}
	return names
}
