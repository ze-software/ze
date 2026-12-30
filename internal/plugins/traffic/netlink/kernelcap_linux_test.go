//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Detail: kernelcap_linux.go -- traffic control kernel capability enrolments

package trafficnetlink

import (
	"slices"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/kernelcap"
)

// VALIDATES: traffic-ingress-policer, all 8 qdisc kinds, and both classifier
// kinds declare their expected Kconfig symbols and modules, and init() enrolls
// every one of them.
// PREVENTS: a qdisc, classifier, or ingress policer missing its kernel
// capability enrolment.
func TestTrafficKernelCapabilitiesAreEnrolled(t *testing.T) {
	want := map[string]string{
		"traffic-ingress-policer": "CONFIG_NET_ACT_POLICE",
		"traffic-qdisc-htb":       "CONFIG_NET_SCH_HTB",
		"traffic-qdisc-hfsc":      "CONFIG_NET_SCH_HFSC",
		"traffic-qdisc-fq":        "CONFIG_NET_SCH_FQ",
		"traffic-qdisc-fq-codel":  "CONFIG_NET_SCH_FQ_CODEL",
		"traffic-qdisc-sfq":       "CONFIG_NET_SCH_SFQ",
		"traffic-qdisc-tbf":       "CONFIG_NET_SCH_TBF",
		"traffic-qdisc-netem":     "CONFIG_NET_SCH_NETEM",
		"traffic-qdisc-prio":      "CONFIG_NET_SCH_PRIO",
		"traffic-filter-fw":       "CONFIG_NET_CLS_FW",
		"traffic-filter-u32":      "CONFIG_NET_CLS_U32",
	}

	caps := trafficKernelCapabilities()
	if len(caps) != len(want) {
		t.Fatalf("trafficKernelCapabilities() returned %d entries, want %d", len(caps), len(want))
	}
	for i := range caps {
		capability := &caps[i]
		kernel, ok := want[capability.Subsystem]
		if !ok {
			t.Errorf("unexpected capability %s", capability.Subsystem)
			continue
		}
		if capability.Kernel != kernel {
			t.Errorf("%s enrolls %s, want %s", capability.Subsystem, capability.Kernel, kernel)
		}
		if capability.ModuleSource != kernelcap.SourceModules {
			t.Errorf("%s ModuleSource = %s, want modules", capability.Subsystem, capability.ModuleSource)
		}
	}

	enrolled := kernelcap.Enrolled()
	for subsystem := range want {
		if !slices.Contains(enrolled, subsystem) {
			t.Errorf("%s is not enrolled by package init()", subsystem)
		}
	}
}

// VALIDATES: AC-19 ingressPolicerInUse returns true when an ingress policer
// (subscriber shaper) is configured on the kernel backend, and false without it
// or under backend vpp.
// PREVENTS: non-policed or VPP configs requiring act_police, or policed configs
// skipping act_police.
func addTestShaperPolicy(tree *config.Tree, name, mode, download string) {
	pol := tree.GetOrCreateContainer("policy")
	entry := config.NewTree()
	if mode != "" {
		entry.Set("mode", mode)
	}
	entry.Set("download-rate", download)
	pol.AddListEntry("shaper", name, entry)
}

func TestIngressPolicerInUse(t *testing.T) {
	if ingressPolicerInUse(nil) {
		t.Fatal("nil tree must not use traffic-ingress-policer")
	}
	if ingressPolicerInUse(config.NewTree()) {
		t.Fatal("empty tree must not use traffic-ingress-policer")
	}

	plainQdisc := config.NewTree()
	iface := config.NewTree()
	iface.GetOrCreateContainer("qdisc").Set("type", "htb")
	plainQdisc.GetOrCreateContainer("traffic").GetOrCreateContainer("control").AddListEntry("interface", "eth0", iface)
	if ingressPolicerInUse(plainQdisc) {
		t.Fatal("plain traffic qdisc without shaper must not use traffic-ingress-policer")
	}

	shaperDefault := config.NewTree()
	addTestShaperPolicy(shaperDefault, "res", "", "10mbit")
	shaperDefault.GetOrCreateContainer("l2tp").Set("shaper", "res")
	if !ingressPolicerInUse(shaperDefault) {
		t.Fatal("referenced policy shaper with default kernel backend must use traffic-ingress-policer")
	}

	unreferenced := config.NewTree()
	addTestShaperPolicy(unreferenced, "res", "", "10mbit")
	if ingressPolicerInUse(unreferenced) {
		t.Fatal("unreferenced policy shaper must not use traffic-ingress-policer")
	}

	shaperVPP := config.NewTree()
	addTestShaperPolicy(shaperVPP, "res", "", "10mbit")
	shaperVPP.GetOrCreateContainer("l2tp").Set("shaper", "res")
	shaperVPP.GetOrCreateContainer("traffic").GetOrCreateContainer("control").Set("backend", "vpp")
	if ingressPolicerInUse(shaperVPP) {
		t.Fatal("policy shaper with traffic backend vpp must not use kernel traffic-ingress-policer")
	}

	pppoeVPP := config.NewTree()
	addTestShaperPolicy(pppoeVPP, "vpp-pol", "policer", "100mbit")
	pppoeVPP.GetOrCreateContainer("interface").Set("backend", "vpp")
	pppoeVPP.GetOrCreateContainer("pppoe").Set("shaper", "vpp-pol")
	if ingressPolicerInUse(pppoeVPP) {
		t.Fatal("pppoe shaper under interface backend vpp must not activate kernel traffic-ingress-policer")
	}
}

