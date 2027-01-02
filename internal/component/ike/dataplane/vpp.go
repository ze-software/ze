// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- VPP dataplane backend
// RFC: standards/rfc/short/rfc4303.md -- ESP SA parameters mapped to VPP ipsec_sad_entry_add_del_v3
// Related: vpp_policy.go -- the security POLICY half: the SPD, its interface binding, and its entries
// Related: vpp_readback.go -- SAD and SPD readback (ListSAs, ListPolicies)
// Related: vpp_numbers.go -- the numbers of Ze's SPD and SAs
// Related: vpp_takeover.go -- what an earlier ze left in VPP
// Related: vpp_leftovers.go -- the doctor finding for it when no backend for VPP runs

//go:build ze_vpp

package dataplane

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"sync"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
	"go.fd.io/govpp/binapi/tunnel_types"

	"github.com/ze-software/ze/internal/component/iface"
	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/component/vpp/incarnation"
)

// This backend sends the GENERATED binary-API messages from go.fd.io/govpp/binapi.
//
// It used to declare its own message structs beside them, and each one carried the
// CRC "00000000". GoVPP resolves a message id from the name and the CRC together. It
// uses the literal key name+"_"+crc against the table VPP sends at connect
// (vendor/go.fd.io/govpp/adapter/socketclient/socketclient.go, GetMsgID). The key
// never matched, so every InstallSA, RemoveSA, InstallPolicy and RemovePolicy
// returned UnknownMsgError before the encoder ran. The layouts were wrong too, and
// that was invisible underneath the refusal.
//
// A hand-maintained copy of a foreign wire format is the defect, so correcting the
// four CRCs by hand would have preserved it. The generated types carry the CRC, the
// layout, Marshal and Size, and they change with the module.

// vppSPDEntryMeta records Ze's installation metadata for one SPD entry so
// ListPolicies can join Owner, OwnerKnown, Role, and ReqID back onto VPP's
// dumped entries without inferring them from VPP's raw SPD selector.
type vppSPDEntryMeta struct {
	owner      string
	ownerKnown bool
	role       PolicyRole
	reqID      uint32
}

type vppBackend struct {
	mu   sync.Mutex
	conn *vppcomp.Connector
	ch   api.Channel

	// sadIDs maps an SA's identity to the VPP SAD id this backend allocated for it,
	// and nextSadID is the next one of Ze's range, 0 until VPP was asked which it
	// holds. See saIdentity and allocSadID: the SPI is
	// NOT the id, because a peer chooses the outbound SPI and two peers can choose
	// the same one.
	sadIDs    map[saIdentity]uint32
	nextSadID uint32

	// spdID is VPPSPDID once this backend created it or took it over, 0 until it has, and
	// spdBound holds the interfaces it is bound to. VPP has NO default SPD and no node-wide one: a
	// policy lives in an SPD, and an SPD applies to the interfaces it is bound to.
	// See ensureSPD.
	spdID    uint32
	spdBound map[uint32]bool

	// spdEntries are the SPD entries this backend added and has not removed. VPP
	// matches an SPD entry by its whole content rather than by a key, so the entry
	// that was sent IS the handle, and Close sends each one back (removeInstalled).
	//
	// MEASURED on VPP v26.06 (internal/le/test/deployment/vppevidence.go, run_ipsec_evidence):
	// a close that unbound the interface and deleted the SPD, without sending the
	// entries back, left the SA of its PROTECT entry INSTALLED while every request
	// returned retval 0. Sending the entries back first is what removes it.
	//
	// VPP says why in its own output: `show ipsec sa` reports "locks 2" for an SA a
	// PROTECT entry names. An SA is REFCOUNTED, the add takes one reference and the
	// entry takes another, and a delete releases one. So RemoveSA returning success
	// while VPP keeps the SA is CORRECT: it released the reference this backend's add
	// took, and the other one belongs to a policy this backend must remove itself.
	spdEntries []ipsec_types.IpsecSpdEntryV2

	// resolveVPPIndex turns a logical interface name into its VPP sw_if_index.
	// Nil falls back to iface.ResolveVPPIndex; tests inject a deterministic resolver.
	resolveVPPIndex func(name string) (uint32, error)

	// resolveInterfaceAddrs returns the non-unspecified, non-link-local IP
	// addresses on the named logical WAN interface so WAN SPD binding installs
	// explicit IKE UDP 500/4500 bypass entries (RFC 4301 Section 5.2). Nil falls
	// back to vppResolveInterfaceAddrs.
	resolveInterfaceAddrs func(name string) ([]netip.Addr, error)

	// policyIface is the logical WAN interface name configured via SetPolicyInterface,
	// and policySwIfIndex is the VPP sw_if_index Ze's SPD is currently bound to for
	// that leaf (0 when unbound). Tracked separately from spdBound, which names <a> too
	// after a leaf change from <a> to <b>, until ReleaseOldInterfaces.
	policyIface     string
	policySwIfIndex uint32

	// policyAddrs are the addresses that the last bind found on that interface. They say
	// which IKE entries stay when the interfaces of before are released.
	policyAddrs []netip.Addr

	// wanIKEAddrs are the WAN interface local IKE endpoints whose UDP 500/4500
	// BYPASS entries were installed at WAN SPD bind, independent of any PROTECT
	// entry. Tracked apart from protectLocal so removing the last PROTECT entry
	// keeps the WAN interface's IKE bypass entries in place while the SPD remains
	// bound, and changing WAN addresses or unbinding releases WAN-only endpoints.
	wanIKEAddrs map[netip.Addr]bool

	// ikeBypass holds the IKE BYPASS entries this backend added and has not removed,
	// by the local IKE endpoint they exempt, and protectLocal names that endpoint for
	// each PROTECT entry in spdEntries. The entries are this backend's own, asked for
	// by no caller, so they are kept apart from spdEntries, which recordedEntry matches
	// a caller's selector against. An endpoint's entries stay while any PROTECT entry
	// or bound WAN interface names it. See ensureIKEBypass (vpp_policy.go).
	ikeBypass    map[netip.Addr][]ipsec_types.IpsecSpdEntryV2
	protectLocal map[ipsec_types.IpsecSpdEntryV2]netip.Addr

	// encapBypass holds the outbound-only, endpoint-pinned ESP/AH BYPASS entry
	// this backend adds for each (local, remote, proto) tunnel pair that has an
	// active outbound PROTECT entry, and protectEncap maps each outbound PROTECT
	// entry in spdEntries to its tunnel key. VPP v26.06 ipsec4/6-output-feature
	// runs on outer ESP/AH packets emitted by esp4/6-encrypt when routed back out
	// the bound WAN interface and drops them with "IPSec policy (no match)"
	// without this outbound bypass. See ensureTunnelEncapBypass (vpp_policy.go).
	encapBypass  map[vppTunnelEncapKey]ipsec_types.IpsecSpdEntryV2
	protectEncap map[ipsec_types.IpsecSpdEntryV2]vppTunnelEncapKey

	// spdOrigin records the (SPI, dst, proto) identity that created each PROTECT
	// entry in spdEntries. When a removed SA's identity is later reused by a new SA
	// (allocating a fresh VPP sad_id), recordedEntry uses spdOrigin together with
	// live SAD tracking to target the orphaned entry rather than missing it or
	// deleting the new SA's live entry.
	spdOrigin map[ipsec_types.IpsecSpdEntryV2]saIdentity

	// spdMeta records Ze's owner, role, and reqID metadata for each installed
	// entry in spdEntries so ListPolicies can report them back accurately.
	spdMeta map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta

	// readSACounters reads VPP's /net/ipsec/sa combined counter vector for
	// (conn, generation). Nil defaults to vppcomp.IPsecSACountersForGeneration;
	// tests inject a deterministic reader.
	readSACounters func(owner *vppcomp.Connector, generation uint64) ([]vppcomp.CombinedCounter, error)

	// connGeneration returns the current VPP API connection generation for
	// readback fencing. Nil defaults to b.conn.ConnectionGeneration() when
	// b.conn != nil, or (0, nil) in unit tests using a fake channel with nil conn.
	connGeneration func() (uint64, error)

	// Desired IPsec state tracked across VPP restarts and form (1) adoptions.
	desiredPolicyIface string
	desiredFinals      []SPParams
	desiredSAOrder     []saIdentity
	desiredSAs         map[saIdentity]SAParams
	desiredPolicies    []vppDesiredPolicy

	// openChannel opens a fresh GoVPP API channel during VPP adoption or
	// reconnect recovery. Nil falls back to b.conn.NewChannel().
	openChannel func() (api.Channel, error)
	log         *slog.Logger

	// sameProcess optionally overrides incarnation checks in unit tests.
	sameProcess func() bool

	// old is what an earlier ze left in VPP and this one did not remove yet, and nil when
	// there is nothing. oldErr is why Ze cannot tell, or cannot take it over, and is nil
	// once it can (findOldRulesLocked).
	old    *vppOldRules
	oldErr error
	// found is what the first look at the SPD of an earlier ze found. It stays whole when old
	// goes (LeaveOldRules), and is nil when there was no such SPD.
	found *vppFoundRules

	// ownSPD says that Ze's SPD in VPP is this ze's own: this ze made it, or has settled its
	// takeover. It outlives the loss of VPP (resetVPPHandlesLocked keeps it), and says then
	// whether the rules that are found again are this ze's (vppOldRules.replay).
	ownSPD bool

	// claims are the holds in force, by the peer that each one waits for. claimsNext are
	// those of an apply that is not settled yet, and claimsMoved says that there are such,
	// because an empty set is an answer too (HoldTunnels, SettleOldRules).
	claims      []vppHoldClaim
	claimsNext  []vppHoldClaim
	claimsMoved bool

	process          incarnation.Tracker
	recordedGen      uint64
	hasRecordedGen   bool
	restoredFollower *iface.RestoreFollower
	closed           bool

	// rulesStay says that everything in VPP outlives this backend (LeaveRules).
	rulesStay bool
}

