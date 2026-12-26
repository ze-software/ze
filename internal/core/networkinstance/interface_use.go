// Design: docs/architecture/cli/command-namespacing.md -- features of the default instance that name an interface of another one
// Related: validate.go -- configuredInterfaces, the interface names a config declares
// Related: devices.go -- InterfaceDevices, the kernel device of each interface
// Related: registry.go -- Registry, which says which instance an interface belongs to
// Related: address_source.go -- AddressSource, the addresses a feature gives an interface
// Related: instance_addresses.go -- configuredUnits, the walk over the units of a config

package networkinstance

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// InterfaceUseKind says what the values of an InterfaceUse are. Zero is
// invalid, so a registration that leaves it out is refused.
type InterfaceUseKind uint8

const (
	// InterfaceUseUnspecified is the invalid zero value.
	InterfaceUseUnspecified InterfaceUseKind = iota
	// InterfaceUseName marks values that each name one interface, by its name in
	// the config or by its kernel device.
	InterfaceUseName
	// InterfaceUsePattern marks values that each name one interface, every
	// interface whose name or device starts with the text before a final '*', or
	// with '@' the interfaces of a `policy interface-group`.
	InterfaceUsePattern
	// InterfaceUseLocalAddress marks values that are each an IP address the
	// feature expects this router to hold.
	InterfaceUseLocalAddress
)

// InterfaceUseValue is one value a config gives an InterfaceUse.
type InterfaceUseValue struct {
	// Value is the interface name, the pattern or the address, as configured.
	Value string
	// Path is the config path of the value, as an operator types it.
	Path string
}

// InstanceInterfaceValue is one interface that a config gives a feature in the
// named instance Instance.
type InstanceInterfaceValue struct {
	Instance string
	InterfaceUseValue
}

// InterfaceUse declares that a feature of the default network instance names
// interfaces, or local addresses, in the config. Such a feature cannot work on
// an interface of a named instance, so ValidateInterfaceUses refuses a value
// that names one.
type InterfaceUse struct {
	// Feature names the feature in a refusal, such as "a routing rule".
	Feature string
	// SchemaPaths lists the config leaves the use covers, separated by '/'.
	SchemaPaths []string
	// Kind says what Values answers.
	Kind InterfaceUseKind
	// Values lists the values root holds, in a fixed order. root is a whole
	// config in Tree.ToPluginMap form. Values MUST NOT change root and MUST be
	// safe for concurrent use. It leaves out a value of another form than Kind
	// says, such as the word "auto" for an address: the leaf's own check judges
	// that value.
	Values func(root map[string]any) []InterfaceUseValue
	// InInstance lists, by name or device, the interfaces root gives the feature
	// in a named instance, in a fixed order. ValidateInterfaceUses refuses one
	// outside that instance, and the kernel device of any instance. It is nil for
	// a feature that runs in the default instance only. The rules of Values hold
	// for it.
	InInstance func(root map[string]any) []InstanceInterfaceValue
	// SendsPackets says that the feature sends packets out of the interface a
	// value names. The kernel device of a named instance has the name of the
	// instance, and a packet sent there goes on by the routes of that instance.
	// So ValidateInterfaceUses also refuses a value that names an instance. Kind
	// is InterfaceUseName then.
	SendsPackets bool
}

// ErrInvalidInterfaceUse is returned for an InterfaceUse that is incomplete or
// covers a schema path another registration covers.
var ErrInvalidInterfaceUse = errors.New("networkinstance: invalid interface use")

var interfaceUses struct {
	sync.RWMutex
	registered []InterfaceUse
}

