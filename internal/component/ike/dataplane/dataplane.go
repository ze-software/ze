// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- dataplane abstraction for SA/SP installation
// Related: takeover.go -- TunnelTakeover, the contract of a backend whose rules outlive ze
// RFC: standards/rfc/short/rfc7296.md -- Child SA keying material (Section 2.17)
// RFC: standards/rfc/short/rfc4301.md -- SAD/SPD architecture

package dataplane

import (
	"errors"
	"fmt"
	"maps"
	"net"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/pkg/ze"
)

// SecurityModuleDenials is the command that lists this boot's denials by SELinux (an
// "avc:" record) and AppArmor (apparmor="DENIED"), the fix step of every IPsec refusal
// a security module answered with EACCES. Both are audit records: where auditd does
// not run the kernel logs them, and where it does, journald reads the audit stream too
// on a standard systemd host, so the journal holds them either way, where ausearch
// needs the audit package and dmesg misses what auditd took.
const SecurityModuleDenials = `sudo journalctl -b --grep 'avc:|apparmor="DENIED"'`

// encAlgNull is the canonical name of integrity-only ESP (RFC 2410 / RFC 4303 §1)
// shared by the Linux XFRM and VPP backends.
const encAlgNull = "null" //nolint:unused // used by Linux XFRM and ze_vpp backends

var (
	ErrNotRegistered = errors.New("dataplane: no backend registered")
	ErrNotSupported  = errors.New("dataplane: operation not supported on this platform")

	// ErrNoNodeWideSPD is CatchAllSupported's answer from a backend whose SPD entries
	// apply only to the interfaces their SPD is bound to (VPP), so it holds no entry
	// bound to no interface. It is a property of the backend, not a platform failure:
	// the engine skips a BYPASS catch-all there rather than failing the apply, and a
	// platform without XFRM, which answers ErrNotSupported alone, fails it.
	ErrNoNodeWideSPD = fmt.Errorf("%w: the backend has no node-wide SPD", ErrNotSupported)

	// ErrNoCgroup2 is the override guard's answer when no cgroup2 file system is
	// mounted, so it has no cgroup root to attach to (cgroup2Root,
	// override_guard_linux.go). It is declared on every platform so the engine can
	// recognize it: the engine's refusal names the mount as the fix, so the error
	// states the fact alone.
	ErrNoCgroup2 = errors.New("no cgroup2 file system is mounted")

	// ErrPolicyInterfaceUnresolvable is SetPolicyInterface's sentinel when a backend
	// that binds its SPD to one WAN interface cannot resolve the configured interface
	// name (absent device, mismatched iface backend such as kernel, or invalid index).
	ErrPolicyInterfaceUnresolvable = errors.New("dataplane: policy interface cannot be resolved")

	// ErrPolicyInterfaceSPDConflict is SetPolicyInterface's sentinel when the
	// forwarding plane refuses Ze's SPD: the named WAN interface already holds
	// another SPD, or one that Ze did not make stands beside the one of an earlier ze.
	ErrPolicyInterfaceSPDConflict = errors.New("dataplane: policy interface already holds another SPD")

	// ErrVPPRead is the sentinel wrapped by VPP dataplane SAD/SPD readback failures
	// (binary API dump, stats segment counter read, generation change, or malformed
	// reply) so callers can distinguish VPP failures from Linux XFRM netlink errnos.
	ErrVPPRead = errors.New("dataplane: vpp read failed")
)

// SAIdentity is the destination-qualified SAD key, including the XFRM interface.
// It is comparable and normalizes IPv4 addresses without allocating strings.
type SAIdentity struct {
	SPI   uint32
	Dst   netip.Addr
	Proto uint8
	IfID  uint32
}

// IdentityOf returns the same key for net.IP's four-byte and sixteen-byte IPv4 forms.
func IdentityOf(spi uint32, dst net.IP, proto uint8, ifID uint32) SAIdentity {
	addr, _ := netip.AddrFromSlice(dst)
	return SAIdentity{SPI: spi, Dst: addr.Unmap(), Proto: proto, IfID: ifID}
}

// SADir is the direction of a Security Association / Policy.
type SADir uint8

const (
	SADirIn  SADir = 1
	SADirOut SADir = 2
	SADirFwd SADir = 3
)

// IPsec protocol numbers used in SAParams.Proto / SPParams tmpl proto.
const (
	ProtoESP uint8 = 50 // RFC 4303 Encapsulating Security Payload
	ProtoAH  uint8 = 51 // RFC 4302 Authentication Header (integrity only, no encryption)
)

// SA / policy modes used in SAParams.Mode and SPParams.Mode.
//
// These values are Ze's own vocabulary. They are 1-based on purpose, so the zero
// value of an unset Mode field is never a valid mode. They are NOT the kernel XFRM
// mode numbers. Use kernelXFRMMode to convert.
const (
	ModeTransport uint8 = 1 // RFC 4301 transport mode (protects the payload, keeps the outer IP header)
	ModeTunnel    uint8 = 2 // RFC 4301 tunnel mode (encapsulates the whole packet)
)

// Kernel XFRM mode numbers from uapi/linux/xfrm.h. They start at 0, so they are
// offset by one from the ModeTransport / ModeTunnel constants above.
const (
	kernelModeTransport uint8 = 0 // XFRM_MODE_TRANSPORT
	kernelModeTunnel    uint8 = 1 // XFRM_MODE_TUNNEL
)

// SPAction is what a Security Policy DOES with the traffic its selector matches.
//
// The zero value is SPActionProtect on purpose, and that choice is the fail-closed
// one (ai/rules/evidence.md). This enumeration is the exception to the
// 1-based convention Mode and SADir follow above, and the reason is the direction
// each mistake fails in. An unset Mode made the kernel protect traffic in the WRONG
// mode, silently, so zero had to be invalid there. An unset Action gives the
// RESTRICTIVE behavior: the traffic is handed to IPsec. A caller who forgets this
// field gets a policy that protects, never one that lets traffic out in the clear.
type SPAction uint8

const (
	// SPActionProtect hands matching traffic to the IPsec transform named by the
	// policy template. This is XFRM_POLICY_ALLOW WITH a template.
	SPActionProtect SPAction = 0
	// SPActionBypass lets matching traffic pass unprotected. This is
	// XFRM_POLICY_ALLOW that asks for no SA, the SPD "BYPASS" disposition of RFC 4301
	// Section 4.4.1. So it needs no mode, no tunnel endpoints and no reqid. On Linux it
	// has no template, but for the outbound forward entry of a Child SA, whose one
	// template is optional (forwardEntryTemplates).
	SPActionBypass SPAction = 1
	// SPActionDiscard drops matching traffic. It is the third SPD disposition of
	// RFC 4301 Section 4.4.1, beside PROTECT and BYPASS, and it is what lets an
	// administrator write an entry that stops traffic at the IPsec boundary.
	//
	// RFC 4301 Section 7.4: "All implementations MUST support DISCARDing of
	// fragments using the normal SPD packet classification mechanisms."
	//
	// It carries no template, because the traffic reaches no transform. So it needs no mode, no tunnel endpoints and no reqid,
	// and a backend projects it as its own drop disposition rather than as an allow.
	// A backend with no drop disposition MUST refuse the install (ai/rules/protocol.md):
	// a discard silently downgraded to a bypass passes exactly the traffic the
	// operator asked to stop, which is the failure this action exists to prevent.
	SPActionDiscard SPAction = 2
	// SPActionResolve represents VPP's IPSEC_API_SPD_ACTION_RESOLVE disposition on
	// foreign SPD entries read back by ListPolicies. Ze never installs RESOLVE
	// policies; readback preserves it verbatim so foreign VPP SPD entries are never
	// substituted or silently omitted.
	SPActionResolve SPAction = 3
)

