// Design: docs/architecture/ike/ipsec-dataplane-inspection.md -- VPP SAD and SPD readback
// Overview: vpp.go -- VPP IPsec dataplane backend and SA installation
// Related: vpp_policy.go -- VPP SPD installation and metadata tracking
// RFC: standards/rfc/short/rfc4301.md -- SAD and SPD management readback

//go:build ze_vpp

package dataplane

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/bits"
	"net"
	"net/netip"
	"slices"

	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
	"go.fd.io/govpp/binapi/tunnel_types"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const vppMaxKeyBytes = 128

// vppRawSA pairs one decoded SAInfo with the VPP /net/ipsec/sa stat index that
// ListSAs joins after releasing b.mu.
type vppRawSA struct {
	info      SAInfo
	statIndex uint32
}

// vppSADLink holds the tunnel metadata ListPolicies joins onto PROTECT entries
// by VPP sad_id.
type vppSADLink struct {
	mode      uint8
	tunnelSrc net.IP
	tunnelDst net.IP
}

func (b *vppBackend) connGen() (uint64, error) {
	if b.connGeneration != nil {
		return b.connGeneration()
	}
	// refuse-by-default: guards ListSAs -- unit tests backed by a fake GoVPP channel leave conn nil and fence on generation 0
	if b.conn == nil {
		return 0, nil
	}
	return b.conn.ConnectionGeneration()
}

func (b *vppBackend) readCounters(generation uint64) ([]vppcomp.CombinedCounter, error) {
	if b.readSACounters != nil {
		return b.readSACounters(b.conn, generation)
	}
	return vppcomp.IPsecSACountersForGeneration(b.conn, generation)
}

// ListSAs enumerates every Security Association VPP holds (both Ze-installed
// and foreign) via ipsec_sa_v5_dump and attaches live packet and byte counters
// from VPP's /net/ipsec/sa stats segment.
//
// VPP has no XFRM interface ID, so any non-zero ifID filter is refused with
// ErrNotSupported. Encryption and integrity key buffers on every reply are
// zeroed in place immediately after reading key lengths. b.mu is released
// before reading stats to avoid lock-order cycles with runtimeStats.mu, and
// the VPP connection generation is checked before and after reading.
func (b *vppBackend) ListSAs(ifID uint32) ([]SAInfo, error) {
	if ifID != 0 {
		return nil, fmt.Errorf(
			"%w: vpp: cannot filter SAs by XFRM if_id %d; VPP has no XFRM interface ID",
			ErrNotSupported, ifID)
	}

	genBefore, err := b.connGen()
	if err != nil {
		return nil, fmt.Errorf("%w: connection generation: %w", ErrVPPRead, err)
	}

	raw, err := b.dumpRawSAs()
	if err != nil {
		return nil, err
	}

	if len(raw) == 0 {
		genAfter, genErr := b.connGen()
		if genErr != nil {
			return nil, fmt.Errorf("%w: connection generation after SAD dump: %w", ErrVPPRead, genErr)
		}
		if genAfter != genBefore {
			return nil, fmt.Errorf(
				"%w: VPP connection generation changed during SAD read (%d -> %d)",
				ErrVPPRead, genBefore, genAfter)
		}
		return []SAInfo{}, nil
	}

	counters, err := b.readCounters(genBefore)
	if err != nil {
		return nil, fmt.Errorf("%w: read /net/ipsec/sa counters: %w", ErrVPPRead, err)
	}

	genAfter, err := b.connGen()
	if err != nil {
		return nil, fmt.Errorf("%w: connection generation after stats read: %w", ErrVPPRead, err)
	}
	if genAfter != genBefore {
		return nil, fmt.Errorf(
			"%w: VPP connection generation changed during SAD read (%d -> %d)",
			ErrVPPRead, genBefore, genAfter)
	}

	out := make([]SAInfo, len(raw))
	for i := range raw {
		statIdx := raw[i].statIndex
		if uint64(statIdx) >= uint64(len(counters)) {
			return nil, fmt.Errorf(
				"%w: SA spi=%#x stat index %d out of bounds (have %d counters)",
				ErrVPPRead, raw[i].info.SPI, statIdx, len(counters))
		}
		info := raw[i].info
		info.PacketsCurrent = counters[statIdx].Packets
		info.BytesCurrent = counters[statIdx].Bytes
		out[i] = info
	}
	return out, nil
}

