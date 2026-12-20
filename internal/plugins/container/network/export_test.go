// Design: docs/architecture/container/network.md -- test helper collecting emitted network doctor fix lines

package network

import (
	"errors"
	"net/netip"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type doctorFixEntry struct {
	source string
	line   string
}

// collectNetworkDoctorFixLines invokes each network sibling doctor check's real
// answer path against synthetic fault states and returns every emitted Fix.
func collectNetworkDoctorFixLines() ([]doctorFixEntry, error) {
	var out []doctorFixEntry
	collect := func(source string, findings []rpc.DoctorCheckDiagnostic) {
		for _, f := range findings {
			out = append(out, doctorFixEntry{source: source, line: f.Fix})
		}
	}

	m := newManager()
	m.cfg = Config{
		Networks: []Network{{
			Name:     "lan",
			Bridge:   bridgePrefix + "lan",
			Prefixes: []netip.Prefix{netip.MustParsePrefix("10.88.0.0/24")},
			Gateways: []netip.Addr{netip.MustParseAddr("10.88.0.1")},
		}},
	}

	// answerNetworkDeviceConflict: unnamed, named bridge, and non-prefixed fallback.
	m.bridgeConflictErrs = map[string]string{
		"":           "owned bridge name conflict",
		"zcn-lan":    "owned bridge name conflict: zcn-lan",
		"foreigndev": "owned bridge name conflict: foreigndev",
	}
	findings, err := m.answerNetworkDeviceConflict()
	if err != nil {
		return nil, err
	}
	collect("network:"+checkNetworkDeviceConflict, findings)

	// answerNetworkDeviceState: apply error, absent bridge, and probe error.
	prevList := listHostInterfaces
	defer func() { listHostInterfaces = prevList }()
	m.bridgeApplyErr = "netlink timeout"
	listHostInterfaces = func() ([]hostInterface, error) { return nil, nil }
	findings, err = m.answerNetworkDeviceState()
	if err != nil {
		return nil, err
	}
	collect("network:"+checkNetworkDeviceState, findings)

	listHostInterfaces = func() ([]hostInterface, error) { return nil, errors.New("permission denied") }
	findings, err = m.answerNetworkDeviceState()
	if err != nil {
		return nil, err
	}
	collect("network:"+checkNetworkDeviceState+":probe-err", findings)

	// answerLinkAttachFailed.
	m.attachErrs = map[string]string{"web": "link failed"}
	findings, err = m.answerLinkAttachFailed()
	if err != nil {
		return nil, err
	}
	collect("network:"+checkLinkAttachFailed, findings)

	// answerAddressOverlapLearned: overlap and probe error.
	listHostInterfaces = func() ([]hostInterface, error) {
		return []hostInterface{{
			name:  "eth0",
			addrs: []netip.Addr{netip.MustParseAddr("10.88.0.50")},
		}}, nil
	}
	findings, err = m.answerAddressOverlapLearned()
	if err != nil {
		return nil, err
	}
	collect("network:"+checkAddressOverlapLearned, findings)

	listHostInterfaces = func() ([]hostInterface, error) { return nil, errors.New("netlink failed") }
	findings, err = m.answerAddressOverlapLearned()
	if err != nil {
		return nil, err
	}
	collect("network:"+checkAddressOverlapLearned+":probe-err", findings)

	// answerTranslationNotApplied.
	m.tablesApplyErr = "nft rejected table"
	findings, err = m.answerTranslationNotApplied()
	if err != nil {
		return nil, err
	}
	collect("network:"+checkTranslationNotApplied, findings)

	// answerForwardingDisabled (Linux returns both IPv4 and IPv6 fixes; other OS returns nil).
	collect("network:"+checkForwardingDisabled, forwardingDoctorFixesForTest())

	// answerResolverEmpty.
	m.emptyResolvers = map[string]bool{"web": true}
	findings, err = m.answerResolverEmpty()
	if err != nil {
		return nil, err
	}
	collect("network:"+checkResolverEmpty, findings)

	// Port policy fixes: acceptingTerm and indeterminateFix (sourced, dynamic, both, none).
	port := publishedPort{
		instance:       "web",
		port:           "http",
		protocol:       "tcp",
		containerPorts: portRange{first: 80, last: 80},
		bridge:         bridgePrefix + "lan",
		targets:        []netip.Addr{netip.MustParseAddr("10.88.0.2")},
	}
	chain := ForwardChain{Table: "wan", Chain: "forward", IPv4: true, IPv6: true}
	var attachFix string
	if opErr, ok := errors.AsType[*opererr.Error](refuseAttach("web", "link failed", errors.New("boom"))); ok {
		attachFix = opErr.Fix()
	}
	out = append(out,
		doctorFixEntry{source: "network:acceptingTerm", line: acceptingTerm(port, chain)},
		doctorFixEntry{source: "network:indeterminateFix:sourced", line: indeterminateFix([]string{"web-targets"}, nil)},
		doctorFixEntry{source: "network:indeterminateFix:dynamic", line: indeterminateFix(nil, []string{"dyn_targets"})},
		doctorFixEntry{source: "network:indeterminateFix:both", line: indeterminateFix([]string{"web-targets"}, []string{"dyn_targets"})},
		doctorFixEntry{source: "network:indeterminateFix:none", line: indeterminateFix(nil, nil)},
		doctorFixEntry{source: "network:refuseAttach", line: attachFix},
	)

	return out, nil
}
