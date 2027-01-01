// VALIDATES: VPP SAD and SPD readback via vppBackend.ListSAs and vppBackend.ListPolicies:
//   - enumerates Ze and foreign SAs via IpsecSaV5Dump with live /net/ipsec/sa counters,
//     canonical algorithm/key-bit mapping, AntiReplayWindowSize (not sliding bitmap),
//     tunnel DF/DSCP options, LimitsUnknown=true, IfID=0, and immediate key-buffer zeroing
//   - refuses non-zero ifID filters with ErrNotSupported and fails closed on API, stats,
//     bounds, decode, nil-channel, and generation-change errors without holding b.mu across stats
//   - enumerates every SPD (Ze bound SPD, foreign/unbound SPDs) with owner/role/reqID join,
//     inbound direction/address/port inversion, priority negation, protocol 255->0, lossless
//     non-CIDR IP and port ranges, RESOLVE action, and absent-SA PROTECT preservation
// PREVENTS: fabricated zero counters or unlimited limits, key material leaking past VPP dump
// replies, lock-order deadlocks with runtimeStats.mu, widened foreign selectors, substituted
// actions, dropped foreign SPDs or orphan PROTECT entries, and silent partial dumps.

//go:build ze_vpp

package dataplane

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"
	"slices"
	"strings"
	"testing"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
	"go.fd.io/govpp/binapi/tunnel_types"

	vppcomp "github.com/ze-software/ze/internal/component/vpp"
)

// readbackTestChannel extends capturingChannel with canned IpsecSaV5Details
// replies, custom SPD entries across multiple SPDs, and per-message stream errors.
type readbackTestChannel struct {
	capturingChannel
	saV5Replies []*ipsec.IpsecSaV5Details
	extraSPDs   map[uint32][]ipsec_types.IpsecSpdEntry
	onDump      func(api.Message)
}

func (c *readbackTestChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	c.dumps = append(c.dumps, msg)
	if c.onDump != nil {
		c.onDump(msg)
	}
	if err := c.dumpErr[msg.GetMessageName()]; err != nil {
		return &capturedMulti{err: err}
	}
	switch m := msg.(type) {
	case *ipsec.IpsecSaV5Dump:
		var fills []func(api.Message)
		for _, src := range c.saV5Replies {
			if m.SaID != math.MaxUint32 && m.SaID != 0 && src.Entry.SadID != m.SaID {
				continue
			}
			item := src
			fills = append(fills, func(reply api.Message) {
				details, ok := reply.(*ipsec.IpsecSaV5Details)
				if !ok {
					panic("an ipsec_sa_v5_dump reply must be ipsec_sa_v5_details")
				}
				*details = *item
			})
		}
		return &capturedMulti{fills: fills}
	case *ipsec.IpsecSpdsDump:
		seen := make(map[uint32]bool)
		var allIDs []uint32
		for _, id := range c.spds {
			if !seen[id] {
				seen[id] = true
				allIDs = append(allIDs, id)
			}
		}
		for id := range c.extraSPDs {
			if !seen[id] {
				seen[id] = true
				allIDs = append(allIDs, id)
			}
		}
		var fills []func(api.Message)
		for _, id := range allIDs {
			spdID := id
			fills = append(fills, func(reply api.Message) {
				details, ok := reply.(*ipsec.IpsecSpdsDetails)
				if !ok {
					panic("an ipsec_spds_dump reply must be ipsec_spds_details")
				}
				details.SpdID = spdID
			})
		}
		return &capturedMulti{fills: fills}
	case *ipsec.IpsecSpdDump:
		var fills []func(api.Message)
		for _, entry := range c.spdEntries {
			if entry.SpdID != m.SpdID {
				continue
			}
			if m.SaID != math.MaxUint32 && entry.SaID != m.SaID {
				continue
			}
			e := ipsec_types.IpsecSpdEntry(entry)
			fills = append(fills, func(reply api.Message) {
				details, ok := reply.(*ipsec.IpsecSpdDetails)
				if !ok {
					panic("an ipsec_spd_dump reply must be ipsec_spd_details")
				}
				details.Entry = e
			})
		}
		for _, entry := range c.extraSPDs[m.SpdID] {
			if m.SaID != math.MaxUint32 && entry.SaID != m.SaID {
				continue
			}
			e := entry
			fills = append(fills, func(reply api.Message) {
				details, ok := reply.(*ipsec.IpsecSpdDetails)
				if !ok {
					panic("an ipsec_spd_dump reply must be ipsec_spd_details")
				}
				details.Entry = e
			})
		}
		return &capturedMulti{fills: fills}
	default:
		return c.capturingChannel.SendMultiRequest(msg)
	}
}

func makeSecretKey(fill byte, n int) []byte {
	buf := make([]byte, 128)
	for i := range n {
		buf[i] = fill + byte(i)
	}
	return buf
}

func isAllZero(b []byte) bool {
	for _, v := range b {
		if v != 0 {
			return false
		}
	}
	return true
}

