// Design: docs/features/interfaces.md -- DHCPv6 client lifecycle
// Related: rfc9915_dhcp_v6_lease_linux_test.go -- the rig and the scripted server these tests drive
// Related: rfc9915_dhcp_v6_messages_linux_test.go -- the builders, whose Elapsed Time the exchange writes again
// RFC: standards/rfc/short/rfc9915.md

//go:build linux

package ifacedhcp

import (
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv6"
)

// The exchange engine writes the Elapsed Time option again before each
// transmission, so a message builder cannot show what leaves the client. Each
// test here runs the worker and reads one message type from the octets of the
// message it gives its link. The option is looked for before its value is read,
// because the library answers 0 for an absent option.

// TestRFC9915SolicitSentCarriesElapsedTime lets no server answer, so the worker
// sends a Solicit and retransmits it.
//
// VALIDATES: the first Solicit and the retransmitted one each carry an Elapsed
// Time option that holds the time since the first.
// PREVENTS: a Solicit that is built with the option and sent without it.
func TestRFC9915SolicitSentCarriesElapsedTime(t *testing.T) {
	// RFC requirement: RFC9915-18.2.1-2 positive -- the first Solicit the worker sends and its retransmission each carry an Elapsed Time option holding the time since the first.
	r := newV6Rig(t, dHCPConfig{})
	r.startWorker()
	r.runUntil(seconds(3))

	solicits := r.sentOf(dhcpv6.MessageTypeSolicit)
	if len(solicits) < 2 {
		t.Fatalf("SOLICIT at %v, want the first and a retransmission", sentTimes(solicits))
	}
	for _, s := range solicits {
		if s.msg.Options.GetOne(dhcpv6.OptionElapsedTime) == nil {
			t.Errorf("SOLICIT sent at %v carries no Elapsed Time option", s.at)
			continue
		}
		want := (s.at - solicits[0].at).Truncate(10 * time.Millisecond)
		if got := s.msg.Options.ElapsedTime(); got != want {
			t.Errorf("SOLICIT sent at %v: Elapsed Time %v, want %v", s.at, got, want)
		}
	}
}

// TestRFC9915RequestSentCarriesElapsedTime answers the Solicit with an
// Advertise and never answers the Request.
//
// VALIDATES: the first Request and the retransmitted one each carry an Elapsed
// Time option that holds the time since the first Request, not since the
// Solicit.
// PREVENTS: a Request that is built with the option and sent without it.
func TestRFC9915RequestSentCarriesElapsedTime(t *testing.T) {
	// RFC requirement: RFC9915-18.2.2-3 positive -- the first Request the worker sends and its retransmission each carry an Elapsed Time option holding the time since the first Request.
	r := newV6Rig(t, dHCPConfig{})
	r.srv.serve = func(req *dhcpv6.Message) []*dhcpv6.Message {
		if req.MessageType != dhcpv6.MessageTypeSolicit {
			return nil
		}
		return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeAdvertise, v6ServerA, lease10x16x30()...)}
	}
	r.startWorker()
	r.runUntil(seconds(3))

	requests := r.sentOf(dhcpv6.MessageTypeRequest)
	if len(requests) < 2 {
		t.Fatalf("REQUEST at %v, want the first and a retransmission; sent %s", sentTimes(requests), r.describeSent())
	}
	for _, s := range requests {
		if s.msg.Options.GetOne(dhcpv6.OptionElapsedTime) == nil {
			t.Errorf("REQUEST sent at %v carries no Elapsed Time option", s.at)
			continue
		}
		want := (s.at - requests[0].at).Truncate(10 * time.Millisecond)
		if got := s.msg.Options.ElapsedTime(); got != want {
			t.Errorf("REQUEST sent at %v: Elapsed Time %v, want %v", s.at, got, want)
		}
	}
}

// TestRFC9915RebindSentCarriesElapsedTime leases an address with T2 16 s and
// answers neither the Renew nor the Rebind.
//
// VALIDATES: the first Rebind and the retransmitted one each carry an Elapsed
// Time option that holds the time since the first Rebind, not since the Renew.
// PREVENTS: a Rebind that is built with the option and sent without it.
func TestRFC9915RebindSentCarriesElapsedTime(t *testing.T) {
	// RFC requirement: RFC9915-21.9-1 positive -- the first Rebind the worker sends and its retransmission each carry an Elapsed Time option holding the time since the first Rebind.
	r := newV6Rig(t, dHCPConfig{})
	r.srv.serve = leaseServer(lease10x16x30, false, false)
	r.startWorker()
	r.runUntil(seconds(26))

	rebinds := r.sentOf(dhcpv6.MessageTypeRebind)
	if len(rebinds) < 2 {
		t.Fatalf("REBIND at %v, want the first and a retransmission; sent %s", sentTimes(rebinds), r.describeSent())
	}
	for _, s := range rebinds {
		if s.msg.Options.GetOne(dhcpv6.OptionElapsedTime) == nil {
			t.Errorf("REBIND sent at %v carries no Elapsed Time option", s.at)
			continue
		}
		want := (s.at - rebinds[0].at).Truncate(10 * time.Millisecond)
		if got := s.msg.Options.ElapsedTime(); got != want {
			t.Errorf("REBIND sent at %v: Elapsed Time %v, want %v", s.at, got, want)
		}
	}
}

// TestRFC9915ReleaseSentCarriesElapsedTime stops a client that holds a lease,
// and answers its Release.
//
// VALIDATES: the one Release sent carries an Elapsed Time option of 0.
// METHOD: the answer ends the exchange, so Stop returns with no step of the
// clock, and the test waits on Stop alone.
// PREVENTS: a Release that is built with the option and sent without it.
func TestRFC9915ReleaseSentCarriesElapsedTime(t *testing.T) {
	// RFC requirement: RFC9915-18.2.7-3 positive -- the Release the worker sends on Stop carries an Elapsed Time option, and its value is 0.
	r := newV6Rig(t, dHCPConfig{})
	lease := leaseServer(lease10x16x30, true, false)
	r.srv.serve = func(req *dhcpv6.Message) []*dhcpv6.Message {
		if req.MessageType == dhcpv6.MessageTypeRelease {
			return []*dhcpv6.Message{testV6Answer(req, dhcpv6.MessageTypeReply, v6ServerA)}
		}
		return lease(req)
	}
	r.startWorker()
	r.runUntil(seconds(5))
	r.client.Stop()

	releases := r.sentOf(dhcpv6.MessageTypeRelease)
	if len(releases) != 1 {
		t.Fatalf("RELEASE at %v, want one; sent %s", sentTimes(releases), r.describeSent())
	}
	options := releases[0].msg.Options
	if options.GetOne(dhcpv6.OptionElapsedTime) == nil {
		t.Error("RELEASE carries no Elapsed Time option")
	}
	if got := options.ElapsedTime(); got != 0 {
		t.Errorf("RELEASE Elapsed Time %v, want 0", got)
	}
}