// RegisterInterfaceUse adds use to the uses ValidateInterfaceUses judges. A
// feature MUST call it during init. A feature that is not in the build
// registers nothing, so no list here names a feature. Safe for concurrent use.
func RegisterInterfaceUse(use InterfaceUse) error {
	if use.Feature == "" {
		return fmt.Errorf("%w: it names no feature", ErrInvalidInterfaceUse)
	}
	if use.Values == nil {
		return fmt.Errorf("%w: %s has no Values", ErrInvalidInterfaceUse, use.Feature)
	}
	if len(use.SchemaPaths) == 0 {
		return fmt.Errorf("%w: %s covers no schema path", ErrInvalidInterfaceUse, use.Feature)
	}
	if slices.Contains(use.SchemaPaths, "") {
		return fmt.Errorf("%w: %s covers an empty schema path", ErrInvalidInterfaceUse, use.Feature)
	}
	switch use.Kind {
	case InterfaceUseName, InterfaceUsePattern, InterfaceUseLocalAddress:
	case InterfaceUseUnspecified:
		return fmt.Errorf("%w: %s has no kind", ErrInvalidInterfaceUse, use.Feature)
	default:
		return fmt.Errorf("%w: %s has unknown kind %d", ErrInvalidInterfaceUse, use.Feature, use.Kind)
	}

	interfaceUses.Lock()
	defer interfaceUses.Unlock()
	for i := range interfaceUses.registered {
		held := &interfaceUses.registered[i]
		for _, path := range use.SchemaPaths {
			if slices.Contains(held.SchemaPaths, path) {
				return fmt.Errorf("%w: %s and %s both cover %q", ErrInvalidInterfaceUse, held.Feature, use.Feature, path)
			}
		}
	}
	use.SchemaPaths = slices.Clone(use.SchemaPaths)
	interfaceUses.registered = append(interfaceUses.registered, use)
	slices.SortStableFunc(interfaceUses.registered, func(a, b InterfaceUse) int {
		return strings.Compare(a.Feature, b.Feature)
	})
	return nil
}

// InterfaceUses returns the registered uses, sorted by feature. The caller owns
// the result. Safe for concurrent use.
func InterfaceUses() []InterfaceUse {
	interfaceUses.RLock()
	defer interfaceUses.RUnlock()
	uses := slices.Clone(interfaceUses.registered)
	for i := range uses {
		uses[i].SchemaPaths = slices.Clone(uses[i].SchemaPaths)
	}
	return uses
}

// ReplaceInterfaceUsesForTest makes uses the only registered ones and returns
// the function that puts the earlier ones back. Only a test calls it.
func ReplaceInterfaceUsesForTest(uses ...InterfaceUse) (restore func()) {
	interfaceUses.Lock()
	defer interfaceUses.Unlock()
	saved := interfaceUses.registered
	interfaceUses.registered = slices.Clone(uses)
	return func() {
		interfaceUses.Lock()
		defer interfaceUses.Unlock()
		interfaceUses.registered = saved
	}
}

// ValidateInterfaceUses refuses the first registered use that names an
// interface of a named instance of r, or an address only such interfaces hold.
// It judges further after the registered uses: a caller passes there a use whose
// values cannot be read from root alone.
//
// root is the whole config in Tree.ToPluginMap form, and kinds is what
// ValidateInterfaceCollisions takes. An address that an interface of the
// default instance also holds is accepted, and so is one that no interface of
// the config holds.
//
// A value can also name an interface by its device (InterfaceDevices). An
// interface with a `mac match` is found by its name alone, because no config
// says which device it is.
//
// It also refuses the first interface of InInstance that is outside its instance, or
// that is the name of an instance, its own included. Of a use with SendsPackets it
// refuses a value of Values that names an instance too.
func ValidateInterfaceUses(r *Registry, root map[string]any, kinds []string, further ...InterfaceUse) error {
	members := newMembership(r, root, kinds)
	named := r.Named()
	uses := append(InterfaceUses(), further...)
	for _, use := range uses {
		if use.InInstance == nil {
			continue
		}
		for _, value := range use.InInstance(root) {
			if use.Kind == InterfaceUseLocalAddress {
				if err := validateInInstanceLocalAddress(members, named, value); err != nil {
					return err
				}
				continue
			}
			// Before outside, which accepts an unknown name while the instance has a
			// `mac match` member.
			if namesInstance(named, value.Value) {
				return deviceInInstanceRefusal(value)
			}
			if owner, outside := members.outside(value.Instance, value.Value); outside {
				return outsideInstanceRefusal(value, owner)
			}
		}
	}
	for _, use := range uses {
		if !use.SendsPackets {
			continue
		}
		for _, value := range use.Values(root) {
			if namesInstance(named, value.Value) {
				return instanceDeviceRefusal(use, value)
			}
		}
	}
	if len(members.names) == 0 {
		return nil
	}
	for _, use := range uses {
		for _, value := range use.Values(root) {
			used := members.usedBy(use.Kind, value.Value)
			if used.name == "" {
				continue
			}
			return interfaceUseRefusal(use, value, used, members.instances[used.name])
		}
	}
	return nil
}