func TestVPPListSAsMapsFieldsAndCounters(t *testing.T) {
	t.Run("non-zero ifID filter is refused with ErrNotSupported", func(t *testing.T) {
		b := &vppBackend{ch: &readbackTestChannel{}}
		sas, err := b.ListSAs(1)
		if !errors.Is(err, ErrNotSupported) {
			t.Fatalf("ListSAs(1) err = %v, want ErrNotSupported", err)
		}
		if sas != nil {
			t.Fatalf("ListSAs(1) sas = %#v, want nil", sas)
		}
	})

	t.Run("empty SAD returns empty non-nil slice", func(t *testing.T) {
		ch := &readbackTestChannel{}
		statsCalled := false
		b := &vppBackend{
			ch: ch,
			readSACounters: func(_ *vppcomp.Connector, _ uint64) ([]vppcomp.CombinedCounter, error) {
				statsCalled = true
				return nil, errors.New("should not be called for empty SAD")
			},
			connGeneration: func() (uint64, error) { return 7, nil },
		}
		sas, err := b.ListSAs(0)
		if err != nil {
			t.Fatalf("ListSAs(0) err = %v, want nil", err)
		}
		if sas == nil || len(sas) != 0 {
			t.Fatalf("ListSAs(0) = %#v, want empty non-nil slice", sas)
		}
		if statsCalled {
			t.Fatal("readSACounters was called for an empty SAD")
		}
	})

	t.Run("maps Ze and foreign SAs, counters, options, replay window, and zeroes keys", func(t *testing.T) {
		keyInGCM := makeSecretKey(0xA1, 32)
		keyOutCBC := makeSecretKey(0xB1, 16)
		keyOutHMAC := makeSecretKey(0xC1, 32)
		keyForeignAH := makeSecretKey(0xD1, 20)
		keyDupA := makeSecretKey(0xE1, 32)
		keyDupB := makeSecretKey(0xF1, 32)

		sentinelA := bytes.Clone(keyInGCM[:16])
		sentinelB := bytes.Clone(keyOutHMAC[:16])

		ch := &readbackTestChannel{
			saV5Replies: []*ipsec.IpsecSaV5Details{
				// 0: Tunnel inbound AES-GCM-256 with anti-replay size 128 (bitmap differs).
				{
					Entry: ipsec_types.IpsecSadEntryV4{
						SadID:              1,
						Spi:                0x10000001,
						Protocol:           ipsec_types.IPSEC_API_PROTO_ESP,
						CryptoAlgorithm:    ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_256,
						CryptoKey:          ipsec_types.Key{Length: 32, Data: keyInGCM},
						IntegrityAlgorithm: ipsec_types.IPSEC_API_INTEG_ALG_NONE,
						Flags: ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND |
							ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL |
							ipsec_types.IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY,
						Tunnel: tunnel_types.Tunnel{
							Src: ip_types.NewAddress(net.ParseIP("198.51.100.2").To4()),
							Dst: ip_types.NewAddress(net.ParseIP("192.0.2.1").To4()),
							EncapDecapFlags: tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_DF |
								tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_DSCP,
						},
						AntiReplayWindowSize: 128,
					},
					ReplayWindow: 0xdeadbeefcafebabe,
					StatIndex:    2,
				},
				// 1: Tunnel outbound AES-CBC-128 + HMAC-SHA256-128, DFClear, fixed DSCP 46, no anti-replay.
				{
					Entry: ipsec_types.IpsecSadEntryV4{
						SadID:              2,
						Spi:                0x20000002,
						Protocol:           ipsec_types.IPSEC_API_PROTO_ESP,
						CryptoAlgorithm:    ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CBC_128,
						CryptoKey:          ipsec_types.Key{Length: 16, Data: keyOutCBC},
						IntegrityAlgorithm: ipsec_types.IPSEC_API_INTEG_ALG_SHA_256_128,
						IntegrityKey:       ipsec_types.Key{Length: 32, Data: keyOutHMAC},
						Flags:              ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL,
						Tunnel: tunnel_types.Tunnel{
							Src:             ip_types.NewAddress(net.ParseIP("192.0.2.1").To4()),
							Dst:             ip_types.NewAddress(net.ParseIP("198.51.100.2").To4()),
							EncapDecapFlags: tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_NONE,
							Dscp:            46,
						},
						AntiReplayWindowSize: 64, // ignored when USE_ANTI_REPLAY is unset
					},
					StatIndex: 0,
				},
				// 2: Foreign transport-mode AH SA.
				{
					Entry: ipsec_types.IpsecSadEntryV4{
						SadID:              50,
						Spi:                0x30000003,
						Protocol:           ipsec_types.IPSEC_API_PROTO_AH,
						CryptoAlgorithm:    ipsec_types.IPSEC_API_CRYPTO_ALG_NONE,
						IntegrityAlgorithm: ipsec_types.IPSEC_API_INTEG_ALG_SHA1_96,
						IntegrityKey:       ipsec_types.Key{Length: 20, Data: keyForeignAH},
						Flags:              ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND,
					},
					StatIndex: 4,
				},
				// 3 & 4: Same SPI to two distinct IPv6 / IPv4 destinations.
				{
					Entry: ipsec_types.IpsecSadEntryV4{
						SadID:           51,
						Spi:             0x44556677,
						Protocol:        ipsec_types.IPSEC_API_PROTO_ESP,
						CryptoAlgorithm: ipsec_types.IPSEC_API_CRYPTO_ALG_CHACHA20_POLY1305,
						CryptoKey:       ipsec_types.Key{Length: 32, Data: keyDupA},
						Flags:           ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL | ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL_V6,
						Tunnel: tunnel_types.Tunnel{
							Src:             ip_types.NewAddress(net.ParseIP("2001:db8::1")),
							Dst:             ip_types.NewAddress(net.ParseIP("2001:db8::2")),
							EncapDecapFlags: tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_DSCP,
						},
					},
					StatIndex: 1,
				},
				{
					Entry: ipsec_types.IpsecSadEntryV4{
						SadID:           52,
						Spi:             0x44556677,
						Protocol:        ipsec_types.IPSEC_API_PROTO_ESP,
						CryptoAlgorithm: ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_128,
						CryptoKey:       ipsec_types.Key{Length: 16, Data: keyDupB},
						Flags:           ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL,
						Tunnel: tunnel_types.Tunnel{
							Src:             ip_types.NewAddress(net.ParseIP("192.0.2.10").To4()),
							Dst:             ip_types.NewAddress(net.ParseIP("198.51.100.9").To4()),
							EncapDecapFlags: tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_DF,
						},
					},
					StatIndex: 3,
				},
			},
		}

		var b *vppBackend
		lockWasFreeDuringStats := false
		b = &vppBackend{
			ch:             ch,
			connGeneration: func() (uint64, error) { return 42, nil },
			readSACounters: func(_ *vppcomp.Connector, gen uint64) ([]vppcomp.CombinedCounter, error) {
				if gen != 42 {
					t.Errorf("readSACounters gen = %d, want 42", gen)
				}
				// Verify b.mu was released BEFORE calling stats read (prevents deadlock with runtimeStats.mu).
				if b.mu.TryLock() {
					lockWasFreeDuringStats = true
					b.mu.Unlock()
				}
				return []vppcomp.CombinedCounter{
					0: {Packets: 11, Bytes: 1100},
					1: {Packets: 22, Bytes: 2200},
					2: {Packets: 33, Bytes: 3300},
					3: {Packets: 44, Bytes: 4400},
					4: {Packets: 55, Bytes: 5500},
				}, nil
			},
		}

		sas, err := b.ListSAs(0)
		if err != nil {
			t.Fatalf("ListSAs(0): %v", err)
		}
		if !lockWasFreeDuringStats {
			t.Fatal("vppBackend.mu was held across readSACounters")
		}
		if len(sas) != 5 {
			t.Fatalf("len(sas) = %d, want 5", len(sas))
		}

		// Verify all key slices were zeroed in place.
		for name, buf := range map[string][]byte{
			"keyInGCM":     keyInGCM,
			"keyOutCBC":    keyOutCBC,
			"keyOutHMAC":   keyOutHMAC,
			"keyForeignAH": keyForeignAH,
			"keyDupA":      keyDupA,
			"keyDupB":      keyDupB,
		} {
			if !isAllZero(buf) {
				t.Errorf("%s was not zeroed in place", name)
			}
		}

		// Verify no key bytes appear in formatted SAInfo slice.
		rendered := fmt.Sprintf("%#v", sas)
		if strings.Contains(rendered, string(sentinelA)) || strings.Contains(rendered, string(sentinelB)) {
			t.Fatal("key material leaked into SAInfo representation")
		}

		// Check SA 0 (inbound AEAD tunnel).
		s0 := sas[0]
		if s0.SPI != 0x10000001 || s0.Proto != ProtoESP || s0.Dir != SADirIn || s0.Mode != ModeTunnel {
			t.Errorf("s0 header = %+v", s0)
		}
		if s0.Src.String() != "198.51.100.2" || s0.Dst.String() != "192.0.2.1" {
			t.Errorf("s0 endpoints = %v -> %v", s0.Src, s0.Dst)
		}
		if s0.Encryption != "aes-gcm-256" || s0.EncryptionKeyBits != 256 || s0.Integrity != "" || s0.IntegrityKeyBits != 0 {
			t.Errorf("s0 algos = %s/%d %s/%d", s0.Encryption, s0.EncryptionKeyBits, s0.Integrity, s0.IntegrityKeyBits)
		}
		if s0.ReplayWindow != 128 {
			t.Errorf("s0 ReplayWindow = %d, want 128 (AntiReplayWindowSize, not bitmap)", s0.ReplayWindow)
		}
		if !s0.OptionsRead || s0.Options.DF != DFCopy || s0.Options.OuterDSCP != OuterDSCPCopy || s0.Options.ICMPErrorCheck {
			t.Errorf("s0 options = read:%v %+v", s0.OptionsRead, s0.Options)
		}
		if s0.PacketsCurrent != 33 || s0.BytesCurrent != 3300 {
			t.Errorf("s0 counters = %d/%d, want 33/3300", s0.PacketsCurrent, s0.BytesCurrent)
		}
		if !s0.LimitsUnknown || s0.CountersUnknown || s0.IfID != 0 || s0.ReqID != 0 || !s0.AddedAt.IsZero() || !s0.UsedAt.IsZero() {
			t.Errorf("s0 metadata = %+v", s0)
		}

		// Check SA 1 (outbound CBC+HMAC tunnel, fixed DSCP 46, DFClear).
		s1 := sas[1]
		if s1.Dir != SADirOut || s1.Encryption != "aes-cbc-128" || s1.EncryptionKeyBits != 128 || s1.Integrity != "hmac-sha256-128" || s1.IntegrityKeyBits != 256 {
			t.Errorf("s1 = %+v", s1)
		}
		if s1.ReplayWindow != 0 {
			t.Errorf("s1 ReplayWindow = %d, want 0 when USE_ANTI_REPLAY unset", s1.ReplayWindow)
		}
		dscpVal, fixed := s1.Options.OuterDSCP.Fixed()
		if !s1.OptionsRead || s1.Options.DF != DFClear || !fixed || dscpVal != 46 || s1.Options.ICMPErrorCheck {
			t.Errorf("s1 options = read:%v %+v (fixed=%v val=%d)", s1.OptionsRead, s1.Options, fixed, dscpVal)
		}
		if s1.PacketsCurrent != 11 || s1.BytesCurrent != 1100 {
			t.Errorf("s1 counters = %d/%d, want 11/1100", s1.PacketsCurrent, s1.BytesCurrent)
		}

		// Check SA 2 (foreign transport AH).
		s2 := sas[2]
		if s2.Proto != ProtoAH || s2.Mode != ModeTransport || s2.Src != nil || s2.Dst != nil || s2.OptionsRead {
			t.Errorf("s2 transport = %+v", s2)
		}
		if s2.Encryption != "null" || s2.EncryptionKeyBits != 0 || s2.Integrity != "hmac-sha1-96" || s2.IntegrityKeyBits != 160 {
			t.Errorf("s2 algos = %s/%d %s/%d", s2.Encryption, s2.EncryptionKeyBits, s2.Integrity, s2.IntegrityKeyBits)
		}
		if s2.PacketsCurrent != 55 || s2.BytesCurrent != 5500 {
			t.Errorf("s2 counters = %d/%d, want 55/5500", s2.PacketsCurrent, s2.BytesCurrent)
		}

		// Check SAs 3 & 4 (same SPI, distinct destinations, distinct SAIdentity and counters).
		id3 := IdentityOf(sas[3].SPI, sas[3].Dst, sas[3].Proto, sas[3].IfID)
		id4 := IdentityOf(sas[4].SPI, sas[4].Dst, sas[4].Proto, sas[4].IfID)
		if id3 == id4 {
			t.Fatalf("same-SPI different-dst SAs collided on SAIdentity %+v", id3)
		}
		if sas[3].Encryption != "chacha20-poly1305" || sas[3].PacketsCurrent != 22 || sas[4].PacketsCurrent != 44 {
			t.Errorf("same-SPI SAs = %+v / %+v", sas[3], sas[4])
		}
	})

	t.Run("all VPP crypto and integrity enum values map cleanly", func(t *testing.T) {
		for alg := ipsec_types.IPSEC_API_CRYPTO_ALG_NONE; alg <= ipsec_types.IPSEC_API_CRYPTO_ALG_AES_NULL_GMAC_256; alg++ {
			name, _, err := vppCryptoAlgName(alg)
			if err != nil || name == "" {
				t.Errorf("vppCryptoAlgName(%v) = (%q, _, %v)", alg, name, err)
			}
		}
		if _, _, err := vppCryptoAlgName(ipsec_types.IpsecCryptoAlg(99)); !errors.Is(err, ErrVPPRead) {
			t.Errorf("unknown crypto alg err = %v, want ErrVPPRead", err)
		}
		for alg := ipsec_types.IPSEC_API_INTEG_ALG_NONE; alg <= ipsec_types.IPSEC_API_INTEG_ALG_SHA_512_256; alg++ {
			name, err := vppIntegAlgName(alg)
			if err != nil {
				t.Errorf("vppIntegAlgName(%v) err = %v", alg, err)
			}
			if alg != ipsec_types.IPSEC_API_INTEG_ALG_NONE && name == "" {
				t.Errorf("vppIntegAlgName(%v) returned empty name", alg)
			}
		}
		if _, err := vppIntegAlgName(ipsec_types.IpsecIntegAlg(99)); !errors.Is(err, ErrVPPRead) {
			t.Errorf("unknown integ alg err = %v, want ErrVPPRead", err)
		}
	})
}

