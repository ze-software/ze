// Design: docs/features/interfaces.md -- a DHCP interface without an address is a fault
// Overview: dhcp_linux.go -- publishDHCP and Stop drive the state kept here
// Related: dhcp_v4_linux.go, dhcp_v6_linux.go -- each failed attempt asks for the fault

//go:build linux

package ifacedhcp

import (
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/iface"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

// addressFaultGrace is how long a client that never held a lease may go without
// one before it is a fault, so that an ordinary start raises none. A lease that is
// lost is a fault at once.
const addressFaultGrace = time.Minute

const fixDHCPNoAddress = "ze show interface"

// leaseFamily is the address family of one worker of a client.
type leaseFamily uint8

const (
	familyV4 leaseFamily = iota + 1
	familyV6
)

func (f leaseFamily) String() string {
	switch f {
	case familyV4:
		return "ipv4"
	case familyV6:
		return "ipv6"
	}
	panic("BUG: iface dhcp: lease family not named")
}

// name is the family as a message to an operator writes it.
func (f leaseFamily) name() string {
	if f == familyV4 {
		return "IPv4"
	}
	return "IPv6"
}

// familyState is what a client knows about the lease of one family. Only the
// worker of that family touches it, and Stop once the worker ended.
type familyState struct {
	started time.Time // zero while no worker runs
	missing time.Time // when the client was last without a lease; zero while it holds one
	// addressed says that an address was held, and not a delegated prefix alone.
	addressed bool
	lost      bool // what it held is gone
	ended     bool // the worker gave up, and nothing asks for an address any more
	// off is the addresses that a server leased and that are not on the interface,
	// because the system refused them, each by its key in heldLeases.
	off    map[string]bool
	raised bool // the fault is reported
}

// startFamily begins the watch of one family. The worker calls it before its first attempt.
func (c *DHCPClient) startFamily(f leaseFamily) {
	now := c.clock.Now()
	*c.family(f) = familyState{started: now, missing: now}
	addressGauge.set(c.ifaceName, c.unit, f, 0)
}

func (c *DHCPClient) family(f leaseFamily) *familyState {
	if f == familyV4 {
		return &c.v4State
	}
	return &c.v6State
}

// settleFamily compares the leases the client holds with the last state. A worker
// calls it once a change is applied whole: a DHCPv6 renewal can drop an address and
// install its successor, and nothing was lost then.
func (c *DHCPClient) settleFamily(f leaseFamily) {
	s := c.family(f)
	if s.started.IsZero() {
		return
	}
	if c.served(f, s) {
		s.missing = time.Time{}
		s.lost = false
		addressGauge.set(c.ifaceName, c.unit, f, 1)
		if s.raised {
			s.raised = false
			report.ClearWarning(reportSourceIface, codeDoctorIfaceDHCPNoAddress, c.faultSubject(f))
			loggerPtr.Load().Info("iface dhcp: the interface has an address again",
				"iface", c.ifaceName, "unit", c.unit, "family", f.String())
		}
		return
	}
	if s.missing.IsZero() {
		s.missing = c.clock.Now()
		s.lost = true
		addressGauge.set(c.ifaceName, c.unit, f, 0)
	}
	c.noAddress(f)
}

// served reports whether the client has what the server gives it: an address on the
// interface, or a delegated prefix from a server that leases no address. The prefix
// does not hide an address that is gone, or one that Ze could not put on the interface.
func (c *DHCPClient) served(f leaseFamily, s *familyState) bool {
	address, prefix := c.held.holds(f, s.off)
	s.addressed = s.addressed || address
	if address {
		return true
	}
	if s.addressed {
		return false
	}
	if len(s.off) > 0 {
		return false
	}
	return prefix
}

// noAddress reports the fault of a client that holds no lease: at once after a
// loss, and after addressFaultGrace when it never held one. Each failed attempt
// calls it, which also brings the reason up to date.
func (c *DHCPClient) noAddress(f leaseFamily) {
	s := c.family(f)
	if s.started.IsZero() {
		return
	}
	if s.missing.IsZero() {
		return
	}
	if c.stopped() {
		return
	}
	known := s.raised || s.lost || s.ended || len(s.off) > 0
	if !known && c.clock.Now().Sub(s.missing) < addressFaultGrace {
		return
	}
	message := c.faultMessage(f, s)
	report.RaiseWarningFix(reportSourceIface, codeDoctorIfaceDHCPNoAddress, c.faultSubject(f), message, fixDHCPNoAddress,
		map[string]any{reportSourceIface: c.ifaceName, "unit": c.unit, "family": f.String(), "since": s.missing.UTC().Format(time.RFC3339)})
	if s.raised {
		return
	}
	s.raised = true
	level := slog.LevelInfo
	if s.lost {
		// Nothing else warns of a loss. Where no server answers, an install fails or
		// the worker gives up, the worker warns itself.
		level = slog.LevelWarn
	}
	loggerPtr.Load().Log(c.life, level, "iface dhcp: "+message, "iface", c.ifaceName, "unit", c.unit, "family", f.String(),
		"code", codeDoctorIfaceDHCPNoAddress, "fix", fixDHCPNoAddress)
}

// endFamily records that the worker of f returned. While the client runs, that is a
// worker that gave up or panicked. Nothing renews its lease any more, so a lease it
// held counts as lost.
func (c *DHCPClient) endFamily(f leaseFamily) {
	if c.stopped() {
		return
	}
	c.held.forget(f)
	c.family(f).ended = true
	c.settleFamily(f)
}

// notOnInterface records that the system refused a leased address, so the interface
// does not have it. It is a fault at once, if the interface has no other address of
// the family: the worker may not try again before the next renewal.
func (c *DHCPClient) notOnInterface(f leaseFamily, key string) {
	s := c.family(f)
	if s.off == nil {
		s.off = map[string]bool{}
	}
	s.off[key] = true
}

// onInterface forgets the refusal of an address that is on the interface now, or that
// the lease no longer holds. The caller MUST call settleFamily after the last address.
func (c *DHCPClient) onInterface(f leaseFamily, key string) { delete(c.family(f).off, key) }

// faultMessage says what is missing and why. An interface whose device is gone,
// turned off or without a link gets no answer, and then the server is not at fault.
func (c *DHCPClient) faultMessage(f leaseFamily, s *familyState) string {
	what := "got no " + f.name() + " address by DHCP"
	if s.lost {
		what = "lost its " + f.name() + " address from DHCP"
	}
	return report.FitMessage("interface " + c.ifaceName + " unit " + c.unit + " " + what + " and has had none since " +
		s.missing.UTC().Format(time.RFC3339) + ": " + c.faultReason(s))
}

func (c *DHCPClient) faultReason(s *familyState) string {
	if s.ended {
		return "its DHCP client stopped and does not ask again; the log names the reason"
	}
	// The logical name can stand for another device (os-name, mac match, a VLAN unit).
	state, err := iface.ReadAddressState(c.ifaceName)
	if errors.Is(err, iface.ErrInterfaceNotFound) {
		if c.config.DUIDDevice != "" {
			return "its PPPoE session is down"
		}
		return "its network card is not there"
	}
	// A backend that reads no addresses does not say what state the interface is in.
	if err != nil && !errors.Is(err, iface.ErrAddressesNotReported) {
		return "the interface cannot be read: " + err.Error()
	}
	if state.AdminState == iface.AdminStateDown {
		return "the interface is turned off"
	}
	if state.State == iface.LinkStateDown {
		return "its link is down; check the cable and the device at the other end"
	}
	if len(s.off) > 0 {
		return "a server leased an address and Ze could not put it on the interface; the log names the reason"
	}
	return "no DHCP server gives it one; check the link, the server and the network between them"
}

func (c *DHCPClient) faultSubject(f leaseFamily) string {
	return c.ifaceName + " unit " + c.unit + " " + f.String()
}

// endFamilies withdraws the faults and the metrics of a client that stopped: its
// interface no longer asks for an address. It MUST run after both workers ended.
func (c *DHCPClient) endFamilies() {
	for _, f := range []leaseFamily{familyV4, familyV6} {
		s := c.family(f)
		if s.started.IsZero() {
			continue
		}
		if s.raised {
			report.ClearWarning(reportSourceIface, codeDoctorIfaceDHCPNoAddress, c.faultSubject(f))
		}
		addressGauge.drop(c.ifaceName, c.unit, f)
		*s = familyState{}
	}
}

// heldGauge is ze_iface_dhcp_address_held. The clients start with the interface
// plugin, before the metrics registry is bound, so the values are kept and written
// when it is. Safe for concurrent use.
type heldGauge struct {
	mu     sync.Mutex
	vec    metrics.GaugeVec
	values map[gaugeKey]float64
}

type gaugeKey struct{ iface, unit, family string }

var addressGauge heldGauge

func (g *heldGauge) bind(reg metrics.Registry) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.vec = reg.GaugeVec("ze_iface_dhcp_address_held",
		"1 while the DHCP client of the interface holds a lease of the family, 0 while it has none.",
		[]string{"interface", "unit", "family"})
	for k, v := range g.values {
		g.vec.With(k.iface, k.unit, k.family).Set(v)
	}
}

func (g *heldGauge) set(ifaceName, unit string, f leaseFamily, v float64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.values == nil {
		g.values = map[gaugeKey]float64{}
	}
	g.values[gaugeKey{ifaceName, unit, f.String()}] = v
	if g.vec != nil {
		g.vec.With(ifaceName, unit, f.String()).Set(v)
	}
}

// any reports whether a DHCP client runs.
func (g *heldGauge) any() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.values) > 0
}

func (g *heldGauge) drop(ifaceName, unit string, f leaseFamily) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.values, gaugeKey{ifaceName, unit, f.String()})
	if g.vec != nil {
		g.vec.Delete(ifaceName, unit, f.String())
	}
}
