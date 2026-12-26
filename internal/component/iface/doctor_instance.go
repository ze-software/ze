// Design: docs/architecture/doctor-and-health-checks.md -- runtime health check of the named network instances
// Related: instance_config.go -- instanceMembers, which says what is in which instance
// Related: instance_place.go -- placeInterfaces, which makes what this check looks for
// Related: running_config.go -- runningConfig, the config the kernel is compared with
// Related: register_doctor_instance.go -- installs the check
//
// The check compares the kernel with the network instances of the running config. It
// writes nothing. Each part of the kernel it cannot read gives a finding that says so,
// and never one that calls the instance healthy or broken.

package iface

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/iprule"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/rtproto"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// codeDoctorInstanceDevice names the VRF device of a network instance that is
	// missing, wrong or somebody else's, or whose table does not end its lookups.
	codeDoctorInstanceDevice = "doctor-instance-device"
	// codeDoctorInstanceMember names an interface that is not in its network instance.
	codeDoctorInstanceMember = "doctor-instance-member"
	// codeDoctorInstanceRules names a routing rule that a named instance needs and the
	// kernel lacks, or one that comes before the rules of Ze.
	codeDoctorInstanceRules = "doctor-instance-rules"
	// codeDoctorInstanceSockets names a kernel setting that lets a socket of the default
	// instance receive the packets of the others.
	codeDoctorInstanceSockets = "doctor-instance-sockets"
)

// fixInstanceRestart brings the kernel to the running config. A reload of a config
// that did not change applies nothing, so it is no fix. Shared with listener
// waiting reports via networkinstance.MissingDeviceFix so the two findings never
// disagree.
var fixInstanceRestart = networkinstance.MissingDeviceFix()

const fixListVRF = "ip -details link show type vrf"

// instanceDoctorCheck runs in the daemon only, because the backend and the running config
// live there. Before a start, the kernel capability check answers for a named instance.
var instanceDoctorCheck = diagnostic.DoctorCheck{
	Name:         "iface-network-instances",
	Phase:        diagnostic.DoctorPhaseRuntime,
	Order:        744,
	Component:    reportSourceIface,
	Dependencies: []string{"interface-backend"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes: []string{
		codeDoctorInstanceDevice,
		codeDoctorInstanceMember,
		codeDoctorInstanceRules,
		codeDoctorInstanceSockets,
	},
	Check: checkInstances,
}

// instanceFamily is an address family that the kernel has.
type instanceFamily struct {
	v6    bool
	rules []InstalledRule
	// unread is why the rules could not be read.
	unread error
}

// readFamilies reads the routing rules of each family. It leaves IPv6 out when the kernel
// runs without it (ipv6.disable=1): there is then no IPv6 packet, and so no rule or route
// that an instance lacks.
func readFamilies(kernel InstanceBackend) []instanceFamily {
	families := make([]instanceFamily, 0, len(instanceRuleFamilies))
	for _, v6 := range instanceRuleFamilies {
		rules, err := kernel.InstanceRules(v6)
		if errors.Is(err, ErrAddressFamilyAbsent) {
			continue
		}
		families = append(families, instanceFamily{v6: v6, rules: rules, unread: err})
	}
	return families
}

// instanceInspection is one run of the check.
type instanceInspection struct {
	cfg    *ifaceConfig
	wanted []networkinstance.Instance
	// links are the interfaces of the kernel by name. It is nil when they cannot be read.
	links map[string]*InterfaceInfo
	// devices are the VRF devices of the kernel by name.
	devices map[string]InstanceDevice
	// configured names the interface of the config that each kernel device is. It is nil
	// while links is.
	configured map[string]string
	// foreign are the VRF devices that neither Ze made nor the config names.
	foreign  []InstanceDevice
	findings []diagnostic.Diagnostic
}

// checkInstances reports what of the named network instances the kernel does not hold. On
// a router with none it asks the kernel for its VRF devices only, and reports what an
// earlier run left, and what a VRF device made by hand changes. Safe for concurrent use.
func checkInstances(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	cfg := runningConfig.Load()
	if cfg == nil {
		return instancesNotApplied(ctx)
	}
	c := &instanceInspection{cfg: cfg, wanted: cfg.Instances.Named()}
	backend := GetBackend()
	kernel, capable := backend.(InstanceBackend)
	if !capable {
		if len(c.wanted) > 0 {
			c.add(codeDoctorInstanceDevice, diagnostic.SeverityWarning,
				"Ze cannot check the named network instances, because the running interface backend holds none", "ze show interface")
		}
		return c.findings
	}

	devices, devicesErr := kernel.ListInstanceDevices()
	if devicesErr != nil {
		c.unread(codeDoctorInstanceDevice, "the VRF devices", devicesErr, fixListVRF)
	}
	if len(c.wanted) == 0 && len(devices) == 0 {
		return c.findings
	}
	infos, err := backend.ListInterfaces()
	if err != nil {
		c.unread(codeDoctorInstanceMember, "the interfaces", err, "ip -details link show")
	} else {
		c.links = make(map[string]*InterfaceInfo, len(infos))
		for i := range infos {
			c.links[infos[i].Name] = &infos[i]
		}
	}
	if devicesErr == nil {
		c.judgeDevices(devices)
		if c.links != nil {
			bound := cfg.bindDevices(infos)
			known := cfg.interfaceDevices(bound)
			c.configured = make(map[string]string, len(known))
			for name := range known {
				c.configured[known[name].Device] = name
			}
			c.judgeMembers(cfg.instanceMembers(bound))
			c.judgePolicies(known)
		}
	}
	families := readFamilies(kernel)
	c.judgeUnreachableDefaults(kernel, families)
	c.judgeRules(families)
	if len(c.wanted) > 0 {
		c.judgeSockets()
	}
	return c.findings
}

// instancesNotApplied answers for a process whose interface component applied no config.
// The saved config tells whether that hides anything.
func instancesNotApplied(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, isTree := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards instanceDoctorCheck -- with no parsed config no named instance is known, and the config checks report why there is none
	if !isTree {
		return nil
	}
	if tree == nil {
		return nil
	}
	network := tree.GetContainer(networkinstance.ConfigRoot)
	if network == nil {
		return nil
	}
	if len(network.GetList(networkinstance.InstanceListKey)) == 0 {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code: codeDoctorInstanceDevice, Severity: diagnostic.SeverityWarning,
		Message: "Ze cannot check the named network instances of the config, because the interface component has applied no config in this daemon",
		Fix:     "ze show warnings",
	}}
}

