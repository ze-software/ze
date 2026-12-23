// Design: docs/features/interfaces.md -- DHCPv4 client lifecycle
// Related: rfc2131_dhcp_lease_maintenance_integration_linux_test.go -- the lab these tests drive
// Related: dhcp_shortframe_integration_linux_test.go -- the veth pair and frame helpers under it
//
// VALIDATES: the RFC 2131 requirements the vendored DHCP library meets for
// Ze's client: what its DHCPDISCOVER and DHCPREQUEST carry, how it is
// addressed, which answers it discards, and how large an answer it reads.
// PREVENTS: a library update, or a change to the modifiers Ze passes it, that
// breaks one of them unseen. The library writes these fields, except the NTP
// servers entry of the parameter request list, which Ze adds.

//go:build linux

package ifacedhcp

import (
	"bytes"
	"errors"
	"net"
	"os"
	"testing"
	"time"

	"github.com/insomniacslk/dhcp/dhcpv4"
	"github.com/mdlayher/packet"

	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/test/userns"
)

const (
	// framesRead bounds the wait for one client message.
	framesRead = 10 * time.Second

	// framesAcquisitions is how many clients draw a transaction identifier in
	// the xid test. Random 32-bit values collide among 64 draws about once in
	// two million runs.
	framesAcquisitions = 64

	// framesBOOTPLen is the fixed part of a DHCP message, 'op' to 'file': the
	// 'options' field starts after it, with the magic cookie.
	framesBOOTPLen = 236
	// framesOptionsLen is the 'options' field length RFC 2131 Section 2 names.
	framesOptionsLen = 312
	// framesDatagramLen is the IP datagram that field makes.
	framesDatagramLen = 576
)

// TestRFC2131SelectingFramesOnVeth reads the DHCPDISCOVER and the DHCPREQUEST
// of a whole acquisition from the wire.
//
// Method: the exchange runs against two servers, each offering its own address
// under its own identifier, so a value that does not follow the DHCPOFFER fails
// one of them. Each DHCPOFFER also carries an siaddr that is not the server
// identifier and a non-zero 'secs', which a client must not copy. The lease is
// then acknowledged and must bind, so the messages read are those of an
// exchange that works.
func TestRFC2131SelectingFramesOnVeth(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	for _, server := range []struct {
		name       string
		identifier net.IP
		offered    net.IP
	}{
		{name: "first server", identifier: sfServerIP, offered: sfClientIP},
		{name: "second server", identifier: lmServerB, offered: lmRenumbered},
	} {
		t.Run(server.name, func(t *testing.T) {
			lab := lmStart(t, dHCPConfig{})
			discover := framesDiscover(lab)

			offer := lab.reply(discover.msg, dhcpv4.MessageTypeOffer, server.identifier, server.offered,
				dhcpv4.WithServerIP(net.IP{192, 0, 2, 9}))
			offer.NumSeconds = 7
			lab.broadcast(server.identifier, offer)
			request := lab.readRequest(framesRead)

			// RFC requirement: RFC2131-3.1-1 positive -- the DHCPREQUEST that answers a DHCPOFFER is broadcast and its server identifier option holds the identifier of that DHCPOFFER, for each of two servers.
			if got := request.msg.ServerIdentifier(); !got.Equal(server.identifier) {
				t.Errorf("DHCPREQUEST server identifier = %v, want the DHCPOFFER's %v", got, server.identifier)
			}
			if !request.target.IP.Equal(net.IPv4bcast) {
				t.Errorf("DHCPREQUEST sent to %v, want 255.255.255.255", request.target.IP)
			}
			// RFC requirement: RFC2131-3.1-2 positive -- the DHCPREQUEST's requested IP address option holds the 'yiaddr' of the DHCPOFFER it answers, for each of two offered addresses.
			if got := request.msg.RequestedIPAddress(); !got.Equal(server.offered) {
				t.Errorf("DHCPREQUEST requested IP address = %v, want the offered %v", got, server.offered)
			}
			// RFC requirement: RFC2131-3.1-8 positive -- the DHCPREQUEST carries the 'secs' value of the DHCPDISCOVER, not that of the DHCPOFFER, and both messages are sent to 255.255.255.255.
			if request.msg.NumSeconds != discover.msg.NumSeconds {
				t.Errorf("DHCPREQUEST secs = %d, want the DHCPDISCOVER's %d", request.msg.NumSeconds, discover.msg.NumSeconds)
			}
			if !discover.target.IP.Equal(net.IPv4bcast) {
				t.Errorf("DHCPDISCOVER sent to %v, want 255.255.255.255", discover.target.IP)
			}
			for _, sent := range []lmFrame{discover, request} {
				kind := sent.msg.MessageType()
				// RFC requirement: RFC2131-4.4.1-1 positive -- the 'chaddr' of the DHCPDISCOVER and of the DHCPREQUEST is the hardware address of the interface the client runs on.
				if !bytes.Equal(sent.msg.ClientHWAddr, lab.zeMAC) {
					t.Errorf("%s chaddr = %v, want the interface's %v", kind, sent.msg.ClientHWAddr, lab.zeMAC)
				}
				// RFC requirement: RFC2131-4.1-16 positive -- the DHCPDISCOVER and the DHCPREQUEST, broadcast before the client holds an address, have the IP source address 0.0.0.0.
				if !sent.source.IP.Equal(net.IPv4zero) {
					t.Errorf("%s sent from %v, want 0.0.0.0", kind, sent.source.IP)
				}
				if sent.source.Port != dhcpv4.ClientPort || sent.target.Port != dhcpv4.ServerPort {
					t.Errorf("%s sent from port %d to port %d, want %d to %d",
						kind, sent.source.Port, sent.target.Port, dhcpv4.ClientPort, dhcpv4.ServerPort)
				}
			}

			lab.broadcast(server.identifier, lab.reply(request.msg, dhcpv4.MessageTypeAck, server.identifier, server.offered))
			lab.awaitAddress(server.offered, true, 5*time.Second)
		})
	}
}

