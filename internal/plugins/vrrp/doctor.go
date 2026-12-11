// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- doctor codes + config-sanity check
//
// The codes live here, not in internal/core/diagnostic's builtin list, so that
// deleting this plugin removes its diagnostics with it
// (ai/rules/repo-maintenance.md, ai/rules/plugins.md). The
// transport owns doctor-vrrp-raw-socket; the iface kernel backend owns
// doctor-iface-macvlan. This file owns only what the CONFIG can be wrong about.
//
// The check re-runs the plugin's own verifier rather than re-implementing the
// rules: one rule set means `ze doctor` and a commit can never disagree.
package vrrp

import (
	"encoding/json"
	"net/netip"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	codeVRRPConfigInvalid    = "doctor-vrrp-config-invalid"
	codeVRRPChecksumMismatch = "doctor-vrrp-checksum-mismatch"

	// checksumMismatchCheckName is the runtime doctor check declared at Stage 1
	// and answered from the plugin's doctor callback.
	checksumMismatchCheckName = "vrrp-checksum-mismatch"
)

// checksumMismatchCheckDecl declares the runtime check that reports IPv4 VRRPv3
// advertisements discarded with ErrChecksum whose checksum verifies under the
// opposite form (RFC 9568 message-only vs RFC 5798 pseudo-header).
func checksumMismatchCheckDecl() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  checksumMismatchCheckName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeVRRPChecksumMismatch},
	}
}

// vrrpDiagnosticCodes is the explanation metadata for the codes this plugin
// owns. Registered from register.go (init-time registration is confined to
// that file, ai/patterns/registration.md).
var vrrpDiagnosticCodes = []diagnostic.CodeMeta{
	{
		Code:        codeVRRPConfigInvalid,
		Title:       "VRRP configuration is not usable",
		Description: "A VRRP group fails a cross-leaf rule that per-leaf YANG constraints cannot express: an advertise interval the configured version cannot encode on the wire, accept-mode combined with version 2, an IPv6 group whose first virtual-address is not link-local, one virtual address claimed by two groups on the same unit, or track configured on the group that owns its virtual address, whose priority is fixed at 255. The affected group does not run; correct the reported group.",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-vrrp-config-invalid"},
	},
	{
		Code:        codeVRRPChecksumMismatch,
		Title:       "VRRPv3 IPv4 peer uses the opposite checksum mode",
		Description: "A VRRPv3 IPv4 group discarded advertisements from a peer because their checksum failed under the configured checksum mode, but the same packets verified under the opposite mode (RFC 9568 message-only vs RFC 5798 pseudo-header, used by keepalived and VyOS). While the two sides disagree, each discards the other's advertisements and both routers claim Active (split-brain). Configure both peers with the same checksum mode (rfc9568 or rfc5798-compatible).",
		Examples:    []string{"ze doctor '|' json", "ze show diagnostic doctor-vrrp-checksum-mismatch"},
	},
}

// checksumMismatchView is the read-only snapshot of an active checksum mismatch
// observed by one running VRRP instance.
type checksumMismatchView struct {
	IfType    string
	Interface string
	Unit      string
	Family    string
	Group     string
	VRID      uint8
	Peer      netip.Addr
	LocalMode packet.ChecksumMode
	PeerMode  packet.ChecksumMode
	Count     uint64
}

// doctorChecksumMismatchFindings renders active IPv4 VRRPv3 checksum mismatches
// as runtime doctor diagnostics.
func (e *engine) doctorChecksumMismatchFindings() []rpc.DoctorCheckDiagnostic {
	mismatches := e.checksumMismatches()
	if len(mismatches) == 0 {
		return nil
	}
	out := make([]rpc.DoctorCheckDiagnostic, 0, len(mismatches))
	for _, m := range mismatches {
		var msg textbuf.Buffer
		msg.Str("VRRP group ").Str(m.Group).
			Str(" (VRID ").Uint8(m.VRID).Str(") on ").
			Str(m.Interface).Str(" unit ").Str(m.Unit).
			Str(" discarded ").Uint(m.Count).
			Str(" IPv4 VRRPv3 advertisement(s) from ").Addr(m.Peer).
			Str(" whose checksum verifies as ").Str(m.PeerMode.String()).
			Str(" instead of the configured ").Str(m.LocalMode.String()).
			Str("; both routers will claim Active (split-brain) until checksum modes match")

		var fix textbuf.Buffer
		fix.Str("set interface ")
		if m.IfType != "" {
			fix.Str(m.IfType).Byte(' ')
		}
		fix.Str(m.Interface).Str(" unit ").Str(m.Unit).
			Str(" ipv4 vrrp group ").Str(m.Group).
			Str(" checksum ").Str(m.PeerMode.String())

		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeVRRPChecksumMismatch,
			Severity: string(diagnostic.SeverityWarning),
			Message:  msg.String(),
			Fix:      fix.String(),
		})
	}
	return out
}

// checkVRRPConfigSanity is the doctor check function.
func checkVRRPConfigSanity(ctx diagnostic.DoctorCheckContext) []diagnostic.Diagnostic {
	tree, ok := ctx.Tree.(*config.Tree)
	if !ok || tree == nil {
		return nil
	}
	ifaceTree := tree.GetContainer(configRoot)
	if ifaceTree == nil {
		return nil
	}
	data, err := json.Marshal(map[string]any{configRoot: ifaceTree.ToMap()})
	if err != nil {
		return nil
	}
	return diagnoseSections([]configSection{{Root: configRoot, Data: string(data)}})
}

// diagnoseSections is the check's rule path: extract, then validate, reporting
// the first failure with the code whose remediation actually fits.
func diagnoseSections(sections []configSection) []diagnostic.Diagnostic {
	specs, err := extractGroupSpecs(sections)
	if err != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeVRRPConfigInvalid,
			Severity: diagnostic.SeverityError,
			Message:  err.Error(),
		}}
	}
	// No groups: the plugin auto-loads with the shared `interface` root, so
	// staying silent here is what keeps `ze doctor` quiet on the vast majority
	// of deployments that never configure VRRP.
	if len(specs) == 0 {
		return nil
	}

	verr := validateGroups(specs)
	if verr == nil {
		return nil
	}
	return []diagnostic.Diagnostic{{
		Code:     codeVRRPConfigInvalid,
		Severity: diagnostic.SeverityError,
		Message:  verr.Error(),
		Fix:      "ze config validate",
	}}
}
