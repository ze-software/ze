//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: policer_linux.go -- ingress policer programming (act_police, clsact, matchall)
// Related: translate_linux.go -- root qdisc and classifier translation
//
// The kernel traffic control backend programs tc qdiscs, classifiers, and the
// subscriber upload ingress policer. Each discipline, classifier, and the
// ingress policer is enrolled here with its Kconfig symbol and vendor module
// names so doctor, start, reload, validate, and the vendor module loader act on
// one declaration.

package trafficnetlink

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/component/traffic"
	coreshaper "github.com/ze-software/ze/internal/core/shaper"
)

const (
	kernelcapComponent       = "traffic"
	configPathTrafficControl = "traffic/control"
)

type qdiscCapabilitySpec struct {
	qdiscKind string
	subsystem string
	kernel    string
	module    string
}

// qdiscCapabilitySpecs enumerates every root qdisc kind translateQdisc supports.
var qdiscCapabilitySpecs = []qdiscCapabilitySpec{
	{qdiscKind: qdiscTypeHTB, subsystem: "traffic-qdisc-htb", kernel: "CONFIG_NET_SCH_HTB", module: "sch_htb"},
	{qdiscKind: "hfsc", subsystem: "traffic-qdisc-hfsc", kernel: "CONFIG_NET_SCH_HFSC", module: "sch_hfsc"},
	{qdiscKind: "fq", subsystem: "traffic-qdisc-fq", kernel: "CONFIG_NET_SCH_FQ", module: "sch_fq"},
	{qdiscKind: qdiscTypeFQCodel, subsystem: "traffic-qdisc-fq-codel", kernel: "CONFIG_NET_SCH_FQ_CODEL", module: "sch_fq_codel"},
	{qdiscKind: qdiscTypeSFQ, subsystem: "traffic-qdisc-sfq", kernel: "CONFIG_NET_SCH_SFQ", module: "sch_sfq"},
	{qdiscKind: qdiscTypeTBF, subsystem: "traffic-qdisc-tbf", kernel: "CONFIG_NET_SCH_TBF", module: "sch_tbf"},
	{qdiscKind: qdiscTypeNetem, subsystem: "traffic-qdisc-netem", kernel: "CONFIG_NET_SCH_NETEM", module: "sch_netem"},
	{qdiscKind: "prio", subsystem: "traffic-qdisc-prio", kernel: "CONFIG_NET_SCH_PRIO", module: "sch_prio"},
}

type filterCapabilitySpec struct {
	subsystem  string
	kernel     string
	module     string
	configLeaf string
	matchTypes []string
}

// filterCapabilitySpecs enumerates the two tc filter families translateFilter
// emits: fw (for mark matches) and u32 (for dscp and protocol matches).
var filterCapabilitySpecs = []filterCapabilitySpec{
	{
		subsystem:  "traffic-filter-fw",
		kernel:     "CONFIG_NET_CLS_FW",
		module:     "cls_fw",
		configLeaf: "traffic control interface qdisc class match mark",
		matchTypes: []string{traffic.FilterMark.String()},
	},
	{
		subsystem:  "traffic-filter-u32",
		kernel:     "CONFIG_NET_CLS_U32",
		module:     "cls_u32",
		configLeaf: "traffic control interface qdisc class match dscp or protocol",
		matchTypes: []string{traffic.FilterDSCP.String(), traffic.FilterProtocol.String()},
	},
}