// TestRFC2131ParameterListIsRepeatedOnVeth reads the parameter request list of
// every message of a lease.
//
// Method: the DHCPDISCOVER's option 55 is compared octet for octet with that of
// the DHCPREQUESTs sent in SELECTING, RENEWING and REBINDING. The DHCPACK
// carries a list of its own, so a renewal that copied the DHCPACK's fails.
func TestRFC2131ParameterListIsRepeatedOnVeth(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	lab := lmStart(t, dHCPConfig{})
	discover := framesDiscover(lab)
	list := discover.msg.Options.Get(dhcpv4.OptionParameterRequestList)
	if len(list) == 0 {
		t.Fatal("DHCPDISCOVER carries no parameter request list, so there is none to repeat")
	}

	echo := dhcpv4.WithGeneric(dhcpv4.OptionParameterRequestList, []byte{dhcpv4.OptionNTPServers.Code()})
	lab.broadcast(sfServerIP, lab.reply(discover.msg, dhcpv4.MessageTypeOffer, sfServerIP, sfClientIP, echo))
	selecting := lab.readRequest(framesRead)
	lab.broadcast(sfServerIP, lab.reply(selecting.msg, dhcpv4.MessageTypeAck, sfServerIP, sfClientIP, echo))
	lab.awaitAddress(sfClientIP, true, 5*time.Second)
	renewing := lab.readRequest(lmT1 + 2*time.Second)
	rebinding := lab.readRequest(lmT2 - lmT1 + 2*time.Second)
	if !rebinding.target.IP.Equal(net.IPv4bcast) {
		t.Fatalf("third DHCPREQUEST sent to %v, want the REBINDING broadcast", rebinding.target.IP)
	}

	for _, request := range []struct {
		state string
		frame lmFrame
	}{{"SELECTING", selecting}, {"RENEWING", renewing}, {"REBINDING", rebinding}} {
		// RFC requirement: RFC2131-3.5-1 positive -- the DHCPREQUESTs sent in SELECTING, RENEWING and REBINDING carry the parameter request list of the DHCPDISCOVER, octet for octet.
		if got := request.frame.msg.Options.Get(dhcpv4.OptionParameterRequestList); !bytes.Equal(got, list) {
			t.Errorf("%s DHCPREQUEST parameter request list = %v, want the DHCPDISCOVER's %v", request.state, got, list)
		}
	}
}

