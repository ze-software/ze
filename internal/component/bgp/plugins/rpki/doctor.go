// Design: docs/features/ai-first.md -- the readiness check this plugin owns
// Overview: register.go -- the init() that installs the registration below
// Related: rtr_session.go -- the RTR client that connects to the caches this check probes
// Related: rpki_config.go -- the cache-server list and the RTR default port, read from JSON at run time
//
// The check lived in internal/component/doctor and the runner reached it by
// writing its name out. A check that probes RPKI caches belongs to the plugin
// that connects to them (ai/patterns/registration.md, "Doctor Check Registry"),
// so it is owned here now and dropping this plugin drops its check with it.

package rpki

import (
	"cmp"
	"context"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/blackholecfg"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// codeRPKIUnreachable names a configuration none of whose RPKI caches accepts
// a TCP connection. internal/core/diagnostic/codes.go declares it, so
// `ze show diagnostic doctor-rpki-unreachable` answers.
const codeRPKIUnreachable = "doctor-rpki-unreachable"

const codeDoctorServiceNotStarted = "doctor-service-not-started"

// rtrDefaultPort is the unprotected RTR TCP port (RFC 8210 Section 9).
// A TLS cache with no explicit port uses 324 instead.
const rtrDefaultPort = "323"

// rpkiCacheProbeTimeout bounds one cache probe. DoctorProbeTimeout can only
// shorten it.
const rpkiCacheProbeTimeout = 3 * time.Second

// rpkiTCPReachable is the probe checkRPKICacheServers runs for default-instance caches.
// It is a variable so a test can stand in an unreachable cache; nothing else assigns it.
var rpkiTCPReachable = rpkiProbeTCP

func rpkiProbeTCP(addr, sourceAddress string, timeout time.Duration) bool {
	return rpkiProbeTCPDevice(addr, sourceAddress, "", timeout)
}

func rpkiProbeTCPInInstance(addr, sourceAddress, networkInstance string, timeout time.Duration) bool {
	dev := network.NormalizeDevice(networkInstance)
	if dev == "" {
		return rpkiTCPReachable(addr, sourceAddress, timeout)
	}
	return rpkiProbeTCPDevice(addr, sourceAddress, dev, timeout)
}

func rpkiProbeTCPDevice(addr, sourceAddress, device string, timeout time.Duration) bool {
	src, err := network.ParseSourceAddress(sourceAddress)
	// refuse-by-default: guards checkRPKICacheServers -- an unparseable or unstated source-address opens no probe socket.
	if err != nil {
		return false
	}
	dialer := &network.RealDialer{
		Timeout: timeout,
		Device:  device,
	}
	// refuse-by-default: guards checkRPKICacheServers -- a source-address rejected by the dialer opens no probe socket.
	if err := dialer.SetSourceAddress(src); err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	// refuse-by-default: guards checkRPKICacheServers -- TCP connect failure means the cache server is unreachable.
	if err != nil {
		return false
	}
	_ = conn.Close() //nolint:errcheck // throwaway probe socket already proved reachability
	return true
}

// rpkiDoctorCheck describes the check. register.go registers it.
//
// Order 2200 reproduces the sequence the doctor runner printed before the check
// moved onto the registry: after the AS112 coordination checks (2150-2180) and
// before the writable-destination check (2270), both in
// internal/component/doctor/doctor_checks.go. The BMP collector check follows
// it at 2210 (bgp/plugins/bmp/doctor.go).
var rpkiDoctorCheck = diagnostic.DoctorCheck{
	Name:         "bgp-rpki-cache-servers",
	Phase:        diagnostic.DoctorPhasePostConfig,
	Order:        2200,
	Component:    "bgp-rpki",
	Dependencies: []string{"rpki-cache"},
	Platforms:    []string{diagnostic.DoctorPlatformAny},
	Codes:        []string{codeRPKIUnreachable},
	Check:        checkRPKICacheServers,
}

// checkRPKICacheServers warns when the config names RPKI caches and none of
// them accepts a TCP connection. One reachable cache is enough: the RTR client
// takes the caches by preference and needs only one to answer.
//
// A nil tree is the missing-config phase, which this check does not run in, and
// a context carrying anything else is a runner defect the runner's own type
// assertion reports (doctorTree, internal/component/doctor/registry.go).
func checkRPKICacheServers(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	bgp := tree.GetContainer(configRootBGP)
	if bgp == nil {
		return nil
	}
	rpki := bgp.GetContainer("rpki")
	if rpki == nil {
		return nil
	}

	timeout := diagnostic.DoctorProbeTimeout(rpkiCacheProbeTimeout)
	var diags []diagnostic.Diagnostic
	probed := false
	reachable := false
	for _, server := range rpki.GetListOrdered("cache-server") {
		// The list is keyed by the cache address.
		if server.Key == "" {
			continue
		}
		sourceAddr, _ := server.Value.Get("source-address")
		src, srcErr := network.ParseSourceAddress(sourceAddr)
		if srcErr == nil {
			srcErr = network.CheckSourceFamily(src, server.Key)
		}
		if srcErr != nil {
			diags = append(diags, diagnostic.Diagnostic{
				Code:     codeDoctorServiceNotStarted,
				Severity: diagnostic.SeverityWarning,
				Message: textbuf.New().
					Str("RPKI cache server ").Str(server.Key).
					Str(": ").Err(srcErr).Str(", so no probe was sent").String(),
				Fix: "set bgp rpki cache-server " + configtext.QuoteCommandWord(server.Key) + " source-address auto",
			})
			continue
		}
		probed = true
		port, hasPort := server.Value.Get("port")
		if !hasPort || port == "" {
			port = rtrDefaultPort
			if server.Value.GetContainer("tls") != nil {
				port = "324"
			}
		}
		networkInst, _ := server.Value.Get("network-instance")
		if rpkiProbeTCPInInstance(net.JoinHostPort(server.Key, port), sourceAddr, networkInst, timeout) {
			reachable = true
		}
	}
	if probed && !reachable {
		diags = append(diags, diagnostic.Diagnostic{
			Code:     codeRPKIUnreachable,
			Severity: diagnostic.SeverityWarning,
			Message:  "none of the configured RPKI cache servers are reachable",
			Fix:      fixShowRPKI,
		})
	}
	return diags
}

const (
	rpkiConfigDoctorName       = "bgp-rpki-config"
	fixRPKIConfigValidate      = "ze config validate"
	fixRPKISetPeerPrefix       = "set bgp peer "
	fixRPKISetGroupPrefix      = "set bgp group "
	fixRPKIRemoteIPSuffix      = " connection remote ip <ip>"
	fixRPKIBlackholeCommSuffix = " blackhole communities 65535:666"
	fixRPKIEnableASN4Suffix    = " session capability asn4 enable"
)

// checkRPKIPeerConfig inspects the pruned BGP config tree for:
//   - AC-62: an RPKI action override or blackhole-exempt on a peer with no
//     static remote IP, or blackhole-exempt without a blackhole community
//     (codeDoctorRPKIPeerConfigUnapplied);
//   - AC-63: a peer with remote AS 23456 (AS_TRANS), asn4 disabled, and global
//     ASPA validation enabled (codeDoctorRPKIASPAAsTrans).
func checkRPKIPeerConfig(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	// refuse-by-default: guards registry.DoctorCheckDef -- no config tree supplied to this post-config check means no BGP peer RPKI config to inspect
	if !ok {
		return nil
	}
	if tree == nil {
		return nil
	}
	if tree.GetContainer(configRootBGP) == nil {
		return nil
	}
	bgpSubtree, groups, present, err := rpkiBGPSubtreeFromTree(tree)
	if err != nil {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorRPKIPeerConfigUnapplied,
			Severity: string(diagnostic.SeverityWarning),
			Message: textbuf.New().
				Str("bgp-rpki: could not inspect peer RPKI configuration because the bgp section could not be read: ").
				Err(err).Str(".").String(),
			Fix: fixRPKIConfigValidate,
		}}
	}
	// refuse-by-default: guards registry.DoctorCheckDef -- an absent or fully inactive bgp section has no peer RPKI overrides to check
	if !present {
		return nil
	}
	return collectRPKIPeerConfigDiagnostics(bgpSubtree, groups)
}

