// Design: docs/architecture/container/network.md -- network doctor codes and runtime checks
// Related: register.go -- registers diagnosticCodes and sibling doctor checks
// Related: policy.go -- the port-blocked doctor check
// Related: apply.go -- records bridge and translation table apply failures
// Related: attach.go -- records link attach failures and clears resolver state
// Related: resolver.go -- records empty resolver lists

package network

import (
	"maps"
	"net"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/vrfnet"
	"github.com/ze-software/ze/internal/plugins/container"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Diagnostic codes owned by the container network package. Every code starts
// with doctor-container- and is registered from register.go via init().
const (
	// Config/verify codes.
	codeNetworkBackend      = "doctor-container-network-backend"
	codeAddressConflict     = "doctor-container-address-conflict"
	codePortConflict        = "doctor-container-port-conflict"
	codeHostNetworkSettings = "doctor-container-host-network-settings"

	// Runtime codes.
	codeNetworkDeviceConflict = "doctor-container-network-device-conflict"
	codeNetworkDeviceState    = "doctor-container-network-device-state"
	codeLinkAttachFailed      = "doctor-container-link-attach-failed"
	codeAddressOverlapLearned = "doctor-container-address-overlap-learned"
	codeTranslationNotApplied = "doctor-container-translation-not-applied"
	codeForwardingDisabled    = "doctor-container-forwarding-disabled"
	// CodeDoctorContainerResolverEmpty reports a container started with neither
	// its own name-server nor any non-loopback router DNS server available.
	CodeDoctorContainerResolverEmpty = "doctor-container-resolver-empty"
	codeResolverEmpty                = CodeDoctorContainerResolverEmpty
)

// Runtime sibling doctor check names and orders. Orders follow
// orderPortBlocked (798).
const (
	checkNetworkDeviceConflict = "container-network-device-conflict"
	checkNetworkDeviceState    = "container-network-device-state"
	checkLinkAttachFailed      = "container-link-attach-failed"
	checkAddressOverlapLearned = "container-address-overlap-learned"
	checkTranslationNotApplied = "container-translation-not-applied"
	checkForwardingDisabled    = "container-forwarding-disabled"
	checkResolverEmpty         = "container-resolver-empty"

	orderNetworkDeviceConflict = 799
	orderNetworkDeviceState    = 800
	orderLinkAttachFailed      = 801
	orderAddressOverlapLearned = 802
	orderTranslationNotApplied = 803
	orderForwardingDisabled    = 804
	orderResolverEmpty         = 805

	severityError   = "error"
	severityWarning = "warning"

	hostEndPrefix      = devicePrefix + "-"
	msgContainerPrefix = "container "
	msgNetworkPrefix   = "container network "
	exampleShowDoc     = "ze show doctor"
	exampleShowNet     = "ze show container network list"
	exampleShowDiag    = "ze show diagnostic "
	fixReapplyBridge   = "ze show container network list; re-apply the configuration with commit"
)

// hostInterface is the snapshot of one host network interface read by the
// container network doctor checks.
type hostInterface struct {
	index int
	name  string
	flags net.Flags
	addrs []netip.Addr
}

// listHostInterfaces reads live host interfaces and their assigned addresses.
// Tests replace it.
var listHostInterfaces = readHostInterfaces

// listInstanceLinks answers the index of each interface of a named network instance.
// Tests replace it.
var listInstanceLinks = vrfnet.InstanceLinks

// listDefaultInstanceInterfaces is listHostInterfaces without the interfaces of the
// named network instances. A container network is in the default instance, so an address
// that only a member of another instance holds does not overlap it.
func listDefaultInstanceInterfaces() ([]hostInterface, error) {
	ifaces, err := listHostInterfaces()
	if err != nil {
		return nil, err
	}
	inside, err := listInstanceLinks()
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(ifaces, func(iface hostInterface) bool {
		_, isInside := inside[iface.index]
		return isInside
	}), nil
}

func readHostInterfaces() ([]hostInterface, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := make([]hostInterface, 0, len(ifaces))
	for _, iface := range ifaces {
		rawAddrs, err := iface.Addrs()
		if err != nil {
			return nil, err
		}
		addrs := make([]netip.Addr, 0, len(rawAddrs))
		for _, raw := range rawAddrs {
			if addr, ok := netAddrIP(raw); ok {
				addrs = append(addrs, addr)
			}
		}
		out = append(out, hostInterface{
			index: iface.Index,
			name:  iface.Name,
			flags: iface.Flags,
			addrs: addrs,
		})
	}
	return out, nil
}

func netAddrIP(addr net.Addr) (netip.Addr, bool) {
	switch v := addr.(type) {
	case *net.IPNet:
		if parsed, ok := netip.AddrFromSlice(v.IP); ok {
			return parsed.Unmap(), true
		}
	case *net.IPAddr:
		if parsed, ok := netip.AddrFromSlice(v.IP); ok {
			return parsed.Unmap(), true
		}
	}
	return netip.Addr{}, false
}

// doctorChecks returns all sibling doctor checks owned by this package.
func (m *manager) doctorChecks() []container.SiblingDoctorCheck {
	return []container.SiblingDoctorCheck{
		{
			Decl: rpc.DoctorCheckDecl{
				Name:  checkPortBlocked,
				Phase: rpc.DoctorPhaseRuntime,
				Order: orderPortBlocked,
				Codes: []string{codePortBlocked, codePortPolicyIndeterminate},
			},
			Answer: m.answerPortBlocked,
		},
		{
			Decl: rpc.DoctorCheckDecl{
				Name:  checkNetworkDeviceConflict,
				Phase: rpc.DoctorPhaseRuntime,
				Order: orderNetworkDeviceConflict,
				Codes: []string{codeNetworkDeviceConflict},
			},
			Answer: m.answerNetworkDeviceConflict,
		},
		{
			Decl: rpc.DoctorCheckDecl{
				Name:  checkNetworkDeviceState,
				Phase: rpc.DoctorPhaseRuntime,
				Order: orderNetworkDeviceState,
				Codes: []string{codeNetworkDeviceState},
			},
			Answer: m.answerNetworkDeviceState,
		},
		{
			Decl: rpc.DoctorCheckDecl{
				Name:  checkLinkAttachFailed,
				Phase: rpc.DoctorPhaseRuntime,
				Order: orderLinkAttachFailed,
				Codes: []string{codeLinkAttachFailed},
			},
			Answer: m.answerLinkAttachFailed,
		},
		{
			Decl: rpc.DoctorCheckDecl{
				Name:  checkAddressOverlapLearned,
				Phase: rpc.DoctorPhaseRuntime,
				Order: orderAddressOverlapLearned,
				Codes: []string{codeAddressOverlapLearned},
			},
			Answer: m.answerAddressOverlapLearned,
		},
		{
			Decl: rpc.DoctorCheckDecl{
				Name:  checkTranslationNotApplied,
				Phase: rpc.DoctorPhaseRuntime,
				Order: orderTranslationNotApplied,
				Codes: []string{codeTranslationNotApplied},
			},
			Answer: m.answerTranslationNotApplied,
		},
		{
			Decl: rpc.DoctorCheckDecl{
				Name:  checkForwardingDisabled,
				Phase: rpc.DoctorPhaseRuntime,
				Order: orderForwardingDisabled,
				Codes: []string{codeForwardingDisabled},
			},
			Answer: m.answerForwardingDisabled,
		},
		{
			Decl: rpc.DoctorCheckDecl{
				Name:  checkResolverEmpty,
				Phase: rpc.DoctorPhaseRuntime,
				Order: orderResolverEmpty,
				Codes: []string{codeResolverEmpty},
			},
			Answer: m.answerResolverEmpty,
		},
	}
}

func isBridgeDeviceConflict(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	if strings.Contains(msg, "owned bridge name conflict") {
		return true
	}
	if strings.Contains(msg, "name occupied by a non-owned") {
		return true
	}
	return strings.Contains(msg, "name occupied by a bridge without the mark")
}

func classifyBridgeConflicts(cfg Config, err error) map[string]string {
	msg := err.Error()
	conflicts := map[string]string{}
	for _, network := range cfg.Networks {
		if strings.Contains(msg, network.Bridge) {
			conflicts[network.Bridge] = msg
		}
	}
	if len(conflicts) == 0 {
		conflicts[""] = msg
	}
	return conflicts
}

func (m *manager) recordBridgeError(cfg Config, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if isBridgeDeviceConflict(err) {
		m.bridgeConflictErrs = classifyBridgeConflicts(cfg, err)
		m.bridgeApplyErr = ""
		return
	}
	m.bridgeConflictErrs = nil
	m.bridgeApplyErr = err.Error()
}

func (m *manager) clearBridgeErrors() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bridgeConflictErrs = nil
	m.bridgeApplyErr = ""
}

