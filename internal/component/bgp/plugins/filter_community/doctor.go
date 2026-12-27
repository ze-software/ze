// Design: docs/architecture/doctor-and-health-checks.md -- post-config doctor check for RFC 7999 BLACKHOLE withholding
// Related: register.go -- registers bgp-filter-community-blackhole
// Related: register_doctor_codes.go -- declares codeDoctorBGPBlackholeWithheld
// Related: blackhole.go -- blackholeReadvertiseRefused, the runtime RFC 7999 Section 3.1 gate
// RFC: standards/rfc/short/rfc7999.md -- Section 3.1 requires agreement before advertising BLACKHOLE on bilateral eBGP

package filter_community

import (
	"encoding/binary"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/blackholecfg"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// blackholeWithheldCheckName names the post-config doctor check in register.go.
	blackholeWithheldCheckName = "bgp-filter-community-blackhole"
	fixCommunityConfigValidate = "ze config validate"
	fixShowErrors              = "ze show errors"
)

// checkBlackholeWithheld warns when BLACKHOLE-tagged routes can reach a
// bilateral eBGP destination peer that has not agreed to the RFC 7999
// BLACKHOLE community (65535:666), explaining why Ze withholds them (AC-45).
func checkBlackholeWithheld(ctx registry.DoctorCheckContext) []rpc.DoctorCheckDiagnostic {
	if ctx.Tree == nil {
		return nil
	}
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok {
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPBlackholeWithheld,
			Severity: string(diagnostic.SeverityWarning),
			Message:  "bgp-filter-community: could not inspect RFC 7999 blackhole agreements because the doctor runner passed an unexpected config tree type.",
			Fix:      fixCommunityConfigValidate,
		}}
	}
	if tree == nil {
		return nil
	}
	subtrees, groups, err := communityBGPSubtreesFromTree(tree)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("bgp-filter-community: could not inspect RFC 7999 blackhole agreements because the bgp configuration could not be read: ").Err(err).Byte('.')
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPBlackholeWithheld,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixCommunityConfigValidate,
		}}
	}
	if len(subtrees) == 0 {
		return nil
	}
	var findings []rpc.DoctorCheckDiagnostic
	for _, entry := range subtrees {
		if entry.instance == "" {
			findings = append(findings, blackholeWithheldFindings(entry.bgp, groups)...)
			continue
		}
		findings = append(findings, blackholeWithheldFindingsInInstance(entry.instance, entry.bgp, groups)...)
	}
	return findings
}

type communityDoctorSubtree struct {
	instance string
	bgp      map[string]any
}

func communityBGPSubtreesFromTree(tree *config.Tree) ([]communityDoctorSubtree, policygroup.Lookup, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, policygroup.Lookup{}, err
	}
	clone := tree.Clone()
	config.PruneInactive(clone, schema)
	groups := config.PolicyLookup(clone)

	blocks := config.BGPBlocks(clone)
	subtrees := make([]communityDoctorSubtree, 0, len(blocks))
	for _, block := range blocks {
		if block.Tree == nil {
			continue
		}
		subtrees = append(subtrees, communityDoctorSubtree{
			instance: block.Instance,
			bgp:      block.Tree.ToPluginMap(),
		})
	}
	return subtrees, groups, nil
}

type blackholePeerInfo struct {
	label               string
	fix                 string
	isIBGP              bool
	isRSClient          bool
	agreedBlackhole     bool
	propagatesBlackhole bool
	tagsBlackholeEgress bool
}

// blackholeWithheldFindings inspects a decoded default-instance bgp config
// subtree and emits one warning per bilateral eBGP destination that lacks
// agreement to 65535:666 when BLACKHOLE-tagged routes can reach it.
func blackholeWithheldFindings(bgpCfg map[string]any, groups policygroup.Lookup) []rpc.DoctorCheckDiagnostic {
	return blackholeWithheldFindingsInInstance("", bgpCfg, groups)
}

