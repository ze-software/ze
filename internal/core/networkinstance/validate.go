// Design: docs/architecture/cli/command-namespacing.md -- names a network instance may take
// Related: registry.go -- NewRegistry, which applies these checks
// Related: config.go -- ParseMap, which reads the values they judge

package networkinstance

import (
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// MaxNameLen is the longest instance name in bytes. The instance's Linux
// device carries the name, and Linux holds 15 bytes and a terminator
// (IFNAMSIZ).
const MaxNameLen = 15

const (
	interfaceRoot   = "interface"
	interfaceVeth   = "veth"
	interfacePeer   = "peer"
	interfaceUnit   = "unit"
	interfaceVLANID = "vlan-id"
)

// ValidateName refuses a name no named instance may take: a reserved name, an
// empty or overlong one, and one with a character a device name cannot hold.
func ValidateName(name string) error {
	if why := reservedNameReason(name); why != "" {
		return nameRefusal(name, "the name is reserved", why)
	}
	if name == "" {
		return nameRefusal(name, "the name is empty", "every network instance needs a name")
	}
	if len(name) > MaxNameLen {
		var why textbuf.Buffer
		why.Str("the name has ").Int(int64(len(name))).Str(" bytes and a Linux device name holds at most ").Int(MaxNameLen)
		return nameRefusal(name, "the name is too long", why.String())
	}
	const badCharacter = "the name holds a character it cannot use"
	if err := naming.ValidateNodeName("network instance", name, MaxNameLen); err != nil {
		return nameRefusal(name, badCharacter,
			"a name holds letters, digits, '_', '-' and '.', and starts with a letter, a digit or '_'")
	}
	if strings.Contains(name, "..") {
		return nameRefusal(name, badCharacter, "a device name cannot hold two dots in a row")
	}
	return nil
}

// reservedNameReason says why Ze reserves name, or answers "" for a name it
// does not reserve.
func reservedNameReason(name string) string {
	switch name {
	case DefaultName:
		return "Ze always provides the default network instance"
	case AllName:
		return "all stands for every network instance in a command"
	case LoopbackName:
		return "Linux already has a device named lo"
	}
	return ""
}

func nameRefusal(name, what, why string) error {
	var problem, fix textbuf.Buffer
	problem.Str("network instance ").Quoted(name).Str(": ").Str(what)
	fix.Str("delete ").Str(instancePath(name))
	return opererr.New(problem.String(), why, fix.String())
}

// ValidateTableID refuses a table ID outside iprule.VRFTables, the range Ze
// holds for network instances. name is the instance the refusal names.
func ValidateTableID(name string, id uint32) error {
	if iprule.VRFTables.Contains(id) {
		return nil
	}
	return tableRefusal(name, int64(id))
}

// ValidateRouteTable refuses a table a Ze route cannot name. A route names
// DefaultTableID, the main table, or a table of iprule.VRFTables, whether or
// not a configured instance uses that number. Zero names no table, so it is
// refused like any other number.
//
// This is the one check of the tables a route may name. A caller that knows the
// route or the setting the number came from adds that to the refusal. The check
// allocates nothing when it accepts id.
func ValidateRouteTable(id uint32) error {
	if id == DefaultTableID {
		return nil
	}
	if iprule.VRFTables.Contains(id) {
		return nil
	}
	var problem, why, fix textbuf.Buffer
	problem.Str("route table ").Uint32(id).Str(" is not a table a route can name")
	why.Str("a route belongs to the main table, ").Uint32(DefaultTableID).
		Str(", or to a network instance table, ")
	writeTableRange(&why)
	why.Str(", and other tables have other owners")
	fix.Str("name table ").Uint32(DefaultTableID).Str(" for the main table, or the table of a network instance, ")
	writeTableRange(&fix)
	return opererr.New(problem.String(), why.String(), fix.String())
}

func tableRefusal(name string, id int64) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(instanceSubject(name)).Str(": table ").Int(id).Str(" is outside ")
	writeTableRange(&problem)
	why.Str("Ze holds tables ")
	writeTableRange(&why)
	why.Str(" for network instances, and other tables have other owners")
	writeSetTableFix(&fix, name)
	return opererr.New(problem.String(), why.String(), fix.String())
}