// TestRFC2131AcquisitionsDrawDistinctXidsOnVeth starts one client after the
// other and reads the transaction identifier each one picks.
//
// Method: each client is a new one, stopped as soon as its DHCPDISCOVER is
// read, so no identifier is a retransmission of another client's.
func TestRFC2131AcquisitionsDrawDistinctXidsOnVeth(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	zeSide, conn := sfSetupLab(t)
	drawnBy := make(map[dhcpv4.TransactionID]int, framesAcquisitions)
	for acquisition := range framesAcquisitions {
		client, err := newDHCPClient(zeSide, "0", &recordingBus{}, true, false, dHCPConfig{}, clock.RealClock{})
		if err != nil {
			t.Fatalf("newDHCPClient(%s): %v", zeSide, err)
		}
		if err := client.Start(); err != nil {
			t.Fatalf("Start: %v", err)
		}
		t.Cleanup(client.Stop)
		xid := sfReadDHCP(t, conn, dhcpv4.MessageTypeDiscover, framesRead).TransactionID
		client.Stop()
		framesDrain(t, conn)

		// RFC requirement: RFC2131-4.1-9 positive -- 64 clients started one after the other each send a DHCPDISCOVER with an 'xid' none of the others used.
		if earlier, taken := drawnBy[xid]; taken {
			t.Fatalf("acquisition %d uses xid %v, already used by acquisition %d", acquisition, xid, earlier)
		}
		drawnBy[xid] = acquisition
	}
}

// TestRFC2131Reads312OctetOptionsFieldOnVeth answers the client with messages
// whose 'options' field is exactly 312 octets.
//
// Method: filler options pad the DHCPOFFER, the DHCPACK that binds the lease
// and the DHCPACK of the renewal. The library writes options in code order and
// both fillers have a code below those of the lease time, the message type and
// the server identifier, so a client that read less than the whole field would
// miss what it needs to act. The renewal is answered with another address, so
// the change of address shows that DHCPACK was read.
func TestRFC2131Reads312OctetOptionsFieldOnVeth(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	lab := lmStart(t, dHCPConfig{})
	discover := framesDiscover(lab)

	// RFC requirement: RFC2131-2-4 positive -- given a DHCPOFFER and DHCPACKs whose 'options' field is 312 octets, in a 576 octet datagram, the client requests the offered address, binds it, and moves to the address of the renewal.
	lab.broadcast(sfServerIP, framesPadded(lab, discover.msg, dhcpv4.MessageTypeOffer, sfClientIP))
	request := lab.readRequest(framesRead)
	if got := request.msg.RequestedIPAddress(); !got.Equal(sfClientIP) {
		t.Fatalf("DHCPREQUEST asks for %v, want the offered %v", got, sfClientIP)
	}
	lab.broadcast(sfServerIP, framesPadded(lab, request.msg, dhcpv4.MessageTypeAck, sfClientIP))
	lab.awaitAddress(sfClientIP, true, 5*time.Second)

	renew := lab.readRequest(lmT1 + 2*time.Second)
	lab.unicast(sfServerIP, sfClientIP, framesPadded(lab, renew.msg, dhcpv4.MessageTypeAck, lmRenumbered))
	lab.awaitAddress(lmRenumbered, true, 5*time.Second)
}

