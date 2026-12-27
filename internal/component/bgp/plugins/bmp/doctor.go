// Design: docs/features/ai-first.md -- the readiness check this plugin owns
// Overview: register.go -- the init() that installs the registration below
// Related: sender.go -- the per-collector session that connects to what this check probes
// Related: sender_config.go -- the collector list, read from JSON at run time
//
// The check lived in internal/component/doctor and the runner reached it by
// writing its name out. A check that probes BMP collectors belongs to the
// plugin that connects to them (ai/patterns/registration.md, "Doctor Check
// Registry"), so it is owned here now and dropping this plugin drops its check
// with it.

package bmp

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// codeBMPUnreachable names a configuration none of whose BMP collectors
// accepts a TCP connection. internal/core/diagnostic/codes.go declares it, so
// `ze show diagnostic doctor-bmp-unreachable` answers.
const codeBMPUnreachable = "doctor-bmp-unreachable"

const codeDoctorServiceNotStarted = "doctor-service-not-started"

// collectorDefaultPort is the port a collector entry that names none is sent
// to. It MUST match the default of the collector port leaf in ze-bmp-conf.yang.
const collectorDefaultPort = "11019"

// collectorProbeTimeout bounds one collector probe. DoctorProbeTimeout can only
// shorten it.
const collectorProbeTimeout = 3 * time.Second

// bmpTCPReachable is the probe checkBMPCollectors runs for default-instance collectors.
// It is a variable so a test can stand in an unreachable collector; nothing else assigns it.
var bmpTCPReachable = bmpProbeTCP

func bmpProbeTCP(addr, sourceAddress string, timeout time.Duration) bool {
	return bmpProbeTCPDevice(addr, sourceAddress, "", timeout)
}

func bmpProbeTCPInInstance(addr, sourceAddress, networkInstance string, timeout time.Duration) bool {
	dev := network.NormalizeDevice(networkInstance)
	if dev == "" {
		return bmpTCPReachable(addr, sourceAddress, timeout)
	}
	return bmpProbeTCPDevice(addr, sourceAddress, dev, timeout)
}

func bmpProbeTCPDevice(addr, sourceAddress, device string, timeout time.Duration) bool {
	src, err := network.ParseSourceAddress(sourceAddress)
	// refuse-by-default: guards checkBMPCollectors -- an unparseable or unstated source-address opens no probe socket.
	if err != nil {
		return false
	}
	dialer := &network.RealDialer{
		Timeout: timeout,
		Device:  device,
	}
	// refuse-by-default: guards checkBMPCollectors -- a source-address rejected by the dialer opens no probe socket.
	if err := dialer.SetSourceAddress(src); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	// refuse-by-default: guards checkBMPCollectors -- TCP connect failure means the collector is unreachable.
	if err != nil {
		return false
	}
	_ = conn.Close() //nolint:errcheck // throwaway probe socket already proved reachability
	return true
}

// bmpDoctorCheck describes the check. register.go registers it.
//
// Order 2210 reproduces the sequence the doctor runner printed before the check
// moved onto the registry: right after the RPKI cache check (2200,
// bgp/plugins/rpki/doctor.go) and before the writable-destination check (2270,
// internal/component/doctor/doctor_checks.go).
var bmpDoctorCheck = diagnostic.DoctorCheck{
	Name:         "bgp-bmp-collectors",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2210,
	Component:    bmpPluginName,
	Dependencies: []string{"bmp-collector"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeBMPUnreachable},
	Check:        checkBMPCollectors,
}

