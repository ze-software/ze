// Design: docs/architecture/policyroute/policy-routing.md -- the l3mdev and local rules
// Related: command_linux.go -- DeleteCommand

package iprule

import (
	"net"
	"testing"

	"github.com/vishvananda/netlink"
	"golang.org/x/sys/unix"
)

// VALIDATES: the command names each selector the rule has, so that it deletes that rule
// and not one beside it. A rule that no command can name exactly has none.
// PREVENTS: an operator who runs the command of an error and loses another rule, and an
// interface name that a shell runs as a command.
//
// MUTATION: take any one selector out of appendSelectors, or any one test out of
// DeleteCommand.
func TestDeleteCommand(t *testing.T) {
	_, network, err := net.ParseCIDR("192.0.2.0/24")
	if err != nil {
		t.Fatal(err)
	}
	mask := uint32(0xffff)
	for _, tc := range []struct {
		name   string
		change func(*Installed)
		want   string
	}{
		{"a bare rule", func(*Installed) {}, "ip rule del priority 1001 protocol 253 lookup 255"},
		{"no protocol", func(r *Installed) { r.Protocol = 0 }, "ip rule del priority 1001 lookup 255"},
		{"IPv6 and l3mdev", func(r *Installed) { r.Family = unix.AF_INET6; r.L3mdev = true }, "ip -6 rule del priority 1001 protocol 253 l3mdev"},
		{"the packet", func(r *Installed) {
			r.Invert, r.Src, r.Dst, r.Tos, r.Mark, r.Mask = true, network, network, 0x10, 0x2a, &mask
		}, "ip rule del priority 1001 not from 192.0.2.0/24 to 192.0.2.0/24 tos 0x10 fwmark 0x0000002a/0x0000ffff protocol 253 lookup 255"},
		{"the interfaces and the tunnel", func(r *Installed) {
			r.IifName, r.OifName, r.TunID = "eth0.7", "eth1", 9
		}, "ip rule del priority 1001 iif eth0.7 oif eth1 tun_id 9 protocol 253 lookup 255"},
		{"the ports and the user", func(r *Installed) {
			r.UIDRange = netlink.NewRuleUIDRange(1, 2)
			r.IPProto, r.Sport, r.Dport = 6, netlink.NewRulePortRange(3, 4), netlink.NewRulePortRange(5, 6)
		}, "ip rule del priority 1001 uidrange 1-2 ipproto 6 sport 3-4 dport 5-6 protocol 253 lookup 255"},
		{"the suppressed routes", func(r *Installed) {
			r.SuppressPrefixlen, r.SuppressIfgroup = 0, 1
		}, "ip rule del priority 1001 suppress_prefixlength 0 suppress_ifgroup 1 protocol 253 lookup 255"},
		{"an attribute that is not known", func(r *Installed) { r.Unread = true }, ""},
		{"a route realm", func(r *Installed) { r.Flow = 1 }, ""},
		{"another action", func(r *Installed) { r.Type = unix.FR_ACT_UNREACHABLE }, ""},
		{"an input interface for a shell", func(r *Installed) { r.IifName = "a;reboot" }, ""},
		{"an output interface for a shell", func(r *Installed) { r.OifName = "$(id)" }, ""},
	} {
		rule := Installed{Rule: *netlink.NewRule()}
		rule.Family, rule.Priority, rule.Table = unix.AF_INET, 1001, unix.RT_TABLE_LOCAL
		rule.Type, rule.Protocol = unix.FR_ACT_TO_TBL, 253
		tc.change(&rule)
		got, exact := rule.DeleteCommand()
		if got != tc.want || exact != (tc.want != "") {
			t.Errorf("%s: %q, exact %v; want %q", tc.name, got, exact, tc.want)
		}
	}
}
