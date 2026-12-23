// Design: docs/architecture/cli/command-namespacing.md -- the default instance and named instances
// Related: config.go -- ParseMap, which builds a Registry from a config
// Related: validate.go -- the name and table checks NewRegistry applies

package networkinstance

import (
	"slices"
	"strings"
	"sync/atomic"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// DefaultName names the instance every router has. It is built in, so no
	// configuration declares it.
	DefaultName = "default"
	// AllName is reserved so that a command can name every instance.
	AllName = "all"
	// LoopbackName is reserved because Linux always holds a device named lo,
	// and a named instance needs a device of its own name.
	LoopbackName = "lo"

	// DefaultTableID is the kernel table of the default instance, the Linux
	// main table (RT_TABLE_MAIN).
	DefaultTableID uint32 = 254
)

// Instance is one network instance.
type Instance struct {
	// Name is the instance name, DefaultName for the built-in one.
	Name string
	// TableID is the kernel routing table that holds the instance's routes.
	TableID uint32
	// Interfaces lists the configured interfaces assigned to the instance,
	// sorted. It is empty for the default instance, which holds every
	// interface no named instance lists: UnassignedInterfaces answers those.
	Interfaces []string
}

// Registry holds the named instances of one configuration. A nil Registry
// holds none, so it answers the default instance alone.
//
// Safe for concurrent use: nothing changes a Registry after NewRegistry.
type Registry struct {
	// named is sorted by name. NewRegistry checked every entry.
	named []Instance
}

// NewRegistry checks the named instances and returns the Registry that holds
// them. It refuses a name or a table ID that ValidateName or ValidateTableID
// refuses, a name or a table used twice, and an interface assigned to two
// instances. It keeps no reference to the caller's slices.
func NewRegistry(instances []Instance) (*Registry, error) {
	named := make([]Instance, 0, len(instances))
	for i := range instances {
		interfaces := slices.Sorted(slices.Values(instances[i].Interfaces))
		named = append(named, Instance{
			Name:       instances[i].Name,
			TableID:    instances[i].TableID,
			Interfaces: slices.Compact(interfaces),
		})
	}
	slices.SortStableFunc(named, func(a, b Instance) int { return strings.Compare(a.Name, b.Name) })

	tables := make(map[uint32]string, len(named))
	owners := make(map[string]string)
	for i := range named {
		instance := &named[i]
		if err := ValidateName(instance.Name); err != nil {
			return nil, err
		}
		if i > 0 && named[i-1].Name == instance.Name {
			return nil, duplicateNameRefusal(instance.Name)
		}
		if err := ValidateTableID(instance.Name, instance.TableID); err != nil {
			return nil, err
		}
		if holder, used := tables[instance.TableID]; used {
			return nil, duplicateTableRefusal(instance.Name, holder, instance.TableID)
		}
		tables[instance.TableID] = instance.Name
		for _, name := range instance.Interfaces {
			if holder, assigned := owners[name]; assigned {
				return nil, duplicateInterfaceRefusal(instance.Name, holder, name)
			}
			owners[name] = instance.Name
		}
	}
	return &Registry{named: named}, nil
}

// Named returns the named instances, sorted by name. The default instance is
// not among them. The caller owns the result.
func (r *Registry) Named() []Instance {
	if r == nil {
		return nil
	}
	named := slices.Clone(r.named)
	for i := range named {
		named[i].Interfaces = slices.Clone(named[i].Interfaces)
	}
	return named
}

// Instances returns the default instance, then the named ones sorted by name.
// The caller owns the result.
func (r *Registry) Instances() []Instance {
	return append([]Instance{{Name: DefaultName, TableID: DefaultTableID}}, r.Named()...)
}

func duplicateNameRefusal(name string) error {
	var problem, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": the name is declared twice")
	fix.Str("delete ").Str(instancePath(name))
	return opererr.New(problem.String(), "each network instance has one definition", fix.String())
}

func duplicateTableRefusal(name, holder string, id uint32) error {
	var problem, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": table ").Uint32(id).
		Str(" already belongs to network instance ").Str(holder)
	writeSetTableFix(&fix, name)
	return opererr.New(problem.String(), "two instances in one table would share their routes", fix.String())
}

func duplicateInterfaceRefusal(name, holder, iface string) error {
	var problem, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": interface ").Quoted(iface).
		Str(" already belongs to network instance ").Str(holder)
	fix.Str("delete ").Str(instancePath(name)).Str(" interface ").Str(commandWord(iface))
	return opererr.New(problem.String(), "an interface belongs to one network instance only", fix.String())
}

var globalRegistry atomic.Pointer[Registry]

// GetRegistry returns the instances of the running configuration, or nil when
// none was published. A nil Registry answers the default instance.
//
// Only the process that runs the network-instance plugin publishes one.
func GetRegistry() *Registry {
	return globalRegistry.Load()
}

// SetRegistry publishes the instances of the running configuration.
func SetRegistry(r *Registry) {
	globalRegistry.Store(r)
}