// isTemplateFree reports whether an action installs a policy with no IPsec template that a
// packet must meet.
//
// BYPASS and DISCARD both do. Neither hands traffic to a transform, so neither names
// a mode, a tunnel endpoint pair or a reqid, and every check that validates a
// template must be skipped for both. Asking the ACTION rather than testing one
// constant keeps the two dispositions from drifting apart: a check written as
// `Action == SPActionBypass` reads a discard as a protect policy and then demands
// tunnel endpoints it must not carry.
func (a SPAction) isTemplateFree() bool {
	return a == SPActionBypass || a == SPActionDiscard
}

// Security Policy priorities.
//
// LOWER VALUE MEANS HIGHER PRECEDENCE. The kernel keeps each policy chain sorted by
// priority ascending and takes the first match (net/xfrm/xfrm_policy.c,
// xfrm_policy_insert and xfrm_policy_lookup_bytype). At EQUAL priority the ordering
// falls back to insertion order, which is why no rank Ze installs is zero: a policy
// another tool installs with no priority lands at zero, and a tie with it would be
// resolved by whichever was installed last.
//
// No rank of this range is reserved for IKE. On the XFRM backend Ze's IKE exchange is
// exempt on Ze's own IKE sockets (BypassIKESocket), and the kernel consults a
// socket's policy before any SPD entry whatever its rank. A socket policy reaches the
// kernel's XFRM alone, so on the VPP backend it decides nothing: there the backend
// installs its own IKE BYPASS entries with every PROTECT entry, at a VPP rank above
// every rank a priority of 0 or more becomes (ensureIKEBypass and vppIKEBypassPriority,
// vpp_policy.go). On both, an operator order and a peer's policy-priority take any rank
// from 1 to 2147483647 (ze-ipsec-conf.yang) without capturing the exchange that builds
// and rekeys the SA.
const (
	// PriorityChildSA ranks a negotiated Child SA policy whose peer states no
	// policy-priority. It is the YANG default of that leaf, and deliberately non-zero.
	PriorityChildSA = 2000
	// PriorityUnmatched ranks the SPD catch-all entry (engine/unmatched.go) LAST:
	// it is the largest value the kernel's u32 priority holds, so every operator
	// entry (order at most 2147483647) and every Child SA policy is searched before
	// it. RFC 4301 Section 5 makes the catch-all the entry a packet meets when
	// "no policy is found in the SPD that matches" it.
	PriorityUnmatched = 1<<32 - 1
	// PriorityUnmatchedXFRMInterface ranks the entries that keep traffic routed into
	// a bound XFRM interface from meeting the DISCARD catch-all at if_id 0
	// (engine/unmatched_xfrm_interface.go), or the hold of a policy-based tunnel. Every
	// Child SA policy and every operator entry (order at most 2147483647) is still
	// searched before it: an operator's own discard keeps winning. Only entries of Ze's
	// own stand behind it.
	PriorityUnmatchedXFRMInterface = PriorityUnmatched - 5
	// PriorityTunnelHold ranks the entries that drop the traffic of a configured tunnel
	// that is not up (engine/tunnel_hold.go). All of them have this one rank, behind every
	// Child SA policy and operator entry, so a tunnel or an entry of the operator that names
	// the packet too decides it first. No hold shares a rank with a delivery entry, because
	// Linux takes the older of two policies with one priority.
	PriorityTunnelHold = PriorityUnmatched - 4
	// PriorityTunnelDelivery ranks the entries that let what a tunnel brought go on to the
	// hosts behind this router (engine/child.go, appendChildDeliveryPolicy). They stand
	// behind every hold, so none of them passes a packet that another tunnel names.
	PriorityTunnelDelivery = PriorityUnmatched - 3
	// PriorityTransitGate ranks the template-free allows that hand a forwarded packet
	// an operator entry admitted on to the lookup that decides it, so the catch-all of
	// the other lookup Linux runs on a forwarded packet does not refuse it
	// (engine/spd_policy.go, spdTransitPolicies). They sit two places above the
	// catch-all, beneath every Child SA policy, every operator entry (order at most
	// 2147483647) and every hold, so a gate never outranks a PROTECT policy or another
	// entry's decision, and never passes a packet that a tunnel names.
	PriorityTransitGate = PriorityUnmatched - 2
)

// kernelXFRMMode converts a Ze dataplane mode to the kernel XFRM mode number.
// The second result is false for an unknown mode. The caller MUST then reject
// the install. The function never defaults. A wrong mode number is silent. The
// kernel accepts it and protects the traffic in the wrong mode.
//
// The two enumerations do not share a numbering. Ze counts from 1, so an unset
// field is invalid. The kernel counts from 0. A direct numeric pass-through
// shifted every mode by one.
//
// ModeTunnel (2) reached the kernel as XFRM_MODE_ROUTEOPTIMIZATION. The array
// xfrm4_mode_map in net/xfrm/xfrm_state.c does not define that index.
// __xfrm_init_state failed the outer-mode lookup and returned EPROTONOSUPPORT.
//
// ModeTransport (1) was worse. It reached the kernel as XFRM_MODE_TUNNEL, which
// is valid. The kernel installed an SA in the wrong mode and reported no error.
//
// This mirrors the direction conversion the same backend already does for SADir.
func kernelXFRMMode(mode uint8) (uint8, bool) {
	switch mode {
	case ModeTransport:
		return kernelModeTransport, true
	case ModeTunnel:
		return kernelModeTunnel, true
	default:
		return 0, false
	}
}

// validTunnelEndpoint reports whether an address can serve as a tunnel endpoint.
// A nil, a malformed, and an unspecified address cannot. The unspecified test is
// the load-bearing one. 0.0.0.0 is the exact value an absent endpoint produced.
func validTunnelEndpoint(ip net.IP) bool {
	return len(ip) > 0 && ip.To16() != nil && !ip.IsUnspecified()
}

// tunnelEndpoints checks the tunnel endpoints of a policy template against the mode
// and returns the pair to write into the template. Transport mode returns no pair.
//
// The guard fails closed. A tunnel-mode policy with no endpoints reaches the kernel
// as tmpl src 0.0.0.0 dst 0.0.0.0. The netlink library derives the template family from a nil
// address and writes zeros. The kernel then resolves the policy to no state, and
// the tunnel forwards nothing. No error reports the fault, so a zero address must
// never be a valid answer here.
//
// RFC 4301 Section 4.4.1.2 leaves a transport-mode template's addresses unused.
// Endpoints in a transport-mode request are a caller mistake. This rejects them
// rather than discards them, because a silent discard hides the same confusion.
func tunnelEndpoints(p SPParams) (net.IP, net.IP, error) {
	if p.Mode != ModeTunnel {
		if len(p.TunnelSrc) > 0 || len(p.TunnelDst) > 0 {
			return nil, nil, fmt.Errorf(
				"transport mode must carry no tunnel endpoints, got src=%v dst=%v: RFC 4301 Section 4.4.1.2 leaves them unused",
				p.TunnelSrc, p.TunnelDst)
		}
		return nil, nil, nil
	}
	if !validTunnelEndpoint(p.TunnelSrc) || !validTunnelEndpoint(p.TunnelDst) {
		return nil, nil, fmt.Errorf(
			"tunnel mode needs both tunnel endpoints, got src=%v dst=%v: an absent endpoint reaches the kernel as 0.0.0.0 and matches no state",
			p.TunnelSrc, p.TunnelDst)
	}
	if (p.TunnelSrc.To4() != nil) != (p.TunnelDst.To4() != nil) {
		return nil, nil, fmt.Errorf(
			"tunnel endpoints must share an address family, got src=%v dst=%v",
			p.TunnelSrc, p.TunnelDst)
	}
	return p.TunnelSrc, p.TunnelDst, nil
}

