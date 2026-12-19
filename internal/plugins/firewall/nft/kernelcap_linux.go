//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: register_kernelcap_linux.go -- the init() that enrolls what this file builds
// Related: backend_linux.go -- the nftables lowering that requires these kernel features
//
// The kernel firewall backend requires CONFIG_NF_TABLES whenever a firewall block
// selects the kernel backend (the default), CONFIG_NFT_FLOW_OFFLOAD (with
// nf_flow_table and nf_flow_table_inet) whenever a table declares a flowtable,
// CONFIG_NFT_TPROXY (with nf_tproxy_ipv4 and nf_tproxy_ipv6) whenever a term
// uses the tproxy action, CONFIG_NFT_SOCKET (with nf_socket_ipv4 and
// nf_socket_ipv6) whenever a term uses the socket-transparent match,
// concatenated interval (PIPAPO) support inside nf_tables (CONFIG_NF_TABLES)
// whenever a config uses policy address-pair-group or source-destination-address,
// and CONFIG_NFT_FIB_INET (with nft_fib_ipv4 and nft_fib_ipv6) whenever a
// family inet table term uses destination-local or fib. Enrolling all six here
// gives doctor, daemon start, reload, validate, and the vendor-kernel module
// loader one shared verdict.

package firewallnft

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"

	"github.com/google/nftables"
	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/firewall"
	"github.com/ze-software/ze/internal/component/kernelcap"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	kernelcapComponent              = "firewall"
	subsystemFirewallNftables       = "firewall-nftables"
	subsystemFirewallConcatInterval = "firewall-concat-interval"
	configNFTables                  = "CONFIG_NF_TABLES"
	moduleNFTables                  = "nf_tables"
	containerWhen                   = "when"
	leafSourceDestinationAddress    = "source-destination-address"
)

var concatIntervalProbeSeq atomic.Uint64

// firewallKernelCapabilities returns the kernel capabilities the nftables
// firewall backend enrolls.
func firewallKernelCapabilities() []kernelcap.Capability {
	return []kernelcap.Capability{
		{
			Subsystem:    subsystemFirewallNftables,
			Component:    kernelcapComponent,
			Kernel:       configNFTables,
			ConfigLeaf:   "firewall",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{moduleNFTables},
			CodeAbsent:   codeFirewallNftables,
			CodeUnknown:  codeFirewallNftablesUnknown,
			Order:        755,
			InUse:        firewallNftablesInUse,
			Probe:        firewallNftablesProbe,
		},
		{
			Subsystem:    "firewall-flowtable",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NFT_FLOW_OFFLOAD",
			ConfigLeaf:   "firewall table flowtable",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"nf_flow_table", "nf_flow_table_inet", "nft_flow_offload"},
			CodeAbsent:   codeFirewallFlowtableUnavailable,
			CodeUnknown:  codeFirewallFlowtableUnknown,
			Order:        756,
			InUse:        firewallFlowtableInUse,
			Probe:        firewallFlowtableProbe,
		},
		{
			Subsystem:    "firewall-tproxy",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NFT_TPROXY",
			ConfigLeaf:   "firewall table chain term then tproxy",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"nf_tproxy_ipv4", "nf_tproxy_ipv6", "nft_tproxy"},
			CodeAbsent:   codeFirewallTProxyUnavailable,
			CodeUnknown:  codeFirewallTProxyUnknown,
			Order:        757,
			InUse:        firewallTProxyInUse,
			Probe:        firewallTProxyProbe,
		},
		{
			Subsystem:    "firewall-socket",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NFT_SOCKET",
			ConfigLeaf:   "firewall table chain term when socket-transparent",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"nf_socket_ipv4", "nf_socket_ipv6", "nft_socket"},
			CodeAbsent:   codeFirewallSocketUnavailable,
			CodeUnknown:  codeFirewallSocketUnknown,
			Order:        758,
			InUse:        firewallSocketInUse,
			Probe:        firewallSocketProbe,
		},
		{
			Subsystem:    subsystemFirewallConcatInterval,
			Component:    kernelcapComponent,
			Kernel:       configNFTables,
			ConfigLeaf:   "firewall table chain term when source-destination-address",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{moduleNFTables},
			CodeAbsent:   codeFirewallConcatIntervalUnavailable,
			CodeUnknown:  codeFirewallConcatIntervalUnknown,
			Order:        759,
			InUse:        firewallConcatIntervalInUse,
			Probe:        firewallConcatIntervalProbe,
		},
		{
			Subsystem:    "firewall-fib-inet",
			Component:    kernelcapComponent,
			Kernel:       "CONFIG_NFT_FIB_INET",
			ConfigLeaf:   "firewall table chain term when destination-local or fib",
			ModuleSource: kernelcap.SourceModules,
			Modules:      []string{"nft_fib_ipv4", "nft_fib_ipv6", "nft_fib_inet"},
			CodeAbsent:   codeFirewallFIBInetUnavailable,
			CodeUnknown:  codeFirewallFIBInetUnknown,
			Order:        760,
			InUse:        firewallFIBInetInUse,
			Probe:        firewallFIBInetProbe,
		},
	}
}