func TestVPPListSAsFailsClosedOnErrors(t *testing.T) {
	validReply := func(statIdx uint32) *ipsec.IpsecSaV5Details {
		return &ipsec.IpsecSaV5Details{
			Entry: ipsec_types.IpsecSadEntryV4{
				SadID:           1,
				Spi:             0x1234,
				Protocol:        ipsec_types.IPSEC_API_PROTO_ESP,
				CryptoAlgorithm: ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_128,
				CryptoKey:       ipsec_types.Key{Length: 16, Data: makeSecretKey(0x11, 16)},
				Flags:           ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL,
				Tunnel: tunnel_types.Tunnel{
					Src: ip_types.NewAddress(net.ParseIP("192.0.2.1").To4()),
					Dst: ip_types.NewAddress(net.ParseIP("198.51.100.1").To4()),
				},
			},
			StatIndex: statIdx,
		}
	}

	t.Run("nil channel", func(t *testing.T) {
		b := &vppBackend{}
		sas, err := b.ListSAs(0)
		if !errors.Is(err, ErrVPPRead) || sas != nil {
			t.Fatalf("nil channel: sas=%v err=%v, want nil and ErrVPPRead", sas, err)
		}
	})

	t.Run("API dump error", func(t *testing.T) {
		sentinel := errors.New("socket broken")
		ch := &readbackTestChannel{}
		ch.dumpErr = map[string]error{
			(&ipsec.IpsecSaV5Dump{}).GetMessageName(): sentinel,
		}
		b := &vppBackend{ch: ch}
		sas, err := b.ListSAs(0)
		if !errors.Is(err, ErrVPPRead) || !errors.Is(err, sentinel) || sas != nil {
			t.Fatalf("dump error: sas=%v err=%v", sas, err)
		}
	})

	t.Run("stats read error", func(t *testing.T) {
		sentinel := errors.New("stats segment gone")
		ch := &readbackTestChannel{saV5Replies: []*ipsec.IpsecSaV5Details{validReply(0)}}
		b := &vppBackend{
			ch: ch,
			readSACounters: func(_ *vppcomp.Connector, _ uint64) ([]vppcomp.CombinedCounter, error) {
				return nil, sentinel
			},
		}
		sas, err := b.ListSAs(0)
		if !errors.Is(err, ErrVPPRead) || !errors.Is(err, sentinel) || sas != nil {
			t.Fatalf("stats error: sas=%v err=%v", sas, err)
		}
	})

	t.Run("stat index boundary", func(t *testing.T) {
		// Last valid index: len(counters)-1 succeeds.
		chOK := &readbackTestChannel{saV5Replies: []*ipsec.IpsecSaV5Details{validReply(1)}}
		bOK := &vppBackend{
			ch: chOK,
			readSACounters: func(_ *vppcomp.Connector, _ uint64) ([]vppcomp.CombinedCounter, error) {
				return []vppcomp.CombinedCounter{{Packets: 1}, {Packets: 2, Bytes: 200}}, nil
			},
		}
		sas, err := bOK.ListSAs(0)
		if err != nil || len(sas) != 1 || sas[0].PacketsCurrent != 2 {
			t.Fatalf("last valid stat index: sas=%+v err=%v", sas, err)
		}

		// First invalid index: len(counters) fails closed.
		chBad := &readbackTestChannel{saV5Replies: []*ipsec.IpsecSaV5Details{validReply(2)}}
		bBad := &vppBackend{
			ch: chBad,
			readSACounters: func(_ *vppcomp.Connector, _ uint64) ([]vppcomp.CombinedCounter, error) {
				return []vppcomp.CombinedCounter{{Packets: 1}, {Packets: 2}}, nil
			},
		}
		sas, err = bBad.ListSAs(0)
		if !errors.Is(err, ErrVPPRead) || sas != nil {
			t.Fatalf("out-of-bounds stat index: sas=%v err=%v", sas, err)
		}
	})

	t.Run("generation changes mid-read", func(t *testing.T) {
		for _, empty := range []bool{false, true} {
			var gen uint64 = 10
			ch := &readbackTestChannel{}
			if !empty {
				ch.saV5Replies = []*ipsec.IpsecSaV5Details{validReply(0)}
			}
			ch.onDump = func(api.Message) { gen = 11 }
			b := &vppBackend{
				ch:             ch,
				connGeneration: func() (uint64, error) { return gen, nil },
				readSACounters: func(_ *vppcomp.Connector, _ uint64) ([]vppcomp.CombinedCounter, error) {
					return []vppcomp.CombinedCounter{{Packets: 1, Bytes: 100}}, nil
				},
			}
			sas, err := b.ListSAs(0)
			if !errors.Is(err, ErrVPPRead) || sas != nil {
				t.Fatalf("empty=%v generation change: sas=%v err=%v", empty, sas, err)
			}
		}
	})

	t.Run("unknown proto and key length over 128 still zero key buffers", func(t *testing.T) {
		keyBadProto := makeSecretKey(0x55, 16)
		badProto := validReply(0)
		badProto.Entry.Protocol = ipsec_types.IpsecProto(99)
		badProto.Entry.CryptoKey.Data = keyBadProto

		b := &vppBackend{ch: &readbackTestChannel{saV5Replies: []*ipsec.IpsecSaV5Details{badProto}}}
		sas, err := b.ListSAs(0)
		if !errors.Is(err, ErrVPPRead) || sas != nil {
			t.Fatalf("unknown proto: sas=%v err=%v", sas, err)
		}
		if !isAllZero(keyBadProto) {
			t.Fatal("key buffer was not zeroed on unknown proto error")
		}

		keyBadLen := makeSecretKey(0x66, 32)
		badLen := validReply(0)
		badLen.Entry.CryptoKey = ipsec_types.Key{Length: 129, Data: keyBadLen}
		b = &vppBackend{ch: &readbackTestChannel{saV5Replies: []*ipsec.IpsecSaV5Details{badLen}}}
		sas, err = b.ListSAs(0)
		if !errors.Is(err, ErrVPPRead) || sas != nil {
			t.Fatalf("crypto key len > 128: sas=%v err=%v", sas, err)
		}
		if !isAllZero(keyBadLen) {
			t.Fatal("key buffer was not zeroed on crypto key length error")
		}

		integKeyBadLen := makeSecretKey(0x77, 32)
		badIntegLen := validReply(0)
		badIntegLen.Entry.IntegrityKey = ipsec_types.Key{Length: 129, Data: integKeyBadLen}
		b = &vppBackend{ch: &readbackTestChannel{saV5Replies: []*ipsec.IpsecSaV5Details{badIntegLen}}}
		sas, err = b.ListSAs(0)
		if !errors.Is(err, ErrVPPRead) || sas != nil {
			t.Fatalf("integ key len > 128: sas=%v err=%v", sas, err)
		}
		if !isAllZero(integKeyBadLen) {
			t.Fatal("integrity key buffer was not zeroed on integrity key length error")
		}
	})

	t.Run("invalid tunnel DSCP over 63 fails closed", func(t *testing.T) {
		badDSCP := validReply(0)
		badDSCP.Entry.Tunnel.Dscp = 64
		b := &vppBackend{ch: &readbackTestChannel{saV5Replies: []*ipsec.IpsecSaV5Details{badDSCP}}}
		sas, err := b.ListSAs(0)
		if !errors.Is(err, ErrVPPRead) || sas != nil {
			t.Fatalf("bad DSCP: sas=%v err=%v", sas, err)
		}
	})
}