// xfrmAlgoPlan describes which XfrmState algorithm slots an SA install must set.
// It isolates the AEAD-vs-crypt+auth-vs-auth-only decision from the kernel-only
// backend so the choice is unit-testable on any platform.
type xfrmAlgoPlan struct {
	AEAD  bool // single combined-mode (AEAD) transform, e.g. AES-GCM
	Crypt bool // separate encryption transform (ESP confidentiality)
	Auth  bool // integrity transform
}

// planStateAlgos decides which algorithm slots an SA install sets. RFC 4302: AH
// carries integrity only and MUST NOT set an encryption transform; RFC 4303: ESP
// sets encryption + integrity, or a single AEAD transform when the algorithm is
// combined-mode.
func planStateAlgos(p SAParams) xfrmAlgoPlan {
	switch {
	case p.IsAEAD:
		return xfrmAlgoPlan{AEAD: true}
	case p.Proto == ProtoAH:
		return xfrmAlgoPlan{Auth: true}
	default:
		return xfrmAlgoPlan{Crypt: true, Auth: true}
	}
}

// SASelector narrows which flows a Security Association matches during kernel state
// resolution (RFC 4301 SPD selector projected onto the SA, i.e. the XFRM x->sel). It
// lets one SA cover many flows: the kernel resolves the SA for any flow matching
// Src/Dst/UpperProto rather than only flows whose daddr equals SAParams.Dst.
//
// RFC 4552 OSPFv3 needs this because one manually-keyed SA per direction must cover
// every OSPFv3 destination (ff02::5 AllSPFRouters, ff02::6 AllDRouters, and neighbor
// link-local unicast for DBD/LSU-retransmit), and the outbound neighbor unicast daddr
// is not known at install time. Src/Dst are prefixes (::/0 = any); UpperProto is the
// upper-layer protocol (0 = any, 89 = OSPF).
//
// IKE uses this for a transport-mode inbound state and, on a backend that declares
// InboundStateSelectorInstaller, a tunnel-mode inbound state with one representable
// pair (RFC 4301 Section 4.4.2, engine/child.go installChildDataplane). SrcPort and
// DstPort are the port half of that selector; their zero value matches every port.
type SASelector struct {
	Src        *net.IPNet
	Dst        *net.IPNet
	UpperProto uint8
	SrcPort    PortMatch
	DstPort    PortMatch
	// IfIndex is the selector's kernel interface index, independent of an SA's IfID.
	IfIndex int
}

// SAParams describes an ESP Security Association to install in the kernel or VPP.
type SAParams struct {
	SPI   uint32
	Src   net.IP
	Dst   net.IP
	IfID  uint32
	Proto uint8 // ProtoESP (50) or ProtoAH (51)
	Mode  uint8 // ModeTransport (1) or ModeTunnel (2)
	ReqID uint32
	// ReplayWin is the anti-replay window, in packets, of the state that receives; zero
	// disables anti-replay. RFC 4301 Section 4.4.2.1 defines the window for an inbound
	// packet, so an SADirOut state carries none and the XFRM backend refuses one.
	ReplayWin uint8

	// Dir names the direction this SA carries traffic in. SADirIn is the state that
	// DECRYPTS what the peer sends. SADirOut is the state that encrypts what we send.
	//
	// Linux XFRM takes it as the XFRMA_SA_DIR attribute (Linux 6.10 and later), which
	// xfrmStateFromParams (xfrm_linux.go) sends for SADirIn and SADirOut. The kernel
	// still resolves the state inbound by (daddr, spi, proto) and outbound through the
	// policy template. The direction makes it refuse the options of the other side (a
	// replay window or the ICMP flag on an outbound state, DF clear or a DSCP rewrite on
	// an inbound one) and lets a dump report the side back. An older kernel ignores the
	// attribute and installs the state without a direction.
	//
	// VPP does take it. ipsec_sad_entry_v3 carries IPSEC_API_SAD_FLAG_IS_INBOUND. An SA
	// that is not flagged inbound is never selected for inbound processing, so the
	// tunnel establishes and decrypts nothing.
	//
	// The zero value names NEITHER direction, following the 1-based SADir constants. A
	// backend that flags direction per SA MUST refuse it rather than pick one. It is
	// what a manually keyed SA used in BOTH directions carries. RFC 4552 Section 7 gives
	// OSPFv3 one wildcard-address state that encrypts egress and verifies ingress
	// (plugins/ospf/ipsec_install.go, buildIPsecSA). No single flag expresses that.
	Dir SADir

	EncAlgo string

	// EncKey is the encryption key material for one direction. Its layout depends on
	// IsAEAD, and a backend that ignores that distinction keys the SA wrongly.
	//
	// IsAEAD false: the cipher key alone.
	//
	// IsAEAD true: the cipher key followed by that cipher's salt, in one slice. RFC 4106
	// Section 8.1 makes AES-GCM KEYMAT four octets longer than the AES key, so AES-GCM-256
	// gives 36 octets: 32 of key then 4 of salt. crypto.encKeyMaterialLen derives the
	// length per algorithm, so a future AEAD whose salt is not four octets changes it.
	//
	// A backend whose API takes the key and the salt in separate fields MUST split the
	// slice. The salt is the last len(EncKey)-keyBytes octets. The Linux XFRM backend
	// takes the whole slice unsplit, because rfc4106(gcm(aes)) expects this layout. The
	// VPP backend does not split it (plan/spec-fixit-vpp-ipsec-inoperable.md).
	EncKey []byte

	AuthAlgo string
	AuthKey  []byte //nolint:gosec // ESP integrity key material, not a credential

	// IsAEAD selects the EncKey layout above, and it selects a single combined-mode
	// transform over the separate encryption and integrity pair.
	IsAEAD bool

	// Sel, when non-nil, installs an explicit XFRM state selector (x->sel) so the
	// kernel resolves this SA for any flow matching the selector, not only for flows
	// whose daddr equals Dst. IKE sets it on a transport-mode inbound state and, when
	// InboundStateSelectorInstaller declares support, a tunnel-mode inbound state of
	// one concrete same-family pair. This binds reception to that state's own scope
	// before a sibling's policy can match. Multiple-pair tunnel states still leave it
	// nil: one selector cannot represent their arbitrary negotiated set. The outbound
	// tunnel state remains unconstrained here so its policies select the inner family.
	Sel *SASelector

	// Scope is the complete directional set of canonical kernel selectors. Nil
	// retains the existing Sel contract for direct and manually keyed callers.
	Scope *SAStateScope

	// NAT-T UDP encapsulation (RFC 3948).
	UDPEncap      bool
	UDPEncapSPort uint16
	UDPEncapDPort uint16

	// AcceptBothESPForms asks the backend to receive BOTH ESP wire forms on this state,
	// rather than only the one UDPEncap selects. It is meaningful on an INBOUND state
	// alone, because it describes what the device accepts and never what it sends.
	//
	// RFC 7296 Section 2.23: "all devices MUST be able to receive and process both
	// UDP-encapsulated ESP and non-UDP-encapsulated ESP packets at any time"
	// (standards/rfc/full/rfc7296.txt:3544-3548). One Linux XFRM state binds exactly one form, so
	// a backend serves the second form beside the kernel rather than through it.
	//
	// A backend that cannot receive both forms MUST reject the install rather than
	// report success (ai/rules/protocol.md). An SA installed for one form only
	// silently drops the other, which is the quietest failure this subsystem has: the
	// tunnel establishes and carries no traffic.
	AcceptBothESPForms bool

	// DF is what this SA writes into the DF bit of the outer IPv4 header it builds
	// (RFC 4301 Section 8.1). It means something only on an outbound tunnel-mode SA;
	// outerHeaderTreatmentError (outer_header.go) refuses any other SA that carries a
	// treatment other than the DFCopy zero value, and each backend refuses a treatment
	// its primitive cannot express.
	DF DFTreatment

	// OuterDSCP is what this SA writes into the DSCP of the outer header it builds
	// (RFC 4301 Section 5.1.2.1 note 5): the inner value, the OuterDSCPCopy zero
	// value, or one fixed value. Like DF it means something only on an outbound
	// tunnel-mode SA.
	OuterDSCP OuterDSCP

	// ICMPErrorCheck asks the backend to check an ICMP error message that arrives on
	// this INBOUND state with IP and ICMP headers no policy of this SA accepts against
	// the header of the packet that triggered it, with source and destination addresses
	// and ports reversed, and to deliver it only when that reversed header matches the
	// selectors of this SA. It is meaningful on an inbound state alone: Linux refuses
	// the flag on an SA flagged outbound (verify_newsa_info, net/xfrm/xfrm_user.c).
	//
	// RFC 4301 Section 6.2: "Thus, an IPsec implementation MUST be configurable to
	// check that this payload header information is consistent with the SA via which
	// it arrives." The Linux XFRM backend sets XFRM_STATE_ICMP. A backend that cannot
	// perform the check MUST reject the install rather than report success.
	ICMPErrorCheck bool

	// RFC 4303 Section 3.3.3: 64-bit extended sequence number; high-order 32 bits not transmitted.
	// ESN enables 64-bit Extended Sequence Numbers on this SA when negotiated by IKEv2
	// (Transform Type 5, value 1). Both inbound and outbound SAs of a Child SA pair carry
	// the same negotiated ESN value because the high-order 32 bits are covered by the ICV.
	ESN bool
}