func (c *instanceInspection) add(code string, severity diagnostic.Severity, message, fix string) {
	c.findings = append(c.findings, diagnostic.Diagnostic{Code: code, Severity: severity, Message: message, Fix: fix})
}

// unread reports a part of the kernel that gave no answer. look is the command that asks
// for the same by hand.
func (c *instanceInspection) unread(code, what string, err error, look string) {
	var message textbuf.Buffer
	message.Str("Ze cannot read ").Str(what).
		Str(" from the kernel, so it cannot tell whether the network instances are as configured: ").Err(err)
	c.add(code, diagnostic.SeverityWarning, message.String(), look)
}

// aboutInstance starts the message of a finding on one instance.
func aboutInstance(name string) *textbuf.Buffer {
	var message textbuf.Buffer
	return message.Str("network instance ").Str(name).Str(": ")
}

// judgeDevices sorts the VRF devices of the kernel, and reports each instance whose own is
// not as Ze makes it.
func (c *instanceInspection) judgeDevices(devices []InstanceDevice) {
	c.devices = make(map[string]InstanceDevice, len(devices))
	for _, device := range devices {
		c.devices[device.Name] = device
	}
	for i := range c.wanted {
		c.judgeDevice(&c.wanted[i])
	}
	for _, name := range slices.Sorted(maps.Keys(c.devices)) {
		if c.isWanted(name) {
			continue
		}
		device := c.devices[name]
		if !isInstanceOfZe(&device) {
			c.foreign = append(c.foreign, device)
			if instance, shared := c.instanceWithTable(device.Table); shared {
				c.addDelete(diagnostic.SeverityError,
					aboutInstance(instance).Str("the VRF device ").Str(name).Str(", which Ze did not make, has table ").Uint32(device.Table).
						Str(" too, so the packets of its interfaces take the routes of this instance"), name, "")
			}
			continue
		}
		c.addDelete(diagnostic.SeverityWarning,
			aboutInstance(name).Str("the kernel still holds its device, and the running config has no such instance. An interface in it does not reach the default instance"), name, "")
	}
}