func (m *manager) recordTablesError(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tablesApplyErr = err.Error()
}

func (m *manager) clearTablesError() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tablesApplyErr = ""
}

func (m *manager) setAttachErr(instance, reason string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.attachErrs == nil {
		m.attachErrs = map[string]string{}
	}
	m.attachErrs[instance] = reason
}

func pruneAttachErrs(errs map[string]string, instances []Instance) {
	if len(errs) == 0 {
		return
	}
	keep := make(map[string]struct{}, len(instances))
	for _, instance := range instances {
		keep[instance.Name] = struct{}{}
	}
	for name := range errs {
		if _, ok := keep[name]; !ok {
			delete(errs, name)
		}
	}
}

func (m *manager) answerNetworkDeviceConflict() ([]rpc.DoctorCheckDiagnostic, error) {
	m.mu.Lock()
	conflicts := maps.Clone(m.bridgeConflictErrs)
	m.mu.Unlock()

	if len(conflicts) == 0 {
		return nil, nil
	}
	bridges := slices.Sorted(maps.Keys(conflicts))
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(bridges))
	for _, bridge := range bridges {
		reason := conflicts[bridge]
		if bridge == "" {
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeNetworkDeviceConflict,
				Severity: severityError,
				Message:  "a device Ze does not own occupies a container network bridge name: " + reason,
				Fix:      "rename the conflicting container network or remove the foreign device",
			})
			continue
		}
		netName := strings.TrimPrefix(bridge, bridgePrefix)
		fix := "rename container network " + netName + " or remove device " + bridge
		if netName == bridge {
			fix = "rename the conflicting container network or remove device " + bridge
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeNetworkDeviceConflict,
			Severity: severityError,
			Message:  "device " + bridge + " is occupied by a device Ze does not own: " + reason,
			Fix:      fix,
		})
	}
	return findings, nil
}