// PortMatch is the port half of a policy selector, as the kernel expresses it: a value
// plus a mask.
//
// A zero Mask matches EVERY port and ignores Port, which is the historical behavior and
// the byte-identical default for a caller that sets neither field. A Mask of 0xffff
// matches exactly Port.
//
// The two-field shape is the kernel's, not a Ze invention: XfrmSelector carries Sport,
// SportMask, Dport and DportMask. A partial mask matches a mask-aligned block, and an
// inclusive range becomes several such blocks (MaskedBlocks, icmp_selector.go), one policy
// each; one PortMatch never carries a range. For ICMP and ICMPv6 the pair carries the
// message type (SrcPort) and code (DstPort), as the kernel reads them (IsICMPProto). The
// engine's responder narrows a proposed range to a single port before it answers (RFC
// 7296 Section 2.9 permits narrowing), and its initiator refuses an answered range,
// because the answer is the negotiated value and RFC 4301 Section 4.4.2 installs it
// exactly (answerSelectors, engine/ts_narrow.go). Rounding outward to "any port" would
// widen the policy.
type PortMatch struct {
	Port uint16
	Mask uint16
}

// AnyPortMatch matches every port. It is the zero value, named so a caller can say so.
func AnyPortMatch() PortMatch { return PortMatch{} }

// ExactPortMatch matches one port.
func ExactPortMatch(port uint16) PortMatch { return PortMatch{Port: port, Mask: 0xffff} }

// IsAny reports whether this match constrains nothing.
func (p PortMatch) IsAny() bool { return p.Mask == 0 }