// instanceWithTable answers the instance of the config that has the table.
func (c *instanceInspection) instanceWithTable(table uint32) (name string, found bool) {
	for i := range c.wanted {
		if c.wanted[i].TableID == table {
			return c.wanted[i].Name, true
		}
	}
	return "", false
}

func (c *instanceInspection) isWanted(name string) bool {
	return slices.ContainsFunc(c.wanted, func(instance networkinstance.Instance) bool { return instance.Name == name })
}

func (c *instanceInspection) judgeDevice(instance *networkinstance.Instance) {
	name := instance.Name
	message := aboutInstance(name)
	device, found := c.devices[name]
	if !found {
		fix := fixInstanceRestart
		if link, taken := c.links[name]; taken {
			message.Str("a device of type ").Str(link.Type).Str(" has the name that its VRF device needs")
			fix = deleteFix(name, c.links) + " && " + fixInstanceRestart
		} else {
			message.Str("its VRF device is missing")
		}
		if len(instance.Interfaces) > 0 {
			message.Str(", so these interfaces are not in it: ").Join(instance.Interfaces, ", ")
		}
		c.add(codeDoctorInstanceDevice, diagnostic.SeverityError, message.String(), fix)
		return
	}
	ofZe := isInstanceOfZe(&device)
	if device.Table != instance.TableID {
		message.Str("its VRF device has table ").Uint32(device.Table).Str(" and the config says ").Uint32(instance.TableID).
			Str(". The kernel cannot change the table of a VRF device, so it has to be made again")
		if !ofZe {
			c.addDelete(diagnostic.SeverityError, message.Str(", and Ze did not make this one"), name, " && "+fixInstanceRestart)
			return
		}
		c.add(codeDoctorInstanceDevice, diagnostic.SeverityError, message.String(), fixInstanceRestart)
		return
	}
	if !ofZe {
		c.add(codeDoctorInstanceDevice, diagnostic.SeverityError,
			message.Str("its VRF device does not carry the mark of Ze, so Ze counts its interfaces as interfaces of the default instance").String(),
			"ip link set dev "+shellWord(name)+" alias "+instanceAlias)
	}
	link, read := c.links[name]
	if !read {
		return
	}
	if link.AdminState == AdminStateDown {
		c.add(codeDoctorInstanceDevice, diagnostic.SeverityError,
			aboutInstance(name).Str("its VRF device is down, and an instance forwards packets only while the device is up").String(),
			"ip link set dev "+shellWord(name)+" up")
	}
}

// judgeMembers reports each interface that is not where the config puts it.
func (c *instanceInspection) judgeMembers(members []instanceMember) {
	named := make(map[string]bool, len(members))
	for i := range members {
		named[members[i].Device] = true
		c.judgeMember(&members[i])
	}
	instanceAt := make(map[int]string, len(c.wanted))
	for i := range c.wanted {
		if device, found := c.devices[c.wanted[i].Name]; found {
			instanceAt[device.Index] = device.Name
		}
	}
	for _, name := range slices.Sorted(maps.Keys(c.links)) {
		instance, inside := instanceAt[c.links[name].MasterIndex]
		if !inside {
			continue
		}
		if named[name] {
			continue // judgeMember reported it, or it is in its place.
		}
		c.add(codeDoctorInstanceMember, diagnostic.SeverityError,
			aboutInstance(instance).Str("the kernel has interface ").Quoted(name).
				Str(" in it, and the running config does not, so its packets take the routes of the wrong instance").String(),
			"ip link set dev "+shellWord(name)+" nomaster")
	}
}