// dumpRawSAs serializes ipsec_sa_v5_dump under b.mu, drains every reply while
// zeroing key material immediately, and releases b.mu before returning.
func (b *vppBackend) dumpRawSAs() ([]vppRawSA, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.ch == nil {
		return nil, fmt.Errorf("%w: VPP API channel is closed", ErrVPPRead)
	}

	var out []vppRawSA
	var firstErr error
	req := b.ch.SendMultiRequest(&ipsec.IpsecSaV5Dump{SaID: math.MaxUint32})
	for {
		details := &ipsec.IpsecSaV5Details{}
		stop, err := req.ReceiveReply(details)
		// Read key lengths and wipe key buffers immediately on every reply,
		// before any branch or error return, so key bytes never outlive the dump.
		cryptoKeyLen := details.Entry.CryptoKey.Length
		integKeyLen := details.Entry.IntegrityKey.Length
		clear(details.Entry.CryptoKey.Data)
		clear(details.Entry.IntegrityKey.Data)
		if err != nil {
			return nil, fmt.Errorf("%w: ipsec_sa_v5_dump: %w", ErrVPPRead, err)
		}
		if stop {
			break
		}
		if firstErr != nil {
			continue
		}
		info, decErr := saInfoFromVPP(details, cryptoKeyLen, integKeyLen)
		if decErr != nil {
			firstErr = decErr
			continue
		}
		out = append(out, vppRawSA{info: info, statIndex: details.StatIndex})
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func saInfoFromVPP(details *ipsec.IpsecSaV5Details, cryptoKeyLen, integKeyLen uint8) (SAInfo, error) {
	entry := &details.Entry
	if cryptoKeyLen > vppMaxKeyBytes {
		return SAInfo{}, fmt.Errorf("%w: SA spi=%#x crypto key length %d exceeds %d bytes", ErrVPPRead, entry.Spi, cryptoKeyLen, vppMaxKeyBytes)
	}
	if integKeyLen > vppMaxKeyBytes {
		return SAInfo{}, fmt.Errorf("%w: SA spi=%#x integrity key length %d exceeds %d bytes", ErrVPPRead, entry.Spi, integKeyLen, vppMaxKeyBytes)
	}

	proto, err := vppProtoFromVPP(entry.Protocol)
	if err != nil {
		return SAInfo{}, fmt.Errorf("SA spi=%#x protocol: %w", entry.Spi, err)
	}
	cryptoName, isAEAD, err := vppCryptoAlgName(entry.CryptoAlgorithm)
	if err != nil {
		return SAInfo{}, fmt.Errorf("SA spi=%#x crypto: %w", entry.Spi, err)
	}

	var integName string
	var integBits int
	if !isAEAD {
		integName, err = vppIntegAlgName(entry.IntegrityAlgorithm)
		if err != nil {
			return SAInfo{}, fmt.Errorf("SA spi=%#x integrity: %w", entry.Spi, err)
		}
		if integName != "" {
			integBits = int(integKeyLen) * 8
		}
	}

	dir := SADirOut
	if entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND != 0 {
		dir = SADirIn
	}

	var replayWindow uint32
	if entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY != 0 {
		replayWindow = entry.AntiReplayWindowSize
	}

	info := SAInfo{
		SPI:               entry.Spi,
		IfID:              0,
		Proto:             proto,
		Mode:              ModeTransport,
		ReqID:             0,
		Dir:               dir,
		Encryption:        cryptoName,
		EncryptionKeyBits: int(cryptoKeyLen) * 8,
		Integrity:         integName,
		IntegrityKeyBits:  integBits,
		ReplayWindow:      replayWindow,
		ESN:               entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN != 0,
		LimitsUnknown:     true,
	}

	if entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL != 0 {
		srcIP, err := vppAddressToIP(entry.Tunnel.Src)
		if err != nil {
			return SAInfo{}, fmt.Errorf("SA spi=%#x tunnel src: %w", entry.Spi, err)
		}
		dstIP, err := vppAddressToIP(entry.Tunnel.Dst)
		if err != nil {
			return SAInfo{}, fmt.Errorf("SA spi=%#x tunnel dst: %w", entry.Spi, err)
		}
		opts, err := vppTunnelOptionsFromVPP(entry.Tunnel.EncapDecapFlags, entry.Tunnel.Dscp)
		if err != nil {
			return SAInfo{}, fmt.Errorf("SA spi=%#x tunnel options: %w", entry.Spi, err)
		}
		info.Mode = ModeTunnel
		info.Src = srcIP
		info.Dst = dstIP
		info.OptionsRead = true
		info.Options = opts
	}

	return info, nil
}

func vppTunnelOptionsFromVPP(flags tunnel_types.TunnelEncapDecapFlags, dscp ip_types.IPDscp) (SAOptions, error) {
	opts := SAOptions{
		DF:             DFClear,
		OuterDSCP:      OuterDSCPCopy,
		ICMPErrorCheck: false,
	}
	if flags&tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_DF != 0 {
		opts.DF = DFCopy
	}
	if flags&tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_DSCP == 0 {
		fixed, err := FixedOuterDSCP(uint8(dscp))
		if err != nil {
			return SAOptions{}, fmt.Errorf("%w: %w", ErrVPPRead, err)
		}
		opts.OuterDSCP = fixed
	}
	return opts, nil
}

func vppProtoFromVPP(proto ipsec_types.IpsecProto) (uint8, error) {
	switch proto {
	case ipsec_types.IPSEC_API_PROTO_ESP:
		return ProtoESP, nil
	case ipsec_types.IPSEC_API_PROTO_AH:
		return ProtoAH, nil
	default:
		// VPP wire protocol enum is open across VPP releases.
		return 0, fmt.Errorf("%w: unknown IPsec protocol %d", ErrVPPRead, proto)
	}
}

func vppCryptoAlgName(alg ipsec_types.IpsecCryptoAlg) (name string, isAEAD bool, err error) {
	switch alg {
	case ipsec_types.IPSEC_API_CRYPTO_ALG_NONE:
		return encAlgNull, false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CBC_128:
		return "aes-cbc-128", false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CBC_192:
		return "aes-cbc-192", false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CBC_256:
		return "aes-cbc-256", false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CTR_128:
		return "aes-ctr-128", false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CTR_192:
		return "aes-ctr-192", false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CTR_256:
		return "aes-ctr-256", false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_128:
		return "aes-gcm-128", true, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_192:
		return "aes-gcm-192", true, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_256:
		return "aes-gcm-256", true, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_DES_CBC:
		return "des-cbc", false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_3DES_CBC:
		return "3des-cbc", false, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_CHACHA20_POLY1305:
		return "chacha20-poly1305", true, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_NULL_GMAC_128:
		return "aes-gmac-128", true, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_NULL_GMAC_192:
		return "aes-gmac-192", true, nil
	case ipsec_types.IPSEC_API_CRYPTO_ALG_AES_NULL_GMAC_256:
		return "aes-gmac-256", true, nil
	default:
		// VPP wire crypto algorithm enum is open across VPP releases.
		return "", false, fmt.Errorf("%w: unknown crypto algorithm %d", ErrVPPRead, alg)
	}
}

func vppIntegAlgName(alg ipsec_types.IpsecIntegAlg) (string, error) {
	switch alg {
	case ipsec_types.IPSEC_API_INTEG_ALG_NONE:
		return "", nil
	case ipsec_types.IPSEC_API_INTEG_ALG_MD5_96:
		return "hmac-md5-96", nil
	case ipsec_types.IPSEC_API_INTEG_ALG_SHA1_96:
		return "hmac-sha1-96", nil
	case ipsec_types.IPSEC_API_INTEG_ALG_SHA_256_96:
		return "hmac-sha256-96", nil
	case ipsec_types.IPSEC_API_INTEG_ALG_SHA_256_128:
		return "hmac-sha256-128", nil
	case ipsec_types.IPSEC_API_INTEG_ALG_SHA_384_192:
		return "hmac-sha384-192", nil
	case ipsec_types.IPSEC_API_INTEG_ALG_SHA_512_256:
		return "hmac-sha512-256", nil
	default:
		// VPP wire integrity algorithm enum is open across VPP releases.
		return "", fmt.Errorf("%w: unknown integrity algorithm %d", ErrVPPRead, alg)
	}
}

func vppSPDActionFromVPP(action ipsec_types.IpsecSpdAction) (SPAction, error) {
	switch action {
	case ipsec_types.IPSEC_API_SPD_ACTION_PROTECT:
		return SPActionProtect, nil
	case ipsec_types.IPSEC_API_SPD_ACTION_BYPASS:
		return SPActionBypass, nil
	case ipsec_types.IPSEC_API_SPD_ACTION_DISCARD:
		return SPActionDiscard, nil
	case ipsec_types.IPSEC_API_SPD_ACTION_RESOLVE:
		return SPActionResolve, nil
	default:
		// VPP wire SPD action enum is open across VPP releases.
		return 0, fmt.Errorf("%w: unknown SPD action %d", ErrVPPRead, action)
	}
}

// ListPolicies enumerates every Security Policy across every SPD VPP holds
// (Ze's bound SPD, foreign SPDs, and unbound SPDs), preserving non-CIDR IP
// ranges, non-exact/non-any port ranges, RESOLVE actions, and PROTECT entries
// whose referenced SA is absent.
func (b *vppBackend) ListPolicies() ([]PolicyInfo, error) {
	genBefore, err := b.connGen()
	if err != nil {
		return nil, fmt.Errorf("%w: connection generation: %w", ErrVPPRead, err)
	}

	policies, err := b.dumpPolicies()
	if err != nil {
		return nil, err
	}

	genAfter, err := b.connGen()
	if err != nil {
		return nil, fmt.Errorf("%w: connection generation after SPD dump: %w", ErrVPPRead, err)
	}
	if genAfter != genBefore {
		return nil, fmt.Errorf(
			"%w: VPP connection generation changed during SPD read (%d -> %d)",
			ErrVPPRead, genBefore, genAfter)
	}
	return policies, nil
}

func (b *vppBackend) dumpPolicies() ([]PolicyInfo, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.ch == nil {
		return nil, fmt.Errorf("%w: VPP API channel is closed", ErrVPPRead)
	}

	spdSet, err := b.spdIDs()
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrVPPRead, err)
	}
	if len(spdSet) == 0 {
		return []PolicyInfo{}, nil
	}

	ids := make([]uint32, 0, len(spdSet))
	for id := range spdSet {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	sadLinks, err := b.dumpSADLinksLocked()
	if err != nil {
		return nil, err
	}

	ikeBypassSet := b.normalizedIKEBypassLocked()
	encapBypassSet := b.normalizedEncapBypassLocked()
	metaByEntry := b.normalizedSPDMetaLocked()

	out := make([]PolicyInfo, 0)
	for _, spdID := range ids {
		spdPolicies, err := b.dumpOneSPDLocked(spdID, sadLinks, metaByEntry, ikeBypassSet, encapBypassSet)
		if err != nil {
			return nil, err
		}
		out = append(out, spdPolicies...)
	}
	return out, nil
}

// dumpSADLinksLocked dumps SAD metadata keyed by VPP sad_id for PROTECT policy
// enrichment, immediately zeroing all key material on every reply. b.mu is held.
func (b *vppBackend) dumpSADLinksLocked() (map[uint32]vppSADLink, error) {
	links := make(map[uint32]vppSADLink)
	var firstErr error
	req := b.ch.SendMultiRequest(&ipsec.IpsecSaV5Dump{SaID: math.MaxUint32})
	for {
		details := &ipsec.IpsecSaV5Details{}
		stop, err := req.ReceiveReply(details)
		clear(details.Entry.CryptoKey.Data)
		clear(details.Entry.IntegrityKey.Data)
		if err != nil {
			return nil, fmt.Errorf("%w: ipsec_sa_v5_dump: %w", ErrVPPRead, err)
		}
		if stop {
			break
		}
		if firstErr != nil {
			continue
		}
		entry := &details.Entry
		if entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL != 0 {
			srcIP, srcErr := vppAddressToIP(entry.Tunnel.Src)
			if srcErr != nil {
				firstErr = fmt.Errorf("SA sad_id=%d tunnel src: %w", entry.SadID, srcErr)
				continue
			}
			dstIP, dstErr := vppAddressToIP(entry.Tunnel.Dst)
			if dstErr != nil {
				firstErr = fmt.Errorf("SA sad_id=%d tunnel dst: %w", entry.SadID, dstErr)
				continue
			}
			links[entry.SadID] = vppSADLink{
				mode:      ModeTunnel,
				tunnelSrc: srcIP,
				tunnelDst: dstIP,
			}
			continue
		}
		links[entry.SadID] = vppSADLink{mode: ModeTransport}
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return links, nil
}

func (b *vppBackend) dumpOneSPDLocked(
	spdID uint32,
	sadLinks map[uint32]vppSADLink,
	metaByEntry map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta,
	ikeBypassSet map[ipsec_types.IpsecSpdEntryV2]bool,
	encapBypassSet map[ipsec_types.IpsecSpdEntryV2]bool,
) ([]PolicyInfo, error) {
	var out []PolicyInfo
	var firstErr error
	req := b.ch.SendMultiRequest(&ipsec.IpsecSpdDump{
		SpdID: spdID,
		SaID:  math.MaxUint32,
	})
	for {
		details := &ipsec.IpsecSpdDetails{}
		stop, err := req.ReceiveReply(details)
		if err != nil {
			return nil, fmt.Errorf("%w: ipsec_spd_dump spd=%d: %w", ErrVPPRead, spdID, err)
		}
		if stop {
			break
		}
		if firstErr != nil {
			continue
		}
		info, decErr := b.policyInfoFromVPP(spdID, &details.Entry, sadLinks, metaByEntry, ikeBypassSet, encapBypassSet)
		if decErr != nil {
			firstErr = decErr
			continue
		}
		out = append(out, info)
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func (b *vppBackend) policyInfoFromVPP(
	spdID uint32,
	entry *ipsec_types.IpsecSpdEntry,
	sadLinks map[uint32]vppSADLink,
	metaByEntry map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta,
	ikeBypassSet map[ipsec_types.IpsecSpdEntryV2]bool,
	encapBypassSet map[ipsec_types.IpsecSpdEntryV2]bool,
) (PolicyInfo, error) {
	action, err := vppSPDActionFromVPP(entry.Policy)
	if err != nil {
		return PolicyInfo{}, fmt.Errorf("spd=%d: %w", spdID, err)
	}

	dir := SADirIn
	srcStart, srcStop := entry.RemoteAddressStart, entry.RemoteAddressStop
	dstStart, dstStop := entry.LocalAddressStart, entry.LocalAddressStop
	srcPortStart, srcPortStop := entry.RemotePortStart, entry.RemotePortStop
	dstPortStart, dstPortStop := entry.LocalPortStart, entry.LocalPortStop
	if entry.IsOutbound {
		dir = SADirOut
		srcStart, srcStop = entry.LocalAddressStart, entry.LocalAddressStop
		dstStart, dstStop = entry.RemoteAddressStart, entry.RemoteAddressStop
		srcPortStart, srcPortStop = entry.LocalPortStart, entry.LocalPortStop
		dstPortStart, dstPortStop = entry.RemotePortStart, entry.RemotePortStop
	}

	srcNet, srcRange, err := vppRangeToCIDR(srcStart, srcStop)
	if err != nil {
		return PolicyInfo{}, fmt.Errorf("spd=%d src range: %w", spdID, err)
	}
	dstNet, dstRange, err := vppRangeToCIDR(dstStart, dstStop)
	if err != nil {
		return PolicyInfo{}, fmt.Errorf("spd=%d dst range: %w", spdID, err)
	}
	srcPort, srcPortRange, err := vppPortRangeToMatch(srcPortStart, srcPortStop)
	if err != nil {
		return PolicyInfo{}, fmt.Errorf("spd=%d src port range: %w", spdID, err)
	}
	dstPort, dstPortRange, err := vppPortRangeToMatch(dstPortStart, dstPortStop)
	if err != nil {
		return PolicyInfo{}, fmt.Errorf("spd=%d dst port range: %w", spdID, err)
	}

	upperProto := entry.Protocol
	if upperProto == vppAnyProtocol {
		upperProto = 0
	}

	spdLabel := vppForeignSPDLabel(spdID)
	ifIndex := 0
	if spdID == b.spdID && b.policyIface != "" && b.policySwIfIndex != 0 {
		spdLabel = b.policyIface
		ifIndex = int(b.policySwIfIndex)
	}

	priority := -int(entry.Priority)
	if entry.Priority == math.MinInt32 {
		priority = PriorityUnmatched
	}

	info := PolicyInfo{
		Src:          srcNet,
		Dst:          dstNet,
		SrcRange:     srcRange,
		DstRange:     dstRange,
		SrcPort:      srcPort,
		DstPort:      dstPort,
		SrcPortRange: srcPortRange,
		DstPortRange: dstPortRange,
		Dir:          dir,
		UpperProto:   upperProto,
		Priority:     priority,
		IfIndex:      ifIndex,
		IfID:         0,
		Action:       action,
		SPDLabel:     spdLabel,
		Role:         PolicyRoleUnspecified,
	}

	key := vppNormalizeSPDEntry(ipsec_types.IpsecSpdEntryV2(*entry))
	if meta, ok := metaByEntry[key]; ok {
		info.Owner = meta.owner
		info.OwnerKnown = meta.ownerKnown
		info.Role = meta.role
		info.ReqID = meta.reqID
	} else if ikeBypassSet[key] {
		info.Role = PolicyRoleIKEBypass
	} else if encapBypassSet[key] {
		info.Role = PolicyRoleTunnelEncapBypass
	}

	if action == SPActionProtect {
		if link, ok := sadLinks[entry.SaID]; ok {
			info.Mode = link.mode
			info.TunnelSrc = link.tunnelSrc
			info.TunnelDst = link.tunnelDst
		}
	}

	return info, nil
}

func (b *vppBackend) normalizedSPDMetaLocked() map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta {
	if len(b.spdMeta) == 0 {
		return nil
	}
	out := make(map[ipsec_types.IpsecSpdEntryV2]vppSPDEntryMeta, len(b.spdMeta))
	for entry, meta := range b.spdMeta {
		out[vppNormalizeSPDEntry(entry)] = meta
	}
	return out
}

func (b *vppBackend) normalizedIKEBypassLocked() map[ipsec_types.IpsecSpdEntryV2]bool {
	if len(b.ikeBypass) == 0 {
		return nil
	}
	out := make(map[ipsec_types.IpsecSpdEntryV2]bool)
	for _, entries := range b.ikeBypass {
		for _, entry := range entries {
			out[vppNormalizeSPDEntry(entry)] = true
		}
	}
	return out
}

func (b *vppBackend) normalizedEncapBypassLocked() map[ipsec_types.IpsecSpdEntryV2]bool {
	if len(b.encapBypass) == 0 {
		return nil
	}
	out := make(map[ipsec_types.IpsecSpdEntryV2]bool, len(b.encapBypass))
	for _, entry := range b.encapBypass {
		out[vppNormalizeSPDEntry(entry)] = true
	}
	return out
}

func vppNormalizeAddress(addr ip_types.Address) ip_types.Address {
	if addr.Af == ip_types.ADDRESS_IP4 {
		v4 := addr.Un.GetIP4()
		return ip_types.NewAddress(v4[:])
	}
	if addr.Af == ip_types.ADDRESS_IP6 {
		v6 := addr.Un.GetIP6()
		return ip_types.NewAddress(v6[:])
	}
	return addr
}

func vppNormalizeSPDEntry(entry ipsec_types.IpsecSpdEntryV2) ipsec_types.IpsecSpdEntryV2 {
	entry.LocalAddressStart = vppNormalizeAddress(entry.LocalAddressStart)
	entry.LocalAddressStop = vppNormalizeAddress(entry.LocalAddressStop)
	entry.RemoteAddressStart = vppNormalizeAddress(entry.RemoteAddressStart)
	entry.RemoteAddressStop = vppNormalizeAddress(entry.RemoteAddressStop)
	if entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		entry.SaID = 0
	}
	return entry
}

func vppForeignSPDLabel(spdID uint32) string {
	var tb textbuf.Buffer
	return tb.Str("vpp-spd-").Uint32(spdID).String()
}

func vppAddressToIP(addr ip_types.Address) (net.IP, error) {
	switch addr.Af {
	case ip_types.ADDRESS_IP4:
		v4 := addr.Un.GetIP4()
		ip := make(net.IP, net.IPv4len)
		copy(ip, v4[:])
		return ip, nil
	case ip_types.ADDRESS_IP6:
		v6 := addr.Un.GetIP6()
		ip := make(net.IP, net.IPv6len)
		copy(ip, v6[:])
		return ip, nil
	default:
		// VPP wire address-family enum is open across VPP releases.
		return nil, fmt.Errorf("%w: unknown VPP address family %d", ErrVPPRead, addr.Af)
	}
}

// vppRangeToCIDR converts an inclusive VPP SPD address range [start, stop] into
// an exact single *net.IPNet when it aligns to one CIDR prefix, or returns
// (nil, "<start>-<stop>", nil) for a valid non-CIDR range without widening.
// Inverted ranges (start > stop), mismatched address families, and unknown
// address families return an error wrapping ErrVPPRead.
func vppRangeToCIDR(start, stop ip_types.Address) (*net.IPNet, string, error) {
	if start.Af != ip_types.ADDRESS_IP4 && start.Af != ip_types.ADDRESS_IP6 {
		return nil, "", fmt.Errorf("%w: unknown start address family %d", ErrVPPRead, start.Af)
	}
	if stop.Af != ip_types.ADDRESS_IP4 && stop.Af != ip_types.ADDRESS_IP6 {
		return nil, "", fmt.Errorf("%w: unknown stop address family %d", ErrVPPRead, stop.Af)
	}
	if start.Af != stop.Af {
		return nil, "", fmt.Errorf("%w: mismatched address families %v and %v", ErrVPPRead, start.Af, stop.Af)
	}
	if start.Af == ip_types.ADDRESS_IP4 {
		return vppRangeToCIDRv4(start.Un.GetIP4(), stop.Un.GetIP4())
	}
	return vppRangeToCIDRv6(start.Un.GetIP6(), stop.Un.GetIP6())
}

func vppRangeToCIDRv4(a, b [4]byte) (*net.IPNet, string, error) {
	lo := binary.BigEndian.Uint32(a[:])
	hi := binary.BigEndian.Uint32(b[:])
	if lo > hi {
		return nil, "", fmt.Errorf(
			"%w: inverted IPv4 range %s-%s",
			ErrVPPRead, netip.AddrFrom4(a), netip.AddrFrom4(b))
	}
	diff := hi ^ lo
	if diff&(diff+1) == 0 && lo&diff == 0 {
		prefixLen := 32 - bits.OnesCount32(diff)
		ip := make(net.IP, net.IPv4len)
		copy(ip, a[:])
		return &net.IPNet{IP: ip, Mask: net.CIDRMask(prefixLen, 32)}, "", nil
	}
	var tb textbuf.Buffer
	tb.Str(netip.AddrFrom4(a).String()).Byte('-').Str(netip.AddrFrom4(b).String())
	return nil, tb.String(), nil
}

func vppRangeToCIDRv6(a, b [16]byte) (*net.IPNet, string, error) {
	loHi := binary.BigEndian.Uint64(a[:8])
	loLo := binary.BigEndian.Uint64(a[8:])
	hiHi := binary.BigEndian.Uint64(b[:8])
	hiLo := binary.BigEndian.Uint64(b[8:])
	if loHi > hiHi {
		return nil, "", fmt.Errorf(
			"%w: inverted IPv6 range %s-%s",
			ErrVPPRead, netip.AddrFrom16(a), netip.AddrFrom16(b))
	}
	if loHi == hiHi && loLo > hiLo {
		return nil, "", fmt.Errorf(
			"%w: inverted IPv6 range %s-%s",
			ErrVPPRead, netip.AddrFrom16(a), netip.AddrFrom16(b))
	}
	diffHi := hiHi ^ loHi
	diffLo := hiLo ^ loLo
	if diffHi == 0 {
		if diffLo&(diffLo+1) == 0 && loLo&diffLo == 0 {
			prefixLen := 128 - bits.OnesCount64(diffLo)
			ip := make(net.IP, net.IPv6len)
			copy(ip, a[:])
			return &net.IPNet{IP: ip, Mask: net.CIDRMask(prefixLen, 128)}, "", nil
		}
	} else if diffLo == math.MaxUint64 && loLo == 0 && diffHi&(diffHi+1) == 0 && loHi&diffHi == 0 {
		prefixLen := 64 - bits.OnesCount64(diffHi)
		ip := make(net.IP, net.IPv6len)
		copy(ip, a[:])
		return &net.IPNet{IP: ip, Mask: net.CIDRMask(prefixLen, 128)}, "", nil
	}
	var tb textbuf.Buffer
	tb.Str(netip.AddrFrom16(a).String()).Byte('-').Str(netip.AddrFrom16(b).String())
	return nil, tb.String(), nil
}

// vppPortRangeToMatch converts an inclusive VPP SPD port range [start, stop]
// into AnyPortMatch (0..65535), ExactPortMatch (p..p), or a verbatim
// "<start>-<stop>" string for non-exact, non-any ranges. Inverted ranges
// (start > stop) return an error wrapping ErrVPPRead.
func vppPortRangeToMatch(start, stop uint16) (PortMatch, string, error) {
	if start > stop {
		return PortMatch{}, "", fmt.Errorf("%w: inverted port range %d-%d", ErrVPPRead, start, stop)
	}
	if start == 0 && stop == math.MaxUint16 {
		return AnyPortMatch(), "", nil
	}
	if start == stop {
		return ExactPortMatch(start), "", nil
	}
	var tb textbuf.Buffer
	tb.Uint16(start).Byte('-').Uint16(stop)
	return PortMatch{}, tb.String(), nil
}