func newVPPBackend() (Dataplane, error) {
	conn := vppcomp.GetActiveConnector()
	if conn == nil {
		return nil, fmt.Errorf("%w: vpp connector not available", ErrNotSupported)
	}
	ch, err := conn.NewChannel()
	if err != nil {
		return nil, fmt.Errorf("vpp dataplane: channel: %w", err)
	}
	b := &vppBackend{
		conn:                  conn,
		ch:                    ch,
		resolveVPPIndex:       iface.ResolveVPPIndex,
		resolveInterfaceAddrs: vppResolveInterfaceAddrs,
	}
	if gen, genErr := conn.ConnectionGeneration(); genErr == nil {
		b.recordedGen = gen
		b.hasRecordedGen = true
	}
	if err := b.process.Record(conn); err != nil {
		b.logger().Warn("vpp: could not record initial VPP process lease; reconnect will reapply from scratch",
			"code", CodeDoctorIPsecVPPRecovery, "fix", vppRecoveryFix, "error", err)
	}
	vppBackendLoaded.Store(true)
	return b, nil
}

// saIdentity names one SA the way RFC 4301 Section 4.1 does: "uniquely identified by
// the triple consisting of a Security Parameter Index (SPI), an IP Destination
// Address, and a security protocol (AH or ESP) identifier".
//
// The SPI alone is NOT that identity. RFC 7296 Section 2.8 has each side choose the
// SPI it wants traffic to arrive with, so the OUTBOUND SPI is the peer's choice and
// two peers can choose the same number. The destination address separates them,
// because it is the peer's own address.
//
// The inbound SPI is this node's choice and is unique here by construction, so the
// triple never collides in either direction.
type saIdentity struct {
	spi   uint32
	dst   string
	proto uint8
}

func saIdentityOf(spi uint32, dst net.IP, proto uint8) (saIdentity, error) {
	if !validTunnelEndpoint(dst) {
		return saIdentity{}, fmt.Errorf(
			"%w: vpp: an SA is named by its SPI, its destination address and its protocol, and the destination is %v",
			ErrNotSupported, dst)
	}
	return saIdentity{spi: spi, dst: dst.String(), proto: proto}, nil
}

// allocSadID returns the VPP SAD id for this SA, allocating one on first sight. The
// second result says whether THIS call allocated it, so a caller whose add VPP then
// refuses can drop the entry again and leave the map saying what VPP holds.
//
// The SPI used to be the id. VPP names an SA by a single u32 sad_id, and an
// ipsec_spd_entry_v2 protects by naming that id. Two peers that chose the same outbound
// SPI therefore shared one SAD entry. The second InstallSA overwrote the first, and both
// policies then resolved to the surviving SA. The identity above separates them, and the
// id is allocated here instead.
//
// A re-install of the SAME identity -- the same SPI, destination and protocol -- keeps
// its id, so VPP updates one entry rather than growing a second. That is an idempotent
// re-install, the shape the OSPF installer produces when it re-applies an interface
// (plugins/ospf/ipsec_install.go). A REKEY is not that case: RFC 7296 Section 2.8 gives
// the replacement Child SA a new SPI, so it is a new identity and gets a new id.
//
// The counter starts ABOVE the highest id of Ze's range that VPP already holds, read
// from VPP itself, or at VPPSADIDFirst. Starting lower would meet an SA that an earlier
// ze left, and VPP refuses an id in use. b.mu is held.
func (b *vppBackend) allocSadID(id saIdentity) (sadID uint32, fresh bool, err error) {
	if got, ok := b.sadIDs[id]; ok {
		return got, false, nil
	}
	if b.nextSadID == 0 {
		next, err := b.firstFreeSadID()
		if err != nil {
			return 0, false, err
		}
		b.nextSadID = next
	}
	if b.nextSadID > VPPSADIDLast {
		return 0, false, fmt.Errorf("vpp: no IPsec SA number of Ze is left: VPP holds, or Ze already used, the last one, %d", VPPSADIDLast)
	}
	allocated := b.nextSadID
	b.nextSadID++
	if b.old != nil {
		// VPP listed no SA with this number, so the old one is gone although its delete was
		// never confirmed. The number is not an old one any more, and is not deleted again.
		delete(b.old.sas, allocated)
	}
	if b.sadIDs == nil {
		b.sadIDs = make(map[saIdentity]uint32)
	}
	b.sadIDs[id] = allocated
	return allocated, true, nil
}