// trafficKernelCapabilities returns every kernel capability the kernel traffic
// control backend enrolls: the ingress policer, each qdisc kind, and each
// classifier kind.
func trafficKernelCapabilities() []kernelcap.Capability {
	caps := make([]kernelcap.Capability, 0, 1+len(qdiscCapabilitySpecs)+len(filterCapabilitySpecs))
	caps = append(caps, kernelcap.Capability{
		Subsystem:    "traffic-ingress-policer",
		Component:    kernelcapComponent,
		Kernel:       "CONFIG_NET_ACT_POLICE",
		ConfigLeaf:   "policy shaper (ingress policer)",
		ModuleSource: kernelcap.SourceModules,
		Modules:      []string{"act_police", "sch_ingress", "cls_matchall"},
		CodeAbsent:   codeDoctorTrafficIngressPolicerUnavailable,
		CodeUnknown:  codeDoctorTrafficIngressPolicerUnknown,
		Order:        760,
		InUse:        ingressPolicerInUse,
		Probe:        ingressPolicerProbe,
	})
	for _, spec := range qdiscCapabilitySpecs {
		caps = append(caps, trafficQdiscCapability(spec))
	}
	for _, spec := range filterCapabilitySpecs {
		caps = append(caps, trafficFilterCapability(spec))
	}
	return caps
}

func trafficQdiscCapability(spec qdiscCapabilitySpec) kernelcap.Capability {
	return kernelcap.Capability{
		Subsystem:    spec.subsystem,
		Component:    kernelcapComponent,
		Kernel:       spec.kernel,
		ConfigLeaf:   "traffic control interface qdisc type " + spec.qdiscKind,
		ModuleSource: kernelcap.SourceModules,
		Modules:      []string{spec.module},
		CodeAbsent:   codeDoctorTrafficQdiscUnavailable,
		CodeUnknown:  codeDoctorTrafficQdiscUnknown,
		Order:        761,
		InUse:        qdiscKindInUse(spec.qdiscKind),
		Probe: func() kernelcap.Result {
			return kernelcap.ProbeModules(
				kernelcap.ModuleProbeSpec{Module: spec.module, Config: spec.kernel},
			)
		},
	}
}

func trafficFilterCapability(spec filterCapabilitySpec) kernelcap.Capability {
	return kernelcap.Capability{
		Subsystem:    spec.subsystem,
		Component:    kernelcapComponent,
		Kernel:       spec.kernel,
		ConfigLeaf:   spec.configLeaf,
		ModuleSource: kernelcap.SourceModules,
		Modules:      []string{spec.module},
		CodeAbsent:   codeDoctorTrafficFilterUnavailable,
		CodeUnknown:  codeDoctorTrafficFilterUnknown,
		Order:        762,
		InUse:        filterTypesInUse(spec.matchTypes),
		Probe: func() kernelcap.Result {
			return kernelcap.ProbeModules(
				kernelcap.ModuleProbeSpec{Module: spec.module, Config: spec.kernel},
			)
		},
	}
}

// trafficBackendIsKernel reports whether tree uses the kernel traffic control
// backend (absent traffic/control container, omitted backend leaf, or explicit
// "kernel").
func trafficBackendIsKernel(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	control := tree.GetContainerPath(configPathTrafficControl)
	if control == nil {
		return true
	}
	backend, set := control.Get("backend")
	// refuse-by-default: guards trafficKernelCapabilities -- YANG ze-traffic-control-conf defaults traffic control backend to kernel when omitted, so an unset leaf uses the kernel backend
	if !set {
		return true
	}
	if backend == "" {
		return true
	}
	return backend == backendName
}

// referencedKernelShaperPolicies returns the policy shaper entries actively
// referenced by kernel-mode L2TP or kernel-mode PPPoE consumers in tree.
func referencedKernelShaperPolicies(tree *config.Tree) []coreshaper.Policy {
	if tree == nil {
		return nil
	}
	policyRoot := tree.GetContainer("policy")
	if policyRoot == nil {
		return nil
	}
	policies, err := coreshaper.ParsePoliciesMap(policyRoot.ToPluginMap(), traffic.ParseRateBps)
	if err != nil {
		return nil
	}
	if len(policies) == 0 {
		return nil
	}
	refs := make(map[string]struct{})
	if l2tp := tree.GetContainer("l2tp"); l2tp != nil {
		if ref, set := l2tp.Get("shaper"); set && ref != "" {
			refs[ref] = struct{}{}
		}
	}
	// PPPoE references need kernel traffic capabilities only when interface backend is kernel.
	pppoeKernel := true
	if iface := tree.GetContainer("interface"); iface != nil {
		if b, set := iface.Get("backend"); set && b != "" && b != backendName {
			pppoeKernel = false
		}
	}
	if pppoeKernel {
		if pppoe := tree.GetContainer("pppoe"); pppoe != nil {
			globalRef, _ := pppoe.Get("shaper")
			if globalRef != "" {
				refs[globalRef] = struct{}{}
			}
			for _, ifEntry := range pppoe.GetListOrdered("interface") {
				if ifEntry.Value == nil {
					continue
				}
				if ref, set := ifEntry.Value.Get("shaper"); set && ref != "" {
					if ref == coreshaper.NoneRef {
						continue
					}
					refs[ref] = struct{}{}
				} else if globalRef != "" {
					refs[globalRef] = struct{}{}
				}
			}
		}
	}
	var out []coreshaper.Policy
	for ref := range refs {
		if p, ok := policies[ref]; ok {
			out = append(out, p)
		}
	}
	return out
}

