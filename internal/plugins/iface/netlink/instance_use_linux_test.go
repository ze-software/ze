//go:build linux

// Design: docs/features/interfaces.md -- Bus Topics: the address events of the network instances
// Related: instance_use_linux.go -- linkWatch
// Related: monitor_linux.go -- seedLinkNames, linkMessageLost, run

package ifacenetlink

import (
	"errors"
	"slices"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/vrfnet"
)

// VALIDATES: the monitor says that it watches the links only after a complete list of them,
// and after it marked an instance that an earlier run left. It takes that back when it
// stops and when it can have missed a message, and never says it again.
// PREVENTS: a reader that is told "no instance", with no request to the kernel, while the
// router has one.
//
// MUTATION: call begin before the loop of seedLinkNames, or after a list that failed. Take
// lose out of linkMessageLost, out of run, or out of the recover of safeHandleLinkUpdate.
// Take the test of lost out of begin.
func TestMonitorSaysThatItWatches(t *testing.T) {
	left := []netlink.Link{vrfDevice(redIndex, "red", 1001, vrfnet.OwnedAliasPrefix+"red")}
	for _, tc := range []struct {
		name  string
		links []netlink.Link
		err   error
		after func(m *monitor)
		want  []string
	}{
		{name: "an instance of an earlier run", links: left, want: []string{"mark", "watch"}},
		{name: "no instance", want: []string{"watch"}},
		{name: "no complete list", err: netlink.ErrDumpInterrupted},
		{name: "the link subscription ends", after: runWithClosedLinks, want: []string{"watch", "withdraw"}},
		{name: "a message is lost, then the end", after: func(m *monitor) {
			m.linkMessageLost(errors.New("no buffer space available"))
			runWithClosedLinks(m)
			m.seedLinkNames()
		}, want: []string{"watch", "withdraw"}},
		{name: "a message that is not handled", after: func(m *monitor) {
			m.safeHandleLinkUpdate(netlink.LinkUpdate{}) // It has no link, which panics.
		}, want: []string{"watch", "withdraw"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var said []string
			m, _ := newTestMonitor()
			m.use = instanceUse{
				inUse: func() bool { return false },
				mark:  func() { said = append(said, "mark") },
				watch: func() func() {
					said = append(said, "watch")
					return func() { said = append(said, "withdraw") }
				},
			}
			m.listLinks = func() ([]netlink.Link, error) { return tc.links, tc.err }
			m.seedLinkNames()
			if tc.after != nil {
				tc.after(m)
			}
			if !slices.Equal(said, tc.want) {
				t.Errorf("said %q, want %q", said, tc.want)
			}
		})
	}
}

// runWithClosedLinks runs the monitor to its end, which a closed link subscription is.
func runWithClosedLinks(m *monitor) {
	links := make(chan netlink.LinkUpdate)
	close(links)
	m.run(links, make(chan netlink.AddrUpdate), make(chan netlink.NeighUpdate))
}