// checkBMPCollectors warns when the config names BMP sender collectors and
// none of them accepts a TCP connection. One reachable collector is enough:
// each collector gets its own session, and the report is about the operator
// having somewhere to send at all.
//
// A nil tree is the missing-config phase, which this check does not run in, and
// a context carrying anything else is a runner defect the runner's own type
// assertion reports (doctorTree, internal/component/doctor/registry.go).
func checkBMPCollectors(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	bgp := tree.GetContainer(configRootBGP)
	if bgp == nil {
		return nil
	}
	bmp := bgp.GetContainer("bmp")
	if bmp == nil {
		return nil
	}
	sender := bmp.GetContainer("sender")
	if sender == nil {
		return nil
	}

	timeout := diagnostic.DoctorProbeTimeout(collectorProbeTimeout)
	var diags []diagnostic.Diagnostic
	probed := false
	reachable := false
	for _, collector := range sender.GetListOrdered("collector") {
		addr, hasAddr := collector.Value.Get("address")
		if !hasAddr || addr == "" {
			continue
		}
		sourceAddr, _ := collector.Value.Get("source-address")
		src, srcErr := network.ParseSourceAddress(sourceAddr)
		if srcErr == nil {
			srcErr = network.CheckSourceFamily(src, addr)
		}
		if srcErr != nil {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeDoctorServiceNotStarted,
				Severity: diagnostic.SeverityWarning,
				Message: textbuf.New().
					Str("BMP collector ").Str(collector.Key).
					Str(": ").Err(srcErr).Str(", so no probe was sent").String(),
				Fix: "set bgp bmp sender collector " + configtext.QuoteCommandWord(collector.Key) + " source-address auto",
			})
			continue
		}
		probed = true
		port, hasPort := collector.Value.Get("port")
		if !hasPort || port == "" {
			port = collectorDefaultPort
		}
		networkInst, _ := collector.Value.Get("network-instance")
		if bmpProbeTCPInInstance(net.JoinHostPort(addr, port), sourceAddr, networkInst, timeout) {
			reachable = true
		}
	}
	if probed && !reachable {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeBMPUnreachable,
			Severity: diagnostic.SeverityWarning,
			Message:  "none of the configured BMP collectors are reachable",
			Fix:      fixShowBMPCollectors,
		})
	}
	return diags
}

// bmpLocRIBIdentityDoctorCheck checks that Loc-RIB monitoring has the local BGP
// router-id and ASN required by RFC 9069 Section 5.1 (AC-31). The DoctorChecks
// field of the plugin registration (register.go) declares it.
var bmpLocRIBIdentityDoctorCheck = registry.DoctorCheckDef{
	Name:         "bgp-bmp-loc-rib-identity",
	Phase:        rpc.DoctorPhasePostConfig,
	Order:        2215,
	Dependencies: []string{"bmp-loc-rib"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeDoctorBMPLocRIBNoIdentity},
	Check:        checkBMPLocRIBIdentity,
}

// checkBMPLocRIBIdentity warns when bgp/bmp/sender/loc-rib is true while
// bgp/router-id or bgp/session/asn/local is missing or unusable, because no
// Loc-RIB Peer Up, Route Monitoring, or Peer Down can be sent without them.
func checkBMPLocRIBIdentity(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards bmpLocRIBIdentityDoctorCheck -- post-config check has no tree in missing-config phase and produces no identity finding
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	bgp := tree.GetContainer(configRootBGP)
	if bgp == nil {
		return nil
	}
	bmp := bgp.GetContainer(protocolBMP)
	if bmp == nil {
		return nil
	}
	sender := bmp.GetContainer("sender")
	if sender == nil {
		return nil
	}
	locRIB, hasLocRIB := sender.Get("loc-rib")
	// refuse-by-default: guards bmpLocRIBIdentityDoctorCheck -- unset loc-rib defaults to false, so no Loc-RIB identity is required
	if !hasLocRIB {
		return nil
	}
	if locRIB != yangTrue {
		return nil
	}

	var diags []rpc.DoctorCheckDiagnostic
	rid, hasRID := bgp.Get("router-id")
	if !hasRID || !validLocRIBRouterID(rid) {
		diags = append(diags, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBMPLocRIBNoIdentity,
			Severity: string(diagnostic.SeverityWarning),
			Message:  "BMP Loc-RIB monitoring is enabled, but bgp router-id is missing, so no Loc-RIB Peer Up, Route Monitoring, or Peer Down message is sent.",
			Fix:      fixSetBGPRouterID,
		})
	}

	var localASN string
	if session := bgp.GetContainer("session"); session != nil {
		if asnContainer := session.GetContainer("asn"); asnContainer != nil {
			localASN, _ = asnContainer.Get("local")
		}
	}
	if !validLocRIBLocalASN(localASN) {
		diags = append(diags, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBMPLocRIBNoIdentity,
			Severity: string(diagnostic.SeverityWarning),
			Message:  "BMP Loc-RIB monitoring is enabled, but bgp session asn local is missing, so no Loc-RIB Peer Up, Route Monitoring, or Peer Down message is sent.",
			Fix:      fixSetBGPLocalASN,
		})
	}
	return diags
}

func validLocRIBRouterID(s string) bool {
	if s == "" {
		return false
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return false
	}
	if !addr.Is4() {
		return false
	}
	octets := addr.As4()
	return binary.BigEndian.Uint32(octets[:]) != 0
}

func validLocRIBLocalASN(s string) bool {
	if s == "" {
		return false
	}
	// asn.Parse takes every RFC 5396 spelling the config accepts, asdot
	// included, so a local AS written as 1.10 is an identity like 65546.
	number, err := asn.Parse(s)
	return err == nil && number != 0
}