const vppChannelClosedMsg = "VPP API channel is closed"

// firstFreeSadID reads the SAD ids VPP holds and returns one past the highest of Ze's
// range, or VPPSADIDFirst when VPP holds none of it. An id outside the range is not
// Ze's and says nothing. The answer is above VPPSADIDLast when that one is in use, and
// allocSadID refuses it.
//
// It is one dump, on the first InstallSA. VPP is the authority on what it holds: this
// backend's own map is empty at start and says nothing about entries an earlier run
// installed.
func (b *vppBackend) firstFreeSadID() (uint32, error) {
	if b.ch == nil {
		return 0, fmt.Errorf("%w: %s", ErrVPPRead, vppChannelClosedMsg)
	}
	next := VPPSADIDFirst
	req := b.ch.SendMultiRequest(&ipsec.IpsecSaV3Dump{})
	for {
		details := &ipsec.IpsecSaV3Details{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			return 0, fmt.Errorf("vpp: ipsec sa dump: %w", err)
		}
		if stop {
			return next, nil
		}
		held := details.Entry.SadID
		if held < next {
			continue
		}
		if held <= VPPSADIDLast {
			next = held + 1
		}
	}
}

// vppUnsupportedSA refuses an SA this backend would install WRONGLY.
//
// TRANSPORT MODE. The SAD entry below is built with tunnel semantics, so a
// transport-mode request would install a tunnel-shaped entry and report success.
//
// STATE SELECTOR. ipsec_sad_entry_v3 has no selector field. An explicit Sel would be
// dropped, and the SA would then resolve for more flows than the caller asked for.
//
// XFRM INTERFACE ID. IfID binds a Linux XFRM state to an xfrm device. VPP has no such
// binding on the SAD entry, so a non-zero IfID would install a node-wide SA.
//
// DIRECTION. ipsec_sad_entry_v3 flags one direction per SA, and an unset SAParams.Dir
// names neither (SAParams.Dir, dataplane.go). Reading it as outbound would install a
// decrypting SA that VPP never selects for inbound processing, so the tunnel would
// establish and carry nothing. The one caller that leaves Dir unset means a
// bidirectional SA (plugins/ospf/ipsec_install.go, buildIPsecSA), which VPP cannot
// express at all.
func vppUnsupportedSA(p SAParams) error {
	if p.Scope != nil {
		return fmt.Errorf("%w: vpp cannot enforce an explicit SA state scope because its SAD entry has no selector-set field; installing it would omit the scope", ErrSAOptionRefused)
	}
	if p.Dir != SADirIn && p.Dir != SADirOut {
		return fmt.Errorf(
			"%w: vpp: SA direction %d names neither inbound (%d) nor outbound (%d), and an ipsec_sad_entry_v3 carries one direction; installing it would program an outbound SA that never decrypts",
			ErrNotSupported, p.Dir, SADirIn, SADirOut)
	}
	if p.Mode != ModeTunnel {
		return fmt.Errorf(
			"%w: vpp: SA mode %d is not implemented by this backend, which builds tunnel-mode SA entries only; installing it would program tunnel mode and report success",
			ErrNotSupported, p.Mode)
	}
	if p.Sel != nil {
		return fmt.Errorf(
			"%w: vpp: an explicit SA state selector is not implemented by this backend, and ipsec_sad_entry_v3 carries no selector field; installing it would match more flows than the selector names",
			ErrNotSupported)
	}
	if p.IfID != 0 {
		return fmt.Errorf(
			"%w: vpp: xfrm interface id %d is not implemented by this backend, and ipsec_sad_entry_v3 has no equivalent binding; installing it would program a node-wide SA",
			ErrNotSupported, p.IfID)
	}
	// RFC 4301 Section 6.2: "Specifically, the receiver must extract the header of the
	// triggering packet from the ICMP payload, and reverse fields as described above to
	// determine if the packet is consistent with the selectors for the SA via which the
	// ICMP error message was received." VPP's inbound path matches a packet to its SA by
	// the outer ESP header (ipsec_input.c) and esp_decrypt.c forwards the inner packet
	// without reading an ICMP payload, so the check would be reported and never made.
	if err := vppICMPErrorCheckError(p.ICMPErrorCheck); err != nil {
		return fmt.Errorf("vpp: %w", err)
	}
	return nil
}

// vppICMPErrorCheckError is the predicate vppUnsupportedSA, vppICMPErrorReturnError and
// SAOptionsSupported share, so the commit-time refusal and the install-time one cannot
// disagree.
func vppICMPErrorCheckError(check bool) error {
	if !check {
		return nil
	}
	return fmt.Errorf(
		"%w: the peer asks for the ICMP error processing of RFC 4301 Section 6.2, and VPP's decrypt path and SPD never read the header an ICMP error embeds; "+
			"set the peer's icmp-error-check to false to run it without that processing, or program it on the Linux XFRM dataplane",
		ErrSAOptionRefused)
}

// vppDFError is the DF predicate vppTunnelFlags and SAOptionsSupported share.
//
// RFC 4301 Section 8.1: "This means that it MUST be possible to configure the
// implementation's treatment of the DF bit (set, clear, copy from inner header) for
// each SA."
func vppDFError(df DFTreatment) error {
	switch df {
	case DFCopy, DFClear:
		return nil
	case DFSet:
		return fmt.Errorf(
			"%w: DF set cannot be expressed: VPP's ESP encrypt path honors ENCAP_COPY_DF but never reads ENCAP_SET_DF; configure df-bit copy or clear on this peer",
			ErrSAOptionRefused)
	}
	return fmt.Errorf("%w: DF treatment %d names none of copy, clear or set", ErrSAOptionRefused, df)
}

// vppValidateSAOptions is the pure static SAOptions check shared by
// vppBackend.SAOptionsSupported and VPP's static BackendCapabilities so offline
// `ze config validate` and cross-backend reload verification enforce the exact
// same DF and RFC 4301 Section 6.2 ICMP error-check rules as runtime.
func vppValidateSAOptions(o SAOptions) error {
	// RFC 4301 Section 8.1
	if err := vppDFError(o.DF); err != nil {
		return fmt.Errorf("vpp: %w", err)
	}
	// RFC 4301 Section 6.2
	if err := vppICMPErrorCheckError(o.ICMPErrorCheck); err != nil {
		return fmt.Errorf("vpp: %w", err)
	}
	return nil
}

