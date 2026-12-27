// Design: docs/architecture/host/inventory.md -- hardware inventory detection

//go:build linux

package host

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// ifreqEthtool mirrors the kernel's `struct ifreq` used with SIOCETHTOOL.
// Layout on amd64 (matches sizeofIfreq = 40 bytes; kernel does
// copy_from_user(ifr, user, sizeof(struct ifreq))):
//
//	offset  0..15  name       IFNAMSIZ-byte NUL-padded interface name
//	offset 16..23  data       pointer to the ETHTOOL request struct
//	offset 24..39  _          padding so the total size matches the
//	                          kernel's ifr_ifru union (24 bytes on 64-bit)
//
// The `data` field being a uintptr gives the struct 8-byte alignment,
// guaranteeing `data` itself is aligned. Because the Go garbage collector
// does not trace pointers stored in uintptr fields, ethtoolIoctl calls
// runtime.KeepAlive on both `data` and `&ifr` immediately after unix.Syscall.
type ifreqEthtool struct {
	name [unix.IFNAMSIZ]byte
	data uintptr
	_    [16]byte
}

// ringparam is `struct ethtool_ringparam` from <linux/ethtool.h>.
// Cmd = ETHTOOL_GRINGPARAM (0x10) on request; kernel fills the rest.
type ringparam struct {
	cmd               uint32
	rxMaxPending      uint32
	rxMiniMaxPending  uint32
	rxJumboMaxPending uint32
	txMaxPending      uint32
	rxPending         uint32
	rxMiniPending     uint32
	rxJumboPending    uint32
	txPending         uint32
}

const (
	ethtoolGDrvinfo   = 0x00000003
	ethtoolGRingparam = 0x00000010
	ethtoolSRingparam = 0x00000011
	ethtoolGChannels  = 0x0000003c
)

// ethtoolChannels mirrors `struct ethtool_channels` from <linux/ethtool.h>.
// Cmd = ETHTOOL_GCHANNELS (0x3c) on request; the kernel fills the rest.
type ethtoolChannels struct {
	cmd           uint32
	maxRx         uint32
	maxTx         uint32
	maxOther      uint32
	maxCombined   uint32
	rxCount       uint32
	txCount       uint32
	otherCount    uint32
	combinedCount uint32
}

var errChannelBoundsUnreadable = errors.New("driver reports zero receive and transmit channels")

// enrichNICEthtool populates FirmwareVersion, RingRx, RingTx via the
// ETHTOOL ioctl. Best-effort: missing driver support or permission
// issues leave the fields at zero value. Never returns an error.
func enrichNICEthtool(nic *NICInfo) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		return
	}
	defer func() { _ = unix.Close(fd) }()

	if fw, ok := ethtoolDrvinfoFW(fd, nic.Name); ok {
		nic.FirmwareVersion = fw
	}
	if rx, tx, ok := ethtoolRingparam(fd, nic.Name); ok {
		nic.RingRx = rx
		nic.RingTx = tx
	}
}

// ethtoolDrvinfoFW issues ETHTOOL_GDRVINFO and returns the trimmed
// firmware-version string. The second return is false when the ioctl
// fails (driver doesn't implement it, or permission denied).
func ethtoolDrvinfoFW(fd int, ifname string) (string, bool) {
	var drv unix.EthtoolDrvinfo
	drv.Cmd = ethtoolGDrvinfo
	if !ethtoolIoctl(fd, ifname, unsafe.Pointer(&drv)) { //nolint:gosec // ETHTOOL ioctl requires raw struct pointer
		return "", false
	}
	return trimCString(drv.Fw_version[:]), true
}

// ethtoolRingparam issues ETHTOOL_GRINGPARAM and returns the current
// rx_pending and tx_pending values (actual configured ring sizes).
func ethtoolRingparam(fd int, ifname string) (rx, tx int, ok bool) {
	var r ringparam
	r.cmd = ethtoolGRingparam
	if !ethtoolIoctl(fd, ifname, unsafe.Pointer(&r)) { //nolint:gosec // ETHTOOL ioctl requires raw struct pointer
		return 0, 0, false
	}
	return int(r.rxPending), int(r.txPending), true
}

// ethtoolIoctl is the lowest-level wrapper: build an ifreq with the
// ETHTOOL data pointer and fire SIOCETHTOOL via unix.Syscall. Returns
// false on any error or errno.
func ethtoolIoctl(fd int, ifname string, data unsafe.Pointer) bool {
	return ethtoolIoctlErrno(fd, ifname, data) == nil
}

// ethtoolIoctlErrno validates ifname against IFNAMSIZ, builds an ifreq with the
// ETHTOOL data pointer, and fires SIOCETHTOOL via unix.Syscall, returning the
// raw kernel errno (or an interface-name validation error) so callers preserve
// EOPNOTSUPP, ENODEV, and EPERM.
//
// Because ifr.data stores a uintptr invisible to the Go GC, both data and &ifr
// are kept alive explicitly via runtime.KeepAlive until unix.Syscall returns.
func ethtoolIoctlErrno(fd int, ifname string, data unsafe.Pointer) error {
	if ifname == "" {
		return fmt.Errorf("empty interface name: %w", unix.EINVAL)
	}
	if len(ifname) >= unix.IFNAMSIZ {
		return fmt.Errorf("interface name %q exceeds %d bytes: %w", ifname, unix.IFNAMSIZ-1, unix.ENAMETOOLONG)
	}
	var ifr ifreqEthtool
	copy(ifr.name[:], ifname)
	ifr.data = uintptr(data)
	_, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), uintptr(unix.SIOCETHTOOL), uintptr(unsafe.Pointer(&ifr))) //nolint:gosec // SIOCETHTOOL requires raw ifreq pointer
	runtime.KeepAlive(data)
	runtime.KeepAlive(&ifr)
	if errno != 0 {
		return errno
	}
	return nil
}

