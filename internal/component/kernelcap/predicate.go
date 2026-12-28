// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Overview: kernelcap.go -- the enrolment these predicates are registered with
//
// One predicate for each enrolled subsystem, and one declaration of each.
// MPLSInUse, MPLSTransitMTUInUse, SRv6InUse and IPsecInUse answer the same
// question for every reader, so a refusal, a doctor row and a listener bind
// cannot disagree about whether a subsystem is configured (owner decision 6,
// 2026-08-14).

package kernelcap

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

const listPeer = "peer"

// kernelDataPlane is the data plane the kernel FIB writer declares it programs
// (registry.Registration.DataPlane): the name `interface { backend }` gives the
// Linux kernel, and the name of its block under `fib`.
const kernelDataPlane = "kernel"

// labeledFamilies are the BGP family names that mean MPLS forwarding, and
// therefore that the kernel needs an AF_MPLS table. Package-level so the test
// that pins them against a parsed config reads the same list the predicate does.
// enumeration: exempt (these are the families whose routes need an AF_MPLS kernel table, a choice made here; the family registry does not say which families forward labels)
var labeledFamilies = []string{"ipv4/mpls-label", "ipv6/mpls-label", "ipv4/mpls-vpn", "ipv6/mpls-vpn"}

// kernelFIBLoads reports whether the engine loads the kernel FIB writer for
// tree. The operator can write it (a `fib { kernel { } }` block, or a bus
// endpoint that runs it). With no FIB writer chosen, the engine adds the writer
// of the data plane `interface { backend }` selects as soon as one plugin that
// will run declares registry.Registration.NeedsDataPlane. That second answer is
// registry.JudgeDataPlaneWriter, the judgement boot and reload make, so no
// producer is named here.
//
// The answer is about tree alone. A plugin given only on the command line
// (`--plugin`) is not in it.
func kernelFIBLoads(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	if fib := tree.GetContainer("fib"); fib != nil {
		if fib.GetContainer(kernelDataPlane) != nil {
			return true
		}
	}
	kernelWriter, registered := registry.PluginForDataPlane(kernelDataPlane)
	if !registered {
		return false
	}
	willRun, err := pluginsThatWillRun(tree)
	// refuse-by-default: guards MPLSInUse -- the config loader refuses the same bus block, and boot refuses the same unresolved dependency, so no plugin runs for this config
	if err != nil {
		return false
	}
	if slices.Contains(willRun, kernelWriter) {
		return true
	}
	schema, err := config.YANGSchema()
	// refuse-by-default: guards MPLSInUse -- no config parses without the schema, so no plugin runs for this config
	if err != nil {
		return false
	}
	dataPlane, err := config.ResolvePrimaryDataPlane(tree, schema)
	// refuse-by-default: guards MPLSInUse -- with no data plane to read, the engine finds no writer to add
	if err != nil {
		return false
	}
	writer, err := registry.JudgeDataPlaneWriter(willRun, willRun, dataPlane)
	// refuse-by-default: guards MPLSInUse -- the engine refuses to start on this error, and doctor-plugin-no-dataplane-writer reports it
	if err != nil {
		return false
	}
	return writer == kernelWriter
}

// pluginsThatWillRun answers the compiled plugins boot counts when it judges
// the data-plane writer (Server.appendDataPlaneWriterWithReason): the ones the
// config sections select, the ones the bus endpoints run, then the producers
// that own the config of a held need (registry.HeldNeedProducers). An endpoint that
// has the name of a compiled plugin replaces it, also when it runs a foreign
// program, and a foreign program is no compiled plugin.
func pluginsThatWillRun(tree *config.Tree) ([]string, error) {
	endpoints, err := config.ExtractPluginsFromTree(tree)
	if err != nil {
		return nil, err
	}
	written := make(map[string]bool, len(endpoints))
	var compiled []string
	for i := range endpoints {
		written[endpoints[i].Name] = true
		compiled = append(compiled, plugin.RegistryNames(endpoints[i])...)
	}
	selected := registry.PluginsForConfigPaths(config.CollectContainerPaths(tree))
	selected = slices.DeleteFunc(selected, func(name string) bool { return written[name] })
	willRun := slices.Concat(selected, compiled)
	held, err := registry.HeldNeedProducers(willRun, config.ConfigNeedHolds(tree.ToMap()))
	if err != nil {
		return nil, err
	}
	return append(willRun, held...), nil
}

