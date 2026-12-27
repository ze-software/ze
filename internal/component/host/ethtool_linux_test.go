//go:build linux

package host

import (
	"errors"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/unix"
)

// VALIDATES: ifreqEthtool struct layout matches the kernel's
// `struct ifreq` on 64-bit Linux (amd64/arm64/other lp64). The
// kernel reads 40 bytes at the ETHTOOL ioctl; any smaller struct
// causes it to read into adjacent stack memory (undefined behavior).
// PREVENTS: a future refactor shrinking the padding or dropping
// the uintptr alignment anchor without noticing that the kernel
// ABI broke.
func TestIfreqEthtoolSize(t *testing.T) {
	const want = 40 // kernel struct ifreq on 64-bit Linux: IFNAMSIZ(16) + ifru union(24)
	if got := unsafe.Sizeof(ifreqEthtool{}); got != want {
		t.Fatalf("unsafe.Sizeof(ifreqEthtool{}) = %d, want %d — SIOCETHTOOL copy_from_user reads past struct end", got, want)
	}
	// Also guard the offset of `data` — the kernel reads a pointer at
	// offset 16 of struct ifreq (first byte of the union).
	var ifr ifreqEthtool
	offset := unsafe.Offsetof(ifr.data)
	if offset != 16 {
		t.Fatalf("unsafe.Offsetof(ifr.data) = %d, want 16 — kernel reads pointer at offset 16", offset)
	}
}

// VALIDATES: R-5, AC-9, AC-10, AC-11 -- ETHTOOL_GCHANNELS computes per-direction
// bounds as max(dir, combined) rather than summing them, treats 0/0/0 as
// unreadable, rejects empty or >= IFNAMSIZ interface names before any ioctl,
// and preserves kernel errno on live ioctls.
// PREVENTS: summing max_rx + max_combined on ice-style drivers (doubling the
// queue cap), passing oversized interface names into ifreq, or losing EOPNOTSUPP
// / ENODEV errnos.
func TestDetectNICChannelBounds(t *testing.T) {
	if got := unsafe.Sizeof(ethtoolChannels{}); got != 36 {
		t.Fatalf("unsafe.Sizeof(ethtoolChannels{}) = %d, want 36 (struct ethtool_channels)", got)
	}

	t.Run("channelBoundsFromRaw math", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			raw  ethtoolChannels
			want NICChannelBounds
			ok   bool
		}{
			{
				name: "combined-only driver",
				raw:  ethtoolChannels{maxRx: 0, maxTx: 0, maxCombined: 8},
				want: NICChannelBounds{MaxRx: 8, MaxTx: 8},
				ok:   true,
			},
			{
				name: "separate rx/tx dominate combined",
				raw:  ethtoolChannels{maxRx: 4, maxTx: 8, maxCombined: 2},
				want: NICChannelBounds{MaxRx: 4, MaxTx: 8},
				ok:   true,
			},
			{
				name: "max not sum when both populated",
				raw:  ethtoolChannels{maxRx: 4, maxTx: 4, maxCombined: 8},
				want: NICChannelBounds{MaxRx: 8, MaxTx: 8},
				ok:   true,
			},
			{
				name: "all zeros unreadable",
				raw:  ethtoolChannels{},
				want: NICChannelBounds{},
				ok:   false,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				got, ok := channelBoundsFromRaw(tc.raw)
				if ok != tc.ok {
					t.Fatalf("channelBoundsFromRaw(%+v) ok = %v, want %v", tc.raw, ok, tc.ok)
				}
				if got != tc.want {
					t.Fatalf("channelBoundsFromRaw(%+v) = %+v, want %+v", tc.raw, got, tc.want)
				}
			})
		}
	})

	t.Run("invalid interface names rejected before ioctl", func(t *testing.T) {
		tooLong := strings.Repeat("a", unix.IFNAMSIZ)
		for _, tc := range []struct {
			name   string
			ifname string
			want   syscall.Errno
		}{
			{name: "empty", ifname: "", want: unix.EINVAL},
			{name: "at IFNAMSIZ", ifname: tooLong, want: unix.ENAMETOOLONG},
		} {
			t.Run(tc.name, func(t *testing.T) {
				// fd = -1 proves ethtoolIoctlErrno never issues SYS_IOCTL (which would return EBADF).
				err := ethtoolIoctlErrno(-1, tc.ifname, nil)
				if !errors.Is(err, tc.want) {
					t.Fatalf("ethtoolIoctlErrno(-1, %q) = %v, want %v", tc.ifname, err, tc.want)
				}
				if _, err := DetectNICChannelBounds(tc.ifname); !errors.Is(err, tc.want) {
					t.Fatalf("DetectNICChannelBounds(%q) = %v, want %v", tc.ifname, err, tc.want)
				}
			})
		}
	})

	t.Run("live ioctl errno propagation", func(t *testing.T) {
		// An absent interface returns ENODEV from the kernel without panicking.
		if _, err := DetectNICChannelBounds("ze_no_such_nic0"); err == nil {
			t.Fatal("DetectNICChannelBounds(ze_no_such_nic0) = nil, want ENODEV error")
		} else if errno, ok := errors.AsType[syscall.Errno](err); !ok || errno == 0 {
			t.Errorf("DetectNICChannelBounds(ze_no_such_nic0) err = %v, want wrapped non-zero syscall.Errno", err)
		}

		// Loopback typically returns EOPNOTSUPP (or EPERM if restricted); in all
		// cases it must not panic and any error must wrap a real syscall.Errno.
		if _, err := DetectNICChannelBounds("lo"); err != nil {
			if errno, ok := errors.AsType[syscall.Errno](err); !ok || errno == 0 {
				t.Errorf("DetectNICChannelBounds(lo) err = %v, want wrapped non-zero syscall.Errno", err)
			}
		}
	})
}
