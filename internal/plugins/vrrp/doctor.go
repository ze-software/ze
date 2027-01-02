// Design: docs/architecture/vrrp/vrrp-first-hop-redundancy.md -- doctor codes + config-sanity check
//
// The codes live here, not in internal/core/diagnostic's builtin list, so that
// deleting this plugin removes its diagnostics with it
// (ai/rules/repo-maintenance.md, ai/rules/plugins.md). The
// transport owns doctor-vrrp-raw-socket; the iface kernel backend owns
// doctor-iface-macvlan. This file owns what the CONFIG can be wrong about, and the
// three runtime checks: a peer's checksum mode, a filter the firewall did not take, and
// a group that does not run as the configuration says.
//
// The config check re-runs the plugin's own verifier rather than re-implementing the
// rules: one rule set means `ze doctor` and a commit can never disagree.
package vrrp

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/vrrp/packet"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	codeVRRPConfigInvalid    = "doctor-vrrp-config-invalid"
	codeVRRPChecksumMismatch = "doctor-vrrp-checksum-mismatch"
	codeVRRPFilterWaiting    = "doctor-vrrp-filter-waiting"
	codeVRRPGroupWaiting     = "doctor-vrrp-group-waiting" //nolint:gosec // G101: a diagnostic code, no credential

	// The runtime doctor checks declared at Stage 1 and answered from the plugin's
	// doctor callback (engine.answerDoctorCheck).
	checksumMismatchCheckName = "vrrp-checksum-mismatch"
	filterWaitingCheckName    = "vrrp-filter-waiting"
	// runVRRPEngine answers this one, from the groups that Ze accepted.
	groupWaitingCheckName = "vrrp-group-waiting" //nolint:gosec // G101: the name of a check, no credential
)

// fixShowInterface shows whether the interface of a waiting group has its card.
const fixShowInterface = "ze show interface"

// groupWaitingCheckDecl declares the runtime check that reports an accepted group that
// does not run as the configuration says.
func groupWaitingCheckDecl() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  groupWaitingCheckName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeVRRPGroupWaiting},
	}
}

// groupWaitingFindings renders each group that waits, each removed group that can still
// serve, and the failure to remove a virtual router that no group explains.
func groupWaitingFindings(status groupStatus) []rpc.DoctorCheckDiagnostic {
	out := make([]rpc.DoctorCheckDiagnostic, 0, len(status.waiting)+len(status.removed)+1)
	add := func(message, fix string) {
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeVRRPGroupWaiting,
			Severity: string(diagnostic.SeverityWarning),
			Message:  message,
			Fix:      fix,
		})
	}
	for i := range status.waiting {
		group := &status.waiting[i]
		var msg textbuf.Buffer
		if group.cardMissing && status.commit == commitWaitNone {
			msg.Str(group.spec.operatorName()).Str(" does not run: ").Str(group.spec.cardMissingText())
			add(msg.String(), fixShowInterface)
			continue
		}
		msg.Str(group.spec.operatorName()).Str(" does not run as the configuration says. ").
			Str(status.commit.waitText())
		if group.err != nil {
			msg.Str(" Last answer: ").Err(group.err)
		}
		add(msg.String(), fixShowInterface)
	}
	for i := range status.removed {
		group := &status.removed[i]
		var msg textbuf.Buffer
		msg.Str(group.spec.operatorName()).
			Str(": the configuration no longer has this group, and Ze could not remove it, so it can still serve its address. ").
			Str(status.commit.waitText()).Str(" Last answer: ").Err(group.err)
		add(msg.String(), fixShowVRRP)
	}
	if status.setErr != nil {
		var msg textbuf.Buffer
		msg.Str("Ze could not remove a VRRP virtual router that the configuration does not have, ").
			Str("so it can still serve its address. ").
			Str(status.commit.waitText()).Str(" Last answer: ").Err(status.setErr)
		add(msg.String(), fixShowVRRP)
	}
	return out
}

// cardMissingText says what a group without its network card waits for.
func (g GroupSpec) cardMissingText() string {
	var msg textbuf.Buffer
	msg.Str(g.Interface).Str(" has no network card")
	if g.VLANID != 0 {
		msg.Str(", or its VLAN ").Uint(uint64(g.VLANID)).Str(" is not there")
	}
	return msg.Str(". Ze starts it when the card is there.").String()
}

// waitText says what the next attempt for a group waits for.
func (w commitWait) waitText() string {
	switch w {
	case commitWaitNone:
		return "Ze tries again by itself."
	case commitWaitOpen:
		return "A commit is open, and Ze changes no group until it has ended. If this stays, VRRP did not learn that it was accepted, or Ze refused it and could not undo it: commit again, and the groups follow."
	case commitWaitUndone:
		return "A refused commit is not undone yet, and Ze changes no group until it is. The next commit tries the undo again."
	case commitWaitUnspecified:
		return "Ze does not know what it waits for."
	default:
		panic("BUG: vrrp: unknown commit wait")
	}
}

// filterWaitingCheckDecl declares the runtime check that reports a dataplane filter
// that the firewall did not take or did not remove.
func filterWaitingCheckDecl() rpc.DoctorCheckDecl {
	return rpc.DoctorCheckDecl{
		Name:  filterWaitingCheckName,
		Phase: rpc.DoctorPhaseRuntime,
		Codes: []string{codeVRRPFilterWaiting},
	}
}