// MPLSInUse reports whether the configuration asks the LINUX KERNEL to forward
// MPLS: a labeled BGP family on a peer or on a group, LDP, RSVP-TE, or a
// per-interface MPLS enable, in a config that loads the kernel FIB writer.
//
// The writer gate comes FIRST and it is load-bearing. fib-kernel is the plugin
// that programs labels into the kernel; a VPP or P4 backend does its own MPLS
// and must never be refused for a kernel table it does not use. LDP and RSVP-TE
// load fib-kernel themselves under the kernel backend, with no `fib` block. A
// labeled BGP family does not, so alone it is not gated. A plain
// BGP-over-kernel config imposes no labels and is not gated either.
func MPLSInUse(tree *config.Tree) bool {
	if !kernelFIBLoads(tree) {
		return false
	}
	return mplsConfigured(tree)
}

// MPLSTransitMTUInUse reports whether the configuration asks the kernel to
// carry a transit path MTU on an AF_MPLS route: RSVP-TE on the kernel FIB.
// RSVP-TE is the only producer of mplsfib.Entry.PathMTU, from the ADSPEC its
// PATH messages carry; LDP and labeled BGP install no MTU.
func MPLSTransitMTUInUse(tree *config.Tree) bool {
	if !MPLSInUse(tree) {
		return false
	}
	return tree.GetContainer("rsvp-te") != nil
}

// SRv6InUse reports whether the configuration can install an SRv6 Service SID
// route on the Linux kernel FIB: a config that loads the kernel FIB writer
// (kernelFIBLoads) and holds at least one BGP peer or peer group.
//
// IBGP always accepts the SRv6 Prefix-SID attribute (ze-bgp-conf.yang,
// `accept-srv6-prefix-sid`), so any BGP peer or group on the kernel FIB can
// install a seg6 encapsulation route. The writer gate comes first so another
// FIB backend (such as VPP) is never probed for the kernel seg6 dataplane.
func SRv6InUse(tree *config.Tree) bool {
	if !kernelFIBLoads(tree) {
		return false
	}
	for _, block := range config.BGPBlocks(tree) {
		if len(block.Tree.GetListOrdered(listPeer)) > 0 {
			return true
		}
		if len(block.Tree.GetListOrdered("group")) > 0 {
			return true
		}
	}
	return false
}

// StaticNextTableInUse reports whether the configuration asks the Linux kernel
// FIB to install a static next-table redirection route: a config that loads
// the kernel FIB writer (kernelFIBLoads) and configures `next-table` under
// `static/table/default/route/*` or `network/instance/*/static/route/*`.
func StaticNextTableInUse(tree *config.Tree) bool {
	if !kernelFIBLoads(tree) {
		return false
	}
	if staticNode := tree.GetContainer("static"); staticNode != nil {
		for _, table := range staticNode.GetListOrdered("table") {
			if table.Key != "default" {
				continue
			}
			if routesHaveNextTable(table.Value) {
				return true
			}
		}
	}
	if networkNode := tree.GetContainer("network"); networkNode != nil {
		for _, inst := range networkNode.GetListOrdered("instance") {
			if inst.Value == nil {
				continue
			}
			if routesHaveNextTable(inst.Value.GetContainer("static")) {
				return true
			}
		}
	}
	return false
}

func routesHaveNextTable(container *config.Tree) bool {
	if container == nil {
		return false
	}
	for _, route := range container.GetListOrdered("route") {
		if route.Value == nil {
			continue
		}
		if target, ok := route.Value.Get("next-table"); ok && target != "" {
			return true
		}
	}
	return false
}

// mplsConfigured reports whether any MPLS-forwarding config is present,
// whatever the FIB writer. MPLSInUse gates it on the kernel FIB writer.
func mplsConfigured(tree *config.Tree) bool {
	if tree.GetContainer("ldp") != nil || tree.GetContainer("rsvp-te") != nil {
		return true
	}
	if interfaceMPLSEnabled(tree.GetContainer("interface")) {
		return true
	}
	for _, block := range config.BGPBlocks(tree) {
		if peersLabeled(block.Tree) {
			return true
		}
		for _, group := range block.Tree.GetListOrdered("group") {
			// A group carries the full peer-fields grouping
			// (internal/component/bgp/yang/ze-bgp-conf.yang `list group { uses
			// peer-fields; }`), so the family may be declared ONCE on the group and
			// on none of its peers; ResolveBGPTree deep-merges it into every member
			// (internal/component/bgp/config/resolve.go). Checking only the group's
			// peers misses that shape, and it is the idiomatic one.
			if sessionLabeled(group.Value) || peersLabeled(group.Value) {
				return true
			}
		}
	}
	return false
}