func (c *instanceInspection) judgeMember(member *instanceMember) {
	home, made := c.devices[member.Instance]
	if !made {
		return // The finding on the device lists the interface.
	}
	message := aboutInstance(member.Instance).Str("interface ").Quoted(member.Name)
	link, present := c.links[member.Device]
	if !present {
		switch {
		case member.Disabled: // Ze neither makes the device nor misses it.
		case member.Created:
			c.add(codeDoctorInstanceMember, diagnostic.SeverityError,
				message.Str(" is not in it, because the device that Ze made for the interface is gone").String(), fixInstanceRestart)
		default:
			c.add(codeDoctorInstanceMember, diagnostic.SeverityWarning,
				message.Str(" is not in it yet, because the kernel has no device for it, or has two that fit its selector: a network card is not in the machine, or a PPPoE session is not up. "+
					"Ze puts it in the instance when its device appears, with no commit").String(), "ze show interface")
		}
		return
	}
	if link.MasterIndex == home.Index {
		return
	}
	switch holder := c.linkAt(link.MasterIndex); {
	case link.MasterIndex == 0:
		message.Str(" is in the default instance")
	case holder == "":
		message.Str(" is under another device")
	default:
		message.Str(" is under the device ").Quoted(holder)
	}
	message.Str(", so its packets do not take the routes of its own instance")
	device := shellWord(member.Device)
	fix := "ip link set dev " + device + " master " + shellWord(member.Instance)
	if !member.Disabled && link.AdminState == AdminStateDown {
		fix += " && ip link set dev " + device + " up"
	}
	c.add(codeDoctorInstanceMember, diagnostic.SeverityError, message.String(), fix)
}

// deleteFix answers the command that deletes the device name. The kernel puts each interface
// under it in the default instance as it is, so the command sets down those that are up, and
// deletes the device only then. links are the interfaces of the kernel, or nil when they are
// not known.
func deleteFix(name string, links map[string]*InterfaceInfo) string {
	var fix textbuf.Buffer
	for _, member := range upUnder(name, links) {
		fix.Str("ip link set dev ").Str(shellWord(member)).Str(" down && ")
	}
	return fix.Str("ip link delete ").Str(shellWord(name)).String()
}

// upUnder answers the interfaces of links that are up and have the device name as their master.
func upUnder(name string, links map[string]*InterfaceInfo) []string {
	holder, found := links[name]
	// refuse-by-default: guards deleteFix -- a listing without the device names no interface under it
	if !found {
		return nil
	}
	var members []string
	for _, member := range slices.Sorted(maps.Keys(links)) {
		link := links[member]
		if link.MasterIndex == holder.Index && link.AdminState != AdminStateDown {
			members = append(members, member)
		}
	}
	return members
}

// addDelete adds a finding on the device name that ends with its deletion, and says what the
// command does to the interfaces under it.
func (c *instanceInspection) addDelete(severity diagnostic.Severity, message *textbuf.Buffer, name, then string) {
	if members := upUnder(name, c.links); len(members) > 0 {
		message.Str(". The command first sets down ").Join(members, ", ").
			Str(", which would run in the default instance without that device")
	}
	c.add(codeDoctorInstanceDevice, severity, message.String(), deleteFix(name, c.links)+then)
}

// linkAt answers the name of the interface with that index, or "" when there is none.
func (c *instanceInspection) linkAt(index int) string {
	for name, link := range c.links {
		if link.Index == index {
			return name
		}
	}
	return ""
}

// judgePolicies reports each interface that a policy route names and that is in a VRF
// device made by hand. known holds the kernel device of each configured interface.
func (c *instanceInspection) judgePolicies(known map[string]instanceMember) {
	for i := range c.foreign {
		device := &c.foreign[i]
		for _, name := range slices.Sorted(maps.Keys(c.links)) {
			if c.links[name].MasterIndex != device.Index {
				continue
			}
			for j := range c.cfg.PolicyNames {
				policy := &c.cfg.PolicyNames[j]
				configured := name
				if target, found := known[policy.Name]; found {
					if target.Device != name {
						continue
					}
					configured = policy.Name
				} else if !policy.matches(name) {
					continue
				}
				c.reportPolicyBehind(policy.Policy, configured, name, device)
			}
		}
	}
}