func TestVPPListPoliciesMapsAllSPDsAndForeignRanges(t *testing.T) {
	t.Run("enumerates Ze SPD, foreign/unbound SPD, non-CIDR ranges, RESOLVE, and orphan PROTECT", func(t *testing.T) {
		wanIP := netip.MustParseAddr("192.0.2.1")
		ch := &readbackTestChannel{}
		b := &vppBackend{
			ch:             ch,
			connGeneration: func() (uint64, error) { return 3, nil },
			resolveVPPIndex: func(name string) (uint32, error) {
				if name == "wan0" {
					return 7, nil
				}
				return 0, errors.New("not found")
			},
			resolveInterfaceAddrs: func(string) ([]netip.Addr, error) {
				return []netip.Addr{wanIP}, nil
			},
		}

		if err := b.SetPolicyInterface("wan0"); err != nil {
			t.Fatalf("SetPolicyInterface: %v", err)
		}

		keyOut := makeSecretKey(0x21, 36)[:36]
		keyIn := makeSecretKey(0x31, 36)[:36]
		if err := b.InstallSA(SAParams{
			SPI: 0x1111, Src: net.ParseIP("192.0.2.1"), Dst: net.ParseIP("198.51.100.2"),
			Proto: ProtoESP, Mode: ModeTunnel, Dir: SADirOut,
			EncAlgo: algoAES256GCM, EncKey: keyOut, IsAEAD: true,
		}); err != nil {
			t.Fatalf("InstallSA out: %v", err)
		}
		if err := b.InstallSA(SAParams{
			SPI: 0x2222, Src: net.ParseIP("198.51.100.2"), Dst: net.ParseIP("192.0.2.1"),
			Proto: ProtoESP, Mode: ModeTunnel, Dir: SADirIn,
			EncAlgo: algoAES256GCM, EncKey: keyIn, IsAEAD: true,
		}); err != nil {
			t.Fatalf("InstallSA in: %v", err)
		}

		_, localNet, _ := net.ParseCIDR("10.10.0.0/24")
		_, remoteNet, _ := net.ParseCIDR("10.20.0.0/24")

		// Child SA outbound & inbound PROTECT policies.
		if err := b.InstallPolicy(SPParams{
			Src: localNet, Dst: remoteNet, Dir: SADirOut,
			Proto: ProtoESP, Mode: ModeTunnel, Action: SPActionProtect,
			TunnelSrc: net.ParseIP("192.0.2.1"), TunnelDst: net.ParseIP("198.51.100.2"),
			SAID: 0x1111, Priority: PriorityChildSA, Owner: "peer-a", Role: PolicyRoleChildSA, ReqID: 42,
		}); err != nil {
			t.Fatalf("InstallPolicy child out: %v", err)
		}
		if err := b.InstallPolicy(SPParams{
			Src: remoteNet, Dst: localNet, Dir: SADirIn,
			Proto: ProtoESP, Mode: ModeTunnel, Action: SPActionProtect,
			TunnelSrc: net.ParseIP("198.51.100.2"), TunnelDst: net.ParseIP("192.0.2.1"),
			SAID: 0x2222, Priority: PriorityChildSA, Owner: "peer-a", Role: PolicyRoleChildSA, ReqID: 42,
			UpperProto: 6, SrcPort: ExactPortMatch(443), DstPort: AnyPortMatch(),
		}); err != nil {
			t.Fatalf("InstallPolicy child in: %v", err)
		}

		// Operator DISCARD policy.
		_, opNet, _ := net.ParseCIDR("10.99.0.0/16")
		if err := b.InstallPolicy(SPParams{
			Src: localNet, Dst: opNet, Dir: SADirOut,
			Action: SPActionDiscard, Priority: 500, Role: PolicyRoleOperator,
		}); err != nil {
			t.Fatalf("InstallPolicy operator: %v", err)
		}

		// Populate VPP's SAD v5 dump for PROTECT enrichment (with live key bytes to prove zeroing).
		sadKey1 := makeSecretKey(0x88, 32)
		sadKey2 := makeSecretKey(0x99, 32)
		ch.saV5Replies = []*ipsec.IpsecSaV5Details{
			{
				Entry: ipsec_types.IpsecSadEntryV4{
					SadID:     VPPSADIDFirst,
					Spi:       0x1111,
					Protocol:  ipsec_types.IPSEC_API_PROTO_ESP,
					CryptoKey: ipsec_types.Key{Length: 32, Data: sadKey1},
					Flags:     ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL,
					Tunnel: tunnel_types.Tunnel{
						Src: ip_types.NewAddress(net.ParseIP("192.0.2.1").To4()),
						Dst: ip_types.NewAddress(net.ParseIP("198.51.100.2").To4()),
					},
				},
			},
			{
				Entry: ipsec_types.IpsecSadEntryV4{
					SadID:     VPPSADIDFirst + 1,
					Spi:       0x2222,
					Protocol:  ipsec_types.IPSEC_API_PROTO_ESP,
					CryptoKey: ipsec_types.Key{Length: 32, Data: sadKey2},
					Flags:     ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL | ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND,
					Tunnel: tunnel_types.Tunnel{
						Src: ip_types.NewAddress(net.ParseIP("198.51.100.2").To4()),
						Dst: ip_types.NewAddress(net.ParseIP("192.0.2.1").To4()),
					},
				},
			},
		}

		// Add foreign SPD 9 (unbound) with:
		//  - non-CIDR IP range (10.0.0.1-10.0.0.5) & non-exact port range (1000-2000)
		//  - RESOLVE action
		//  - PROTECT referencing absent sa_id 999
		ch.extraSPDs = map[uint32][]ipsec_types.IpsecSpdEntry{
			9: {
				{
					SpdID:              9,
					Priority:           -100,
					IsOutbound:         true,
					Policy:             ipsec_types.IPSEC_API_SPD_ACTION_BYPASS,
					Protocol:           17,
					LocalAddressStart:  ip_types.NewAddress(net.ParseIP("10.0.0.1").To4()),
					LocalAddressStop:   ip_types.NewAddress(net.ParseIP("10.0.0.5").To4()),
					RemoteAddressStart: ip_types.NewAddress(net.ParseIP("10.0.1.0").To4()),
					RemoteAddressStop:  ip_types.NewAddress(net.ParseIP("10.0.1.255").To4()),
					LocalPortStart:     1000,
					LocalPortStop:      2000,
					RemotePortStart:    0,
					RemotePortStop:     math.MaxUint16,
				},
				{
					SpdID:              9,
					Priority:           -200,
					IsOutbound:         false,
					Policy:             ipsec_types.IPSEC_API_SPD_ACTION_RESOLVE,
					Protocol:           vppAnyProtocol,
					LocalAddressStart:  ip_types.NewAddress(net.ParseIP("10.0.2.0").To4()),
					LocalAddressStop:   ip_types.NewAddress(net.ParseIP("10.0.2.255").To4()),
					RemoteAddressStart: ip_types.NewAddress(net.ParseIP("10.0.3.0").To4()),
					RemoteAddressStop:  ip_types.NewAddress(net.ParseIP("10.0.3.255").To4()),
					LocalPortStart:     0,
					LocalPortStop:      math.MaxUint16,
					RemotePortStart:    0,
					RemotePortStop:     math.MaxUint16,
				},
				{
					SpdID:              9,
					Priority:           -300,
					IsOutbound:         true,
					Policy:             ipsec_types.IPSEC_API_SPD_ACTION_PROTECT,
					SaID:               999, // absent from SAD
					Protocol:           vppAnyProtocol,
					LocalAddressStart:  ip_types.NewAddress(net.ParseIP("10.0.4.0").To4()),
					LocalAddressStop:   ip_types.NewAddress(net.ParseIP("10.0.4.255").To4()),
					RemoteAddressStart: ip_types.NewAddress(net.ParseIP("10.0.5.0").To4()),
					RemoteAddressStop:  ip_types.NewAddress(net.ParseIP("10.0.5.255").To4()),
					LocalPortStart:     0,
					LocalPortStop:      math.MaxUint16,
					RemotePortStart:    0,
					RemotePortStop:     math.MaxUint16,
				},
			},
		}

		// Inject non-zero union padding in one Ze IPv4 SPD entry to verify normalized lookup still joins spdMeta.
		for i := range ch.spdEntries {
			if ch.spdEntries[i].Policy == ipsec_types.IPSEC_API_SPD_ACTION_DISCARD {
				ch.spdEntries[i].LocalAddressStart.Un.XXX_UnionData[15] = 0xee
			}
		}

		policies, err := b.ListPolicies()
		if err != nil {
			t.Fatalf("ListPolicies: %v", err)
		}

		if !isAllZero(sadKey1) || !isAllZero(sadKey2) {
			t.Fatal("ListPolicies did not zero SAD enrichment key buffers")
		}

		// Expect: 4 IKE bypass + 1 outbound tunnel encap bypass + 2 child PROTECT + 1 operator DISCARD in Ze's SPD, plus 3 in SPD 9 = 11 entries.
		if len(policies) != 11 {
			t.Fatalf("len(policies) = %d, want 11", len(policies))
		}

		var sawChildOut, sawChildIn, sawOperator, sawEncapBypass, sawForeignRange, sawResolve, sawOrphanProtect bool
		ikeBypassCount := 0
		for i := range policies {
			p := &policies[i]
			switch {
			case p.Role == PolicyRoleChildSA && p.Dir == SADirOut:
				sawChildOut = true
				if p.Owner != "peer-a" || !p.OwnerKnown || p.ReqID != 42 || p.Priority != PriorityChildSA {
					t.Errorf("child out metadata = %+v", p)
				}
				if p.SPDName() != "wan0" || p.IfIndex != 7 || p.IfID != 0 {
					t.Errorf("child out SPD = %q ifIndex=%d ifID=%d", p.SPDName(), p.IfIndex, p.IfID)
				}
				if p.Src.String() != "10.10.0.0/24" || p.Dst.String() != "10.20.0.0/24" || p.UpperProto != 0 {
					t.Errorf("child out selector = %v -> %v proto=%d", p.Src, p.Dst, p.UpperProto)
				}
				if p.Mode != ModeTunnel || p.TunnelSrc.String() != "192.0.2.1" || p.TunnelDst.String() != "198.51.100.2" {
					t.Errorf("child out tunnel = mode:%d %v -> %v", p.Mode, p.TunnelSrc, p.TunnelDst)
				}
			case p.Role == PolicyRoleChildSA && p.Dir == SADirIn:
				sawChildIn = true
				// Inbound local/remote MUST be swapped back to packet src/dst (remote -> local).
				if p.Src.String() != "10.20.0.0/24" || p.Dst.String() != "10.10.0.0/24" {
					t.Errorf("child in selector = %v -> %v, want 10.20.0.0/24 -> 10.10.0.0/24", p.Src, p.Dst)
				}
				if p.UpperProto != 6 || p.SrcPort != ExactPortMatch(443) || !p.DstPort.IsAny() {
					t.Errorf("child in L4 = proto:%d sport:%+v dport:%+v", p.UpperProto, p.SrcPort, p.DstPort)
				}
				if p.Mode != ModeTunnel || p.TunnelSrc.String() != "198.51.100.2" || p.TunnelDst.String() != "192.0.2.1" {
					t.Errorf("child in tunnel = mode:%d %v -> %v", p.Mode, p.TunnelSrc, p.TunnelDst)
				}
			case p.Role == PolicyRoleOperator:
				sawOperator = true
				if p.OwnerKnown || p.Owner != "" || p.Action != SPActionDiscard || p.Priority != 500 || p.SPDName() != "wan0" {
					t.Errorf("operator entry = %+v", p)
				}
			case p.Role == PolicyRoleIKEBypass:
				ikeBypassCount++
				if p.OwnerKnown || p.SPDName() != "wan0" || p.Action != SPActionBypass {
					t.Errorf("ike bypass entry = %+v", p)
				}
			case p.Role == PolicyRoleTunnelEncapBypass:
				sawEncapBypass = true
				if p.OwnerKnown || p.SPDName() != "wan0" || p.Action != SPActionBypass || p.Dir != SADirOut || p.UpperProto != ProtoESP {
					t.Errorf("tunnel encap bypass entry = %+v", p)
				}
				if p.Src.String() != "192.0.2.1/32" || p.Dst.String() != "198.51.100.2/32" {
					t.Errorf("tunnel encap bypass selector = %v -> %v, want 192.0.2.1/32 -> 198.51.100.2/32", p.Src, p.Dst)
				}
			case p.SPDName() == "vpp-spd-9" && p.Action == SPActionBypass:
				sawForeignRange = true
				if p.IfIndex != 0 || p.OwnerKnown || p.Role != PolicyRoleUnspecified {
					t.Errorf("foreign range metadata = %+v", p)
				}
				if p.Src != nil || p.SrcRange != "10.0.0.1-10.0.0.5" || p.Dst.String() != "10.0.1.0/24" || p.DstRange != "" {
					t.Errorf("foreign range IPs = src:%v/%q dst:%v/%q", p.Src, p.SrcRange, p.Dst, p.DstRange)
				}
				if !p.SrcPort.IsAny() || p.SrcPortRange != "1000-2000" || !p.DstPort.IsAny() || p.DstPortRange != "" {
					t.Errorf("foreign range ports = sport:%+v/%q dport:%+v/%q", p.SrcPort, p.SrcPortRange, p.DstPort, p.DstPortRange)
				}
			case p.SPDName() == "vpp-spd-9" && p.Action == SPActionResolve:
				sawResolve = true
				if p.Dir != SADirIn || p.Src.String() != "10.0.3.0/24" || p.Dst.String() != "10.0.2.0/24" || p.Priority != 200 {
					t.Errorf("resolve entry = %+v", p)
				}
			case p.SPDName() == "vpp-spd-9" && p.Action == SPActionProtect:
				sawOrphanProtect = true
				if p.Mode != 0 || p.TunnelSrc != nil || p.TunnelDst != nil {
					t.Errorf("orphan protect should keep Mode=0 and nil tunnel endpoints, got %+v", p)
				}
			}
		}

		if !sawChildOut || !sawChildIn || !sawOperator || !sawEncapBypass || ikeBypassCount != 4 || !sawForeignRange || !sawResolve || !sawOrphanProtect {
			t.Fatalf("missing expected rows: childOut=%v childIn=%v op=%v encap=%v ike=%d range=%v resolve=%v orphan=%v",
				sawChildOut, sawChildIn, sawOperator, sawEncapBypass, ikeBypassCount, sawForeignRange, sawResolve, sawOrphanProtect)
		}

		// Restore padding before RemovePolicyParams so capturingChannel removes the exact entry,
		// then verify RemovePolicyParams cleans up b.spdMeta for that entry.
		for i := range ch.spdEntries {
			if ch.spdEntries[i].Policy == ipsec_types.IPSEC_API_SPD_ACTION_DISCARD {
				ch.spdEntries[i].LocalAddressStart.Un.XXX_UnionData[15] = 0
			}
		}
		if len(b.spdMeta) != 3 {
			t.Fatalf("len(b.spdMeta) before remove = %d, want 3", len(b.spdMeta))
		}
		if err := b.RemovePolicyParams(SPParams{
			Src: localNet, Dst: opNet, Dir: SADirOut,
			Action: SPActionDiscard, Priority: 500, Role: PolicyRoleOperator,
		}); err != nil {
			t.Fatalf("RemovePolicyParams operator: %v", err)
		}
		if len(b.spdMeta) != 2 {
			t.Fatalf("len(b.spdMeta) after operator remove = %d, want 2", len(b.spdMeta))
		}

		// Verify Close cleans up remaining spdMeta completely.
		if err := b.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		if len(b.spdMeta) != 0 {
			t.Fatalf("Close left %d entries in b.spdMeta", len(b.spdMeta))
		}
	})

	t.Run("SPDName precedence keeps XFRM semantics intact", func(t *testing.T) {
		if got := (&PolicyInfo{PerSocket: true, SPDLabel: "wan0"}).SPDName(); got != "socket" {
			t.Errorf("PerSocket SPDName = %q, want socket", got)
		}
		if got := (&PolicyInfo{SPDLabel: "wan0", IfID: 0}).SPDName(); got != "wan0" {
			t.Errorf("SPDLabel SPDName = %q, want wan0", got)
		}
		if got := (&PolicyInfo{IfID: 0}).SPDName(); got != "node" {
			t.Errorf("XFRM IfID=0 SPDName = %q, want node", got)
		}
		if got := (&PolicyInfo{IfID: 5, SPDInterface: "xfrm5"}).SPDName(); got != "xfrm5" {
			t.Errorf("XFRM SPDInterface SPDName = %q, want xfrm5", got)
		}
		if got := (&PolicyInfo{IfID: 5}).SPDName(); got != "if-id 5" {
			t.Errorf("XFRM unknown ifID SPDName = %q, want 'if-id 5'", got)
		}
	})

	t.Run("InstallPolicy refuses SPActionResolve cleanly", func(t *testing.T) {
		_, cidr, _ := net.ParseCIDR("10.0.0.0/24")
		b := &vppBackend{ch: &readbackTestChannel{}}
		err := b.InstallPolicy(SPParams{Src: cidr, Dst: cidr, Dir: SADirOut, Action: SPActionResolve})
		if !errors.Is(err, ErrNotSupported) {
			t.Fatalf("InstallPolicy(SPActionResolve) err = %v, want ErrNotSupported", err)
		}
	})

	t.Run("fails closed on malformed entries, API errors, nil channel, and generation change", func(t *testing.T) {
		baseEntry := func() ipsec_types.IpsecSpdEntry {
			return ipsec_types.IpsecSpdEntry{
				SpdID:              1,
				Priority:           -10,
				IsOutbound:         true,
				Policy:             ipsec_types.IPSEC_API_SPD_ACTION_BYPASS,
				Protocol:           vppAnyProtocol,
				LocalAddressStart:  ip_types.NewAddress(net.ParseIP("10.0.0.0").To4()),
				LocalAddressStop:   ip_types.NewAddress(net.ParseIP("10.0.0.255").To4()),
				RemoteAddressStart: ip_types.NewAddress(net.ParseIP("10.1.0.0").To4()),
				RemoteAddressStop:  ip_types.NewAddress(net.ParseIP("10.1.0.255").To4()),
				LocalPortStart:     0,
				LocalPortStop:      math.MaxUint16,
				RemotePortStart:    0,
				RemotePortStop:     math.MaxUint16,
			}
		}

		cases := []struct {
			name   string
			mutate func(*ipsec_types.IpsecSpdEntry)
		}{
			{
				name: "inverted IPv4 range",
				mutate: func(e *ipsec_types.IpsecSpdEntry) {
					e.LocalAddressStart = ip_types.NewAddress(net.ParseIP("10.0.0.10").To4())
					e.LocalAddressStop = ip_types.NewAddress(net.ParseIP("10.0.0.5").To4())
				},
			},
			{
				name: "mixed address family",
				mutate: func(e *ipsec_types.IpsecSpdEntry) {
					e.RemoteAddressStop = ip_types.NewAddress(net.ParseIP("2001:db8::1"))
				},
			},
			{
				name: "inverted port range",
				mutate: func(e *ipsec_types.IpsecSpdEntry) {
					e.LocalPortStart = 2000
					e.LocalPortStop = 1000
				},
			},
			{
				name: "unknown action",
				mutate: func(e *ipsec_types.IpsecSpdEntry) {
					e.Policy = ipsec_types.IpsecSpdAction(99)
				},
			},
		}
		for _, tc := range cases {
			e := baseEntry()
			tc.mutate(&e)
			ch := &readbackTestChannel{extraSPDs: map[uint32][]ipsec_types.IpsecSpdEntry{1: {e}}}
			b := &vppBackend{ch: ch}
			pols, err := b.ListPolicies()
			if !errors.Is(err, ErrVPPRead) || pols != nil {
				t.Errorf("%s: pols=%v err=%v, want nil and ErrVPPRead", tc.name, pols, err)
			}
		}

		// Nil channel.
		if pols, err := (&vppBackend{}).ListPolicies(); !errors.Is(err, ErrVPPRead) || pols != nil {
			t.Errorf("nil channel: pols=%v err=%v", pols, err)
		}

		// API dump errors for spds, sa, and spd dumps.
		for _, dumpMsg := range []api.Message{
			&ipsec.IpsecSpdsDump{},
			&ipsec.IpsecSaV5Dump{},
			&ipsec.IpsecSpdDump{},
		} {
			sentinel := errors.New("dump failed")
			ch := &readbackTestChannel{
				extraSPDs: map[uint32][]ipsec_types.IpsecSpdEntry{1: {baseEntry()}},
			}
			ch.dumpErr = map[string]error{dumpMsg.GetMessageName(): sentinel}
			pols, err := (&vppBackend{ch: ch}).ListPolicies()
			if !errors.Is(err, ErrVPPRead) || !errors.Is(err, sentinel) || pols != nil {
				t.Errorf("%s error: pols=%v err=%v", dumpMsg.GetMessageName(), pols, err)
			}
		}

		// Generation change mid-read.
		var gen uint64 = 5
		ch := &readbackTestChannel{
			extraSPDs: map[uint32][]ipsec_types.IpsecSpdEntry{1: {baseEntry()}},
			onDump:    func(api.Message) { gen = 6 },
		}
		b := &vppBackend{ch: ch, connGeneration: func() (uint64, error) { return gen, nil }}
		if pols, err := b.ListPolicies(); !errors.Is(err, ErrVPPRead) || pols != nil {
			t.Errorf("generation change: pols=%v err=%v", pols, err)
		}

		// Empty SPD list returns empty non-nil slice.
		bEmpty := &vppBackend{ch: &readbackTestChannel{}}
		pols, err := bEmpty.ListPolicies()
		if err != nil || pols == nil || len(pols) != 0 {
			t.Errorf("empty SPDs: pols=%#v err=%v", pols, err)
		}
	})
}