// firewallNftablesInUse reports whether tree configures a firewall block on the
// kernel backend (default or explicit "kernel").
func firewallNftablesInUse(tree *config.Tree) bool {
	if tree == nil {
		return false
	}
	fw := tree.GetContainer("firewall")
	if fw == nil {
		return false
	}
	backend, set := fw.Get("backend")
	// refuse-by-default: guards firewallKernelCapabilities -- YANG ze-firewall-conf defaults firewall backend to kernel when omitted, so an unset leaf uses the kernel nftables backend
	if !set {
		return true
	}
	if backend == "" {
		return true
	}
	return backend == backendName
}

// firewallFlowtableInUse reports whether tree configures at least one flowtable
// inside a firewall table on the kernel backend.
func firewallFlowtableInUse(tree *config.Tree) bool {
	if !firewallNftablesInUse(tree) {
		return false
	}
	fw := tree.GetContainer("firewall")
	for _, table := range fw.GetListOrdered("table") {
		if table.Value == nil {
			continue
		}
		if len(table.Value.GetListOrdered("flowtable")) > 0 {
			return true
		}
	}
	return false
}

func firewallNftablesProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: moduleNFTables, Config: configNFTables},
	)
}

func firewallFlowtableProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_flow_table", Config: "CONFIG_NF_FLOW_TABLE"},
		kernelcap.ModuleProbeSpec{Module: "nf_flow_table_inet", Config: "CONFIG_NF_FLOW_TABLE_INET"},
		kernelcap.ModuleProbeSpec{Module: "nft_flow_offload", Config: "CONFIG_NFT_FLOW_OFFLOAD"},
	)
}

// firewallHasTermMatching reports whether tree configures at least one firewall
// term on the kernel backend satisfying pred.
func firewallHasTermMatching(tree *config.Tree, pred func(term *config.Tree) bool) bool {
	return firewallHasTableTermMatching(tree, nil, pred)
}

// firewallHasTableTermMatching reports whether tree configures at least one
// firewall term on the kernel backend whose enclosing table satisfies tablePred
// (when non-nil) and whose term satisfies termPred.
func firewallHasTableTermMatching(tree *config.Tree, tablePred, termPred func(*config.Tree) bool) bool {
	if !firewallNftablesInUse(tree) {
		return false
	}
	fw := tree.GetContainer(kernelcapComponent)
	for _, table := range fw.GetListOrdered("table") {
		if table.Value == nil {
			continue
		}
		if tablePred != nil {
			if !tablePred(table.Value) {
				continue
			}
		}
		for _, chain := range table.Value.GetListOrdered("chain") {
			if chain.Value == nil {
				continue
			}
			for _, term := range chain.Value.GetListOrdered("term") {
				if term.Value == nil {
					continue
				}
				if termPred(term.Value) {
					return true
				}
			}
		}
	}
	return false
}

// firewallTProxyInUse reports whether tree configures at least one term with a
// tproxy action on the kernel backend.
func firewallTProxyInUse(tree *config.Tree) bool {
	return firewallHasTermMatching(tree, func(term *config.Tree) bool {
		then := term.GetContainer("then")
		if then == nil {
			return false
		}
		return then.GetContainer("tproxy") != nil
	})
}

// firewallSocketInUse reports whether tree configures at least one term with a
// socket-transparent match on the kernel backend.
func firewallSocketInUse(tree *config.Tree) bool {
	return firewallHasTermMatching(tree, func(term *config.Tree) bool {
		when := term.GetContainer(containerWhen)
		if when == nil {
			return false
		}
		_, ok := when.Get("socket-transparent")
		return ok
	})
}

// firewallFIBInetInUse reports whether tree configures at least one term using
// destination-local or fib inside a family inet firewall table on the kernel
// backend.
func firewallFIBInetInUse(tree *config.Tree) bool {
	return firewallHasTableTermMatching(tree, func(table *config.Tree) bool {
		family, ok := table.Get("family")
		if !ok {
			return false
		}
		return family == "inet"
	}, func(term *config.Tree) bool {
		when := term.GetContainer(containerWhen)
		if when == nil {
			return false
		}
		if _, ok := when.Get("destination-local"); ok {
			return true
		}
		return when.GetContainer("fib") != nil
	})
}

func firewallFIBInetProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nft_fib_ipv4", Config: "CONFIG_NFT_FIB_IPV4"},
		kernelcap.ModuleProbeSpec{Module: "nft_fib_ipv6", Config: "CONFIG_NFT_FIB_IPV6"},
		kernelcap.ModuleProbeSpec{Module: "nft_fib_inet", Config: "CONFIG_NFT_FIB_INET"},
	)
}

func firewallTProxyProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_tproxy_ipv4", Config: "CONFIG_NF_TPROXY_IPV4"},
		kernelcap.ModuleProbeSpec{Module: "nf_tproxy_ipv6", Config: "CONFIG_NF_TPROXY_IPV6"},
		kernelcap.ModuleProbeSpec{Module: "nft_tproxy", Config: "CONFIG_NFT_TPROXY"},
	)
}

func firewallSocketProbe() kernelcap.Result {
	return kernelcap.ProbeModules(
		kernelcap.ModuleProbeSpec{Module: "nf_socket_ipv4", Config: "CONFIG_NF_SOCKET_IPV4"},
		kernelcap.ModuleProbeSpec{Module: "nf_socket_ipv6", Config: "CONFIG_NF_SOCKET_IPV6"},
		kernelcap.ModuleProbeSpec{Module: "nft_socket", Config: "CONFIG_NFT_SOCKET"},
	)
}

// firewallConcatIntervalInUse reports whether tree configures concatenated
// interval pair sets on the kernel backend: either a policy address-pair-group
// alongside a kernel firewall block, or a firewall term referencing
// source-destination-address.
func firewallConcatIntervalInUse(tree *config.Tree) bool {
	if !firewallNftablesInUse(tree) {
		return false
	}
	if policy := tree.GetContainer("policy"); policy != nil {
		if len(policy.GetListOrdered("address-pair-group")) > 0 {
			return true
		}
	}
	return firewallHasTermMatching(tree, func(term *config.Tree) bool {
		when := term.GetContainer(containerWhen)
		if when == nil {
			return false
		}
		if len(when.GetMultiValues(leafSourceDestinationAddress)) > 0 {
			return true
		}
		_, ok := when.Get(leafSourceDestinationAddress)
		return ok
	})
}

// firewallConcatIntervalProbe runs a behavioral nf_tables probe over netlink to
// verify that the running kernel supports concatenated interval (PIPAPO) sets.
// Upstream Linux >=5.6 compiles nft_set_pipapo unconditionally into nf_tables
// without a separate Kconfig symbol, so creating and immediately deleting a
// scratch inet table carrying an ipv4_addr . ipv4_addr interval set is the
// authoritative check.
func firewallConcatIntervalProbe() kernelcap.Result {
	if nftRes := firewallNftablesProbe(); nftRes.State == kernelcap.StateAbsent {
		return kernelcap.Result{State: kernelcap.StateAbsent, Reason: nftRes.Reason}
	}
	if err := refuseHostNetnsFirewall(); err != nil {
		return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
	}
	return probeConcatIntervalSet()
}

func probeConcatIntervalSet() kernelcap.Result {
	conn, err := nftables.New(withNetlinkDeadline(netlinkTimeout()))
	if err != nil {
		return classifyConcatIntervalProbeErr(err)
	}
	var nameBuf textbuf.Buffer
	nameBuf.Str("_ze_probe_pipapo_").Int(int64(os.Getpid())).Byte('_').Uint(concatIntervalProbeSeq.Add(1))
	tbl := conn.AddTable(&nftables.Table{
		Name:   nameBuf.String(),
		Family: nftables.TableFamilyINet,
	})
	set := &nftables.Set{
		Table:         tbl,
		Name:          "pipapo_probe",
		KeyType:       nftables.MustConcatSetType(nftables.TypeIPAddr, nftables.TypeIPAddr),
		Interval:      true,
		Concatenation: true,
		Constant:      false,
	}
	if err := conn.AddSet(set, nil); err != nil {
		return kernelcap.Result{
			State:  kernelcap.StateUnknown,
			Reason: fmt.Errorf("build concat-interval probe set: %w", err),
		}
	}
	if err := conn.Flush(); err != nil {
		return classifyConcatIntervalProbeErr(err)
	}
	conn.DelTable(tbl)
	if delErr := conn.Flush(); delErr != nil {
		firewall.Logger().Warn("firewallnft: failed to delete concat-interval probe table",
			"code", codeFirewallConcatIntervalUnknown, "table", tbl.Name, "error", delErr)
	}
	return kernelcap.Result{State: kernelcap.StatePresent}
}

func classifyConcatIntervalProbeErr(err error) kernelcap.Result {
	if errors.Is(err, unix.EOPNOTSUPP) {
		return kernelcap.Result{State: kernelcap.StateAbsent, Reason: err}
	}
	if errors.Is(err, unix.ENOENT) {
		return kernelcap.Result{State: kernelcap.StateAbsent, Reason: err}
	}
	if errors.Is(err, unix.EPERM) {
		return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
	}
	if errors.Is(err, unix.EACCES) {
		return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
	}
	return kernelcap.Result{State: kernelcap.StateUnknown, Reason: err}
}