func rpkiBGPSubtreeFromTree(tree *config.Tree) (map[string]any, policygroup.Lookup, bool, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, policygroup.Lookup{}, false, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)
	groups := config.PolicyLookup(clone)

	sections, err := config.BuildPluginConfigSections(clone.ToPluginMap(), []string{configRootBGP})
	if err != nil {
		return nil, policygroup.Lookup{}, false, err
	}
	for _, section := range sections {
		if section.Root != configRootBGP {
			continue
		}
		bgpSubtree, ok := configjson.ParseBGPSubtree(section.Data)
		if !ok {
			return nil, policygroup.Lookup{}, false, errRpkiInvalidBgpConfigJson
		}
		return bgpSubtree, groups, true, nil
	}
	return nil, groups, false, nil
}

func collectRPKIPeerConfigDiagnostics(bgpSubtree map[string]any, groups policygroup.Lookup) []rpc.DoctorCheckDiagnostic {
	agreements, blackholeErr := blackholecfg.Parse(bgpSubtree, groups)
	aspaEnabled := isASPAValidationEnabled(bgpSubtree)

	var diags []rpc.DoctorCheckDiagnostic
	if blackholeErr != nil {
		diags = append(diags, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorRPKIPeerConfigUnapplied,
			Severity: string(diagnostic.SeverityWarning),
			Message: textbuf.New().
				Str("bgp-rpki: could not parse RFC 7999 blackhole agreements: ").
				Err(blackholeErr).Byte('.').String(),
			Fix: fixRPKIConfigValidate,
		})
	}
	configjson.ForEachPeer(bgpSubtree, func(peerName string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		var peerRPKI, groupRPKI map[string]any
		if peerMap != nil {
			peerRPKI, _ = peerMap["rpki"].(map[string]any)
		}
		if groupMap != nil {
			groupRPKI, _ = groupMap["rpki"].(map[string]any)
		}

		peerOv := parseActionOverride(peerRPKI)
		groupOv := parseActionOverride(groupRPKI)
		blackholeExempt := resolveBoolLeaf(groupOv.blackholeExempt, peerOv.blackholeExempt)
		leaves := rpkiOverrideLeaves(peerOv, groupOv, blackholeExempt)

		if len(leaves) > 0 {
			key, ok := configjson.KeyFor(peerName, peerMap, groupMap, origin)
			if !ok {
				diags = append(diags, rpc.DoctorCheckDiagnostic{
					Code:     codeDoctorRPKIPeerConfigUnapplied,
					Severity: string(diagnostic.SeverityWarning),
					Message: textbuf.New().Str("bgp-rpki: peer ").Str(peerName).
						Str(" configures ").Join(leaves, ", ").
						Str(" without a static remote IP address, so the override is ignored and global RPKI actions apply.").String(),
					Fix: rpkiPeerFix(origin.Group, peerName, fixRPKIRemoteIPSuffix),
				})
			} else if blackholeExempt && blackholeErr == nil {
				if !key.Template {
					if addr, addrErr := netip.ParseAddr(key.ID); addrErr == nil {
						key.ID = addr.String()
					}
				}
				rule, agreed := agreements[key]
				if !agreed || len(rule.Communities) == 0 {
					label := "peer " + peerName
					fix := rpkiPeerFix(origin.Group, peerName, fixRPKIBlackholeCommSuffix)
					if key.Template {
						label = "group " + key.ID
						fix = fixRPKISetGroupPrefix + key.ID + fixRPKIBlackholeCommSuffix
					}
					diags = append(diags, rpc.DoctorCheckDiagnostic{
						Code:     codeDoctorRPKIPeerConfigUnapplied,
						Severity: string(diagnostic.SeverityWarning),
						Message: textbuf.New().Str("bgp-rpki: ").Str(label).
							Str(" configures rpki blackhole-exempt without a blackhole community, so the exemption has no effect.").String(),
						Fix: fix,
					})
				}
			}
		}

		if aspaEnabled && !origin.Template && configuredLocalRole(peerMap, groupMap) != roleRSClient {
			remoteAS, hasRemoteAS := peerRemoteASN(peerMap, groupMap, bgpSubtree)
			if hasRemoteAS && remoteAS == attribute.ASTrans && peerASN4Disabled(peerMap, groupMap, bgpSubtree) {
				diags = append(diags, rpc.DoctorCheckDiagnostic{
					Code:     codeDoctorRPKIASPAAsTrans,
					Severity: string(diagnostic.SeverityWarning),
					Message: textbuf.New().Str("bgp-rpki: peer ").Str(peerName).
						Str(" configures remote AS 23456 (AS_TRANS) with asn4 disabled while ASPA validation is enabled; ").
						Str("every route received from this peer evaluates as ASPA Invalid.").String(),
					Fix: rpkiPeerFix(origin.Group, peerName, fixRPKIEnableASN4Suffix),
				})
			}
		}
	})

	slices.SortFunc(diags, func(a, b rpc.DoctorCheckDiagnostic) int {
		if c := cmp.Compare(a.Code, b.Code); c != 0 {
			return c
		}
		return cmp.Compare(a.Message, b.Message)
	})
	return diags
}