// reportPolicyBehind reports a policy route on an interface in a VRF device made by hand.
// configured is the name of the interface in the config, and name that of its device.
func (c *instanceInspection) reportPolicyBehind(policy, configured, name string, device *InstanceDevice) {
	var message textbuf.Buffer
	message.Str("policy route ").Str(policy).Str(" acts on interface ").Quoted(configured).
		Str(" only for the packets that table ").Uint32(device.Table).Str(" has no route for, because the VRF device ").
		Str(device.Name).Str(", which Ze did not make, holds that interface. With the device configured as a network instance the policy comes first")
	fix, possible := c.configureForeign(device)
	if !possible {
		fix = "ip link set dev " + shellWord(name) + " nomaster"
	}
	c.add(codeDoctorInstanceMember, diagnostic.SeverityWarning, message.String(), fix)
}

// configureForeign answers the config lines with which Ze takes over a VRF device made by
// hand, with every interface it holds: one that no line names would leave the device. It is
// not possible for a device that placeInterfaces or the config checks refuse, for one with
// an interface that the config does not have, and while the interfaces are unread.
func (c *instanceInspection) configureForeign(device *InstanceDevice) (lines string, possible bool) {
	if device.Alias != "" {
		return "", false
	}
	if c.configured == nil {
		return "", false
	}
	if networkinstance.ValidateName(device.Name) != nil {
		return "", false
	}
	if networkinstance.ValidateTableID(device.Name, device.Table) != nil {
		return "", false
	}
	if _, taken := c.instanceWithTable(device.Table); taken {
		return "", false
	}
	var tb textbuf.Buffer
	tb.Str("set network instance ").Str(device.Name).Str(" table ").Uint32(device.Table)
	for _, name := range slices.Sorted(maps.Keys(c.links)) {
		if c.links[name].MasterIndex != device.Index {
			continue
		}
		configured, known := c.configured[name]
		if !known {
			return "", false
		}
		tb.Str("; set network instance ").Str(device.Name).Str(" interface ").Str(configured)
	}
	return tb.String(), true
}

// shellWord answers name as one word of a shell. The kernel allows characters in the name
// of an interface that a shell acts on.
func shellWord(name string) string {
	plain := !strings.ContainsFunc(name, func(r rune) bool {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return false
		default:
			return !strings.ContainsRune("-_.@:", r)
		}
	})
	if plain {
		return name
	}
	return "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
}

// ipCommand answers the start of an iproute2 command for the family, and its name.
func ipCommand(v6 bool) (command, family string) {
	if v6 {
		return "ip -6 ", "IPv6"
	}
	return "ip ", "IPv4"
}

// judgeUnreachableDefaults reports each instance whose table does not end a lookup that
// finds no route.
func (c *instanceInspection) judgeUnreachableDefaults(kernel InstanceBackend, families []instanceFamily) {
	for i := range c.wanted {
		instance := &c.wanted[i]
		for f := range families {
			v6 := families[f].v6
			command, family := ipCommand(v6)
			held, err := kernel.HasUnreachableDefault(instance.TableID, v6)
			var tb textbuf.Buffer
			if err != nil {
				what := "the unreachable " + family + " default route of network instance " + instance.Name
				c.unread(codeDoctorInstanceDevice, what, err,
					tb.Str(command).Str("route show table ").Uint32(instance.TableID).String())
				continue
			}
			if held {
				continue
			}
			c.add(codeDoctorInstanceDevice, diagnostic.SeverityError,
				aboutInstance(instance.Name).Str("table ").Uint32(instance.TableID).Str(" has no unreachable default route for ").Str(family).
					Str(", so a packet that the table has no route for leaves by the default instance").String(),
				// With the protocol of the interface component, because Ze deletes no other.
				tb.Str(command).Str("route replace unreachable default table ").Uint32(instance.TableID).
					Str(" metric ").Uint32(iprule.UnreachableDefaultMetric).
					Str(" protocol ").Int(int64(rtproto.Iface)).String())
		}
	}
}