func interfaceUseRefusal(use InterfaceUse, value InterfaceUseValue, used usedMember, instance string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(value.Path).Str(": ")
	switch {
	case use.Kind == InterfaceUseLocalAddress:
		problem.Str("address ").Str(value.Value).Str(" is only on interface ").Quoted(used.name).Str(", which belongs to ")
	case used.device != "":
		problem.Quoted(value.Value).Str(" matches device ").Str(used.device).Str(" of interface ").
			Quoted(used.name).Str(", which belongs to ")
	case value.Value == used.name:
		problem.Str("interface ").Quoted(used.name).Str(" belongs to ")
	default:
		problem.Quoted(value.Value).Str(" matches interface ").Quoted(used.name).Str(", which belongs to ")
	}
	problem.Str(instanceSubject(instance))
	why.Str(use.Feature).Str(" works in the default network instance only")
	fix.Str("delete ").Str(instancePath(instance)).Str(" interface ").Str(commandWord(used.name))
	return opererr.New(problem.String(), why.String(), fix.String())
}

// instanceDeviceRefusal refuses a value that names a network instance, and with it the
// kernel device of that instance.
func instanceDeviceRefusal(use InterfaceUse, value InterfaceUseValue) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(value.Path).Str(": ").Quoted(value.Value).Str(" is a network instance, not an interface")
	why.Str(use.Feature).Str(" works in the default network instance only, and this one would send packets into ").
		Str(instanceSubject(value.Value)).Str(". Join two instances with an interface cross-connect")
	fix.Str("delete ").Str(value.Path)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// namesInstance reports whether value is the name of an instance in named, and with it
// of the kernel device of that instance.
func namesInstance(named []Instance, value string) bool {
	return slices.ContainsFunc(named, func(instance Instance) bool { return instance.Name == value })
}

// deviceInInstanceRefusal refuses a value of a named instance that names an instance:
// another one, or its own.
func deviceInInstanceRefusal(value InstanceInterfaceValue) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(value.Path).Str(": ").Quoted(value.Value).Str(" is a network instance, not an interface")
	why.Str(instanceSubject(value.Instance)).Str(" sends and receives only on its own interfaces, and ")
	if value.Value == value.Instance {
		why.Str("its own device sends a packet back to the routes it came from")
	} else {
		why.Str("this one would send packets into ").Str(instanceSubject(value.Value)).
			Str(". Join two instances with an interface cross-connect")
	}
	fix.Str("delete ").Str(value.Path)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// validateInInstanceLocalAddress checks a local-address use declared inside a
// named network instance. A zoned address (such as fe80::1%eth1) is judged by
// its zone interface; an unzoned address is accepted when an interface of
// value.Instance holds it or when no configured interface holds it, and refused
// when only interfaces outside value.Instance hold it.
func parseLocalAddress(text string) (netip.Addr, bool) {
	parsed, err := netip.ParseAddr(text)
	return parsed, err == nil
}

func validateInInstanceLocalAddress(members membership, named []Instance, value InstanceInterfaceValue) error {
	parsed, ok := parseLocalAddress(value.Value)
	// refuse-by-default: guards ValidateInterfaceUses -- text that is no address names no interface, and the leaf's own type refuses it.
	if !ok {
		return nil
	}
	if zone := parsed.Zone(); zone != "" {
		var zoned InstanceInterfaceValue
		zoned.Instance = value.Instance
		zoned.Value = zone
		zoned.Path = value.Path
		if namesInstance(named, zone) {
			return deviceInInstanceRefusal(zoned)
		}
		if owner, outside := members.outside(value.Instance, zone); outside {
			return outsideInstanceRefusal(zoned, owner)
		}
		return nil
	}
	holders := members.holders[parsed.Unmap()]
	if len(holders) == 0 {
		return nil
	}
	for _, name := range holders {
		if members.instances[name] == value.Instance {
			return nil
		}
	}
	return outsideInstanceAddressRefusal(value, holders[0], members.instances[holders[0]])
}