// SPParams describes a Security Policy to install in the kernel or VPP.
type SPParams struct {
	Src   *net.IPNet
	Dst   *net.IPNet
	Dir   SADir
	Proto uint8 // IPsec transform proto for the policy template: ESP = 50, AH = 51
	Mode  uint8 // ModeTransport = 1, ModeTunnel = 2
	IfID  uint32
	ReqID uint32

	// Action is what the policy does with matching traffic. The zero value protects
	// it (see SPAction). SPActionBypass installs a policy that asks for no SA, and a
	// backend that cannot express one MUST reject the install rather than fall back
	// to protecting (ai/rules/protocol.md): a bypass silently downgraded to a
	// protect policy black-holes the traffic it was meant to let through.
	Action SPAction

	// Owner names who this policy's selector belongs to, so a backend can tell one
	// installer's re-install from a DIFFERENT installer's takeover.
	//
	// The kernel cannot make that distinction. A policy's whole identity there is its
	// selector, its direction, its mark and its if_id, and IKE leaves mark unset and
	// if_id 0 unless an XFRM interface is configured. Two site-to-site peers that both
	// negotiate 0.0.0.0/0 therefore describe the SAME kernel policy, and the backend
	// upserts (see xfrmBackend.InstallPolicy), so the second peer to establish would
	// silently capture the first peer's traffic into its own tunnel and either peer's
	// teardown would blackhole the survivor.
	//
	// A per-peer kernel MARK does not fix it. The kernel's packet-matching predicate
	// is (flowi_mark & pol->mark.m) == pol->mark.v, so Linux 7.4 refuses a value with
	// bits outside its mask (verify_mark), and the rest match only packets something else has
	// already marked. Nothing in ze marks them, so a marked policy forwards nothing.
	// Two identical 0.0.0.0/0 selectors are also ambiguous by construction: even if
	// they coexisted, the kernel could not tell which tunnel a packet belongs to.
	//
	// So the second install is REFUSED instead, which is what the kernel did through
	// EEXIST before the upsert landed. Ownership is what separates the refusal from
	// the rekey: a rekey re-installs an IDENTICAL selector under the SAME owner and
	// must still upsert (ai/rules/protocol.md).
	//
	// An empty Owner is the historical, unowned policy. It collides only with another
	// empty one, so a caller that never sets it installs exactly what it installed
	// before this field existed.
	Owner string

	// Role names why the installer built this entry, and SPD names the XFRM interface
	// whose SPD holds it. A backend that can list its SPD records both against the
	// selector at install and joins them back on read (policyOwners.label), so
	// `show vpn ipsec dataplane policy` can say which SPD and which job each entry has.
	// Neither takes part in the selector: the kernel identifies a policy without them.
	//
	// SPD is empty for an entry at if_id 0, the node-wide SPD, and may be empty at an
	// interface if_id when the installer does not hold the interface name (a Child SA
	// policy): the read then names the SPD from another entry Ze recorded at the same
	// if_id (nameInterfaceSPDs). A zero Role reads as "unknown".
	Role PolicyRole
	SPD  string

	// Priority ranks this policy against every other policy whose selector also
	// matches. LOWER VALUE MEANS HIGHER PRECEDENCE. Use the operator's rank or one of
	// the Priority constants; a bare 0 ties with every other unset policy and the
	// winner is then decided by installation order.
	Priority int

	// SrcPort and DstPort narrow the policy selector to a port. The zero value of each
	// matches every port, so a caller that never sets them installs the same policy it
	// installed before these fields existed.
	//
	// RFC 7296 Section 3.13.1 negotiates a port RANGE, and this pair carries only ANY or
	// one exact port, so the IKE engine narrows the negotiated range to a form that fits
	// before it reaches here (engine/ts_narrow.go). A backend that cannot honor a
	// non-any value MUST reject the install rather than widen it.
	SrcPort PortMatch
	DstPort PortMatch
	// UpperProto is the upper-layer protocol selector for the policy (0 = any,
	// the historical IKE default; 89 restricts the policy to OSPF traffic per
	// RFC 4552 §5/§6). It threads onto the XfrmPolicy selector, not the template.
	UpperProto uint8
	// IfIndex is the interface index of the policy selector IN THE FORWARDING PLANE
	// THE BACKEND PROGRAMS. On Linux that is the kernel index (XFRM sel.ifindex, the
	// outbound oif / inbound iif). The VPP backend NEVER reads IfIndex as a VPP
	// sw_if_index: it binds its one SPD to the WAN interface named by
	// SetPolicyInterface (`vpn ipsec interface`), routes IfIndex 0 there
	// (vppPolicyInterface, vpp_policy.go), and refuses any non-zero IfIndex upfront
	// (vppRefuseKernelIfIndex, vpp_policy.go) so a Linux kernel ifindex from
	// buildIPsecPolicies (plugins/ospf/ipsec_install.go) or xfrmInterfaceExemptions
	// (engine/unmatched_xfrm_interface.go) never reaches VPP.
	//
	// Four additional VPP checks keep OSPF manual-key policies closed too:
	// buildIPsecPolicies emits SADirOut, SADirIn and SADirFwd. spdEntry (vpp_policy.go)
	// refuses the SADirFwd one on its direction, before the mode is read. vppProtectMode
	// (vpp_policy.go) refuses the other two for their transport mode. vppUnsupportedSA
	// (vpp.go) refuses the SA all three protect with for its unset Dir. Even after
	// vppProtectMode, buildIPsecPolicies leaves SAID at 0 while SPActionProtect is the
	// zero value of SPParams.Action, so spdEntry also refuses every OSPF policy on
	// SAID 0.
	//
	// RFC 4552 §6 interface-based selectors: a non-zero value scopes the policy to a
	// single interface so a plain non-IPsec OSPFv3 interface on the same node keeps
	// passing OSPF unprotected. It is distinct from IfID (the XFRM if_id /
	// XFRMA_IF_ID used by IKE to bind an SA to an xfrm interface device). IKE leaves
	// IfIndex 0 (node-wide on XFRM, bound WAN SPD on VPP), byte-identical on XFRM.
	IfIndex int

	// TunnelSrc and TunnelDst are the tunnel endpoints of the policy template. They
	// are the outer IP header addresses of the encapsulated packet (RFC 4301 Section
	// 4.4.1.2, "the tunnel header IP source and destination addresses").
	//
	// They are NOT the selector. Src and Dst above are the selector, the inner
	// traffic the policy matches, and they are prefixes. The tunnel endpoints are
	// single addresses, so a mix-up of the two pairs is a compile error.
	//
	// Tunnel mode needs both. The kernel resolves a policy to a state through the
	// template addresses. An absent pair leaves the template at 0.0.0.0, no state
	// matches it, and the tunnel forwards nothing.
	//
	// Transport mode needs neither. RFC 4301 Section 4.4.1.2 leaves a transport-mode
	// template's addresses unused. tunnelEndpoints rejects both mistakes.
	TunnelSrc net.IP
	TunnelDst net.IP

	// SAID names the SA that a PROTECT policy hands its matching traffic to. It is
	// the SPI of the SA installed for the same direction. An outbound policy carries
	// the outbound SPI, and an inbound policy carries the inbound one.
	//
	// It is how a template-free dataplane binds a policy to a state. VPP is one:
	// ipsec_spd_entry_v2 carries sa_id and holds no template addresses at all. A
	// policy sent with SAID 0 protects with whatever SA holds id 0, or with none.
	// The Linux XFRM backend binds through TunnelSrc and TunnelDst above instead. It
	// ignores this field, so an unset SAID changes nothing there.
	//
	// It carries the SPI, NOT a backend's own identifier for the SA. A backend whose
	// identifier differs resolves the two through the SPI, TunnelDst above and Proto
	// (saIdentity, vpp.go), because a peer-chosen SPI does not name one SA on its own.
	//
	// A bypass policy needs no SA and leaves it 0.
	SAID uint32

	// ICMPErrorReturn lets an outbound ICMP error message that no SA and no SPD entry
	// would carry be mapped to this PROTECT policy when the policy matches the header
	// of the packet that triggered it with addresses and ports reversed, which is the
	// return traffic of that packet. It is meaningful on an outbound PROTECT policy.
	//
	// RFC 4301 Section 6.2: "If no SA exists that would carry the outbound ICMP message
	// in question, and if no SPD entry would allow carriage of this outbound ICMP error
	// message, then an IPsec implementation MUST map the message to the SA that would
	// carry the return traffic associated with the packet that triggered the ICMP error
	// message." The Linux XFRM backend sets XFRM_POLICY_ICMP, which xfrm_lookup_with_ifid
	// requires of the policy an XFRM_LOOKUP_ICMP lookup finds. A forwarded error whose
	// OUT lookup answers BLOCK reaches that lookup only on Ze's kernel, through K1's
	// feature bit 6 (xfrmZECapICMPForwardMap), which InstallSA requires of every scoped
	// SA (checkXFRMStateScopeCapabilities). A backend that
	// cannot perform the mapping MUST reject the install rather than report success.
	ICMPErrorReturn bool

	// ICMPErrorPayload marks a forward BYPASS that a forwarded ICMP error which arrived
	// on an SA does not stop: the error is judged by the forward policy its payload
	// header selects, as when no policy matches its own headers. It is meaningful on
	// the template-free FWD allows of an operator bypass alone (engine/spd_policy.go,
	// spdTransitPolicies): the transit gate, which only keeps a catch-all from refusing
	// what another entry admitted, and the FWD decision of an in or both bypass at the
	// operator's order (owner ruling 2026-11-20). The Linux backend refuses it on any
	// other policy: an OUT policy, a discard, a protect policy.
	//
	// RFC 4301 Section 5.2, step 4: "Then match the packet against the inbound
	// selectors identified by the SAD entry to verify that the received packet is
	// appropriate for the SA via which it was received." The Linux XFRM backend sets
	// XFRM_POLICY_ICMP, which Ze's kernel reads on a template-free FWD allow through
	// K1's feature bit 7 (xfrmZECapICMPForwardGate), required of every scoped SA
	// (checkXFRMStateScopeCapabilities). Stock Linux takes the payload policy only when
	// no policy matched, so the gate's empty template list refuses the error.
	ICMPErrorPayload bool
}