// judgeRules reports the routing rules. With a named instance it reports what a lookup
// lacks and what comes before local delivery. With a VRF device made by hand it lists the
// rules that act after the table of that device.
func (c *instanceInspection) judgeRules(families []instanceFamily) {
	behind := make([][]string, len(c.foreign))
	for f := range families {
		v6, rules := families[f].v6, families[f].rules
		command, family := ipCommand(v6)
		if err := families[f].unread; err != nil {
			c.unread(codeDoctorInstanceRules, "the "+family+" routing rules", err, command+"rule show")
			continue
		}
		held := make(map[InstanceRule]bool)
		for i := range rules {
			held[rules[i].Rule] = true
		}
		if len(c.wanted) > 0 {
			c.judgeL3mdevRule(held, v6)
			c.judgeLocalRule(rules, held, v6)
			c.judgeForeignRules(rules, v6)
		}
		if !held[L3mdevRule] {
			continue // No packet is looked up in the table of a VRF device first.
		}
		for i := range c.foreign {
			for j := range rules {
				if actsBehind(&rules[j], &c.foreign[i]) {
					var tb textbuf.Buffer
					behind[i] = append(behind[i], tb.Int(int64(rules[j].Priority)).Str(" (").Str(family).Byte(')').String())
				}
			}
		}
	}
	for i := range behind {
		if len(behind[i]) == 0 {
			continue
		}
		device := &c.foreign[i]
		var message textbuf.Buffer
		message.Str("the VRF device ").Str(device.Name).Str(" is not a network instance of Ze. For its packets, the routing rules at these priorities act only when table ").
			Uint32(device.Table).Str(" has no route: ").Join(behind[i], ", ").
			Str(". With the device configured as a network instance, a policy route steers its packets first")
		fix, possible := c.configureForeign(device)
		if !possible {
			fix = fixListVRF
		}
		c.add(codeDoctorInstanceRules, diagnostic.SeverityInfo, message.String(), fix)
	}
}

// actsBehind reports whether rule is an operator rule or an MPLS selector that a packet of
// device can match. The kernel compares the input interface of a rule with the VRF device.
func actsBehind(rule *InstalledRule, device *InstanceDevice) bool {
	if rule.InputInterface != "" {
		if rule.InputInterface != device.Name {
			return false
		}
	}
	return rule.Priority == iprule.MPLSSelectorPriority || iprule.OperatorPriority(rule.Priority)
}

// judgeL3mdevRule reports the rule that sends a packet of an instance to its table when it
// is missing. held says what the rules do, and not who added them.
func (c *instanceInspection) judgeL3mdevRule(held map[InstanceRule]bool, v6 bool) {
	if held[L3mdevRule] {
		return
	}
	command, family := ipCommand(v6)
	var message, fix textbuf.Buffer
	message.Str("the ").Str(family).Str(" routing rule l3mdev at ").Int(iprule.L3mdevPriority).
		Str(" is missing, so the packets of every named network instance take the routes of the default instance")
	// With the protocol of the kernel's own rule, Ze removes it with the last instance.
	c.add(codeDoctorInstanceRules, diagnostic.SeverityError, message.String(),
		fix.Str(command).Str("rule add l3mdev pref ").Int(iprule.L3mdevPriority).Str(" protocol kernel").String())
}

// judgeLocalRule reports a rule of the local table that is not at its place, which is
// after the l3mdev rule. One there that another program added does the same as Ze's.
//
// The commands of the fix are joined with "&&": when the add fails, the delete MUST NOT
// run, or the router would have no rule of the local table.
func (c *instanceInspection) judgeLocalRule(rules []InstalledRule, held map[InstanceRule]bool, v6 bool) {
	moved, early := held[LocalRuleWithInstance], held[LocalRule]
	if moved && !early {
		return
	}
	command, family := ipCommand(v6)
	var message textbuf.Buffer
	var fix []string
	message.Str("the ").Str(family).Str(" routing rule of the local table is ")
	if early {
		message.Str("at ").Int(iprule.LocalPriority)
		if !moved {
			message.Str(" and not at ").Int(iprule.LocalPriorityWithInstance)
		}
		message.Str(", so a packet of a named network instance reaches this router at an address that only the default instance has")
	} else {
		message.Str("missing at ").Int(iprule.LocalPriorityWithInstance).
			Str(", so no packet of the default network instance reaches the addresses of this router")
	}
	if !moved {
		// With the protocol of the interface component, Ze takes the rule for its own and
		// removes it with the last instance.
		var add textbuf.Buffer
		fix = append(fix, add.Str(command).Str("rule add pref ").Int(iprule.LocalPriorityWithInstance).
			Str(" table local protocol ").Int(int64(rtproto.Iface)).String())
	}
	// Two rules at 0 that differ in the protocol alone both have to go.
	for i := range rules {
		if rules[i].Rule == LocalRule {
			fix = append(fix, deleteRuleFix(rules, i, v6))
		}
	}
	c.add(codeDoctorInstanceRules, diagnostic.SeverityError, message.String(), strings.Join(fix, " && "))
}