// SAOptionsSupported answers config verify for VPP from the predicates the install
// path uses: DF copy or clear, any outer DSCP (the SAD entry's tunnel carries a fixed
// value, or ENCAP_COPY_DSCP copies it), and no RFC 4301 Section 6.2 ICMP error
// processing.
func (b *vppBackend) SAOptionsSupported(o SAOptions) error {
	return vppValidateSAOptions(o)
}

// SACountersSupported refuses: volume-lifetime enforcement is not enabled on
// the VPP backend yet, so esp-group life-bytes and life-packets remain refused
// at commit.
func (b *vppBackend) SACountersSupported() error {
	return fmt.Errorf("%w: the vpp backend does not expose SA byte or packet counters", ErrNotSupported)
}

// vppSAEndpoints checks the pair that becomes the SAD entry's tunnel.
//
// ip_types.NewAddress turns a nil into the unspecified address of a family it picks
// itself, so an absent endpoint would reach VPP as :: and no traffic would match the
// SA. That is the same absent-endpoint fault tunnelEndpoints guards on the policy
// side (dataplane.go), in the form this message takes.
func vppSAEndpoints(p SAParams) error {
	if !validTunnelEndpoint(p.Src) || !validTunnelEndpoint(p.Dst) {
		return fmt.Errorf(
			"vpp: a tunnel-mode SA needs both endpoints, got src=%v dst=%v: an absent endpoint reaches VPP as the unspecified address",
			p.Src, p.Dst)
	}
	if (p.Src.To4() != nil) != (p.Dst.To4() != nil) {
		return fmt.Errorf("vpp: SA tunnel endpoints must share an address family, got src=%v dst=%v", p.Src, p.Dst)
	}
	return nil
}

// RequiresForwardPolicy is false because VPP applies its inbound SPD before routing.
// It has no separate local-delivery and transit policy directions.
func (b *vppBackend) RequiresForwardPolicy() bool { return false }

// RequiresPolicyInterface is true because VPP has no node-wide SPD: Ze binds its
// one VPP SPD to the WAN interface named by `vpn ipsec interface`.
func (b *vppBackend) RequiresPolicyInterface() bool { return true }

func (b *vppBackend) InstallSA(p SAParams) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	identity, err := b.installSALocked(&p)
	if err != nil {
		return err
	}
	b.recordDesiredSALocked(identity, &p)
	return nil
}

func (b *vppBackend) installSALocked(p *SAParams) (saIdentity, error) {
	if err := vppUnsupportedSA(*p); err != nil {
		return saIdentity{}, err
	}
	if err := vppSAEndpoints(*p); err != nil {
		return saIdentity{}, err
	}
	proto, err := vppProto(p.Proto)
	if err != nil {
		return saIdentity{}, err
	}
	cryptoAlg, err := vppCryptoAlg(p.EncAlgo, p.IsAEAD)
	if err != nil {
		return saIdentity{}, err
	}
	integAlg, err := vppIntegAlg(p.AuthAlgo, p.IsAEAD)
	if err != nil {
		return saIdentity{}, err
	}
	cryptoKey, salt, err := vppCryptoKeyAndSalt(*p)
	if err != nil {
		return saIdentity{}, err
	}
	tunnelFlags, err := vppTunnelFlags(*p)
	if err != nil {
		return saIdentity{}, err
	}
	identity, err := saIdentityOf(p.SPI, p.Dst, p.Proto)
	if err != nil {
		return saIdentity{}, err
	}
	if b.ch == nil {
		return saIdentity{}, fmt.Errorf("%w: %s", ErrVPPRead, vppChannelClosedMsg)
	}

	sadID, fresh, err := b.allocSadID(identity)
	if err != nil {
		return saIdentity{}, err
	}

	req := &ipsec.IpsecSadEntryAddDelV3{
		IsAdd: true,
		Entry: ipsec_types.IpsecSadEntryV3{
			// The SAD id is what an SPD entry names in SaID. InstallPolicy resolves the
			// same identity to the same id (spdEntry).
			SadID:              sadID,
			Spi:                p.SPI,
			Protocol:           proto,
			CryptoAlgorithm:    cryptoAlg,
			CryptoKey:          vppKey(cryptoKey),
			IntegrityAlgorithm: integAlg,
			IntegrityKey:       vppKey(p.AuthKey), //nolint:gosec // ESP integrity key
			Flags:              vppSAFlags(*p),
			Tunnel: tunnel_types.Tunnel{
				Src: ip_types.NewAddress(p.Src),
				Dst: ip_types.NewAddress(p.Dst),
				// RFC 7296 Section 2.24: a tunnel encapsulator and decapsulator for a
				// tunnel-mode SA created by IKEv2 MUST support the ECN
				// full-functionality option, which copies the congestion indication
				// from the inner header on encapsulation and back onto it on
				// decapsulation. VPP does neither unless it is asked: the flags
				// default to TUNNEL_API_ENCAP_DECAP_FLAG_NONE, so an unset field is a
				// tunnel that DISCARDS the indication. vppTunnelFlags adds the outer
				// header treatment of RFC 4301 Section 8.1 to that option.
				EncapDecapFlags: tunnelFlags,
				// RFC 4301 Section 5.1.2.1 note 5: tunnel_build_v4_hdr and
				// tunnel_build_v6_hdr write this value into every outer header; with
				// ENCAP_COPY_DSCP the fixup overwrites it with the inner value.
				Dscp: vppTunnelDSCP(*p),
			},
			Salt:       salt,
			UDPSrcPort: p.UDPEncapSPort,
			UDPDstPort: p.UDPEncapDPort,
		},
	}

	// SAParams.AcceptBothESPForms (RFC 7296 Section 2.23) is satisfied natively by
	// VPP v26.06 (c3200b88dc) policy-mode tunnel SAs. In ipsec4_input_node and
	// ipsec6_input_node (with Ze patch 0109), ipsec_esp_packet_process matches
	// inbound tunnel PROTECT entries by (spi, da, sa) without checking
	// IPSEC_SA_FLAG_UDP_ENCAP or is_udp and advances the buffer to esp0; in
	// esp_decrypt_post_crypto, tunnel mode never reads irt->udp_sz.
	//
	// MEASURED live on patched real VPP v26.06 (ze-vpp-deployment, commit
	// e1b8e94eef, `./le test deployment vpp scenario ipsec`,
	// TestVPPRealCleartextProbe + internal/le/test/deployment/vppevidencecleartext.go):
	// SA #1 (UDPEncap: false, SPI 0x45450001) decrypted bare ESP seq=1, UDP-4500
	// non-zero-checksum seq=2, and UDP-4500 zero-checksum seq=3 (packets
	// 0->1->2->3, inbound seq 0->1->2->3) and dropped cross-form UDP-4500 seq=1
	// replay (replayed 0->1); SA #2 (UDPEncap: true, SPI 0x45450002) decrypted
	// UDP-4500 seq=1 and bare ESP seq=2 (packets 0->1->2, inbound seq 0->1->2)
	// with UDP-4500 IKE bypass intact.
	//
	// Transport mode (where esp_decrypt_post_crypto reads fixed irt->udp_sz)
	// remains refused by vppUnsupportedSA.

	reply := &ipsec.IpsecSadEntryAddDelV3Reply{}
	err = b.ch.SendRequest(req).ReceiveReply(reply)
	if err == nil && reply.Retval != 0 {
		err = fmt.Errorf("retval %d", reply.Retval)
	}
	if err != nil {
		// VPP REFUSED the add, so it holds no such SA and this backend must not say
		// it does. b.sadIDs is what spdEntry's "this backend has installed no such
		// SA" guard reads, and a refused add that left its identity there opened the
		// guard for an SA VPP never made: the policy would then protect with a SAD id
		// nothing answers to.
		//
		// Only an id allocated by THIS call is dropped. An identity already in the map
		// records an EARLIER successful add, which the refusal did not undo. That is an
		// idempotent re-install of one SA, not a rekey: a rekey arrives with a new SPI
		// and therefore a new identity (allocSadID).
		if fresh {
			delete(b.sadIDs, identity)
		}
		return saIdentity{}, fmt.Errorf("vpp: ipsec sa add spi=%d: %w", p.SPI, err)
	}
	return identity, nil
}

