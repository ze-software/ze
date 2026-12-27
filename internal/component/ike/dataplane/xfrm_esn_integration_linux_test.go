// VALIDATES: Linux XFRM installs and reads back 64-bit ESN Child SAs in both
// directions -- inbound (SADirIn, ReplayWin 64, ESN true) and outbound
// (SADirOut, ReplayWin 0, ESN true via netlink-xfrm-11) -- and keeps default
// non-ESN SAs (ESN false) unchanged across absence -> presence -> absence.
// PREVENTS: outbound ESN SA installation failing under Linux 6.10+
// XFRM_SA_DIR_OUT zero-replay-window enforcement or XFRM readback dropping the
// XFRM_STATE_ESN flag.
//
// Design: docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md -- Linux XFRM ESN install and readback
// RFC: standards/rfc/short/rfc4303.md -- Extended Sequence Numbers (Section 3.3.3)

//go:build linux

package dataplane

import (
	"net"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/test/userns"
)

// TestXFRMESNInstallAndReadback installs inbound and outbound ESN SAs plus
// non-ESN baseline SAs into a real kernel netns via xfrmBackend.InstallSA,
// verifies ListSAs(0) reports ESN and direction accurately on all four, and
// confirms RemoveSA deletes every state cleanly.
func TestXFRMESNInstallAndReadback(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	b := &xfrmBackend{}
	local := net.ParseIP("10.89.0.1")
	remote := net.ParseIP("10.89.0.2")

	const (
		esnInSPI     uint32 = 0x5e500001
		esnOutSPI    uint32 = 0x5e500002
		noESNInSPI   uint32 = 0x5e500003
		noESNOutSPI  uint32 = 0x5e500004
		esnTestReqID uint32 = 0x5e50
	)

	makeSA := func(spi uint32, src, dst net.IP, dir SADir, replayWin uint8, esn bool) SAParams {
		return SAParams{
			SPI:       spi,
			Src:       src,
			Dst:       dst,
			Dir:       dir,
			Proto:     ProtoESP,
			Mode:      ModeTunnel,
			ReqID:     esnTestReqID,
			ReplayWin: replayWin,
			EncAlgo:   "aes256",
			EncKey:    make([]byte, 32),
			AuthAlgo:  "sha256",
			AuthKey:   make([]byte, 32),
			ESN:       esn,
		}
	}

	cases := []struct {
		name    string
		params  SAParams
		wantESN bool
		wantDir SADir
		wantWin uint32
	}{
		{
			name:    "inbound ESN",
			params:  makeSA(esnInSPI, remote, local, SADirIn, 64, true),
			wantESN: true,
			wantDir: SADirIn,
			wantWin: 64,
		},
		{
			name:    "outbound ESN zero window",
			params:  makeSA(esnOutSPI, local, remote, SADirOut, 0, true),
			wantESN: true,
			wantDir: SADirOut,
			wantWin: 0,
		},
		{
			name:    "inbound default non-ESN",
			params:  makeSA(noESNInSPI, remote, local, SADirIn, 64, false),
			wantESN: false,
			wantDir: SADirIn,
			wantWin: 64,
		},
		{
			name:    "outbound default non-ESN",
			params:  makeSA(noESNOutSPI, local, remote, SADirOut, 0, false),
			wantESN: false,
			wantDir: SADirOut,
			wantWin: 0,
		},
	}

	for _, tc := range cases {
		if existing := findSA(t, b, tc.params.SPI); existing != nil {
			t.Fatalf("%s: SPI %#x already present before install: %+v", tc.name, tc.params.SPI, existing)
		}
		if err := b.InstallSA(tc.params); err != nil {
			t.Fatalf("%s: InstallSA spi=%#x: %v", tc.name, tc.params.SPI, err)
		}
		t.Cleanup(func() { _ = b.RemoveSA(tc.params.SPI, tc.params.Dst, ProtoESP) })
	}

	for _, tc := range cases {
		got := findSA(t, b, tc.params.SPI)
		if got == nil {
			t.Fatalf("%s: SPI %#x missing from ListSAs(0)", tc.name, tc.params.SPI)
		}
		if got.ESN != tc.wantESN {
			t.Errorf("%s: ESN = %v, want %v", tc.name, got.ESN, tc.wantESN)
		}
		if got.ReplayWindow != tc.wantWin {
			t.Errorf("%s: ReplayWindow = %d, want %d", tc.name, got.ReplayWindow, tc.wantWin)
		}
		if got.Dir != tc.wantDir {
			var name unix.Utsname
			release := "unknown"
			if unix.Uname(&name) == nil {
				release = unix.ByteSliceToString(name.Release[:])
			}
			t.Errorf("%s: Dir = %d, want %d (kernel %s; XFRMA_SA_DIR requires Linux 6.10+)", tc.name, got.Dir, tc.wantDir, release)
		}
	}

	for _, tc := range cases {
		if err := b.RemoveSA(tc.params.SPI, tc.params.Dst, ProtoESP); err != nil {
			t.Fatalf("%s: RemoveSA spi=%#x: %v", tc.name, tc.params.SPI, err)
		}
		if got := findSA(t, b, tc.params.SPI); got != nil {
			t.Errorf("%s: SPI %#x still present after RemoveSA: %+v", tc.name, tc.params.SPI, got)
		}
	}
}