func TestVPPRangeToCIDRAndPortRangeBoundary(t *testing.T) {
	ipAddr := func(s string) ip_types.Address {
		ip := net.ParseIP(s)
		if v4 := ip.To4(); v4 != nil {
			return ip_types.NewAddress(v4)
		}
		return ip_types.NewAddress(ip.To16())
	}

	addrCases := []struct {
		name      string
		start     ip_types.Address
		stop      ip_types.Address
		wantCIDR  string
		wantRange string
		wantErr   bool
	}{
		{"v4 /0", ipAddr("0.0.0.0"), ipAddr("255.255.255.255"), "0.0.0.0/0", "", false},
		{"v4 /32", ipAddr("192.0.2.7"), ipAddr("192.0.2.7"), "192.0.2.7/32", "", false},
		{"v4 max /32", ipAddr("255.255.255.255"), ipAddr("255.255.255.255"), "255.255.255.255/32", "", false},
		{"v4 /31 aligned", ipAddr("10.0.0.2"), ipAddr("10.0.0.3"), "10.0.0.2/31", "", false},
		{"v4 /24", ipAddr("192.0.2.0"), ipAddr("192.0.2.255"), "192.0.2.0/24", "", false},
		{"v4 unaligned 2-host", ipAddr("10.0.0.1"), ipAddr("10.0.0.2"), "", "10.0.0.1-10.0.0.2", false},
		{"v4 non-cidr 5-host", ipAddr("10.0.0.1"), ipAddr("10.0.0.5"), "", "10.0.0.1-10.0.0.5", false},
		{"v4 non-power-of-two", ipAddr("10.0.0.0"), ipAddr("10.0.0.2"), "", "10.0.0.0-10.0.0.2", false},
		{"v4 inverted", ipAddr("10.0.0.5"), ipAddr("10.0.0.1"), "", "", true},
		{"v6 /0", ipAddr("::"), ipAddr("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"), "::/0", "", false},
		{"v6 /128", ipAddr("2001:db8::1"), ipAddr("2001:db8::1"), "2001:db8::1/128", "", false},
		{"v6 max /128", ipAddr("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"), ipAddr("ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"), "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff/128", "", false},
		{"v6 /64", ipAddr("2001:db8::"), ipAddr("2001:db8::ffff:ffff:ffff:ffff"), "2001:db8::/64", "", false},
		{"v6 /63", ipAddr("2001:db8::"), ipAddr("2001:db8:0:1:ffff:ffff:ffff:ffff"), "2001:db8::/63", "", false},
		{"v6 /120", ipAddr("2001:db8::"), ipAddr("2001:db8::ff"), "2001:db8::/120", "", false},
		{"v6 non-cidr low", ipAddr("2001:db8::1"), ipAddr("2001:db8::5"), "", "2001:db8::1-2001:db8::5", false},
		{"v6 non-cidr cross-64", ipAddr("2001:db8::"), ipAddr("2001:db8:0:1::"), "", "2001:db8::-2001:db8:0:1::", false},
		{"v6 inverted low", ipAddr("2001:db8::5"), ipAddr("2001:db8::1"), "", "", true},
		{"v6 inverted high", ipAddr("2001:db9::"), ipAddr("2001:db8::ffff"), "", "", true},
		{"mixed AF", ipAddr("10.0.0.1"), ipAddr("2001:db8::1"), "", "", true},
		{"unknown AF", ip_types.Address{Af: 99}, ipAddr("10.0.0.1"), "", "", true},
	}

	for _, tc := range addrCases {
		gotNet, gotRange, err := vppRangeToCIDR(tc.start, tc.stop)
		if tc.wantErr {
			if !errors.Is(err, ErrVPPRead) {
				t.Errorf("%s: err = %v, want ErrVPPRead", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: unexpected err = %v", tc.name, err)
			continue
		}
		if tc.wantCIDR != "" {
			if gotNet == nil || gotNet.String() != tc.wantCIDR || gotRange != "" {
				t.Errorf("%s: got (%v, %q), want (%s, \"\")", tc.name, gotNet, gotRange, tc.wantCIDR)
			}
		} else if gotNet != nil || gotRange != tc.wantRange {
			t.Errorf("%s: got (%v, %q), want (nil, %q)", tc.name, gotNet, gotRange, tc.wantRange)
		}
	}

	portCases := []struct {
		name      string
		start     uint16
		stop      uint16
		wantMatch PortMatch
		wantRange string
		wantErr   bool
	}{
		{"any 0..65535", 0, 65535, AnyPortMatch(), "", false},
		{"exact 0..0", 0, 0, ExactPortMatch(0), "", false},
		{"exact 4500..4500", 4500, 4500, ExactPortMatch(4500), "", false},
		{"exact 65535..65535", 65535, 65535, ExactPortMatch(65535), "", false},
		{"range 1000..2000", 1000, 2000, PortMatch{}, "1000-2000", false},
		{"range 0..65534", 0, 65534, PortMatch{}, "0-65534", false},
		{"range 1..65535", 1, 65535, PortMatch{}, "1-65535", false},
		{"inverted 2000..1000", 2000, 1000, PortMatch{}, "", true},
		{"inverted 1..0", 1, 0, PortMatch{}, "", true},
	}

	for _, tc := range portCases {
		gotMatch, gotRange, err := vppPortRangeToMatch(tc.start, tc.stop)
		if tc.wantErr {
			if !errors.Is(err, ErrVPPRead) {
				t.Errorf("%s: err = %v, want ErrVPPRead", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: unexpected err = %v", tc.name, err)
			continue
		}
		if gotMatch != tc.wantMatch || gotRange != tc.wantRange {
			t.Errorf("%s: got (%+v, %q), want (%+v, %q)", tc.name, gotMatch, gotRange, tc.wantMatch, tc.wantRange)
		}
	}

	// Verify spdIDs sorting order is deterministic when extraSPDs has multiple IDs.
	ch := &readbackTestChannel{
		extraSPDs: map[uint32][]ipsec_types.IpsecSpdEntry{
			20: {{
				SpdID: 20, IsOutbound: true, Policy: ipsec_types.IPSEC_API_SPD_ACTION_BYPASS, Protocol: vppAnyProtocol,
				LocalAddressStart: ipAddr("10.0.0.0"), LocalAddressStop: ipAddr("10.0.0.255"),
				RemoteAddressStart: ipAddr("10.0.0.0"), RemoteAddressStop: ipAddr("10.0.0.255"),
				LocalPortStart: 0, LocalPortStop: 65535, RemotePortStart: 0, RemotePortStop: 65535,
			}},
			3: {{
				SpdID: 3, IsOutbound: true, Policy: ipsec_types.IPSEC_API_SPD_ACTION_BYPASS, Protocol: vppAnyProtocol,
				LocalAddressStart: ipAddr("10.0.0.0"), LocalAddressStop: ipAddr("10.0.0.255"),
				RemoteAddressStart: ipAddr("10.0.0.0"), RemoteAddressStop: ipAddr("10.0.0.255"),
				LocalPortStart: 0, LocalPortStop: 65535, RemotePortStart: 0, RemotePortStop: 65535,
			}},
		},
	}
	pols, err := (&vppBackend{ch: ch}).ListPolicies()
	if err != nil {
		t.Fatalf("sorted SPDs ListPolicies: %v", err)
	}
	gotSPDs := []string{pols[0].SPDName(), pols[1].SPDName()}
	if !slices.Equal(gotSPDs, []string{"vpp-spd-3", "vpp-spd-20"}) {
		t.Fatalf("SPD order = %v, want [vpp-spd-3 vpp-spd-20]", gotSPDs)
	}
}

// VALIDATES: saInfoFromVPP and vppBackend.ListSAs decode
// IPSEC_API_SAD_FLAG_USE_ESN into SAInfo.ESN for both inbound and outbound VPP
// SAs while reporting ESN false when the flag is clear.
// PREVENTS: VPP readback losing ESN state on show vpn ipsec dataplane sa.
func TestVPPSAReadbackESNFlag(t *testing.T) {
	tun := tunnel_types.Tunnel{
		Src: ip_types.NewAddress(net.ParseIP("192.0.2.1").To4()),
		Dst: ip_types.NewAddress(net.ParseIP("198.51.100.2").To4()),
	}
	ch := &readbackTestChannel{
		saV5Replies: []*ipsec.IpsecSaV5Details{
			{
				Entry: ipsec_types.IpsecSadEntryV4{
					SadID:                1,
					Spi:                  0x6101,
					Protocol:             ipsec_types.IPSEC_API_PROTO_ESP,
					CryptoAlgorithm:      ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_256,
					CryptoKey:            ipsec_types.Key{Length: 32, Data: makeSecretKey(0x11, 32)},
					Flags:                ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND | ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL | ipsec_types.IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY | ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN,
					Tunnel:               tun,
					AntiReplayWindowSize: 64,
				},
				StatIndex: 0,
			},
			{
				Entry: ipsec_types.IpsecSadEntryV4{
					SadID:           2,
					Spi:             0x6102,
					Protocol:        ipsec_types.IPSEC_API_PROTO_ESP,
					CryptoAlgorithm: ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_256,
					CryptoKey:       ipsec_types.Key{Length: 32, Data: makeSecretKey(0x22, 32)},
					Flags:           ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL | ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN,
					Tunnel:          tun,
				},
				StatIndex: 1,
			},
			{
				Entry: ipsec_types.IpsecSadEntryV4{
					SadID:           3,
					Spi:             0x6103,
					Protocol:        ipsec_types.IPSEC_API_PROTO_ESP,
					CryptoAlgorithm: ipsec_types.IPSEC_API_CRYPTO_ALG_AES_GCM_256,
					CryptoKey:       ipsec_types.Key{Length: 32, Data: makeSecretKey(0x33, 32)},
					Flags:           ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL,
					Tunnel:          tun,
				},
				StatIndex: 2,
			},
		},
	}

	b := &vppBackend{
		ch:             ch,
		connGeneration: func() (uint64, error) { return 1, nil },
		readSACounters: func(_ *vppcomp.Connector, _ uint64) ([]vppcomp.CombinedCounter, error) {
			return make([]vppcomp.CombinedCounter, 3), nil
		},
	}
	sas, err := b.ListSAs(0)
	if err != nil {
		t.Fatalf("ListSAs(0): %v", err)
	}
	if len(sas) != 3 {
		t.Fatalf("len(sas) = %d, want 3", len(sas))
	}
	if !sas[0].ESN || sas[0].Dir != SADirIn {
		t.Errorf("inbound ESN SA: ESN=%v Dir=%d, want true and SADirIn", sas[0].ESN, sas[0].Dir)
	}
	if !sas[1].ESN || sas[1].Dir != SADirOut || sas[1].ReplayWindow != 0 {
		t.Errorf("outbound ESN SA: ESN=%v Dir=%d ReplayWindow=%d, want true, SADirOut, 0", sas[1].ESN, sas[1].Dir, sas[1].ReplayWindow)
	}
	if sas[2].ESN {
		t.Errorf("non-ESN SA: ESN=true, want false")
	}
}