// SAInfo is one Security Association as the DATAPLANE holds it, returned by
// ListSAs.
//
// It reports the kernel's SAD, never the IKE engine's belief about it. The two
// disagree whenever the kernel expires an SA, an operator flushes it, or a rekey
// strands one, and reporting that disagreement is why this type exists.
//
// NO KEY MATERIAL IS CARRIED. The kernel returns the encryption and integrity
// keys on every dump (netlink.XfrmState carries Auth, Crypt and Aead, each with
// a Key), and this type keeps the algorithm NAME and the key LENGTH instead. A
// key that reaches this struct reaches a terminal, a log, and a `| json` pipe.
type SAInfo struct {
	SPI  uint32
	Src  net.IP
	Dst  net.IP
	IfID uint32

	// Proto is the IPsec transform: ESP = 50, AH = 51.
	Proto uint8
	// Mode is ModeTransport or ModeTunnel.
	Mode  uint8
	ReqID uint32

	// Encryption names the cipher. For an AEAD cipher it names the combined
	// transform and Integrity is empty, because RFC 7296 Section 3.3.2 lets an
	// AEAD transform carry integrity itself rather than negotiating a separate
	// one. An empty Integrity beside a non-empty Encryption is therefore a fact
	// about the negotiation, not a missing read.
	Encryption        string
	EncryptionKeyBits int
	Integrity         string
	IntegrityKeyBits  int

	ReplayWindow uint32
	// ESN reports whether the dataplane holds 64-bit Extended Sequence Numbers
	// enabled on this SA (Linux XFRM_STATE_ESN or VPP IPSEC_API_SAD_FLAG_USE_ESN),
	// read back from the dataplane rather than config.
	ESN bool

	// BytesCurrent and PacketsCurrent are what the SA has carried. They come
	// from the dataplane because the IKE engine never sees ESP payload: counting
	// in userspace would report zero forever. CountersUnknown is true when the
	// backend did not read live counters for this SA, so zero values MUST NOT be
	// treated as measured zero.
	BytesCurrent    uint64
	PacketsCurrent  uint64
	CountersUnknown bool
	// BytesHard and PacketsHard are the lifetime ceilings. Zero means no limit
	// when LimitsUnknown is false. LimitsUnknown is true when the dataplane holds
	// no byte/packet ceilings (such as VPP's ipsec_sa_t), so renderers emit null
	// rather than zero.
	BytesHard     uint64
	PacketsHard   uint64
	LimitsUnknown bool

	// AddedAt is when the kernel accepted the SA. UsedAt is when it last carried
	// a packet, and is the zero time when it has carried none.
	AddedAt time.Time
	UsedAt  time.Time

	// Options are the DF treatment (RFC 4301 Section 8.1), the outer DSCP treatment
	// (Section 5.1.2.1) and the ICMP error payload check (Section 6.2) this SA holds,
	// READ BACK from the dataplane and never taken from config: an SA installed
	// before a reload, or by a backend that dropped a flag, holds what it holds, and
	// that is what an operator debugging a tunnel needs to see.
	//
	// OptionsRead is false when the backend did not read them back, and Options is
	// then meaningless. The guard is deliberate: copy and false are the zero values
	// of the treatments and real treatments too, so a renderer that read Options
	// without OptionsRead would report an unread SA as copying both fields with no
	// ICMP check.
	OptionsRead bool
	Options     SAOptions

	// StateScopeRead distinguishes an inspected legacy state (nil Scope) from a
	// backend that did not inspect scope data. A failed conversion refuses the dump.
	StateScopeRead bool
	Scope          *SAStateScope

	// Dir is the direction the dataplane itself records for the SA: SADirIn or
	// SADirOut from the kernel's XFRMA_SA_DIR attribute. The zero value means the
	// dataplane holds no direction, which is the answer for every state installed
	// without that attribute: Ze's shared RFC 4552 OSPFv3 multicast states, a state
	// another program installed, and any state on a kernel older than 6.10. The
	// kernel then stores none (x->dir stays 0), and neither the addresses nor the
	// flags say which side an SA carries. A renderer reads zero as unknown and never
	// derives a direction.
	Dir SADir
}

// PolicyInfo is one Security Policy as the DATAPLANE holds it, returned by
// ListPolicies.
//
// RFC 4301 Section 4.4 defines the SPD and the SAD as two databases, and this
// type is deliberately not merged into SAInfo: a policy with no matching state
// is the failure the read surface exists to show, and a merged view hides it.
type PolicyInfo struct {
	// Src and Dst are the SELECTOR, the inner traffic the policy matches. A nil
	// prefix is the wildcard unless SrcRange or DstRange carries an inclusive
	// non-CIDR address range read back from a foreign VPP SPD entry verbatim as
	// "<start>-<stop>".
	Src          *net.IPNet
	Dst          *net.IPNet
	SrcRange     string
	DstRange     string
	SrcPort      PortMatch
	DstPort      PortMatch
	SrcPortRange string
	DstPortRange string
	Dir          SADir
	// UpperProto is the upper-layer protocol the selector matches. Zero is any.
	UpperProto uint8
	Priority   int
	IfIndex    int
	IfID       uint32
	Action     SPAction

	// TunnelSrc and TunnelDst are the TEMPLATE endpoints, single addresses, not
	// prefixes. They are how the kernel resolves this policy to a state. Both are
	// nil for a bypass policy, which asks for no SA.
	TunnelSrc net.IP
	TunnelDst net.IP
	Mode      uint8
	ReqID     uint32

	// ICMPErrorReturn is the RFC 4301 Section 6.2 ICMP error return mapping as the
	// dataplane holds it on this entry (SPParams.ICMPErrorReturn): on Linux the
	// XFRM_POLICY_ICMP flag read back from the dump, never taken from config.
	ICMPErrorReturn bool

	// ICMPErrorYield says this DISCARD entry lets the RFC 4301 Section 6.2 inbound
	// payload check admit an ICMP error whose reversed payload header matches the SA it
	// arrived on: on Linux the XFRM_POLICY_ICMP flag read back from a BLOCK policy,
	// which Ze sets on the catch-all's inbound entry alone. An operator's discard entry
	// carries no such flag, so Ze's kernel drops an ICMP error it covers whatever the
	// payload says.
	ICMPErrorYield bool

	// ICMPErrorPayload says this forward BYPASS lets a forwarded ICMP error that
	// arrived on an SA be judged by the policy its payload selects
	// (SPParams.ICMPErrorPayload): on Linux the XFRM_POLICY_ICMP flag read back from a
	// template-free FWD allow, which Ze sets on an operator bypass's FWD gate and FWD
	// decision alone.
	ICMPErrorPayload bool

	// Owner names the peer that installed this policy, and OwnerKnown says
	// whether ze installed it at all.
	//
	// A false OwnerKnown is a legitimate and common answer, not an error: the
	// kernel SPD holds every policy on the node, including ones another daemon
	// or the operator installed. A renderer MUST say so rather than leaving the
	// field blank, because a blank owner reads as "unowned" when the truth is
	// "not ours" (ai/rules/evidence.md).
	Owner      string
	OwnerKnown bool

	// Role is the job the installer recorded for this entry. An entry Ze did not
	// install, or one installed with no role, carries PolicyRoleUnspecified, which
	// renders as "unknown", never as a blank cell.
	//
	// SPDInterface names the XFRM interface whose SPD holds the entry, when Ze knows
	// one at this if_id. SPDLabel overrides SPDName() for backends whose SPDs are
	// not addressed by Linux XFRM if_id (for example VPP's bound WAN interface name
	// or "vpp-spd-<id>"). SPDName (policy_role.go) renders the SPD for a reader.
	Role         PolicyRole
	SPDInterface string
	SPDLabel     string

	// Displaced names the final entry of the SPD this PROTECT policy stands in for
	// (policy_final.go): a peer negotiated the wildcard, so its policy has the kernel
	// identity of the catch-all, the kernel holds one of the two, and Ze puts the
	// catch-all back when the policy is removed. A renderer MUST show it, because the
	// listing then holds no catch-all row for that direction and family. It is the
	// zero value, whose Held answers false, on every other row.
	Displaced DisplacedFinalEntry

	// PerSocket is true for a per-socket policy, which a process set on one of its
	// sockets with IP_XFRM_POLICY or IPV6_XFRM_POLICY. It sits in no SPD: the kernel
	// consults it before every SPD entry for that socket's traffic, so it is listed
	// with the SPD name "socket" (SPDName).
	PerSocket bool
}

// TunnelMigration changes only the outer addresses and ESP encapsulation of one
// Child SA pair. Non-nil Policies MUST be the installed inbound and outbound
// entries, including unchanged selectors and owners. Nil Policies moves a retired
// pair whose replacement already moved their shared policies. Callers MUST
// serialize this operation with rekey and teardown of that Child SA.
type TunnelMigration struct {
	OldLocal, OldRemote, NewLocal, NewRemote net.IP
	InboundSPI, OutboundSPI, IfID, ReqID     uint32
	Policies                                 []SPParams
	LocalPort, RemotePort                    uint16
	NATDetected                              bool
}

// TunnelMigrator is an optional backend capability. An implementation MUST
// preserve the live replay window, outbound sequence and key lifetime; reinstalling
// an SA from its original keys is not migration. A failed operation restores the
// old endpoints, or returns ErrTunnelMigrationLost after fail-closed cleanup.
// Callers MUST retire the Child SA on ErrTunnelMigrationLost, never reinstall its
// keys. Inbound ESP continues to accept both wire forms independently of NATDetected.
type TunnelMigrator interface {
	MigrateTunnel(TunnelMigration) error
}

