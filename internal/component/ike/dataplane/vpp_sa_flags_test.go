// VALIDATES: vppSAFlags sets USE_ANTI_REPLAY exactly when the SA carries a window, so
// the inbound SA keeps the check and the outbound SA, which carries none, sets no flag.
// PREVENTS: a flag on the sending SA standing in for a check VPP performs anyway: VPP
// v26.06 refuses a cycled sequence counter on every outbound SA (esp_seq_advance).

//go:build ze_vpp

package dataplane

import (
	"testing"

	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
)

// TestVPPSAFlagsAntiReplayPerDirection proves the anti-replay flag follows the window.
// Method: derive the flags for each direction with and without a window.
func TestVPPSAFlagsAntiReplayPerDirection(t *testing.T) {
	cases := []struct {
		name   string
		dir    SADir
		window uint8
		want   bool
	}{
		{"outbound without a window", SADirOut, 0, false},
		// The window, not the direction, decides: a direction test in its place
		// would pass the three other cases and fail this one.
		{"outbound with a window", SADirOut, 64, true},
		{"inbound with a window", SADirIn, 64, true},
		{"inbound without a window", SADirIn, 0, false},
	}
	for _, tc := range cases {
		p := testSAParams()
		p.Dir, p.ReplayWin = tc.dir, tc.window
		got := vppSAFlags(p)&ipsec_types.IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY != 0
		if got != tc.want {
			t.Errorf("%s: USE_ANTI_REPLAY = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// VALIDATES: vppSAFlags and vppBackend.InstallSA set IPSEC_API_SAD_FLAG_USE_ESN
// on IpsecSadEntryAddDelV3 for both inbound (with USE_ANTI_REPLAY) and outbound
// (without USE_ANTI_REPLAY) SAs when SAParams.ESN is true, and leave it clear
// when SAParams.ESN is false (RFC 4303 Section 3.3.3).
// PREVENTS: VPP programming 32-bit sequence numbers for a negotiated ESN Child
// SA or coupling USE_ESN to USE_ANTI_REPLAY on outbound SAs.
func TestVPPSAEntryESNFlag(t *testing.T) {
	cases := []struct {
		name           string
		spi            uint32
		dir            SADir
		replayWin      uint8
		esn            bool
		wantESN        bool
		wantAntiReplay bool
		wantInbound    bool
	}{
		{"inbound ESN enabled", 0x5001, SADirIn, 64, true, true, true, true},
		{"outbound ESN enabled without anti-replay", 0x5002, SADirOut, 0, true, true, false, false},
		{"inbound ESN disabled", 0x5003, SADirIn, 64, false, false, true, true},
		{"outbound ESN disabled", 0x5004, SADirOut, 0, false, false, false, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ch := &capturingChannel{}
			b := &vppBackend{ch: ch}
			p := testSAParams()
			p.SPI = tc.spi
			p.Dir = tc.dir
			p.ReplayWin = tc.replayWin
			p.ESN = tc.esn

			if got := vppSAFlags(p)&ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN != 0; got != tc.wantESN {
				t.Errorf("vppSAFlags USE_ESN = %v, want %v", got, tc.wantESN)
			}
			if err := b.InstallSA(p); err != nil {
				t.Fatalf("InstallSA: %v", err)
			}
			if len(ch.sent) != 1 {
				t.Fatalf("sent %d messages, want 1", len(ch.sent))
			}
			req, ok := ch.sent[0].(*ipsec.IpsecSadEntryAddDelV3)
			if !ok {
				t.Fatalf("sent %T, want *ipsec.IpsecSadEntryAddDelV3", ch.sent[0])
			}
			flags := req.Entry.Flags
			if got := flags&ipsec_types.IPSEC_API_SAD_FLAG_USE_ESN != 0; got != tc.wantESN {
				t.Errorf("IpsecSadEntryAddDelV3 USE_ESN = %v, want %v (flags=%v)", got, tc.wantESN, flags)
			}
			if got := flags&ipsec_types.IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY != 0; got != tc.wantAntiReplay {
				t.Errorf("IpsecSadEntryAddDelV3 USE_ANTI_REPLAY = %v, want %v (flags=%v)", got, tc.wantAntiReplay, flags)
			}
			if got := flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND != 0; got != tc.wantInbound {
				t.Errorf("IpsecSadEntryAddDelV3 IS_INBOUND = %v, want %v (flags=%v)", got, tc.wantInbound, flags)
			}
		})
	}
}