func qdiscKindMatchesMode(kind string, mode coreshaper.Mode) bool {
	// Only root-qdisc modes require kernel qdisc modules; mode policer uses clsact/act_police alone.
	//exhaustive:ignore
	switch mode {
	case coreshaper.ModeTBF:
		return kind == qdiscTypeTBF
	case coreshaper.ModeHTB:
		return kind == qdiscTypeHTB
	default:
		return false
	}
}

// ingressPolicerInUse reports whether tree configures an ingress policer on the
// kernel traffic backend via any referenced `policy shaper` policy.
func ingressPolicerInUse(tree *config.Tree) bool {
	if !trafficBackendIsKernel(tree) {
		return false
	}
	return len(referencedKernelShaperPolicies(tree)) > 0
}

// qdiscKindInUse reports whether tree configures the named root qdisc kind on
// the kernel backend, either under `traffic control interface <name> qdisc` or
// via a referenced `policy shaper` policy with mode tbf/htb.
func qdiscKindInUse(kind string) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		if !trafficBackendIsKernel(tree) {
			return false
		}
		if control := tree.GetContainerPath(configPathTrafficControl); control != nil {
			for _, iface := range control.GetListOrdered("interface") {
				if iface.Value == nil {
					continue
				}
				qdisc := iface.Value.GetContainer("qdisc")
				if qdisc == nil {
					continue
				}
				if qt, _ := qdisc.Get("type"); qt == kind {
					return true
				}
			}
		}
		for _, pol := range referencedKernelShaperPolicies(tree) {
			if qdiscKindMatchesMode(kind, pol.Mode) {
				return true
			}
		}
		return false
	}
}

// filterTypesInUse reports whether tree configures any tc class match of one of
// matchTypes under `traffic control interface <name> qdisc class <c> match` on
// the kernel backend.
func filterTypesInUse(matchTypes []string) func(*config.Tree) bool {
	return func(tree *config.Tree) bool {
		if !trafficBackendIsKernel(tree) {
			return false
		}
		control := tree.GetContainerPath(configPathTrafficControl)
		if control == nil {
			return false
		}
		for _, iface := range control.GetListOrdered("interface") {
			if iface.Value == nil {
				continue
			}
			qdisc := iface.Value.GetContainer("qdisc")
			if qdisc == nil {
				continue
			}
			for _, class := range qdisc.GetListOrdered("class") {
				if class.Value == nil {
					continue
				}
				for _, match := range class.Value.GetListOrdered("match") {
					if slices.Contains(matchTypes, match.Key) {
						return true
					}
					if match.Value != nil {
						if mt, _ := match.Value.Get("type"); slices.Contains(matchTypes, mt) {
							return true
						}
					}
				}
			}
		}
		return false
	}
}

func ingressPolicerProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "act_police", Config: "CONFIG_NET_ACT_POLICE"},
		kernelcap.ModuleProbeSpec{Module: "sch_ingress", Config: "CONFIG_NET_SCH_INGRESS"},
		kernelcap.ModuleProbeSpec{Module: "cls_matchall", Config: "CONFIG_NET_CLS_MATCHALL"},
	)
}
