// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: wireguard_linux.go -- the WireGuard device the family serves
// Related: xfrm_linux.go -- the xfrm link the interface probe asks for
//
// Two interface kinds this backend creates need a kernel piece no other check
// asks about: WireGuard (CONFIG_WIREGUARD, configured through its generic
// netlink family) and the xfrm interface (CONFIG_XFRM_INTERFACE, an rtnetlink
// link kind). Each is a capability, so ze doctor names the missing one and a
// Docker host that lacks one is refused before a lab runs.
//
// The xfrm interface has no read-only question. rtnetlink answers ENODEV to a
// RTM_NEWLINK without NLM_F_CREATE before it looks at the kind
// (net/core/rtnetlink.c, __rtnl_newlink), and it exposes no list of kinds. With
// NLM_F_CREATE it resolves the kind, loading its module on demand, and answers
// EOPNOTSUPP "Unknown device type" when no kind matches. xfrmi_newlink
// (net/xfrm/xfrm_interface_core.c) then refuses interface id 0 with EINVAL
// "if_id must be non zero" before registering anything, so on a kernel that
// has the kind nothing is created. Kernels before that check would create the
// link, so the request runs inside a throwaway namespace
// (kernelcap.InThrowawayNetworkNamespace), and whatever the kernel does there
// disappears with it. Creating that namespace needs CAP_SYS_ADMIN; without it
// the probe answers unknown and says so.

//go:build linux

package ifacenetlink

import (
	"errors"
	"fmt"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

const (
	kernelcapComponent = "iface"
	wireguardFamily    = "wireguard"
	xfrmProbeLinkName  = "zeprobe0"
	bondProbeLinkName  = "zebondprobe0"
)

// xfrmInterfaceProbeAdd sends the RTM_NEWLINK from inside the throwaway
// namespace. Tests replace it and MUST restore it.
var xfrmInterfaceProbeAdd = func(handle *netlink.Handle) error {
	return handle.LinkAdd(&netlink.Xfrmi{Name: xfrmProbeLinkName})
}

// bondInterfaceProbeAdd sends the RTM_NEWLINK for a bond with an invalid mode
// from inside the throwaway namespace. If a kernel unexpectedly creates the
// link, it is deleted before returning. Tests replace it and MUST restore it.
var bondInterfaceProbeAdd = func(handle *netlink.Handle) error {
	bond := netlink.NewLinkBond(netlink.LinkAttrs{Name: bondProbeLinkName})
	bond.Mode = netlink.BOND_MODE_UNKNOWN
	err := handle.LinkAdd(bond)
	if err == nil {
		if delErr := handle.LinkDel(bond); delErr != nil {
			logger().Warn("iface: failed to delete probe bond inside throwaway namespace", "bond", bondProbeLinkName, "err", delErr, "code", codeDoctorBondUnknown)
		}
	}
	return err
}

// ifaceKernelCapabilities returns the capabilities this backend enrolls.
func ifaceKernelCapabilities() []kernelcap.Capability {
	return []kernelcap.Capability{
		{
			Subsystem:    "wireguard",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_WIREGUARD",
			ConfigLeaf:   "interface wireguard",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"wireguard"},
			CodeAbsent:   codeDoctorWireGuardUnavailable,
			CodeUnknown:  codeDoctorWireGuardUnknown,
			Order:        751,
			InUse:        interfaceKindInUse("wireguard"),
			Probe:        wireguardProbe,
		},
		{
			Subsystem:    "xfrm-interface",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_XFRM_INTERFACE",
			ConfigLeaf:   "interface xfrm",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"xfrm_interface"},
			CodeAbsent:   codeDoctorXFRMInterfaceUnavailable,
			CodeUnknown:  codeDoctorXFRMInterfaceUnknown,
			Order:        752,
			InUse:        interfaceKindInUse("xfrm"),
			Probe:        xfrmInterfaceProbe,
		},
		{
			Subsystem:    "iface-mirror",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NET_ACT_MIRRED",
			ConfigLeaf:   "interface unit mirror",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"act_mirred", "sch_ingress", "cls_matchall"},
			CodeAbsent:   codeDoctorIfaceMirrorUnavailable,
			CodeUnknown:  codeDoctorIfaceMirrorUnknown,
			Order:        753,
			InUse:        interfaceMirrorInUse,
			Probe:        ifaceMirrorProbe,
		},
		{
			Subsystem:    "bond",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_BONDING",
			ConfigLeaf:   "interface bond",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"bonding"},
			CodeAbsent:   codeDoctorBondUnavailable,
			CodeUnknown:  codeDoctorBondUnknown,
			Order:        754,
			InUse:        interfaceKindInUse(linkTypeBond),
			Probe:        bondInterfaceProbe,
		},
	}
}