// TestRFC2131SelectingDiscardsStrayAnswersOnVeth sends a client in SELECTING
// two answers it must not act on, then the one it must.
//
// Method: a DHCPOFFER with another 'xid', a DHCPACK with the right one, and the
// matching DHCPOFFER leave in that order on one link, each naming its own
// address. The next message of the client must be the DHCPREQUEST for the third
// address, and the lease that follows must configure that address alone.
func TestRFC2131SelectingDiscardsStrayAnswersOnVeth(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	strayOffered := net.IP{192, 0, 2, 77}
	strayAcked := net.IP{192, 0, 2, 78}
	lab := lmStart(t, dHCPConfig{})
	discover := framesDiscover(lab)

	strayOffer := lab.reply(discover.msg, dhcpv4.MessageTypeOffer, sfServerIP, strayOffered)
	strayOffer.TransactionID[0] ^= 0xff
	lab.broadcast(sfServerIP, strayOffer)
	lab.broadcast(sfServerIP, lab.reply(discover.msg, dhcpv4.MessageTypeAck, sfServerIP, strayAcked))
	lab.broadcast(sfServerIP, lab.reply(discover.msg, dhcpv4.MessageTypeOffer, sfServerIP, sfClientIP))

	// RFC requirement: RFC2131-4.4.1-4 positive -- in SELECTING a DHCPOFFER whose 'xid' is not the DHCPDISCOVER's and a DHCPACK whose 'xid' is each draw no message and configure no address.
	// RFC requirement: RFC2131-4.4.1-4 negative -- the DHCPOFFER that follows with the DHCPDISCOVER's 'xid' is not discarded: the client's next message is the DHCPREQUEST for its address, which the client then binds.
	request := lab.readRequest(framesRead)
	if request.msg.TransactionID != discover.msg.TransactionID {
		t.Errorf("DHCPREQUEST xid = %v, want the DHCPDISCOVER's %v", request.msg.TransactionID, discover.msg.TransactionID)
	}
	if got := request.msg.RequestedIPAddress(); !got.Equal(sfClientIP) {
		t.Fatalf("DHCPREQUEST asks for %v, want %v of the matching DHCPOFFER", got, sfClientIP)
	}
	lab.broadcast(sfServerIP, lab.reply(request.msg, dhcpv4.MessageTypeAck, sfServerIP, sfClientIP))
	lab.awaitAddress(sfClientIP, true, 5*time.Second)
	for _, stray := range []net.IP{strayOffered, strayAcked} {
		if lab.hasAddress(stray) {
			t.Errorf("address %v of a discarded answer is configured", stray)
		}
	}
}

// framesDiscover reads the client's first message, which must be a
// DHCPDISCOVER.
func framesDiscover(lab *lmLab) lmFrame {
	lab.t.Helper()

	discover := lab.read(framesRead)
	if got := discover.msg.MessageType(); got != dhcpv4.MessageTypeDiscover {
		lab.t.Fatalf("first message %s, want DHCPDISCOVER", got)
	}
	return discover
}

// framesPadded is lab.reply with filler options that make the 'options' field
// framesOptionsLen octets, the magic cookie and the end option included.
func framesPadded(lab *lmLab, request *dhcpv4.DHCPv4, kind dhcpv4.MessageType, yiaddr net.IP) *dhcpv4.DHCPv4 {
	lab.t.Helper()

	// One option holds at most 255 octets, so two of them fill the field: the
	// first is fixed and the second grows one octet at a time.
	fixed := bytes.Repeat([]byte{0xa5}, 200)
	for size := range 256 {
		msg := lab.reply(request, kind, sfServerIP, yiaddr,
			dhcpv4.WithGeneric(dhcpv4.OptionVendorSpecificInformation, fixed),
			dhcpv4.WithGeneric(dhcpv4.OptionNetBIOSOverTCPIPScope, bytes.Repeat([]byte{0xa5}, size)))
		payload := msg.ToBytes()
		if len(payload)-framesBOOTPLen != framesOptionsLen {
			continue
		}
		if got := len(lmIPv4Frame(sfServerIP, net.IPv4bcast, payload)); got != framesDatagramLen {
			lab.t.Fatalf("a %d octet options field makes a %d octet datagram, want %d", framesOptionsLen, got, framesDatagramLen)
		}
		return msg
	}
	lab.t.Fatalf("no filler makes the options field of the %s %d octets", kind, framesOptionsLen)
	return nil
}

// framesDrain discards what the client already sent. A client that lived past
// the library's five second timeout on a loaded host has sent its DHCPDISCOVER
// twice, and the second copy must not be read as the next client's.
func framesDrain(t *testing.T, conn *packet.Conn) {
	t.Helper()

	if err := conn.SetReadDeadline(time.Now().Add(10 * time.Millisecond)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}
	buf := make([]byte, 2048)
	// The deadline ends the loop: every read after it fails.
	for {
		_, _, err := conn.ReadFrom(buf)
		if errors.Is(err, os.ErrDeadlineExceeded) {
			return
		}
		if err != nil {
			t.Fatalf("drain the lab socket: %v", err)
		}
	}
}