// RemoveSA deletes the SAD entry this backend installed for the SA identity its
// three arguments name (saIdentity).
//
// A VPP SA is refcounted by every PROTECT SPD entry that names its sad_id
// (vppBackend.spdEntries). During make-before-break Child SA rekey,
// removeChildSAKeeping (ike/engine/child.go) keeps the shared policies while the
// retired inbound PROTECT entry still references the retiring SA. Before calling
// deleteSAD, RemoveSA deletes every recorded PROTECT entry referencing sadID
// and releases its protectLocal IKE bypass ref. It then verifies via
// ipsec_sa_v3_dump that VPP actually dropped the SA before removing identity
// from b.sadIDs, so a retval-0 delete that left the SA installed is returned as
// an error and remains tracked for Close.
//
// After LeaveRules the SA stays, because its tunnel entries need it, and the answer is nil.
func (b *vppBackend) RemoveSA(spi uint32, dst net.IP, proto uint8) error {
	identity, err := saIdentityOf(spi, dst, proto)
	if err != nil {
		return err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.rulesStay {
		return nil
	}
	if b.ch == nil {
		return fmt.Errorf("%w: %s", ErrVPPRead, vppChannelClosedMsg)
	}

	sadID, ok := b.sadIDs[identity]
	if !ok {
		return fmt.Errorf(
			"%w: vpp: no SA is installed for spi=%d dst=%v proto=%d, and VPP deletes an SA by the id this backend allocated for it",
			ErrNotSupported, spi, dst, proto)
	}

	var referencing []ipsec_types.IpsecSpdEntryV2
	for _, held := range b.spdEntries {
		if held.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
			continue
		}
		if held.SaID != sadID {
			continue
		}
		referencing = append(referencing, held)
	}
	var protectErrs []error
	var bypassErrs []error
	for _, entry := range referencing {
		removed, delErr := b.removeRecordedSPDEntry(entry)
		if !removed {
			protectErrs = append(protectErrs, delErr)
			continue
		}
		if delErr != nil {
			bypassErrs = append(bypassErrs, delErr)
		}
	}
	if len(protectErrs) > 0 {
		return fmt.Errorf("ipsec sa del spi=%d: referencing protect policies still held: %w",
			spi, errors.Join(append(protectErrs, bypassErrs...)...))
	}

	if err := b.deleteSADAndVerify(sadID); err != nil {
		return errors.Join(append(bypassErrs, fmt.Errorf("vpp: ipsec sa del spi=%d: %w", spi, err))...)
	}
	delete(b.sadIDs, identity)
	b.deleteDesiredSALocked(identity)
	return errors.Join(bypassErrs...)
}

// isLiveSADID reports whether sadID currently belongs to a live SA in b.sadIDs.
// b.mu is held.
func (b *vppBackend) isLiveSADID(sadID uint32) bool {
	for _, id := range b.sadIDs {
		if id == sadID {
			return true
		}
	}
	return false
}

// sadPresent reports whether VPP still holds an SA with sadID in its SAD.
// Every reply in the dump stream is drained before returning so the GoVPP
// channel stays synchronized. b.mu is held.
func (b *vppBackend) sadPresent(sadID uint32) (bool, error) {
	if b.ch == nil {
		return false, fmt.Errorf("%w: %s", ErrVPPRead, vppChannelClosedMsg)
	}
	present := false
	req := b.ch.SendMultiRequest(&ipsec.IpsecSaV3Dump{})
	for {
		details := &ipsec.IpsecSaV3Details{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			return false, fmt.Errorf("ipsec sa dump: %w", err)
		}
		if stop {
			return present, nil
		}
		if details.Entry.SadID == sadID {
			present = true
		}
	}
}

// deleteSADAndVerify deletes sadID from VPP and reads the SAD back via
// ipsec_sa_v3_dump to confirm VPP no longer holds it. A delete that returns
// retval 0 while keeping the SA (for example while an SPD entry still holds a
// reference) is returned as an error rather than read as success. b.mu is held.
func (b *vppBackend) deleteSADAndVerify(sadID uint32) error {
	if err := b.deleteSAD(sadID); err != nil {
		return err
	}
	present, err := b.sadPresent(sadID)
	if err != nil {
		return fmt.Errorf("sad-id=%d: verify deletion: %w", sadID, err)
	}
	if present {
		return fmt.Errorf("sad-id=%d: VPP returned retval 0 for delete while keeping the SA installed", sadID)
	}
	return nil
}

// Close stops recovery workers, removes the VPP state this backend installed,
// releases the VPP process lease, and closes the channel.
//
// Nothing in VPP expires an SA or an SPD. Both live until an API client deletes them,
// so a ze that is KILLED rather than closed leaves the SAs of a dead IKE session installed
// and its SPD still BOUND to the interface. An ipsec_sad_entry_v3 and an ipsec_spd carry no
// name and no owner, and their numbers (VPPSPDID, VPPSADIDFirst) say that they are Ze's. The
// next ze takes them over (vpp_takeover.go).
//
// A Close before that takeover is settled removes what the earlier ze left too. After LeaveRules
// it removes nothing (endRulesLocked).
//
// Workers are stopped and awaited outside b.mu so an in-flight recovery callback
// acquiring b.mu cannot deadlock with Close. Every removal is attempted even after
// one fails, so a single refusal does not strand the rest, and the errors are joined.
func (b *vppBackend) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	restored := b.restoredFollower
	b.restoredFollower = nil
	b.mu.Unlock()

	if restored != nil {
		restored.Stop()
		restored.Wait()
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	var errs []error
	if b.ch != nil {
		if err := b.endRulesLocked(); err != nil {
			errs = append(errs, err)
		}
		b.ch.Close()
		b.ch = nil
	}
	b.clearDesiredStateLocked()
	if err := b.process.Close(); err != nil {
		errs = append(errs, err)
	}
	vppBackendLoaded.Store(false)
	return errors.Join(errs...)
}