// deleteRuleFix answers the command that deletes rules[at]. The kernel deletes the first
// rule that has everything the command names. When that is another rule, the answer is the
// command that shows the rules of that priority, and the operator has to choose.
func deleteRuleFix(rules []InstalledRule, at int, v6 bool) string {
	rule := &rules[at]
	command, _ := ipCommand(v6)
	var fix textbuf.Buffer
	for i := range rules[:at] {
		if rules[i] == *rule {
			continue // It has a command of its own, with the same text.
		}
		if deleteFits(rule, &rules[i]) {
			return fix.Str(command).Str("-details rule show priority ").Int(int64(rule.Priority)).String()
		}
	}
	fix.Str(command).Str("rule del pref ").Int(int64(rule.Priority))
	if rule.InputInterface != "" {
		fix.Str(" iif ").Str(shellWord(rule.InputInterface))
	}
	if rule.Mask != 0 {
		fix.Str(" fwmark ").Uint32(rule.Mark).Byte('/').Uint32(rule.Mask)
	}
	if rule.Table != 0 {
		fix.Str(" table ").Uint32(rule.Table)
	}
	if rule.Protocol != 0 {
		fix.Str(" protocol ").Uint8(rule.Protocol)
	}
	return fix.String()
}

// deleteFits reports whether the kernel can take held when it is told to delete rule. A
// delete compares only what it names.
func deleteFits(rule, held *InstalledRule) bool {
	named := *rule
	named.Rule = held.Rule
	if named.Table == 0 {
		named.Table = held.Table
	}
	if named.Mark == 0 {
		named.Mark = held.Mark
	}
	if named.Mask == 0 {
		named.Mask = held.Mask
	}
	if named.InputInterface == "" {
		named.InputInterface = held.InputInterface
	}
	if named.Protocol == 0 {
		named.Protocol = held.Protocol
	}
	return named == *held
}

// judgeForeignRules reports each rule of another program that comes before local delivery.
func (c *instanceInspection) judgeForeignRules(rules []InstalledRule, v6 bool) {
	_, family := ipCommand(v6)
	for i := range rules {
		rule := &rules[i]
		if rule.Rule != InstanceRuleUnspecified {
			continue
		}
		if rule.Priority >= iprule.LocalPriorityWithInstance {
			continue
		}
		protocol := int(rule.Protocol)
		if rtproto.IsZe(protocol) {
			continue
		}
		if protocol == int(rtproto.Iface) {
			continue // IsZe leaves the interface component out.
		}
		var message textbuf.Buffer
		message.Str("the ").Str(family).Str(" routing rule at ").Int(int64(rule.Priority)).
			Str(" is not one of Ze, and comes before the rule that delivers packets to this router, so a packet for the router that matches it can be lost")
		c.add(codeDoctorInstanceRules, diagnostic.SeverityWarning, message.String(), deleteRuleFix(rules, i, v6))
	}
}

// judgeSockets reports each kernel setting that is not at the value an instance needs. Its
// fix writes the value itself: a config that holds it already would write nothing.
func (c *instanceInspection) judgeSockets() {
	for _, key := range instanceSocketKeys {
		value, err := readInstanceSocket(key)
		if err != nil {
			c.unread(codeDoctorInstanceSockets, "the setting "+key, err, "sysctl "+key)
			continue
		}
		if value == instanceSocketClosed {
			continue
		}
		var message textbuf.Buffer
		message.Str("the kernel setting ").Str(key).Str(" is ").Str(value).
			Str(". A named network instance needs 0, because with any other value ").Str(instanceSocketWhy)
		c.add(codeDoctorInstanceSockets, diagnostic.SeverityError, message.String(), "sysctl -w "+key+"="+instanceSocketClosed)
	}
}
