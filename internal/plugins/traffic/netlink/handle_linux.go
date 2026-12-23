// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- what the handle of a root says, and the one a refusal names
// Related: backend_linux.go -- writeOriginal and replaceRootFix, which ask here

//go:build linux

package trafficnetlink

import (
	"strings"

	"github.com/vishvananda/netlink"
)

// foreignRoot reports whether somebody else installed root: Ze gives its own the
// handle 1:0, and Linux gives 0 to one it made itself.
func foreignRoot(root netlink.Qdisc) bool {
	handle := root.Attrs().Handle
	return handle != 0 && handle != tcHandle(0)
}

// qdiscBelow answers one of qdiscs that hangs below root, which MUST have a handle,
// or nil when none does.
func qdiscBelow(root netlink.Qdisc, qdiscs []netlink.Qdisc) netlink.Qdisc {
	for _, qdisc := range qdiscs {
		parent := qdisc.Attrs().Parent
		if parent != netlink.HANDLE_ROOT && parent>>16 == root.Attrs().Handle>>16 {
			return qdisc
		}
	}
	return nil
}

// freeRootHandle answers a handle for a new root qdisc, as tc writes it, that none
// of qdiscs has. Linux refuses a new root when a root of another kind, or a qdisc
// below the root, has its handle (tc_modify_qdisc, net/sched/sch_api.c).
func freeRootHandle(qdiscs []netlink.Qdisc) string {
	used := make(map[uint32]bool, len(qdiscs))
	for _, qdisc := range qdiscs {
		used[qdisc.Attrs().Handle>>16] = true
	}
	major := uint32(2) // 1: is the handle of Ze's own root
	for used[major] {
		major++
	}
	return strings.TrimSuffix(formatTCHandle(major<<16), "0")
}