// removeInstalled deletes everything this backend put in VPP or took over, POLICY FIRST.
//
// The order is the reverse of the order it was created in: unbind every interface,
// send back every SPD entry, then the IKE BYPASS entries those policies needed
// (ensureIKEBypass, vpp_policy.go), delete the SPD, then delete the SAs. An SPD entry
// names the SAD id of the SA that protects its traffic (spdEntry, vpp_policy.go), so
// deleting the SAs first would leave entries naming ids VPP no longer holds.
// Unbinding first stops the SPD acting on traffic while it is emptied.
//
// The ENTRIES are sent back rather than left to the SPD delete. Measured on VPP
// v26.06: without that step the SA of a PROTECT entry stayed installed and every
// request still returned retval 0 (vppBackend.spdEntries). b.mu is held.
func (b *vppBackend) removeInstalled() error {
	var errs []error
	for swIfIndex := range b.spdBound {
		if err := b.unbindSPD(swIfIndex); err != nil {
			errs = append(errs, err)
			continue
		}
		if b.policySwIfIndex == swIfIndex {
			b.policySwIfIndex = 0
		}
	}
	var kept []ipsec_types.IpsecSpdEntryV2
	for _, entry := range b.spdEntries {
		if sendErr := b.sendSPDEntry(false, entry); sendErr != nil {
			present, dumpErr := b.spdEntryPresent(entry)
			if dumpErr != nil {
				errs = append(errs, fmt.Errorf("close: %w", errors.Join(sendErr, dumpErr)))
				kept = append(kept, entry)
				continue
			}
			if present {
				errs = append(errs, fmt.Errorf("close: %w", sendErr))
				kept = append(kept, entry)
				continue
			}
		}
	}
	b.spdEntries = kept
	for entry := range b.protectLocal {
		if !slices.Contains(b.spdEntries, entry) {
			delete(b.protectLocal, entry)
		}
	}
	for entry := range b.protectEncap {
		if !slices.Contains(b.spdEntries, entry) {
			delete(b.protectEncap, entry)
		}
	}
	for entry := range b.spdOrigin {
		if !slices.Contains(b.spdEntries, entry) {
			delete(b.spdOrigin, entry)
		}
	}
	for entry := range b.spdMeta {
		if !slices.Contains(b.spdEntries, entry) {
			delete(b.spdMeta, entry)
		}
	}
	// An entry whose delete is refused stays in b.ikeBypass, as a refused policy
	// entry stays in b.spdEntries.
	for local, entries := range b.ikeBypass {
		if err := b.releaseIKEBypass(local, slices.Clone(entries)); err != nil {
			errs = append(errs, fmt.Errorf("vpp: close: %w", err))
			continue
		}
		delete(b.wanIKEAddrs, local)
	}
	for key := range b.encapBypass {
		if err := b.releaseTunnelEncapBypass(key); err != nil {
			errs = append(errs, fmt.Errorf("close: %w", err))
		}
	}
	if len(b.wanIKEAddrs) == 0 {
		b.wanIKEAddrs = nil
	}
	if err := b.removeOldAtCloseLocked(); err != nil {
		errs = append(errs, err)
	}
	if b.spdID != 0 {
		if err := b.deleteSPD(); err != nil {
			errs = append(errs, err)
		}
	}
	for identity, sadID := range b.sadIDs {
		if err := b.deleteSADAndVerify(sadID); err != nil {
			errs = append(errs, fmt.Errorf("vpp: close: ipsec sa del spi=%d: %w", identity.spi, err))
			continue
		}
		delete(b.sadIDs, identity)
	}
	if b.old != nil {
		for sadID := range b.old.sas {
			if err := b.deleteSADAndVerify(sadID); err != nil {
				errs = append(errs, fmt.Errorf("vpp: close: an ipsec sa of an earlier ze: %w", err))
			}
		}
	}
	b.old, b.oldErr = nil, nil
	b.claims, b.claimsNext, b.claimsMoved = nil, nil, false
	return errors.Join(errs...)
}

// sadIDsInVPPLocked lists the numbers of the SAs that VPP holds. b.mu is held.
func (b *vppBackend) sadIDsInVPPLocked() (map[uint32]bool, error) {
	if b.ch == nil {
		return nil, fmt.Errorf("vpp: ipsec sa dump: %w: %s", ErrVPPRead, vppChannelClosedMsg)
	}
	held := make(map[uint32]bool)
	req := b.ch.SendMultiRequest(&ipsec.IpsecSaV3Dump{})
	for {
		details := &ipsec.IpsecSaV3Details{}
		stop, err := req.ReceiveReply(details)
		clear(details.Entry.CryptoKey.Data)
		clear(details.Entry.IntegrityKey.Data)
		if err != nil {
			return nil, fmt.Errorf("vpp: ipsec sa dump: %w", err)
		}
		if stop {
			return held, nil
		}
		held[details.Entry.SadID] = true
	}
}

// deleteSAD sends the SAD delete for one id. VPP deletes an SA by the id alone, so the
// entry carries nothing else. b.mu is held.
func (b *vppBackend) deleteSAD(sadID uint32) error {
	if b.ch == nil {
		return fmt.Errorf("%w: %s", ErrVPPRead, vppChannelClosedMsg)
	}
	req := &ipsec.IpsecSadEntryAddDelV3{
		IsAdd: false,
		Entry: ipsec_types.IpsecSadEntryV3{SadID: sadID},
	}
	reply := &ipsec.IpsecSadEntryAddDelV3Reply{}
	err := b.ch.SendRequest(req).ReceiveReply(reply)
	if err == nil && reply.Retval != 0 {
		err = fmt.Errorf("retval %d", reply.Retval)
	}
	if err != nil {
		return fmt.Errorf("sad-id=%d: %w", sadID, err)
	}
	return nil
}

// vppProto maps the Ze IPsec transform protocol to the VPP enum.
//
// It never defaults. The value sent before was the literal 1, commented "ESP".
// ProtoESP in this package is already 50, and so is IPSEC_API_PROTO_ESP. The backend
// disagreed with its own package, AH was unreachable, and p.Proto was ignored.
func vppProto(proto uint8) (ipsec_types.IpsecProto, error) {
	switch proto {
	case ProtoESP:
		return ipsec_types.IPSEC_API_PROTO_ESP, nil
	case ProtoAH:
		return ipsec_types.IPSEC_API_PROTO_AH, nil
	}
	return 0, fmt.Errorf(
		"%w: vpp: IPsec protocol %d is neither ESP (%d) nor AH (%d)",
		ErrNotSupported, proto, ProtoESP, ProtoAH)
}

