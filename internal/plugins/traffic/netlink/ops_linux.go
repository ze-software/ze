// Design: docs/architecture/traffic/tc-original-qdisc-restore.md -- traffic control original-qdisc restore
// Related: backend_linux.go -- kernel traffic control backend using this operation seam

//go:build linux

package trafficnetlink

import "github.com/vishvananda/netlink"

type tcOps interface {
	linkByName(name string) (netlink.Link, error)
	linkByIndex(index int) (netlink.Link, error)
	linkList() ([]netlink.Link, error)
	qdiscList(link netlink.Link) ([]netlink.Qdisc, error)
	qdiscReplace(qdisc netlink.Qdisc) error
	// qdiscAdd adds a qdisc without disturbing one already there. Used for the
	// shared clsact hook at ffff:, whose object the mirror and sampling paths
	// also attach filters to: replacing it would drop theirs.
	qdiscAdd(qdisc netlink.Qdisc) error
	// qdiscDel removes a root that Linux would otherwise change in place, or
	// restores the kernel's own root by deleting Ze's.
	qdiscDel(qdisc netlink.Qdisc) error
	classList(link netlink.Link, parent uint32) ([]netlink.Class, error)
	classAdd(class netlink.Class) error
	filterList(link netlink.Link, parent uint32) ([]netlink.Filter, error)
	filterAdd(filter netlink.Filter) error
	// filterDel removes one filter. Used to clear the ingress policer's own
	// priority on session teardown, which is how a shared hook is released.
	filterDel(filter netlink.Filter) error
}

type netlinkOps struct{}

func (netlinkOps) linkByName(name string) (netlink.Link, error) { return netlink.LinkByName(name) }
func (netlinkOps) linkByIndex(index int) (netlink.Link, error)  { return netlink.LinkByIndex(index) }
func (netlinkOps) linkList() ([]netlink.Link, error)            { return netlink.LinkList() }
func (netlinkOps) qdiscList(link netlink.Link) ([]netlink.Qdisc, error) {
	return netlink.QdiscList(link)
}
func (netlinkOps) qdiscReplace(qdisc netlink.Qdisc) error { return netlink.QdiscReplace(qdisc) }
func (netlinkOps) qdiscDel(qdisc netlink.Qdisc) error     { return netlink.QdiscDel(qdisc) }
func (netlinkOps) qdiscAdd(qdisc netlink.Qdisc) error     { return netlink.QdiscAdd(qdisc) }
func (netlinkOps) classList(link netlink.Link, parent uint32) ([]netlink.Class, error) {
	return netlink.ClassList(link, parent)
}
func (netlinkOps) classAdd(class netlink.Class) error { return netlink.ClassAdd(class) }
func (netlinkOps) filterList(link netlink.Link, parent uint32) ([]netlink.Filter, error) {
	return netlink.FilterList(link, parent)
}
func (netlinkOps) filterAdd(filter netlink.Filter) error { return netlink.FilterAdd(filter) }
func (netlinkOps) filterDel(filter netlink.Filter) error { return netlink.FilterDel(filter) }