// ForwardDefaultInstaller uses a namespace FWD default instead of explicit forward
// catch-alls, so a backend's ICMP payload lookup can run before the final disposition.
// IN/OUT defaults MUST remain unchanged. Wrappers MUST forward the strategy query;
// implementing the interface alone must not advertise it for an unsupported backend.
type ForwardDefaultInstaller interface {
	UsesForwardDefault() bool
	// ApplyForwardDefault snapshots the original FWD value only on the first claim.
	// Its undo restores the preceding apply if another final-entry install fails and
	// MUST be called before another apply. Errors retain any unrestored claim.
	ApplyForwardDefault(SPAction) (undo func() error, err error)
	// ReleaseForwardDefault restores the original value only after all Ze SPD entries
	// are removed. It MUST refuse an observed external change rather than overwrite it.
	ReleaseForwardDefault() error
}

// ForwardDefaultChecker reads the host dependency and any held namespace claim.
// It changes no policy or ownership and returns an operator error when unreadable
// or when another policy manager changed the value Ze holds.
type ForwardDefaultChecker interface {
	CheckForwardDefault() error
}

// InboundStateSelectorInstaller is an optional declaration that a backend accepts
// and enforces SAParams.Sel on an inbound tunnel state. The engine MUST populate
// only an exactly representable negotiated pair; the backend MUST enforce every
// selector field before accepting decrypted traffic. Transport-mode selectors keep
// their existing mandatory contract independently of this declaration.
//
// An undeclared backend keeps its existing policy-installation path. This is not a
// declaration that its policies provide per-SA selector isolation.
type InboundStateSelectorInstaller interface {
	InboundStateSelectorSupported() bool
}

// CatchAllInstaller is implemented by a backend that states, ahead of any install,
// whether it can hold an SPD entry bound to no interface. The engine's catch-all
// (engine/unmatched.go) is such an entry, and config verify asks this question before
// it accepts `unmatched discard`, so a discard the backend cannot enforce is refused at
// commit rather than discovered at apply.
//
// A backend that does not implement the interface has declared nothing, and the
// engine treats that as unable: a new backend is refused a discard until it answers.
type CatchAllInstaller interface {
	// CatchAllSupported returns nil when the backend can install an entry bound to no
	// interface, and the reason, wrapping ErrNotSupported, when it cannot.
	CatchAllSupported() error
}

// SACounterChecker is implemented by a backend that states, ahead of any install,
// whether it exposes per-SA byte and packet counters through ListSAs. Config verify
// asks this question before it accepts non-zero esp-group life-bytes or life-packets
// (engine verifyVolumeLifetimes), so volume lifetimes on a counterless backend (such
// as VPP) are refused at commit rather than silently ignored at runtime.
//
// A backend that does not implement the interface has declared nothing, and the
// engine treats that as unable: non-zero volume lifetimes are refused until it answers.
type SACounterChecker interface {
	// SACountersSupported returns nil when the backend reports per-SA byte and packet
	// counters through ListSAs, and an error wrapping ErrNotSupported when it does not.
	SACountersSupported() error
}

// ErrTunnelMigrationLost means rollback could not restore the live SA pair.
// Protective policies remain owned until the caller tears down the Child SA.
var ErrTunnelMigrationLost = errors.New("dataplane: tunnel lost during migration")

// Dataplane abstracts the ESP SA/SP installation backend.
// Implementations: XFRM (Linux netlink socket), VPP (binary API).
type Dataplane interface {
	// RequiresForwardPolicy declares whether tunnel-mode reception needs a separate
	// SADirFwd PROTECT policy. Without it, SADirIn MUST cover local and transit traffic.
	RequiresForwardPolicy() bool
	// RequiresPolicyInterface declares whether this backend binds its security policy
	// database to one configured WAN interface (`vpn ipsec interface`) instead of
	// holding a node-wide SPD. A backend answering true refuses commits that omit
	// `vpn ipsec interface` and binds its SPD when SetPolicyInterface is called.
	RequiresPolicyInterface() bool
	// SetPolicyInterface hands the backend the logical WAN interface name from
	// `vpn ipsec interface` (empty when cleared). A node-wide backend (such as Linux
	// XFRM) ignores it as a documented no-op and returns nil. A per-interface-SPD
	// backend (such as VPP) resolves the name in its own forwarding plane, binds its
	// SPD there, unbinds any previously bound WAN interface, and ensures IKE UDP
	// 500/4500 bypass entries exist for the WAN interface's local addresses.
	SetPolicyInterface(name string) error
	InstallSA(p SAParams) error
	RemoveSA(spi uint32, dst net.IP, proto uint8) error
	InstallPolicy(p SPParams) error
	RemovePolicy(src, dst *net.IPNet, dir SADir) error
	// RemovePolicyParams removes a policy by its full selector (Src, Dst, Dir,
	// UpperProto, IfID). RemovePolicy only carries src/dst/dir, so it cannot
	// delete a policy installed with an upper-layer-protocol selector (e.g. the
	// OSPF proto-89 policies): the kernel identifies a policy by its whole
	// selector, so the proto must match on delete.
	RemovePolicyParams(p SPParams) error

	// ListSAs dumps the SAD. A zero ifID means every if_id; any other value
	// filters on it.
	//
	// A backend that cannot enumerate MUST return ErrNotSupported and a nil
	// slice, never an empty slice and a nil error. The two are indistinguishable
	// to a caller, and the second one renders as "no SAs are installed", which
	// answers the operator's question with a confident lie
	// (ai/rules/evidence.md).
	ListSAs(ifID uint32) ([]SAInfo, error)

	// ListPolicies dumps the SPD, every policy the dataplane holds. The same
	// ErrNotSupported obligation as ListSAs applies.
	ListPolicies() ([]PolicyInfo, error)

	Close() error
}

// PreBindPolicyInterfaceSetter is optionally implemented by a dataplane backend
// whose SPD must hold its final catch-all entries BEFORE the WAN interface bind
// (IpsecInterfaceAddDelSpd) takes effect.
//
// When bestEffort is false (reload), any error in finals aborts and rolls back
// before the interface bind is committed. When bestEffort is true (startup or
// retry), accepted final entries stay installed, the interface still binds so
// tunnels recover, and the joined final-entry refusal is returned in finalsErr
// while bindErr stays nil.
//
// A bind of another interface leaves the one of before bound too, so that a commit that is
// refused later finds its rules in force there. Once nothing can refuse the configuration any
// more, the caller MUST call ReleaseOldInterfaces. SetPolicyInterface does both in one call.
type PreBindPolicyInterfaceSetter interface {
	BindPolicyInterface(name string, finals []SPParams, bestEffort bool) (bindErr error, finalsErr error)
	// ReleaseOldInterfaces takes the SPD off every interface but the one of the last bind
	// that succeeded, and the IKE entries of their addresses with it. With nothing to
	// release it changes nothing. After an error the caller tries again.
	ReleaseOldInterfaces() error
	// PolicyInterfaceBound says whether the SPD judges the packets of name now. It asks the
	// dataplane, because a listed binding can be dead: an interface that was deleted and made
	// again. It answers false for an interface that cannot be resolved, when the dataplane
	// gives no answer, and after its restart until the next bind.
	PolicyInterfaceBound(name string) bool
}

// VPPRecoveryCatchAllEvent carries the outcome of the VPP recovery replay's
// PolicyRoleCatchAll installation pass after `vpp/reconnected` or `vpp/adopted`.
// Err is nil when every PolicyRoleCatchAll final entry installed cleanly, and
// non-nil when one or more final entries were refused during recovery.
type VPPRecoveryCatchAllEvent struct {
	Err error
}