func blackholeWithheldFindingsInInstance(instance string, bgpCfg map[string]any, groups policygroup.Lookup) []rpc.DoctorCheckDiagnostic {
	rules, err := blackholecfg.Parse(bgpCfg, groups)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("bgp-filter-community: ")
		if instance != "" {
			tb.Str("network instance ").Str(instance).Str(": ")
		}
		tb.Str("could not parse RFC 7999 blackhole agreements: ").Err(err).Byte('.')
		return []rpc.DoctorCheckDiagnostic{{
			Code:     codeDoctorBGPBlackholeWithheld,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      fixCommunityConfigValidate,
		}}
	}

	defs, defErr := parseCommunityDefinitions(bgpCfg)
	if defErr != nil {
		defs = nil
	}
	blackholeDefs := defsCarryingBlackhole(defs)
	bgpFilter := parseFilterConfig(bgpCfg)

	var peers []blackholePeerInfo
	hasPropagatingSource := false

	configjson.ForEachPeer(bgpCfg, func(peerName string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		fc := bgpFilter
		if groupMap != nil {
			fc = mergeFilterConfigs(fc, parseFilterConfig(groupMap))
		}
		if peerMap != nil {
			fc = mergeFilterConfigs(fc, parseFilterConfig(peerMap))
		}

		localASN, hasLocal := effectiveSessionASN("local", peerMap, groupMap, bgpCfg)
		remoteASN, hasRemote := effectiveSessionASN("remote", peerMap, groupMap)
		isIBGP := hasLocal && hasRemote && localASN != 0 && localASN == remoteASN
		isRSClient := sessionRSClient(peerMap, groupMap)

		agreed := peerAgreedBlackhole(rules, peerMap, groupMap, origin)
		guardActive := fc.blackholeGuardToken() != blackholeGuardNone
		tagsIngress := refsIncludeAny(fc.ingressTag, blackholeDefs)
		tagsEgress := refsIncludeAny(fc.egressTag, blackholeDefs)
		propagates := !guardActive && (agreed || tagsIngress)
		if propagates {
			hasPropagatingSource = true
		}

		peers = append(peers, blackholePeerInfo{
			label:               blackholePeerLabelInInstance(instance, peerName, origin),
			fix:                 blackholeAgreementFixInInstance(instance, peerName, origin),
			isIBGP:              isIBGP,
			isRSClient:          isRSClient,
			agreedBlackhole:     agreed,
			propagatesBlackhole: propagates,
			tagsBlackholeEgress: tagsEgress,
		})
	})

	slices.SortFunc(peers, func(a, b blackholePeerInfo) int {
		return strings.Compare(a.label, b.label)
	})

	var findings []rpc.DoctorCheckDiagnostic
	for _, p := range peers {
		if p.isIBGP {
			continue
		}
		if p.isRSClient {
			continue
		}
		if p.agreedBlackhole {
			continue
		}
		if !p.tagsBlackholeEgress && !hasPropagatingSource {
			continue
		}
		var tb textbuf.Buffer
		tb.Str("bgp-filter-community: bilateral eBGP ").Str(p.label).
			Str(" did not agree to the RFC 7999 BLACKHOLE community (65535:666), so BLACKHOLE-tagged routes are withheld from it per RFC 7999 Section 3.1. Add the agreement only when that network agreed to it.")
		findings = append(findings, rpc.DoctorCheckDiagnostic{
			Code:     codeDoctorBGPBlackholeWithheld,
			Severity: string(diagnostic.SeverityWarning),
			Message:  tb.String(),
			Fix:      p.fix,
		})
	}
	return findings
}

func peerAgreedBlackhole(rules map[configjson.PeerConfigKey]blackholecfg.Rule, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) bool {
	if origin.Template {
		rule, ok := rules[configjson.GroupKey(origin.Group)]
		return ok && rule.Agreed(attribute.CommunityBlackhole)
	}
	if ipStr := configjson.PeerRemoteIP(peerMap, groupMap); ipStr != "" {
		if addr, err := netip.ParseAddr(ipStr); err == nil {
			if rule, ok := rules[configjson.PeerConfigKey{ID: addr.Unmap().String()}]; ok {
				return rule.Agreed(attribute.CommunityBlackhole)
			}
		}
	}
	if origin.Group != "" {
		if rule, ok := rules[configjson.GroupKey(origin.Group)]; ok {
			return rule.Agreed(attribute.CommunityBlackhole)
		}
	}
	return false
}

func defsCarryingBlackhole(defs communityDefs) map[string]bool {
	if len(defs) == 0 {
		return nil
	}
	var out map[string]bool
	for name, def := range defs {
		if def == nil {
			continue
		}
		if def.typ != communityTypeStandard {
			continue
		}
		for _, wire := range def.wireValues {
			if len(wire) == 4 && attribute.Community(binary.BigEndian.Uint32(wire)) == attribute.CommunityBlackhole {
				if out == nil {
					out = make(map[string]bool)
				}
				out[name] = true
				break
			}
		}
	}
	return out
}

func refsIncludeAny(refs []string, target map[string]bool) bool {
	if len(target) == 0 {
		return false
	}
	for _, ref := range refs {
		if target[ref] {
			return true
		}
	}
	return false
}

func effectiveSessionASN(leaf string, levels ...map[string]any) (uint32, bool) {
	for _, m := range levels {
		if v, ok := sessionASNLeaf(m, leaf); ok {
			return v, true
		}
	}
	return 0, false
}

func sessionASNLeaf(m map[string]any, leaf string) (uint32, bool) {
	if m == nil {
		return 0, false
	}
	session, ok := m["session"].(map[string]any)
	if !ok {
		return 0, false
	}
	asnBlock, ok := session["asn"].(map[string]any)
	if !ok {
		return 0, false
	}
	return readUint32(asnBlock[leaf])
}

func sessionRSClient(peerMap, groupMap map[string]any) bool {
	for _, m := range [...]map[string]any{peerMap, groupMap} {
		if m == nil {
			continue
		}
		session, ok := m["session"].(map[string]any)
		if !ok {
			continue
		}
		if b := optBool(session["rs-client"]); b != nil {
			return *b
		}
	}
	return false
}

func blackholePeerLabelInInstance(instance, peerName string, origin configjson.PeerOrigin) string {
	var tb textbuf.Buffer
	if instance != "" {
		tb.Str("network instance ").Str(instance).Byte(' ')
	}
	if origin.Template {
		return tb.Str("group ").Str(origin.Group).String()
	}
	return tb.Str("peer ").Str(peerName).String()
}

func blackholeAgreementFixInInstance(instance, peerName string, origin configjson.PeerOrigin) string {
	var tb textbuf.Buffer
	tb.Str("set ")
	if instance != "" {
		tb.Str("network instance ").Str(instance).Byte(' ')
	}
	if origin.Template {
		return tb.Str("bgp group ").Str(origin.Group).Str(" blackhole communities blackhole").String()
	}
	tb.Str("bgp ")
	if origin.Group != "" {
		tb.Str("group ").Str(origin.Group).Byte(' ')
	}
	return tb.Str("peer ").Str(peerName).Str(" blackhole communities blackhole").String()
}