// ecnFullFunctionality is the ECN option RFC 7296 Section 2.24 makes mandatory for a
// tunnel-mode SA created by IKEv2, in the form a VPP tunnel takes it.
//
// ENCAP_COPY_ECN copies the inner header's congestion indication onto the outer one
// when the packet is encapsulated. DECAP_COPY_ECN copies it back onto the inner
// header when the packet is decapsulated. Together they are the "full-functionality
// option for tunnels" of RFC 3168 Section 9.1, and the second one is what stops a
// congestion indication set inside the tunnel being discarded at its far end.
//
// The XFRM backend needs no equivalent assignment: Linux does this by default and the
// state ze installs carries no XFRM_STATE_NOECN (TestEcnKernelStoresTunnelSAWithoutNoECN,
// rfc7296_ecn_kernel_state_linux_test.go). VPP is the opposite way round. Zero is
// TUNNEL_API_ENCAP_DECAP_FLAG_NONE, so a tunnel that says nothing copies nothing.
const ecnFullFunctionality = tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_ECN |
	tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_DECAP_COPY_ECN

// vppTunnelDSCP is the fixed outer DSCP the SA asks for, or 0 for copy, where
// ENCAP_COPY_DSCP (vppTunnelFlags) replaces it with the inner value per packet.
//
// RFC 4301 Section 5.1.2.1 note 5: "If the packet will immediately enter a domain for
// which the DSCP value in the outer header is not appropriate, that value MUST be
// mapped to an appropriate value for the domain [NiBlBaBL98]."
func vppTunnelDSCP(p SAParams) ip_types.IPDscp {
	v, _ := p.OuterDSCP.Fixed()
	return ip_types.IPDscp(v)
}

// vppTunnelFlags builds the SAD entry's tunnel encap/decap flags: the ECN option above,
// plus the outer header treatment the SA asks for, or a refusal of a treatment VPP's
// IPsec path cannot express.
//
// RFC 4301 Section 8.1: "This means that it MUST be possible to configure the
// implementation's treatment of the DF bit (set, clear, copy from inner header) for
// each SA."
//
// VPP builds the outer IPv4 header once per SA in tunnel_build_v4_hdr
// (src/vnet/tunnel/tunnel.c), which never writes the DF bit, so with no flag the bit is
// clear. esp_encrypt then calls tunnel_encap_fixup_4o4_w_chksum
// (src/vnet/tunnel/tunnel_dp.h), which sets it when ENCAP_COPY_DF is present and the
// inner header carries it. ENCAP_SET_DF exists in tunnel_types.api, but only the ipip
// plugin reads it (src/plugins/ipip/ipip.c): the ESP encrypt path never does, so a set
// request is refused rather than installed as a clear bit.
//
// VPP's behavior here CHANGED with this function. Before it, no SA carried
// ENCAP_COPY_DF, so every VPP tunnel cleared DF. DFCopy is the zero value and the
// RFC's mandated option, so a VPP SA that states nothing now copies, as Linux does.
func vppTunnelFlags(p SAParams) (tunnel_types.TunnelEncapDecapFlags, error) {
	flags := ecnFullFunctionality
	if err := outerHeaderTreatmentError(p); err != nil {
		return flags, fmt.Errorf("vpp: %w", err)
	}
	// RFC 4301 Section 5.1.2.1: the DS Field is "copied from inner hdr (5)" unless the
	// SA fixes a value for the domain. Before this, no SA carried ENCAP_COPY_DSCP, so
	// every VPP tunnel wrote DSCP 0 into its outer header.
	if _, fixed := p.OuterDSCP.Fixed(); !fixed {
		flags |= tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_DSCP
	}
	if err := vppDFError(p.DF); err != nil {
		return flags, fmt.Errorf("vpp: SA spi=%d: %w", p.SPI, err)
	}
	if p.DF == DFCopy {
		flags |= tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_DF
	}
	// DFClear: tunnel_build_v4_hdr writes no DF bit, and no flag adds one.
	return flags, nil
}

// vppSAFlags derives the SAD entry flags from the parameters.
//
// The hand-rolled struct had no flags field at all, so every one of these was zero.
// Zero means transport mode with anti-replay off: the tunnel endpoints below would
// have been ignored and a replayed packet accepted.
func vppSAFlags(p SAParams) ipsec_types.IpsecSadFlags {
	flags := ipsec_types.IPSEC_API_SAD_FLAG_NONE
	// An inbound SA carries IS_INBOUND and an outbound one does not.
	// vppUnsupportedSA has already refused a Dir that names neither direction.
	//
	// UNVERIFIED against a running VPP: that VPP selects an SA for inbound processing
	// by this flag ALONE is read from the VPP IPsec documentation, not from code this
	// repository can compile. The AC-7 deployment run
	// (internal/le/test/deployment/vppevidence.go, run_ipsec_evidence) reads the installed SA
	// back through `vppctl show ipsec sa`, so what it settles is that VPP RECORDS the
	// flag this backend sent. What it does not settle is that inbound selection reads
	// nothing else, which needs ESP arriving at a real VPP.
	if p.Dir == SADirIn {
		flags |= ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND
	}
	if p.Mode == ModeTunnel {
		flags |= ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL
		if p.Dst.To4() == nil {
			flags |= ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL_V6
		}
	}
	// ipsec_sad_entry_v3 carries no window SIZE, so p.ReplayWin selects anti-replay on
	// or off and VPP applies its own window. ipsec_sad_entry_v4 adds
	// anti_replay_window_size and go.fd.io/govpp v0.13.0 does not generate it.
	//
	// An outbound SA carries no window (SAParams.ReplayWin), so it carries no flag, and
	// that costs the sender nothing. RFC 4303 Section 3.3.3: "the sender checks to ensure
	// that the counter has not cycled before inserting the new value in the Sequence
	// Number field." VPP v26.06 does that on every outbound SA: esp_seq_advance
	// (src/vnet/ipsec/esp.h) refuses the cycle whatever the flag, and esp_encrypt drops
	// the packet with ESP_ENCRYPT_ERROR_SEQ_CYCLED. The flag is read on inbound only.
	if p.ReplayWin > 0 {
		flags |= ipsec_types.IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY
	}
	if p.UDPEncap {
		flags |= ipsec_types.IPSEC_API_SAD_FLAG_UDP_ENCAP
	}
	// RFC 4303 Section 3.3.3: 64-bit extended sequence number; high-order 32 bits not transmitted.
	if p.ESN {
		flags |= ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN
	}
	return flags
}

// aeadSaltBytes returns the octets this AEAD cipher takes as salt beyond its key, and
// false for a cipher whose salt this backend does not know. It is read per algorithm
// rather than from one number shared by every AEAD, the same rule
// crypto.encKeyMaterialLen follows.
func aeadSaltBytes(algo string) (int, bool) {
	switch algo {
	case algoAES128GCM, algoAES256GCM:
		return 4, true // RFC 4106 Section 8.1
	case algoChaCha20Poly1305:
		return 4, true // RFC 7634 Section 2
	}
	return 0, false
}

