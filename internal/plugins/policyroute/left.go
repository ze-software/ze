// Design: docs/architecture/policyroute/policy-routing.md -- policy routing an earlier process left
// Related: register.go -- the registration of the boot effect
// Related: register_doctor_codes.go -- the code and the runtime check that report it
// Related: installer.go -- policyState, which knows whether a policy is installed

package policyroute

import (
	"encoding/binary"
	"errors"
	"log/slog"
	"strings"

	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// deleteTableCommand deletes ze_pr by hand.
const deleteTableCommand = "nft delete table inet " + policyRoutingTable

// leftObject is one thing of policy routing in the kernel: the table, a routing rule or
// a next-hop route. command deletes it by hand.
type leftObject struct {
	name    string
	command string
	remove  func() error
}

// leftLogger answers the logger of the boot effect. The logger of the plugin is set only
// when the plugin runs, and the boot effect runs without it.
var leftLogger = func() *slog.Logger { return slogutil.Logger("policy.routes") }

// removeLeftAtStart is the boot effect of this plugin (registry.Registration.BootEffect).
// The daemon calls it once at its start, after every plugin has configured, whether or
// not this plugin is loaded. When this process has no policy installed it removes the
// policy routing an earlier process left in the kernel. The table goes first, so no
// packet is marked or dropped any more, then the rules, then the routes.
//
// It talks to the kernel itself: with no firewall in the configuration the table registry
// would load a backend that nobody closes, and with the VPP firewall it would change VPP
// and leave the kernel table.
func (s *policyState) removeLeftAtStart() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasPolicy() {
		return
	}
	// A filter restore puts a ze_pr of this process in or takes it out, and the worker
	// removes the rest after it.
	if s.queued() {
		return
	}
	kernel, err := s.openKernel()
	if err != nil {
		if !errors.Is(err, errNeedsLinux) {
			leftLogger().Warn("cannot look for policy routing that an earlier ze left",
				"code", codePolicyRouteLeft, "error", err)
		}
		return
	}
	defer kernel.close()
	s.removeLeft(kernel)
}

// removeLeft deletes every object of policy routing the kernel holds, and goes on when
// one cannot be deleted. It logs one line that names what went and one for each failure,
// and nothing when nothing was there. The caller MUST hold mu, and this process MUST have
// no policy installed.
func (s *policyState) removeLeft(kernel policyKernel) {
	log := leftLogger()
	objects, unseen := lookForLeft(kernel)
	for _, err := range unseen {
		if errors.Is(err, errTableUnseen) {
			log.Warn("cannot tell whether an earlier ze left the nftables table "+policyRoutingTable+", because reading nftables needs CAP_NET_ADMIN",
				"code", codePolicyRouteLeft, "fix", "nft list table inet "+policyRoutingTable)
			continue
		}
		log.Warn("cannot look for policy routing that an earlier ze left", "code", codePolicyRouteLeft, "error", err)
	}

	s.leftReasons = make(map[string]error)
	var removed []string
	for _, object := range objects {
		if err := object.remove(); err != nil {
			s.leftReasons[object.name] = err
			log.Warn("policy routing that an earlier ze left could not be deleted",
				"code", codePolicyRouteLeft, "object", object.name, "error", err, "fix", object.command)
			continue
		}
		removed = append(removed, object.name)
	}
	if len(removed) == 0 {
		return
	}
	log.Warn("removed the policy routing that an earlier ze left, because this ze has no policy installed; "+
		"another ze that still runs in this network namespace has lost its policy routing until it is restarted",
		"code", codePolicyRouteLeft, "removed", textbuf.Join(removed, "; "))
}

// lookForLeft lists the objects of policy routing in the kernel, in the order a removal
// takes. unseen holds what could not be read, each with its reason.
func lookForLeft(kernel policyKernel) (objects []leftObject, unseen []error) {
	table, err := kernel.policyTableHeld()
	if err != nil {
		unseen = append(unseen, err)
	}
	if table {
		objects = append(objects, leftObject{
			name:    "table inet " + policyRoutingTable,
			command: deleteTableCommand,
			remove:  kernel.deletePolicyTable,
		})
	}
	held, _, err := kernel.held()
	if err != nil {
		return objects, append(unseen, err)
	}
	return append(objects, leftObjects(kernel, held.IPRules, held.AutoRoutes)...), unseen
}

// leftObjects names each rule and each route, the rules first.
func leftObjects(kernel policyKernel, rules []ipRuleSpec, routes []autoRouteSpec) []leftObject {
	objects := make([]leftObject, 0, len(rules)+len(routes))
	for _, rule := range rules {
		text := ipRuleText(rule)
		command := "ip rule del " + text
		name := "routing rule " + text
		if rule.IsV6 {
			command = "ip -6 rule del " + text
			name = "IPv6 routing rule " + text
		}
		objects = append(objects, leftObject{
			name:    name,
			command: command,
			remove:  func() error { return kernel.removeIPRules([]ipRuleSpec{rule}) },
		})
	}
	for _, route := range routes {
		text := autoRouteText(route)
		objects = append(objects, leftObject{
			name:    "route " + text,
			command: "ip route del " + text,
			remove:  func() error { return kernel.removeAutoRoutes([]autoRouteSpec{route}) },
		})
	}
	return objects
}

// ipRuleText writes the rule as the ip command takes it.
func ipRuleText(rule ipRuleSpec) string {
	var b textbuf.Buffer
	return b.Str("priority ").Int(int64(rule.Priority)).
		Str(" fwmark 0x").Str(hexText(rule.Mark)).
		Str("/0x").Str(hexText(rule.Mask)).
		Str(" table ").Uint32(rule.Table).String()
}

// hexText writes a mark or a mask as the ip command prints it. The value MUST NOT be 0.
func hexText(value uint32) string {
	var b textbuf.Buffer
	return strings.TrimLeft(b.Hex(binary.BigEndian.AppendUint32(nil, value)).String(), "0")
}

// autoRouteText writes the route as the ip command takes it.
func autoRouteText(route autoRouteSpec) string {
	var b textbuf.Buffer
	b.Str("default")
	if route.NextHop.IsValid() {
		b.Str(" via ").Str(route.NextHop.String())
	}
	if route.Member != "" {
		b.Str(" dev ").Str(route.Member)
	}
	return b.Str(" table ").Uint32(route.Table).String()
}