func writeTableRange(b *textbuf.Buffer) {
	b.Uint32(iprule.VRFTables.First).Str(" to ").Uint32(iprule.VRFTables.Last)
}

func writeSetTableFix(b *textbuf.Buffer, name string) {
	b.Str("set ").Str(instancePath(name)).Str(" table <unused ID from ")
	writeTableRange(b)
	b.Byte('>')
}

// ValidateInterfaceCollisions refuses a named instance whose name is also the
// name of a configured interface, because both need a device of that name.
//
// root is the whole configuration in Tree.ToPluginMap form. kinds names the
// lists under `interface` whose entries are interfaces (ethernet, veth, ...).
// The caller derives kinds from the compiled schema, which this package cannot
// read: `interface { loopback { unit ... } }` has the shape of a list and is
// none, so guessing kinds from root would invent interfaces.
//
// The names compared are the ones the `configured-interface` reference source
// accepts (internal/component/iface, configuredInterfaceNames).
func ValidateInterfaceCollisions(r *Registry, root map[string]any, kinds []string) error {
	configured := configuredInterfaces(root, kinds)
	for _, instance := range r.Named() {
		path, collides := configured[instance.Name]
		if !collides {
			continue
		}
		var problem, why, fix textbuf.Buffer
		problem.Str(instanceSubject(instance.Name)).Str(": an interface has the same name")
		why.Str(path).Str(" creates device ").Str(instance.Name).Str(", and the network instance needs a device of that name")
		fix.Str("delete ").Str(instancePath(instance.Name))
		return opererr.New(problem.String(), why.String(), fix.String())
	}
	return nil
}

// configuredInterfaces maps each interface name root declares to the config
// path that declares it: every list entry, the peer end of a veth, and every
// unit with a vlan-id as <entry>.<vlan-id>. The first path in kind and entry
// order wins, so one config gives one refusal.
func configuredInterfaces(root map[string]any, kinds []string) map[string]string {
	section, _ := root[interfaceRoot].(map[string]any) // no interface section declares no interface
	configured := make(map[string]string)
	add := func(name, path string) {
		if _, held := configured[name]; !held {
			configured[name] = path
		}
	}
	for _, kind := range slices.Sorted(slices.Values(kinds)) {
		entries, _ := section[kind].(map[string]any) // an absent kind declares no entry
		for _, name := range slices.Sorted(maps.Keys(entries)) {
			var b textbuf.Buffer
			path := b.Str(interfaceRoot).Byte(' ').Str(kind).Byte(' ').Str(name).String()
			add(name, path)
			entry, _ := entries[name].(map[string]any) // an empty entry has no peer and no unit
			if kind == interfaceVeth {
				addVethPeer(add, path, entry)
			}
			addVLANUnits(add, name, path, entry)
		}
	}
	return configured
}

func addVethPeer(add func(name, path string), path string, entry map[string]any) {
	peer, _ := entry[interfacePeer].(string) // a veth with no peer leaf names no second device
	if peer != "" {
		add(peer, path+" "+interfacePeer)
	}
}

func addVLANUnits(add func(name, path string), parent, path string, entry map[string]any) {
	units, _ := entry[interfaceUnit].(map[string]any) // an entry with no unit declares no VLAN
	for _, id := range slices.Sorted(maps.Keys(units)) {
		unit, _ := units[id].(map[string]any)       // an empty unit carries no vlan-id
		vlanID, _ := unit[interfaceVLANID].(string) // a unit with no vlan-id is its parent's device
		if vlanID == "" {
			continue
		}
		add(parent+"."+vlanID, path+" "+interfaceUnit+" "+id)
	}
}

// instanceSubject starts a refusal about a named instance.
func instanceSubject(name string) string {
	return "network instance " + name
}

// instancePath is the config path of a named instance, as an operator types it.
func instancePath(name string) string {
	return ConfigRoot + " " + InstanceListKey + " " + commandWord(name)
}

// commandWord quotes text where the command line needs it.
func commandWord(text string) string {
	return configtext.QuoteCommandWord(text)
}