// The AEAD cipher names SAParams.EncAlgo carries. Both the salt length and the VPP
// algorithm id are keyed on them, so they are named once.
const (
	algoAES128GCM        = "aes128gcm"
	algoAES256GCM        = "aes256gcm"
	algoChaCha20Poly1305 = "chacha20poly1305"
)

// vppCryptoKeyAndSalt splits SAParams.EncKey into the two fields VPP takes.
//
// EncKey carries the cipher key FOLLOWED BY that cipher's salt when IsAEAD is true
// (SAParams.EncKey, dataplane.go). Linux XFRM takes the two together, because
// rfc4106(gcm(aes)) expects that layout. VPP does not. ipsec_sad_entry_v3 has its own
// salt field, and its key field is sized at the cipher key. All 36 octets of an
// AES-GCM-256 KEYMAT used to go into the key field, with the salt hardcoded to 0. VPP
// read an over-long key, and it encrypted with a zero salt while the peer used the
// real one.
//
// The salt reaches the wire as the four KEYMAT octets in KEYMAT order, because GoVPP
// encodes a u32 big-endian (vendor/go.fd.io/govpp/codec/buffer.go, EncodeUint32).
//
// MEASURED on VPP v26.06 in the AC-7 deployment run
// (internal/le/test/deployment/vppevidence.go, run_ipsec_evidence). An AES-GCM-256 SA whose
// KEYMAT ends de ad be ef is reported by `show ipsec sa 0` as "salt 0xdeadbeef", with
// "crypto alg aes-gcm-256 key 000102...1e1f", the 32 cipher octets alone. So the four
// KEYMAT octets reach VPP's salt in KEYMAT order, and the key field holds the cipher
// key without them.
//
// What that does NOT settle is where VPP then places those octets in the GCM nonce,
// which needs ESP arriving at a real VPP and a peer to decrypt it.
func vppCryptoKeyAndSalt(p SAParams) ([]byte, uint32, error) {
	if !p.IsAEAD {
		return p.EncKey, 0, nil
	}
	saltLen, ok := aeadSaltBytes(p.EncAlgo)
	if !ok {
		return nil, 0, fmt.Errorf(
			"%w: vpp: the salt length of AEAD cipher %q is unknown to this backend, and guessing it would key the SA at the wrong offset",
			ErrNotSupported, p.EncAlgo)
	}
	if saltLen != 4 {
		return nil, 0, fmt.Errorf(
			"%w: vpp: ipsec_sad_entry_v3 carries a four octet salt and AEAD cipher %q takes %d",
			ErrNotSupported, p.EncAlgo, saltLen)
	}
	if len(p.EncKey) <= saltLen {
		return nil, 0, fmt.Errorf(
			"vpp: AEAD cipher %s key material is %d octets, which leaves no cipher key once its %d octet salt is taken",
			p.EncAlgo, len(p.EncKey), saltLen)
	}
	split := len(p.EncKey) - saltLen
	return p.EncKey[:split], binary.BigEndian.Uint32(p.EncKey[split:]), nil
}

func vppKey(key []byte) ipsec_types.Key {
	// Marshal writes exactly 128 octets whatever the slice holds
	// (vendor/go.fd.io/govpp/binapi/ipsec/ipsec.ba.go, EncodeBytes(..., 128)).
	return ipsec_types.Key{
		Length: uint8(min(len(key), 128)), //nolint:gosec // clamped to 128
		Data:   key,
	}
}

// vppCryptoAlg maps the negotiated cipher name to VPP's ipsec_crypto_alg_t.
//
// It never defaults. An unknown name used to become AES_CBC_128, so a cipher this
// backend does not know was programmed as a cipher it does know, and the SA came up
// encrypting with something the operator never configured. That is the same fault as
// "3des" reaching VPP as AES_CTR_128, which is what this function was rewritten to
// remove, and ai/rules/protocol.md forbids applying a config the backend cannot
// express exactly.
func vppCryptoAlg(algo string, isAEAD bool) (ipsec_types.IpsecCryptoAlg, error) {
	if isAEAD {
		switch algo {
		case algoAES128GCM:
			return ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_128, nil
		case algoAES256GCM:
			return ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_256, nil
		case algoChaCha20Poly1305:
			return ipsec_types.IPSEC_API_CRYPTO_ALG_CHACHA20_POLY1305, nil
		}
		return 0, fmt.Errorf(
			"%w: vpp: AEAD cipher %q is not one this backend can name to VPP; installing it would encrypt with a different cipher",
			ErrNotSupported, algo)
	}
	// enumeration: gated by TestVPPManualSACipherVocabularyMatchesModel
	switch algo {
	case "aes128":
		return ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CBC_128, nil
	case "aes256":
		return ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CBC_256, nil
	case "3des":
		// 4 stood here, and 4 is AES_CTR_128. The operator configured 3DES and VPP
		// encrypted with a different cipher.
		return ipsec_types.IPSEC_API_CRYPTO_ALG_3DES_CBC, nil
	case encAlgNull:
		// RFC 4303 Section 1: "Integrity-only ESP MUST be offered as a service
		// selection option". VPP's ipsec_crypto_alg_t names the null cipher NONE, and
		// the SA keeps its integrity algorithm (vppIntegAlg).
		return ipsec_types.IPSEC_API_CRYPTO_ALG_NONE, nil
	}
	return 0, fmt.Errorf(
		"%w: vpp: cipher %q is not one this backend can name to VPP; installing it would encrypt with a different cipher",
		ErrNotSupported, algo)
}

// vppIntegAlg maps the negotiated integrity algorithm to VPP's ipsec_integ_alg_t.
//
// It never defaults either, and for the same reason: an unknown name became
// SHA_256_128, so the SA authenticated with an algorithm the peer did not negotiate
// and every packet failed its integrity check.
func vppIntegAlg(algo string, isAEAD bool) (ipsec_types.IpsecIntegAlg, error) {
	// enumeration: gated by TestVPPIntegrityVocabularyMatchesModel
	const (
		integSHA256 = "sha256"
		integSHA384 = "sha384"
		integSHA512 = "sha512"
		integSHA1   = "sha1"
	)
	// An AEAD cipher authenticates in the cipher, so VPP takes NONE here whatever the
	// SA carries beside it (RFC 4106 Section 4).
	if isAEAD {
		return ipsec_types.IPSEC_API_INTEG_ALG_NONE, nil
	}
	switch algo {
	case integSHA256:
		return ipsec_types.IPSEC_API_INTEG_ALG_SHA_256_128, nil
	case integSHA384:
		return ipsec_types.IPSEC_API_INTEG_ALG_SHA_384_192, nil
	case integSHA512:
		return ipsec_types.IPSEC_API_INTEG_ALG_SHA_512_256, nil
	case integSHA1:
		return ipsec_types.IPSEC_API_INTEG_ALG_SHA1_96, nil
	}
	return 0, fmt.Errorf(
		"%w: vpp: integrity algorithm %q is not one this backend can name to VPP; installing it would authenticate with a different algorithm",
		ErrNotSupported, algo)
}