func (m *manager) answerNetworkDeviceState() ([]rpc.DoctorCheckDiagnostic, error) {
	m.mu.Lock()
	applyErr := m.bridgeApplyErr
	networks := slices.Clone(m.cfg.Networks)
	m.mu.Unlock()

	var findings []rpc.DoctorCheckDiagnostic
	if applyErr != "" {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeNetworkDeviceState,
			Severity: severityError,
			Message:  "the container network bridges could not be applied: " + applyErr,
			Fix:      fixReapplyBridge,
		})
	}
	if len(networks) == 0 {
		return findings, nil
	}
	ifaces, err := listHostInterfaces()
	if err != nil {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeNetworkDeviceState,
			Severity: severityError,
			Message:  "host interfaces could not be read while checking container network bridges: " + err.Error(),
			Fix:      exampleShowNet,
		})
		return findings, nil //nolint:nilerr // doctor reports probe failure as a finding rather than aborting the check
	}
	byName := make(map[string]hostInterface, len(ifaces))
	for _, iface := range ifaces {
		byName[iface.name] = iface
	}
	for _, network := range networks {
		iface, exists := byName[network.Bridge]
		if !exists {
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeNetworkDeviceState,
				Severity: severityError,
				Message:  msgNetworkPrefix + network.Name + " bridge " + network.Bridge + " is absent",
				Fix:      fixReapplyBridge,
			})
			continue
		}
		if iface.flags&net.FlagUp == 0 {
			findings = append(findings, rpc.DoctorCheckDiagnostic{
				Code:     codeNetworkDeviceState,
				Severity: severityError,
				Message:  msgNetworkPrefix + network.Name + " bridge " + network.Bridge + " is down",
				Fix:      fixReapplyBridge,
			})
		}
		for _, gw := range network.Gateways {
			if !slices.Contains(iface.addrs, gw.Unmap()) {
				findings = append(findings, rpc.DoctorCheckDiagnostic{
					Code:     codeNetworkDeviceState,
					Severity: severityError,
					Message:  msgNetworkPrefix + network.Name + " bridge " + network.Bridge + " lacks gateway address " + gw.String(),
					Fix:      fixReapplyBridge,
				})
			}
		}
	}
	return findings, nil
}

func (m *manager) answerLinkAttachFailed() ([]rpc.DoctorCheckDiagnostic, error) {
	m.mu.Lock()
	errs := maps.Clone(m.attachErrs)
	m.mu.Unlock()

	if len(errs) == 0 {
		return nil, nil
	}
	instances := slices.Sorted(maps.Keys(errs))
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(instances))
	for _, instance := range instances {
		reason := errs[instance]
		message := reason
		if !strings.Contains(reason, msgContainerPrefix+instance) {
			message = msgContainerPrefix + instance + " link could not be attached: " + reason
		}
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeLinkAttachFailed,
			Severity: severityError,
			Message:  message,
			Fix:      "ze request container restart name " + instance,
		})
	}
	return findings, nil
}