// trimCString returns the Go string up to the first NUL byte in the
// C-style fixed-length buffer common in kernel ioctl responses.
func trimCString(b []byte) string {
	for i, c := range b {
		if c == 0 {
			return string(b[:i])
		}
	}
	return strings.TrimSpace(string(b))
}

// openEthtoolSocket opens an AF_INET DGRAM socket for ethtool ioctls.
func openEthtoolSocket() (int, error) {
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		return -1, fmt.Errorf("ethtool socket: %w", err)
	}
	return fd, nil
}

// closeEthtoolSocket closes an ethtool socket. Close errors on sockets
// are non-actionable so the error is intentionally not propagated.
func closeEthtoolSocket(fd int) {
	unix.Close(fd) //nolint:errcheck // socket close error is non-actionable
}

// getEthtoolRingParam reads the current ring parameters for the named interface.
func getEthtoolRingParam(fd int, ifname string) (ringparam, error) {
	var r ringparam
	r.cmd = ethtoolGRingparam
	if !ethtoolIoctl(fd, ifname, unsafe.Pointer(&r)) { //nolint:gosec // ETHTOOL ioctl requires raw struct pointer
		return r, fmt.Errorf("ETHTOOL_GRINGPARAM failed for %s", ifname)
	}
	return r, nil
}

// setEthtoolRingParam writes ring parameters for the named interface.
func setEthtoolRingParam(fd int, ifname string, r ringparam) error {
	r.cmd = ethtoolSRingparam
	if !ethtoolIoctl(fd, ifname, unsafe.Pointer(&r)) { //nolint:gosec // ETHTOOL ioctl requires raw struct pointer
		runtime.KeepAlive(&r)
		return fmt.Errorf("ETHTOOL_SRINGPARAM failed for %s", ifname)
	}
	runtime.KeepAlive(&r)
	return nil
}

// channelBoundsFromRaw computes effective per-direction channel maxima from a
// kernel ethtool_channels reply. Drivers such as virtio_net, ixgbe, i40e, and
// mlx5_core populate max_combined with max_rx=0 and max_tx=0, while drivers
// such as ice populate both; each direction's ceiling is max(dir, combined),
// never the sum. A zero result on both directions means unreadable.
func channelBoundsFromRaw(raw ethtoolChannels) (NICChannelBounds, bool) {
	rxRaw := max(raw.maxRx, raw.maxCombined)
	txRaw := max(raw.maxTx, raw.maxCombined)
	if uint64(rxRaw) > math.MaxInt {
		return NICChannelBounds{}, false
	}
	if uint64(txRaw) > math.MaxInt {
		return NICChannelBounds{}, false
	}
	bounds := NICChannelBounds{
		MaxRx: int(rxRaw),
		MaxTx: int(txRaw),
	}
	if bounds.MaxRx == 0 {
		if bounds.MaxTx == 0 {
			return NICChannelBounds{}, false
		}
	}
	return bounds, true
}

// DetectNICChannelBounds queries ETHTOOL_GCHANNELS for ifname and returns its
// maximum receive and transmit queue counts. Kernel errnos such as EOPNOTSUPP,
// ENODEV, and EPERM are preserved in the returned error chain.
func DetectNICChannelBounds(ifname string) (NICChannelBounds, error) {
	if ifname == "" {
		return NICChannelBounds{}, fmt.Errorf("ETHTOOL_GCHANNELS: empty interface name: %w", unix.EINVAL)
	}
	if len(ifname) >= unix.IFNAMSIZ {
		return NICChannelBounds{}, fmt.Errorf("ETHTOOL_GCHANNELS for %q: interface name exceeds %d bytes: %w", ifname, unix.IFNAMSIZ-1, unix.ENAMETOOLONG)
	}
	fd, err := openEthtoolSocket()
	if err != nil {
		return NICChannelBounds{}, err
	}
	defer closeEthtoolSocket(fd)

	var ch ethtoolChannels
	ch.cmd = ethtoolGChannels
	if err := ethtoolIoctlErrno(fd, ifname, unsafe.Pointer(&ch)); err != nil { //nolint:gosec // ETHTOOL ioctl requires raw struct pointer
		return NICChannelBounds{}, fmt.Errorf("ETHTOOL_GCHANNELS for %s: %w", ifname, err)
	}
	bounds, ok := channelBoundsFromRaw(ch)
	if !ok {
		return NICChannelBounds{}, fmt.Errorf("ETHTOOL_GCHANNELS for %s: %w", ifname, errChannelBoundsUnreadable)
	}
	return bounds, nil
}