// interfaceMirrorInUse reports whether tree configures ingress or egress
// traffic mirroring on any interface unit under the kernel interface backend.
func interfaceMirrorInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	block := tree.GetContainer("interface")
	if block == nil {
		return false
	}
	backend, set := block.Get("backend")
	if set && backend != "" && backend != backendName {
		return false
	}
	for _, kind := range block.ListNames() {
		for _, entry := range block.GetListOrdered(kind) {
			if entry.Value == nil {
				continue
			}
			for _, unit := range entry.Value.GetListOrdered("unit") {
				if unit.Value == nil {
					continue
				}
				mirror := unit.Value.GetContainer("mirror")
				if mirror == nil {
					continue
				}
				if ingress, _ := mirror.Get("ingress"); ingress != "" {
					return true
				}
				if egress, _ := mirror.Get("egress"); egress != "" {
					return true
				}
			}
		}
	}
	return false
}

func ifaceMirrorProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "act_mirred", Config: "CONFIG_NET_ACT_MIRRED"},
		kernelcap.ModuleProbeSpec{Module: "sch_ingress", Config: "CONFIG_NET_SCH_INGRESS"},
		kernelcap.ModuleProbeSpec{Module: "cls_matchall", Config: "CONFIG_NET_CLS_MATCHALL"},
	)
}

// interfaceKindInUse answers whether the configuration asks THIS backend for at
// least one interface of the list kind. A vpp backend creates its interfaces in
// VPP, so the kernel is not asked; the backend leaf defaults to kernel
// (ze-iface-conf.yang).
func interfaceKindInUse(kind string) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		if tree == nil {
			return false
		}
		block := tree.GetContainer("interface")
		if block == nil {
			return false
		}
		backend, set := block.Get("backend")
		if set && backend != backendName {
			return false
		}
		return len(block.GetList(kind)) > 0
	}
}

func wireguardProbe() kernelcap.Result {
	return kernelcap.GenericNetlinkFamily(wireguardFamily)
}

// xfrmInterfaceProbe sends the link request from a throwaway namespace, so a
// kernel that creates the link creates it there and nowhere else.
func xfrmInterfaceProbe() kernelcap.Result {
	return kernelcap.InThrowawayNetworkNamespace(askXFRMInterface)
}

// askXFRMInterface runs inside the throwaway namespace of xfrmInterfaceProbe.
func askXFRMInterface() kernelcap.Result {
	handle, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	if err != nil {
		return kernelcap.Result{State: kernelcap.StateUnknown, Reason: fmt.Errorf("open rtnetlink in the probe namespace: %w", err)}
	}
	defer handle.Close()

	return classifyXFRMInterfaceProbe(xfrmInterfaceProbeAdd(handle))
}

// classifyXFRMInterfaceProbe maps the RTM_NEWLINK answer to a verdict. EINVAL is
// xfrmi_newlink refusing interface id 0, which it reaches only after the kind
// resolved; success is an older kernel creating the link in the throwaway
// namespace. EOPNOTSUPP is rtnetlink's "Unknown device type". Anything else, an
// EPERM for one, says nothing about the kernel.
func classifyXFRMInterfaceProbe(err error) kernelcap.Result {
	if err == nil {
		return kernelcap.Result{State: kernelcap.StatePresent}
	}
	if errors.Is(err, unix.EINVAL) {
		return kernelcap.Result{State: kernelcap.StatePresent}
	}
	if errors.Is(err, unix.EOPNOTSUPP) {
		return kernelcap.Result{State: kernelcap.StateAbsent, Reason: err}
	}
	return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
}

// bondInterfaceProbe sends the link request from a throwaway namespace, so a
// kernel that creates the link creates it there and nowhere else.
func bondInterfaceProbe() kernelcap.Result {
	return kernelcap.InThrowawayNetworkNamespace(askBondInterface)
}

// askBondInterface runs inside the throwaway namespace of bondInterfaceProbe.
func askBondInterface() kernelcap.Result {
	handle, err := netlink.NewHandle(unix.NETLINK_ROUTE)
	if err != nil {
		return kernelcap.Result{State: kernelcap.StateUnknown, Reason: fmt.Errorf("open rtnetlink in the probe namespace: %w", err)}
	}
	defer handle.Close()

	return classifyBondInterfaceProbe(bondInterfaceProbeAdd(handle))
}

// classifyBondInterfaceProbe maps the RTM_NEWLINK answer for a bond link to a
// verdict. EINVAL or ERANGE means the kernel resolved the bond link kind and
// refused the invalid mode; nil means the bond link was created (and removed)
// inside the throwaway namespace. EOPNOTSUPP is rtnetlink's "Unknown device
// type". Anything else, such as EPERM, says nothing about kernel support.
func classifyBondInterfaceProbe(err error) kernelcap.Result {
	if err == nil {
		return kernelcap.Result{State: kernelcap.StatePresent}
	}
	if errors.Is(err, unix.EINVAL) {
		return kernelcap.Result{State: kernelcap.StatePresent}
	}
	if errors.Is(err, unix.ERANGE) {
		return kernelcap.Result{State: kernelcap.StatePresent}
	}
	if errors.Is(err, unix.EOPNOTSUPP) {
		return kernelcap.Result{State: kernelcap.StateAbsent, Reason: err}
	}
	return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
}