// answerDoctorCheck runs the runtime check of that name.
func (e *engine) answerDoctorCheck(name string) ([]rpc.DoctorCheckDiagnostic, error) {
	switch name {
	case checksumMismatchCheckName:
		return e.doctorChecksumMismatchFindings(), nil
	case filterWaitingCheckName:
		return e.doctorFilterWaitingFindings(filterFaults()), nil
	default:
		return nil, fmt.Errorf("unknown vrrp doctor check %s", name)
	}
}

// doctorFilterWaitingFindings renders each waiting filter change. The virtual router
// can be gone from the configuration while its withdrawal waits, and the finding then
// names its device.
func (e *engine) doctorFilterWaitingFindings(faults []filterFault) []rpc.DoctorCheckDiagnostic {
	if len(faults) == 0 {
		return nil
	}
	names := e.routerNames()
	out := make([]rpc.DoctorCheckDiagnostic, 0, len(faults))
	for _, fault := range faults {
		name, running := names[fault.router]
		if !running {
			name = "removed VRRP group with device " + strings.TrimPrefix(fault.router, ownerPrefix)
		}
		var msg textbuf.Buffer
		msg.Str(name).Str(": the firewall did not confirm a change of its ").Str(fault.filter).
			Str(" filter. Without that change, ").Str(fault.effect).
			Str(". Ze tries again by itself. Last answer: ").Err(fault.err)
		out = append(out, rpc.DoctorCheckDiagnostic{
			Code:     codeVRRPFilterWaiting,
			Severity: string(diagnostic.SeverityError),
			Message:  msg.String(),
			Fix:      "ze show firewall ruleset",
		})
	}
	return out
}

// routerNames maps the address-owner string of each running instance to the words an
// operator knows it by.
func (e *engine) routerNames() map[string]string {
	e.mu.Lock()
	instances := slices.Collect(maps.Values(e.instances))
	e.mu.Unlock()

	names := make(map[string]string, len(instances))
	for _, in := range instances {
		names[in.own] = in.operatorName()
	}
	return names
}

// operatorName says which group this instance runs.
func (in *instance) operatorName() string {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.spec.operatorName()
}

// operatorName is the group in the words of the configuration.
func (g GroupSpec) operatorName() string {
	var tb textbuf.Buffer
	return tb.Str("VRRP group ").Str(g.Name).Str(" (VRID ").Uint8(g.VRID).
		Str(") on ").Str(g.Interface).Str(" unit ").Str(g.Unit).String()
}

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
	{
		Code:        codeVRRPFilterWaiting,
		Title:       "The firewall did not take a VRRP filter",
		Description: "A VRRP group asked the firewall to add or remove one of its three filters, and the firewall refused or did not answer. The group stays in the election and keeps its state meanwhile. backup-discard stops a backup forwarding frames sent to the virtual MAC, accept-mode stops a master accepting packets sent to the virtual address, and address-owner stops the parent interface answering for the virtual address with its physical MAC. Ze tries again by itself, after 1 second at first and every 30 seconds at the longest, and the finding clears when the firewall takes the change. The message carries the firewall's last answer: a table it names is the one to correct, and it can belong to another feature.",
		Examples:    []string{exampleDoctorJSON, exampleShowDiagPrefix + codeVRRPFilterWaiting, fixShowVRRP},
	},
	{
		Code:        codeVRRPGroupWaiting,
		Title:       "A VRRP group does not run as the configuration says",
		Description: "Ze accepted the configuration of a VRRP group, and the group does not run, or runs on the device or with the settings it had before. A commit does not wait for its groups and is not refused for them, so the group is started after the commit. The message names the last answer: the interface can have no network card, the device with the virtual MAC address can be missing, or VPP can have refused the group or be restarting. It can also name a commit that is open. When that stays, VRRP did not learn that the commit was accepted, or Ze refused the commit and could not undo it, and another commit cures both. The finding also names a group that the configuration no longer has and that Ze could not remove, because it can still serve its address. Until the finding clears, this router does not serve the virtual address of a group that never started. Ze starts a group without a network card when the card is there. In the other cases it tries again by itself, after 1 second at first and every 30 seconds at the longest.",
		Examples:    []string{exampleDoctorJSON, exampleShowDiagPrefix + codeVRRPGroupWaiting, fixShowInterface},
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

const (
	fixConfigValidate = "ze config validate"
)

// diagnoseSections is the check's rule path: extract, then validate, reporting
// the first failure with the code whose remediation actually fits.
func diagnoseSections(sections []configSection) []diagnostic.Diagnostic {
	backend := extractBackend(sections)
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

	if backend == BackendKernel {
		if perr := validateNoProxyARP(sections); perr != nil {
			return []diagnostic.Diagnostic{{
				Code:     codeVRRPConfigInvalid,
				Severity: diagnostic.SeverityError,
				Message:  perr.Error(),
				Fix:      fixConfigValidate,
			}}
		}
	}

	if verr := validateGroups(specs); verr != nil {
		return []diagnostic.Diagnostic{{
			Code:     codeVRRPConfigInvalid,
			Severity: diagnostic.SeverityError,
			Message:  verr.Error(),
			Fix:      fixConfigValidate,
		}}
	}

	if berr := validateForBackend(backend, specs); berr != nil {
		fix := fixConfigValidate
		if opErr, ok := errors.AsType[*opererr.Error](berr); ok {
			if opErr.Fix() != "" {
				fix = opErr.Fix()
			}
		}
		return []diagnostic.Diagnostic{{
			Code:     codeVRRPConfigInvalid,
			Severity: diagnostic.SeverityError,
			Message:  berr.Error(),
			Fix:      fix,
		}}
	}
	return nil
}