func (m *manager) answerAddressOverlapLearned() ([]rpc.DoctorCheckDiagnostic, error) {
	m.mu.Lock()
	networks := slices.Clone(m.cfg.Networks)
	m.mu.Unlock()

	if len(networks) == 0 {
		return nil, nil
	}
	ifaces, err := listDefaultInstanceInterfaces()
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{{ //nolint:nilerr // doctor reports probe failure as a finding rather than aborting the check
			Code:     codeAddressOverlapLearned,
			Severity: severityWarning,
			Message:  "host interfaces could not be inspected for container network prefix overlap: " + err.Error(),
			Fix:      exampleShowNet,
		}}, nil
	}
	slices.SortFunc(ifaces, func(a, b hostInterface) int {
		return strings.Compare(a.name, b.name)
	})
	var findings []rpc.DoctorCheckDiagnostic
	for _, network := range networks {
		for _, prefix := range network.Prefixes {
			for _, iface := range ifaces {
				if strings.HasPrefix(iface.name, bridgePrefix) {
					continue
				}
				if strings.HasPrefix(iface.name, hostEndPrefix) {
					continue
				}
				for _, addr := range iface.addrs {
					if !prefix.Contains(addr) {
						continue
					}
					findings = append(findings, rpc.DoctorCheckDiagnostic{
						Code:     codeAddressOverlapLearned,
						Severity: severityWarning,
						Message:  msgNetworkPrefix + network.Name + " prefix " + prefix.String() + " contains address " + addr.String() + " held by interface " + iface.name,
						Fix:      "set container network " + network.Name + " prefix PREFIX",
					})
				}
			}
		}
	}
	return findings, nil
}

func (m *manager) answerTranslationNotApplied() ([]rpc.DoctorCheckDiagnostic, error) {
	m.mu.Lock()
	applyErr := m.tablesApplyErr
	m.mu.Unlock()

	if applyErr == "" {
		return nil, nil
	}
	return []rpc.DoctorCheckDiagnostic{{
		Code:     codeTranslationNotApplied,
		Severity: severityError,
		Message:  "the container translation tables were not applied; re-apply the configuration with commit after resolving the firewall error: " + applyErr,
		Fix:      "ze show firewall ruleset",
	}}, nil
}

func (m *manager) answerForwardingDisabled() ([]rpc.DoctorCheckDiagnostic, error) {
	m.mu.Lock()
	wanted := forwardingWanted(m.cfg)
	m.mu.Unlock()

	return probeForwardingDisabled(wanted), nil
}

func (m *manager) answerResolverEmpty() ([]rpc.DoctorCheckDiagnostic, error) {
	m.mu.Lock()
	instances := slices.Sorted(maps.Keys(m.emptyResolvers))
	m.mu.Unlock()

	if len(instances) == 0 {
		return nil, nil
	}
	findings := make([]rpc.DoctorCheckDiagnostic, 0, len(instances))
	for _, instance := range instances {
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeResolverEmpty,
			Severity: severityWarning,
			Message:  msgContainerPrefix + instance + " has no resolver address: neither name-server nor any non-loopback router DNS server was available when it started",
			Fix:      "set container instance " + instance + " name-server ADDRESS",
		})
	}
	return findings, nil
}