func rpkiPeerFix(group, peer, suffix string) string {
	var tb textbuf.Buffer
	if group != "" {
		return tb.Str(fixRPKISetGroupPrefix).Str(group).Str(" peer ").Str(peer).Str(suffix).String()
	}
	return tb.Str(fixRPKISetPeerPrefix).Str(peer).Str(suffix).String()
}

func rpkiOverrideLeaves(peerOv, groupOv actionOverride, blackholeExempt bool) []string {
	var leaves []string
	if peerOv.originInvalid != nil || groupOv.originInvalid != nil {
		leaves = append(leaves, "rpki action invalid")
	}
	if peerOv.originNotFound != nil || groupOv.originNotFound != nil {
		leaves = append(leaves, "rpki action not-found")
	}
	if peerOv.aspaInvalid != nil || groupOv.aspaInvalid != nil {
		leaves = append(leaves, "rpki aspa action invalid")
	}
	if peerOv.aspaUnknown != nil || groupOv.aspaUnknown != nil {
		leaves = append(leaves, "rpki aspa action unknown")
	}
	if blackholeExempt {
		leaves = append(leaves, "rpki blackhole-exempt")
	}
	return leaves
}

func isASPAValidationEnabled(bgpSubtree map[string]any) bool {
	rpkiMap, ok := bgpSubtree["rpki"].(map[string]any)
	if !ok {
		return false
	}
	aspaMap, ok := rpkiMap["aspa"].(map[string]any)
	if !ok {
		return false
	}
	if b := parseBoolLeaf(aspaMap["validation"]); b != nil {
		return *b
	}
	valStr, ok := aspaMap["validation"].(string)
	return ok && valStr == "1"
}

func peerRemoteASN(layers ...map[string]any) (uint32, bool) {
	for _, m := range layers {
		if m == nil {
			continue
		}
		session, ok := m["session"].(map[string]any)
		if !ok {
			continue
		}
		asnMap, ok := session["asn"].(map[string]any)
		if !ok {
			continue
		}
		raw, present := asnMap["remote"]
		if !present {
			continue
		}
		var text string
		switch v := raw.(type) {
		case string:
			text = v
		case float64:
			text = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			continue
		}
		parsed, err := asn.Parse(text)
		if err != nil {
			continue
		}
		return parsed, true
	}
	return 0, false
}

func peerASN4Disabled(layers ...map[string]any) bool {
	for _, m := range layers {
		capMap := configjson.GetCapability(m)
		if capMap == nil {
			continue
		}
		mode, ok := capMap["asn4"].(string)
		if !ok {
			continue
		}
		if mode == "" {
			continue
		}
		return mode == "disable" || mode == "refuse"
	}
	// YANG default for session > capability > asn4 is enable.
	return false
}