// VALIDATES: each qdisc predicate activates only for its own qdisc kind on the
// kernel backend (and l2tp shaper's tbf/htb selection).
// PREVENTS: configuring one qdisc kind from loading or gating unrelated qdiscs.
func TestTrafficQdiscInUse(t *testing.T) {
	for _, spec := range qdiscCapabilitySpecs {
		t.Run(spec.qdiscKind, func(t *testing.T) {
			tree := config.NewTree()
			iface := config.NewTree()
			iface.GetOrCreateContainer("qdisc").Set("type", spec.qdiscKind)
			tree.GetOrCreateContainer("traffic").GetOrCreateContainer("control").AddListEntry("interface", "eth0", iface)

			for _, other := range qdiscCapabilitySpecs {
				got := qdiscKindInUse(other.qdiscKind)(tree)
				want := other.qdiscKind == spec.qdiscKind
				if got != want {
					t.Errorf("qdiscKindInUse(%s) on %s config = %t, want %t", other.qdiscKind, spec.qdiscKind, got, want)
				}
			}

			// Explicit backend vpp disables every kernel qdisc predicate.
			tree.GetOrCreateContainer("traffic").GetOrCreateContainer("control").Set("backend", "vpp")
			if qdiscKindInUse(spec.qdiscKind)(tree) {
				t.Errorf("qdiscKindInUse(%s) must be false under backend vpp", spec.qdiscKind)
			}
		})
	}

	// Referenced policy shaper defaults to tbf, switches to htb when requested,
	// and requires neither sch_tbf nor sch_htb for mode policer.
	shaperTBF := config.NewTree()
	addTestShaperPolicy(shaperTBF, "res-tbf", "", "10mbit")
	shaperTBF.GetOrCreateContainer("l2tp").Set("shaper", "res-tbf")
	if !qdiscKindInUse("tbf")(shaperTBF) {
		t.Fatal("policy shaper with default mode must activate traffic-qdisc-tbf")
	}
	if qdiscKindInUse("htb")(shaperTBF) {
		t.Fatal("policy shaper with default mode must not activate traffic-qdisc-htb")
	}

	shaperHTB := config.NewTree()
	addTestShaperPolicy(shaperHTB, "res-htb", "htb", "10mbit")
	shaperHTB.GetOrCreateContainer("l2tp").Set("shaper", "res-htb")
	if !qdiscKindInUse("htb")(shaperHTB) {
		t.Fatal("policy shaper with mode htb must activate traffic-qdisc-htb")
	}
	if qdiscKindInUse("tbf")(shaperHTB) {
		t.Fatal("policy shaper with mode htb must not activate traffic-qdisc-tbf")
	}

	shaperPolicer := config.NewTree()
	addTestShaperPolicy(shaperPolicer, "res-pol", "policer", "10mbit")
	shaperPolicer.GetOrCreateContainer("l2tp").Set("shaper", "res-pol")
	if qdiscKindInUse("tbf")(shaperPolicer) || qdiscKindInUse("htb")(shaperPolicer) {
		t.Fatal("policy shaper with mode policer must not activate tbf or htb qdisc capability")
	}
}

// VALIDATES: fw classifier activates only for mark matches and u32 activates
// only for dscp/protocol matches on the kernel backend.
// PREVENTS: classifier modules being loaded or gated when unused or on VPP.
func TestTrafficFilterInUse(t *testing.T) {
	fwInUse := filterTypesInUse([]string{"mark"})
	u32InUse := filterTypesInUse([]string{"dscp", "protocol"})

	build := func(backend, matchKey string) *config.Tree {
		tree := config.NewTree()
		ctrl := tree.GetOrCreateContainer("traffic").GetOrCreateContainer("control")
		if backend != "" {
			ctrl.Set("backend", backend)
		}
		iface := config.NewTree()
		qdisc := iface.GetOrCreateContainer("qdisc")
		qdisc.Set("type", "htb")
		cls := config.NewTree()
		cls.Set("rate", "10mbit")
		if matchKey != "" {
			m := config.NewTree()
			m.Set("value", "1")
			cls.AddListEntry("match", matchKey, m)
		}
		qdisc.AddListEntry("class", "c1", cls)
		ctrl.AddListEntry("interface", "eth0", iface)
		return tree
	}

	if fwInUse(build("", "")) || u32InUse(build("", "")) {
		t.Fatal("qdisc class without match must activate neither fw nor u32")
	}

	markTree := build("", "mark")
	if !fwInUse(markTree) || u32InUse(markTree) {
		t.Fatal("mark match must activate fw only")
	}

	dscpTree := build("kernel", "dscp")
	if fwInUse(dscpTree) || !u32InUse(dscpTree) {
		t.Fatal("dscp match must activate u32 only")
	}

	protoTree := build("", "protocol")
	if fwInUse(protoTree) || !u32InUse(protoTree) {
		t.Fatal("protocol match must activate u32 only")
	}

	vppTree := build("vpp", "mark")
	if fwInUse(vppTree) {
		t.Fatal("backend vpp must not activate kernel fw classifier")
	}
}