// interfaceMPLSEnabled reports whether any interface unit enables MPLS label
// input. `interface` is a container of per-kind lists (ethernet, dummy, veth,
// ...), each interface carries a `unit` list, and the enable lives on the unit
// (internal/component/iface/yang/ze-iface-conf.yang, `container mpls`). The
// kinds are read from the tree, so a new interface kind needs no edit here.
// `mpls { enabled false; }` asks the kernel for nothing and does not count.
func interfaceMPLSEnabled(iface *config.Tree) bool {
	if iface == nil {
		return false
	}
	for _, entry := range config.AllInterfaceEntries(iface) {
		for _, unit := range entry.Value.GetListOrdered("unit") {
			mpls := unit.Value.GetContainer("mpls")
			if mpls == nil {
				continue
			}
			if enabled, _ := mpls.Get("enabled"); enabled == "true" {
				return true
			}
		}
	}
	return false
}

// sessionLabeled reports whether the container's OWN session negotiates a
// labeled family. Used for a group, whose session every member peer inherits.
func sessionLabeled(container *config.Tree) bool {
	session := container.GetContainer("session")
	if session == nil {
		return false
	}
	for _, family := range session.GetListOrdered("family") {
		if slices.Contains(labeledFamilies, family.Key) {
			return true
		}
	}
	return false
}

// peersLabeled reports whether any peer directly under the container negotiates
// a labeled-unicast or MPLS-VPN family.
//
// `family` is a LIST keyed by the family name, not a container: `family
// ipv4/mpls-label { ... }` parses to a list ENTRY whose key is the family, so
// GetContainer("family") is nil for it and the loop below would be unreachable.
func peersLabeled(container *config.Tree) bool {
	for _, peer := range container.GetListOrdered(listPeer) {
		if sessionLabeled(peer.Value) {
			return true
		}
	}
	return false
}

// IPsecInUse reports whether the configuration installs an IPsec Security
// Association on the Linux kernel XFRM dataplane, and therefore needs Linux
// XFRM kernel capabilities. When `vpn ipsec backend` selects a non-kernel
// backend (such as `"vpp"`), IPsecInUse returns false so VPP deployments are
// never probed or refused for Linux XFRM symbols, matching MPLSInUse and
// SRv6InUse.
//
// A `vpn { ipsec { } }` block with neither `site-to-site/peer` nor
// `remote-access` describes no tunnel and installs no Security Association:
// ParseIPsecConfig (internal/component/ike/ipsec/config.go) fills Peers only
// from `site-to-site/peer` and RemoteAccess only from `remote-access`, and this
// predicate answers false for it. Such a block still reaches the kernel: the
// IKE engine's first apply of any `vpn ipsec` block installs the XFRM SPD
// catch-all (`unmatched`, discard by default) and, under the default
// `application-override deny`, attaches the setsockopt guard (applyConfig,
// internal/component/ike/engine/apply.go). Whether a block that installs only
// those should be gated on XFRM is open in
// plan/release/validation/spec-kernel-capability-gate.md, AC-11. Reporting a
// peerless block as in use once refused a start, opened two UDP listeners and
// warned about kernel modules for a configuration that negotiates no tunnel.
func IPsecInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	vpn := tree.GetContainer("vpn")
	if vpn == nil {
		return false
	}
	ipsec := vpn.GetContainer("ipsec")
	if ipsec == nil {
		return false
	}
	if backend, ok := ipsec.Get("backend"); ok {
		if backend != "" {
			if backend != kernelDataPlane {
				return false
			}
		}
	}
	if ipsec.GetContainer("remote-access") != nil {
		return true
	}
	siteToSite := ipsec.GetContainer("site-to-site")
	if siteToSite == nil {
		return false
	}
	return len(siteToSite.GetListOrdered(listPeer)) > 0
}
