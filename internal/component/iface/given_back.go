// Design: docs/architecture/config/apply-ordering.md -- what an interface did not get back, and a lease that goes back
// Related: adopted.go -- giveBack, which answers these failures
// Related: held_routes.go -- returnRoutes, which answers these failures for the routes
// Related: adoption.go -- heldLease is a part of what the record holds

package iface

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// notGivenBack says that device did not get an address or a route back that it had before a commit.
// fix is the command that adds it.
type notGivenBack struct {
	device, kind, value, fix string
	cause                    error
	// route is set for a route that can go back once Ze's own DHCP client has a lease again.
	route *HeldRoute
}

func (n *notGivenBack) Error() string {
	return "interface " + n.device + " did not get its " + n.kind + " " + n.value + " back: " + n.cause.Error()
}

func (n *notGivenBack) Unwrap() error { return n.cause }

// The causes for a device that is not where it was held.
var (
	errDeviceGone      = errors.New("the interface is not there")
	errDeviceElsewhere = errors.New("the interface is in another network instance")
	errOtherMaster     = errors.New("an interface can be put back only in a bridge, a bond or a VRF device")
	// errBareAddress is the cause for an address that is back without its settings.
	errBareAddress = errors.New("an address is given back without its label, peer, scope and noprefixroute")
)

// bareAddresses answers one error for each address whose settings are not what they were. now is a
// listing from before the last addresses went back, so one that it does not have is bare too.
func (a *adoption) bareAddresses(now heldInterfaces) []error {
	var errs []error
	for _, device := range a.touched() {
		held := a.held[device]
		if !a.held.inPlace(now, device) {
			continue
		}
		for _, cidr := range held.addrs {
			settings := held.settings[cidr]
			if settings == "" {
				continue
			}
			if settings == now[device].settings[cidr] {
				continue
			}
			if held.learned[cidr] { // Whoever gives it decides them.
				continue
			}
			errs = append(errs, &notGivenBack{
				device: device, kind: "address-settings", value: cidr + " " + settings, cause: errBareAddress,
				fix: "ip address del " + cidr + " dev " + device + " && ip address add " + cidr + " dev " + device + " " + settings,
			})
		}
	}
	return errs
}

// displaced answers one error for each device that had an address, a lease or a route to get back
// and is not where it was held. Nothing goes back to such a device. The device of a PPPoE client of
// running gets its addresses from the next session, so only its routes count.
func (a *adoption) displaced(running *ifaceConfig, now heldInterfaces) []error {
	touched := a.touched()
	for i := range running.PPPoEClient {
		touched = slices.DeleteFunc(touched, func(device string) bool { return device == running.PPPoEClient[i].Name })
	}
	var errs []error
	for _, device := range slices.Sorted(maps.Keys(a.held)) {
		held := a.held[device]
		if a.held.inPlace(now, device) {
			continue
		}
		var lost []string
		if slices.Contains(touched, device) {
			lost = slices.DeleteFunc(slices.Clone(held.addrs), func(cidr string) bool { return held.learned[cidr] })
			lost = append(lost, slices.Sorted(maps.Keys(held.leases))...)
		}
		for i := range held.routes {
			lost = append(lost, held.routes[i].Text)
		}
		if len(lost) == 0 {
			continue
		}
		missing := &notGivenBack{
			device: device, kind: "addresses-and-routes", value: strings.Join(lost, ", "),
			fix: "ip -details link show", cause: errDeviceGone,
		}
		if now.has(device) {
			missing.cause, missing.fix = errDeviceElsewhere, "ip link set dev "+device+" nomaster"
			if instance := a.held.instanceOf(device); instance != "" {
				missing.fix = "ip link set dev " + device + " master " + instance
			}
		}
		errs = append(errs, missing)
	}
	return errs
}

// logNotGivenBack logs a warning for each error of errs. A nil element is no error.
func logNotGivenBack(message string, errs []error) {
	log := loggerPtr.Load()
	for _, err := range errs {
		if err == nil {
			continue
		}
		if lost, known := errors.AsType[*notGivenBack](err); known {
			log.Warn(message, "iface", lost.device, lost.kind, lost.value, "err", lost.cause,
				"code", codeDoctorIfaceNotGivenBack, "fix", lost.fix)
			continue
		}
		log.Warn(message, "err", err, "code", codeDoctorIfaceNotGivenBack, "fix", "ze show interface")
	}
}

// originOfSystemLease is the AddrInfo.Origin of an IPv4 address that ends on its own.
const originOfSystemLease = "dynamic"

// heldLease is when an address of the DHCP client of the system ends, in seconds of Unix time. A
// restart of Ze reads it again, so it is no time of this process.
type heldLease struct {
	Valid     int64 `json:"valid"`
	Preferred int64 `json:"preferred"`
}

// systemLeases answers the leases of info at the time read. ofZe are the addresses that Ze leased:
// its own client asks for those again. An IPv6 address that ends is not here, because a router
// advertises its prefix again.
func systemLeases(info *InterfaceInfo, ofZe map[string]bool, read time.Time) map[string]heldLease {
	leases := map[string]heldLease{}
	cidrs := currentAddrLists([]InterfaceInfo{*info})[info.Name]
	for i := range info.Addresses {
		address := &info.Addresses[i]
		if address.Origin != originOfSystemLease {
			continue
		}
		if address.ValidLifetime == 0 { // It has no end.
			continue
		}
		if ofZe[cidrs[i]] {
			continue
		}
		leases[cidrs[i]] = heldLease{
			Valid: read.Unix() + int64(address.ValidLifetime), Preferred: read.Unix() + int64(address.PreferredLifetime),
		}
	}
	return leases
}

// giveBack gives device the address cidr for the rest of the lease. It writes nothing when the
// lease is over.
func (l heldLease) giveBack(b Backend, device, cidr string) error {
	now := time.Now().Unix()
	if l.Valid <= now {
		return nil
	}
	return b.ReplaceAddressWithLifetime(device, cidr, int(l.Valid-now), int(max(0, l.Preferred-now)))
}

// words answers the rest of the lease in the words of `ip address add`.
func (l heldLease) words() string {
	var text textbuf.Buffer
	now := time.Now().Unix()
	return text.Str(" valid_lft ").Int(max(1, l.Valid-now)).Str(" preferred_lft ").Int(max(0, l.Preferred-now)).String()
}

// lostLeases answers the leased addresses that device had before the commits moved it to another
// instance, and does not have now that it is back. The move took them, and the client does not
// know. A lease that went away on a device that did not move was ended by the client itself.
func (a *adoption) lostLeases(now heldInterfaces, device string) []string {
	if !a.moved[device] {
		return nil
	}
	if !a.held.inPlace(now, device) {
		return nil
	}
	return slices.DeleteFunc(slices.Sorted(maps.Keys(a.held[device].leases)), func(cidr string) bool {
		return slices.Contains(now[device].addrs, cidr)
	})
}