// diagnosticCodes is the explanation of each code this package owns. It is
// registered from register.go, so a build without the plugin holds none.
var diagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:  codeNetworkBackend,
		Title: "Container network requires the kernel interface and firewall backends",
		Description: "The configured container networks, outbound masquerade, or published ports require the kernel interface backend for veth and bridge devices, " +
			"or the kernel firewall backend for translation chains and local-address matching.",
		Examples: []string{exampleShowDoc, exampleShowDiag + codeNetworkBackend},
	},
	{
		Code:  codeAddressConflict,
		Title: "Container network address configuration conflicts",
		Description: "Two container networks have overlapping prefixes, an attachment holds a duplicate address or one outside its network prefix, " +
			"or a network prefix has no free host address left to assign.",
		Examples: []string{exampleShowDoc, exampleShowDiag + codeAddressConflict},
	},
	{
		Code:        codePortConflict,
		Title:       "Published container port conflicts with another publisher or Ze listener",
		Description: "Two published container ports, or a published container port and a Ze listener, overlap on the same protocol, address, and port range.",
		Examples:    []string{exampleShowDoc, exampleShowDiag + codePortConflict},
	},
	{
		Code:        codeHostNetworkSettings,
		Title:       "Container sharing the host network namespace holds incompatible network settings",
		Description: "An instance configured with host-namespace network cannot also declare a network attachment, a published port, or a net.* sysctl setting.",
		Examples:    []string{exampleShowDoc, exampleShowDiag + codeHostNetworkSettings},
	},
	{
		Code:  codeNetworkDeviceConflict,
		Title: "Container network bridge name is occupied by a foreign device",
		Description: "A kernel device that does not carry Ze's ownership mark already occupies the bridge name zcn-NAME for a configured container network. " +
			"Ze refuses to modify or delete devices it does not own.",
		Examples: []string{exampleShowDoc, exampleShowDiag + codeNetworkDeviceConflict},
	},
	{
		Code:  codeNetworkDeviceState,
		Title: "Container network bridge is missing, down, or lacks its gateway address",
		Description: "The bridge device for a configured container network could not be applied, does not exist in the kernel, is administratively down, " +
			"or is missing one of its configured gateway addresses.",
		Examples: []string{exampleShowDoc, exampleShowNet, exampleShowDiag + codeNetworkDeviceState},
	},
	{
		Code:        codeLinkAttachFailed,
		Title:       "Container link attachment failed",
		Description: "A container attached to a network did not start because its veth link pair could not be created or previous links could not be cleaned up.",
		Examples:    []string{exampleShowDoc, exampleShowDiag + codeLinkAttachFailed},
	},
	{
		Code:  codeAddressOverlapLearned,
		Title: "Container network prefix overlaps an address held by another host interface",
		Description: "A configured container network prefix contains an IP address held by a non-container host interface. " +
			"Routing between that interface and the container network can collide.",
		Examples: []string{exampleShowDoc, exampleShowNet, exampleShowDiag + codeAddressOverlapLearned},
	},
	{
		Code:        codeTranslationNotApplied,
		Title:       "Container translation tables were not applied",
		Description: "The firewall component refused or failed to write the outbound masquerade and published-port translation tables owned by the container plugin.",
		Examples:    []string{exampleShowDoc, "ze show firewall ruleset", exampleShowDiag + codeTranslationNotApplied},
	},
	{
		Code:  codeForwardingDisabled,
		Title: "IP forwarding is disabled for a container network family",
		Description: "A configured container network uses IPv4 or IPv6, and the corresponding net.ipv4.conf.all.forwarding or net.ipv6.conf.all.forwarding sysctl is 0. " +
			"Traffic between container networks and destinations beyond their bridges is not forwarded until forwarding is enabled.",
		Examples: []string{exampleShowDoc, exampleShowDiag + codeForwardingDisabled},
	},
	{
		Code:  codePortBlocked,
		Title: "The firewall policy blocks a published container port",
		Description: "A container publishes a port, and a base chain of the firewall configuration at the forward hook has policy drop and no accepting term that names the container network's bridge as output interface or the container's address as destination. " +
			"A connection from beyond the router to a published port is translated, then forwarded to the container, so it crosses every chain at the forward hook, and a drop in any of them is final: publishing a port never opens the firewall policy. " +
			"The check judges those two matches only, so it also reports a port that a term accepts by another match, and it does not see a drop term ahead of the accepting one. " +
			"It reads the forward hook only: a chain at the output or input hook that blocks a connection the router itself opens is not reported. " +
			"The finding names the container, the port entry, the chain and the table, and its fix lines add the accepting term. The replies need a term too, by connection state established,related or by input interface the bridge.",
		Examples: []string{exampleShowDoc, exampleShowDiag + codePortBlocked},
	},
	{
		Code:  codePortPolicyIndeterminate,
		Title: "A published container port's firewall policy cannot be judged because a sourced address group is unavailable",
		Description: "A published container port crosses a forward-hook drop chain whose accepting destination-address term references a sourced policy address-group, and the firewall component's applied destination view is unavailable or the table is held back because the group has no stored members yet. " +
			"The container network check refuses to treat an unavailable sourced destination group either as a wildcard accept or as proof that the port is blocked.",
		Examples: []string{exampleShowDoc, "ze show policy address-group", exampleShowDiag + codePortPolicyIndeterminate},
	},
	{
		Code:  codeResolverEmpty,
		Title: "Container has no resolver addresses",
		Description: "When the container started, neither its own name-server entries nor any non-loopback router DNS server (configured or learned) was available. " +
			"Its /etc/resolv.conf holds no nameserver lines.",
		Examples: []string{exampleShowDoc, exampleShowDiag + codeResolverEmpty},
	},
}
