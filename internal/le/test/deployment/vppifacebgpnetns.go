// Design: docs/architecture/testing/interop.md -- BGP over the ports of a real VPP
// Overview: vppifacebgp.go -- the table that names these proofs
// Related: vppifacebgpcheck.go -- the states these steps wait for

package testdeployment

import (
	"slices"
	"strings"
)

const (
	// bgpNetnsDirectory is where Linux and VPP look for a namespace by its name.
	bgpNetnsDirectory = "/run/netns/"
	// bgpNetns is the namespace a scenario makes, and bgpNetnsSetting asks for it.
	bgpNetns        = "core"
	bgpNetnsSetting = "    lcp { netns " + bgpNetns + "; }\n"

	bgpSide      = "side0"
	bgpDummy     = "dummy0"
	bgpDummy4    = "198.18.90.1/24"
	bgpExtra     = "extra0"
	bgpExtra4    = "198.18.92.1/24"
	readOnlyWord = "read-only"
)

// bgpExtraEntry is a dummy that a commit adds to a configuration that changes
// nothing else. Its Linux device shows that the commit was applied.
var bgpExtraEntry = bgpEntry("dummy", bgpExtra, bgpUnit("", bgpExtra4))

// makeNetns makes the named namespace, held by a process of the container. The
// name is a link to the namespace of that process, which needs no mount.
func (l *bgpLab) makeNetns() error {
	path := bgpNetnsDirectory + bgpNetns
	if err := l.run(l.ze, "sh", "-c", joined("mkdir -p ", bgpNetnsDirectory,
		"; unshare -n sleep ", sleepForever, " >/dev/null 2>&1 & ln -s /proc/$!/ns/net ", path)); err != nil {
		return err
	}
	// The process has its own namespace a moment after it starts.
	if err := l.await("the lab makes a named network namespace", func() string {
		own, err := l.output(l.ze, nil, "readlink", "/proc/self/ns/net")
		if err != nil {
			return err.Error()
		}
		named, err := l.output(l.ze, nil, "nsenter", joined("--net=", path), "readlink", "/proc/self/ns/net")
		if err != nil {
			return err.Error()
		}
		if strings.TrimSpace(own) == strings.TrimSpace(named) {
			return joined(path, " is still the namespace of Ze")
		}
		return ""
	}); err != nil {
		return labFault(err)
	}
	return nil
}

// inOwnNetns judges a state in the namespace Ze runs in, whatever namespace the
// devices of VPP are in.
func (l *bgpLab) inOwnNetns(state bgpState) bgpState {
	return func() string {
		named := l.netns
		l.netns = ""
		defer func() { l.netns = named }()
		return state()
	}
}

// proveSettingRefused runs Ze where /proc/sys is read-only, so the kernel
// refuses the two settings of each Linux device VPP makes. A port loses its
// device and forwards, and a dummy keeps its own.
func (l *bgpLab) proveSettingRefused() error {
	config := func(lcp string, entries ...string) string {
		return joined(bgpVPPBlock(lcp), bgpInterfaces(bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit), bgpSideEntry,
			bgpDummyEntry, joined(entries...)))
	}
	if err := l.startLab(); err != nil {
		return err
	}
	if err := l.startZe(config("")); err != nil {
		return err
	}
	refused := []bgpState{
		l.forwards(bgpNeighbor4), l.paired(bgpPortVPP, false), l.paired(bgpSideVPP, false), l.linuxLacks(bgpPort, bgpSide),
		l.linuxHolds(bgpDummy, bgpDummy4), l.reports(pairFinding, bgpPort, readOnlyWord),
		l.reports(pairFinding, bgpSide, readOnlyWord), l.reports(pairFinding, bgpDummy, readOnlyWord),
	}
	return l.prove(
		bgpStep{name: "ports whose settings the kernel refuses have no Linux side, and a dummy keeps its own", states: refused},
		bgpStep{name: "a commit succeeds there too", act: func() error { return l.commit(config("", bgpExtraEntry)) },
			states: append(slices.Clone(refused), l.linuxHolds(bgpExtra, bgpExtra4))},
		// VPP starts again, because the pairs it holds stay in the namespace they
		// were made in.
		bgpStep{name: "the same holds with the Linux devices in a named namespace", act: func() error {
			l.stopZe()
			if err := l.makeNetns(); err != nil {
				return err
			}
			if err := l.restartVPP(true); err != nil {
				return err
			}
			l.netns = bgpNetns
			return l.startZe(config(bgpNetnsSetting))
		}, states: append(slices.Clone(refused), l.inOwnNetns(l.linuxLacks(bgpPort, bgpSide, bgpDummy)))},
	)
}

// proveNamedNetns starts Ze before the namespace of the setting exists, then
// makes it. FRR advertises itself as a router, and the Linux side of the port
// learns nothing from that in the named namespace either.
func (l *bgpLab) proveNamedNetns() error {
	config := func(entries ...string) string {
		return joined(bgpVPPBlock(bgpNetnsSetting),
			bgpInterfaces(bgpEthernet(bgpPort, bgpPortVPP, bgpPortUnit), bgpSideEntry, joined(entries...)))
	}
	if err := l.startLab(); err != nil {
		return err
	}
	if err := l.startZe(config()); err != nil {
		return err
	}
	return l.prove(
		bgpStep{name: "the port forwards with no Linux side before the namespace exists", states: []bgpState{
			l.forwards(bgpNeighbor4), l.paired(bgpPortVPP, false), l.reports(pairFinding, bgpPort, bgpNetns),
		}},
		bgpStep{name: "the next commit after the namespace exists makes the Linux side in it", act: func() error {
			if err := l.makeNetns(); err != nil {
				return err
			}
			l.netns = bgpNetns
			return l.commit(config(bgpExtraEntry))
		}, states: []bgpState{
			l.portHolds(), l.linuxHolds(bgpSide, bgpSide4+"/24"), l.linuxHolds(bgpExtra, bgpExtra4),
			l.inOwnNetns(l.linuxLacks(bgpPort, bgpSide, bgpExtra)), l.forwards(bgpNeighbor4), l.silent(codePair),
		}},
		bgpStep{name: "the Linux side there learns nothing from a router advertisement", states: []bgpState{
			l.advertised(), l.learnsNothing(bgpPort), l.linuxHoldsOnly(bgpPort, bgpPort4+"/24", bgpPort6+"/64"), l.noDefaultRoute(),
		}},
	)
}