// outsideInstanceAddressRefusal refuses a local address in a named instance
// that is held only by interfaces outside that instance.
func outsideInstanceAddressRefusal(value InstanceInterfaceValue, holder, owner string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(value.Path).Str(": address ").Str(value.Value).Str(" is only on interface ").Quoted(holder)
	if owner == "" {
		problem.Str(", which is not in ").Str(instanceSubject(value.Instance))
	} else {
		problem.Str(", which belongs to ").Str(instanceSubject(owner)).Str(", not to ").Str(instanceSubject(value.Instance))
	}
	why.Str(instanceSubject(value.Instance)).Str(" binds only addresses on its own interfaces")
	fix.Str("delete ").Str(value.Path)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// outsideInstanceRefusal refuses a value that is not in its instance. owner is the
// named instance that has the interface, empty when none has it.
func outsideInstanceRefusal(value InstanceInterfaceValue, owner string) error {
	var problem, why, fix textbuf.Buffer
	problem.Str(value.Path).Str(": interface ").Quoted(value.Value)
	if owner == "" {
		problem.Str(" is not in ").Str(instanceSubject(value.Instance))
	} else {
		problem.Str(" belongs to ").Str(instanceSubject(owner)).Str(", not to ").Str(instanceSubject(value.Instance))
		fix.Str("delete ").Str(instancePath(owner)).Str(" interface ").Str(commandWord(value.Value)).Str(", then ")
	}
	why.Str(instanceSubject(value.Instance)).Str(" sends and receives only on its own interfaces")
	fix.Str("set ").Str(instancePath(value.Instance)).Str(" interface ").Str(commandWord(value.Value))
	return opererr.New(problem.String(), why.String(), fix.String())
}

// membership says which interfaces of one config belong to a named instance.
type membership struct {
	// names holds the members, sorted.
	names []string
	// instances maps a member to its instance.
	instances map[string]string
	// devices maps every configured interface to its kernel device.
	devices map[string]InterfaceDevice
	// groups reads the `policy interface-group` definitions.
	groups policygroup.Lookup
	// holders maps an address to the interfaces that hold it, sorted.
	holders map[netip.Addr][]string
}

// usedMember is the member a value names. The zero value is no member.
type usedMember struct {
	name string
	// device is set when the value names the device of the member, not its name.
	device string
}

func newMembership(r *Registry, root map[string]any, kinds []string) membership {
	m := membership{instances: make(map[string]string)}
	for _, instance := range r.Named() {
		for _, name := range instance.Interfaces {
			m.names = append(m.names, name)
			m.instances[name] = instance.Name
		}
	}
	slices.Sort(m.names)
	if len(m.names) > 0 || len(r.Named()) > 0 {
		m.devices = InterfaceDevices(root, kinds)
		policy, _ := root[policyRoot].(map[string]any) // no policy section defines no group
		m.groups = policygroup.FromSection(policy)
		m.holders = m.addressHolders(root, kinds)
	}
	return m
}

// usedBy answers the first member that value names, if it names one.
func (m *membership) usedBy(kind InterfaceUseKind, value string) usedMember {
	switch kind {
	case InterfaceUseName:
		return m.namedBy(value)
	case InterfaceUsePattern:
		return m.matchedBy(value)
	case InterfaceUseLocalAddress:
		return m.onlyHolder(value)
	case InterfaceUseUnspecified:
		panic("BUG: networkinstance: an interface use with no kind was registered")
	default:
		panic("BUG: networkinstance: an interface use of an unknown kind was registered")
	}
}

// namedBy answers the member called value, or else the one on the device value
// stands for: a configured name stands for its own device, and any other text
// is a device.
func (m *membership) namedBy(value string) usedMember {
	if _, member := m.instances[value]; member {
		return usedMember{name: value}
	}
	device := value
	if configured, ok := m.devices[value]; ok {
		device = configured.Name
	}
	// refuse-by-default: guards ValidateInterfaceUses -- a `mac match` of the default instance selects a device no config names, so there is none to compare.
	if device == "" {
		return usedMember{}
	}
	for _, name := range m.names {
		if m.devices[name].Name == device {
			return usedMember{name: name, device: device}
		}
	}
	return usedMember{}
}

// outside reports whether value names an interface that is not in instance, and the
// named instance that has it, if one has. A name that no interface of the config has
// can be the device of a `mac match` member, so it passes while instance has one.
func (m *membership) outside(instance, value string) (owner string, outside bool) {
	if used := m.namedBy(value); used.name != "" {
		owner = m.instances[used.name]
		return owner, owner != instance
	}
	if _, configured := m.devices[value]; configured {
		return "", true
	}
	for _, name := range m.names {
		if m.instances[name] == instance && m.devices[name].Name == "" {
			return "", false
		}
	}
	return "", true
}

// matchedBy answers the first member that pattern matches. A group matches what
// one of its interfaces matches.
func (m *membership) matchedBy(pattern string) usedMember {
	if !strings.HasPrefix(pattern, "@") {
		return m.matchedByText(pattern)
	}
	group, err := policygroup.ResolveInterface("interface", pattern, m.groups)
	// refuse-by-default: guards ValidateInterfaceUses -- a missing or wrong group names no interface, and the reference check of the leaf refuses it.
	if err != nil {
		return usedMember{}
	}
	for _, name := range group.Names {
		if used := m.matchedByText(name); used.name != "" {
			return used
		}
	}
	return usedMember{}
}

// matchedByText compares text with the name and the device of each member. A
// final '*' matches every ending.
func (m *membership) matchedByText(text string) usedMember {
	prefix, wildcard := strings.CutSuffix(text, "*")
	matches := func(candidate string) bool {
		if wildcard {
			return strings.HasPrefix(candidate, prefix)
		}
		return candidate == text
	}
	for _, name := range m.names {
		if matches(name) {
			return usedMember{name: name}
		}
		if device := m.devices[name].Name; device != "" && matches(device) {
			return usedMember{name: name, device: device}
		}
	}
	return usedMember{}
}

// onlyHolder answers the first interface that holds address when each one that
// holds it is a member, and no member in every other case. An address with a
// zone, such as fe80::1%eth0, is on the interface the zone names and on no other.
func (m *membership) onlyHolder(address string) usedMember {
	parsed, err := netip.ParseAddr(address)
	// refuse-by-default: guards ValidateInterfaceUses -- text that is no address names no interface, and the leaf's own type refuses it.
	if err != nil {
		return usedMember{}
	}
	if zone := parsed.Zone(); zone != "" {
		return m.namedBy(zone)
	}
	holders := m.holders[parsed.Unmap()]
	if len(holders) == 0 {
		return usedMember{}
	}
	for _, name := range holders {
		// refuse-by-default: guards ValidateInterfaceUses -- an interface of the default instance also holds the address, so the feature can use it.
		if _, member := m.instances[name]; !member {
			return usedMember{}
		}
	}
	return usedMember{name: holders[0]}
}

// policyRoot is the config root that holds the interface groups.
const policyRoot = "policy"

// interfaceLoopback is the container under `interface` that holds the units of
// the loopback. It is a container beside the lists of interfaces.
const interfaceLoopback = "loopback"

// interfaceDisable is the leaf that disables an interface or a unit. It has no
// value, so its presence disables.
const interfaceDisable = "disable"

// addressHolders maps each address root gives a unit to the interfaces that
// hold it. A unit with a vlan-id is the interface <entry>.<vlan-id>. The
// loopback container is a holder too, and it belongs to the default instance.
//
// Ze installs no address of a disabled interface or unit, so in the default
// instance neither is a holder. A disabled member stays one, or the config would
// be refused on the day the member is enabled.
func (m *membership) addressHolders(root map[string]any, kinds []string) map[netip.Addr][]string {
	holders := make(map[netip.Addr][]string)
	for _, unit := range configuredUnits(root, kinds) {
		if _, member := m.instances[unit.name]; !member && (unit.entryDisabled || unit.disabled) {
			continue
		}
		for _, address := range unitAddresses(unit.fields) {
			if !slices.Contains(holders[address], unit.name) {
				holders[address] = append(holders[address], unit.name)
			}
		}
	}
	for address := range holders {
		slices.Sort(holders[address])
	}
	return holders
}

// unitAddresses answers the addresses of one unit, without their prefix
// lengths. It leaves out text that is no prefix, which the leaf's type refuses.
func unitAddresses(unit map[string]any) []netip.Addr {
	var addresses []netip.Addr
	for _, family := range []string{"ipv4", "ipv6"} {
		block, _ := unit[family].(map[string]any) // a unit with no block of a family has no address of it
		for _, text := range configvalue.LeafList(block["address"]) {
			prefix, err := netip.ParsePrefix(text)
			if err != nil {
				continue
			}
			addresses = append(addresses, prefix.Addr().Unmap())
		}
	}
	return addresses
}