// VPPRecoveryCatchAllSink receives the recovery catch-all status strictly after
// the VPP backend lock has been released. The registered callback must not
// synchronously invoke methods that re-enter the backend or acquire engine locks;
// the IKE engine registers a lock-free atomic store plus addressWorker wakeup.
type VPPRecoveryCatchAllSink func(VPPRecoveryCatchAllEvent)

var vppRecoveryCatchAllSink atomic.Pointer[VPPRecoveryCatchAllSink]

// RegisterVPPRecoveryCatchAllSink registers sink to receive VPP catch-all
// replay outcomes outside the backend lock; nil clears the sink. Safe for
// concurrent use.
func RegisterVPPRecoveryCatchAllSink(sink VPPRecoveryCatchAllSink) {
	if sink == nil {
		vppRecoveryCatchAllSink.Store(nil)
		return
	}
	vppRecoveryCatchAllSink.Store(&sink)
}

// Factory constructs a Dataplane backend instance on Load.
type Factory func() (Dataplane, error)

// EventBusAttacher is optionally implemented by a dataplane backend that
// subscribes to daemon EventBus lifecycle notifications after Load (never during
// Stage 1 declaration).
type EventBusAttacher interface {
	AttachEventBus(bus ze.EventBus)
}

// AttachEventBus attaches bus to the active dataplane backend when it
// implements EventBusAttacher. Safe for concurrent use.
func AttachEventBus(bus ze.EventBus) {
	if bus == nil {
		return
	}
	mu.Lock()
	dp := active
	mu.Unlock()
	if attacher, ok := dp.(EventBusAttacher); ok {
		attacher.AttachEventBus(bus)
	}
}

// BackendCapabilities declares static dataplane capabilities for a registered
// backend so offline config validation (`ze config validate`) and cross-backend
// reload verification can refuse unsupported configurations before the target
// backend is loaded.
type BackendCapabilities struct {
	// PolicyInterfaceRequired is true when the backend has no node-wide SPD
	// and binds its security policy database to `vpn ipsec interface` (VPP).
	PolicyInterfaceRequired bool
	// CatchAllUnavailable is true when the backend cannot install an SPD
	// catch-all entry bound to no interface, so `unmatched discard` must be
	// refused (VPP).
	CatchAllUnavailable bool
	// SACountersUnavailable is true when the backend does not expose per-SA
	// byte and packet counters for volume-lifetime enforcement, so non-zero
	// `esp-group` `life-bytes` and `life-packets` must be refused (VPP).
	SACountersUnavailable bool
	// SAOptionsCheck validates per-peer SA options (DF bit, outer DSCP,
	// RFC 4301 Section 6.2 ICMP error check) without a live backend instance.
	// Nil means no static per-SA option restriction is declared.
	SAOptionsCheck func(SAOptions) error
}

var (
	mu                  sync.Mutex
	backends            = make(map[string]Factory)
	productionBackends  = make(map[string]bool)
	backendCapabilities = make(map[string]BackendCapabilities)
	active              Dataplane
	// activeName is the name active was registered and loaded under, so a message
	// about the backend names it as the operator and Register spell it.
	activeName string
)

// RegisterCapabilities records static validation capabilities for the backend
// registered under name.
func RegisterCapabilities(name string, caps BackendCapabilities) {
	mu.Lock()
	defer mu.Unlock()
	backendCapabilities[name] = caps
}

// BackendCapabilitiesFor returns the static capabilities registered for name.
func BackendCapabilitiesFor(name string) (BackendCapabilities, bool) {
	mu.Lock()
	defer mu.Unlock()
	caps, ok := backendCapabilities[name]
	return caps, ok
}

// MarkPolicyInterfaceRequired records that the registered backend named name
// requires a configured `vpn ipsec interface` to bind its SPD. Offline config
// validation queries BackendRequiresPolicyInterface or BackendCapabilitiesFor
// when no dataplane is loaded yet so it enforces the same rule as a live daemon
// without naming any backend in the engine.
func MarkPolicyInterfaceRequired(name string) {
	mu.Lock()
	defer mu.Unlock()
	caps := backendCapabilities[name]
	caps.PolicyInterfaceRequired = true
	backendCapabilities[name] = caps
}

// BackendRequiresPolicyInterface reports whether the backend registered under
// name requires a configured `vpn ipsec interface`.
func BackendRequiresPolicyInterface(name string) bool {
	mu.Lock()
	defer mu.Unlock()
	return backendCapabilities[name].PolicyInterfaceRequired
}

// Register registers a dataplane backend factory by name without exposing it
// as an operator-selectable production backend (used by test fixtures such as
// "noop", zetest "recording*", and unit-test fakes).
func Register(name string, factory Factory) error {
	mu.Lock()
	defer mu.Unlock()
	return registerLocked(name, factory)
}

// RegisterProduction registers an operator-selectable production dataplane
// backend factory by name (such as "kernel" and "vpp"). Only names registered
// through RegisterProduction appear in RegisteredBackends.
func RegisterProduction(name string, factory Factory) error {
	mu.Lock()
	defer mu.Unlock()
	if err := registerLocked(name, factory); err != nil {
		return err
	}
	productionBackends[name] = true
	return nil
}

// RegisteredBackends returns the sorted names of all operator-selectable
// production dataplane backends compiled into this build ("kernel", plus "vpp"
// under ze_vpp). Test-only backends registered via Register ("noop", zetest
// "recording*", and test fakes) are excluded.
func RegisteredBackends() []string {
	mu.Lock()
	defer mu.Unlock()
	return slices.Sorted(maps.Keys(productionBackends))
}

func registerLocked(name string, factory Factory) error {
	if _, ok := backends[name]; ok {
		return fmt.Errorf("dataplane: backend %q already registered", name)
	}
	backends[name] = factory
	return nil
}

// Load instantiates the named backend and sets it as the active dataplane.
func Load(name string) error {
	mu.Lock()
	defer mu.Unlock()
	return loadLocked(name)
}

// GetOrLoad returns the active dataplane backend, and loads the named one first when none is
// active. The look and the load are one step, so it never replaces a backend that another
// caller loads at the same time, which would lose the policy owners that backend recorded.
// Safe for concurrent use.
func GetOrLoad(name string) (Dataplane, error) {
	mu.Lock()
	defer mu.Unlock()
	if active == nil {
		if err := loadLocked(name); err != nil {
			return nil, err
		}
	}
	return active, nil
}

// loadLocked makes a new instance of the named backend the active dataplane. The caller
// holds mu.
func loadLocked(name string) error {
	factory, ok := backends[name]
	if !ok {
		return fmt.Errorf("dataplane: backend %q not registered", name)
	}
	dp, err := factory()
	if err != nil {
		return fmt.Errorf("dataplane: load %q: %w", name, err)
	}
	active = dp
	activeName = name
	return nil
}

// Get returns the active dataplane backend, or nil if none loaded.
func Get() Dataplane {
	mu.Lock()
	defer mu.Unlock()
	return active
}

// GetNamed returns the active dataplane backend with the name it was loaded under,
// read under one lock so the two always describe the same backend. Both are zero
// when none is loaded.
func GetNamed() (Dataplane, string) {
	mu.Lock()
	defer mu.Unlock()
	return active, activeName
}

// CloseBackend shuts down the active dataplane backend.
func CloseBackend() error {
	mu.Lock()
	defer mu.Unlock()
	// refuse-by-default: guards Dataplane.Close -- with no backend loaded there is nothing to close, and that is what the caller asked for
	if active == nil {
		return nil
	}
	err := active.Close()
	active = nil
	activeName = ""
	return err
}
