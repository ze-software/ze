// Design: docs/architecture/bfd.md -- the sequence number of a silent peer
// RFC: standards/rfc/short/rfc5880.md
// Related: bfd_fixture.go -- bfdSessionDetail, the session as the operator reads it
// Related: plugin_fixture_03_bfd.go -- listenBFDUDP03, the socket the peer sends from
// Related: register_bfd.go -- the name a .ci calls this scenario by
//
// bfd_fixture_silent_peer.go plays an authenticated BFD peer whose path is cut,
// and that counts on while Ze hears nothing. It signs with crypto/sha1 and not
// with the signer of Ze, so a wrong digest in Ze cannot agree with itself.

package fixture

import (
	"context"
	"crypto/sha1" //nolint:gosec // RFC 5880 Section 6.7.4 defines Meticulous Keyed SHA1 over SHA-1
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"os"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/packet"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The session test/plugin/bfd-auth-silent-peer.ci configures.
const (
	bfdSilentSecret = "BFD-SILENT-PEER" //nolint:gosec // the made-up key of the test
	bfdSilentKeyID  = 7
	bfdSilentDiscr  = 0x51e27001

	// The peer names 500 ms and a multiplier of 3, so the Detection Time is
	// 1.5 seconds and Ze forgets the number after 3 seconds.
	bfdSilentIntervalUs = 500_000

	// What the peer counted while its path was cut: far more than the window
	// of 3 * Detect Mult, 9 numbers.
	bfdSilentJump = 1_000_000

	// Each wait ends on a state of the session. The share of the test's budget
	// is only the bound of a run that fails.
	bfdSilentWaitPercent = 22
	bfdSilentDelay       = 100 * time.Millisecond
)

// The words `show bfd` answers for a session, as an operator reads them.
const (
	bfdSilentShownDown         = "down"
	bfdSilentShownInit         = "init"
	bfdSilentShownUp           = "up"
	bfdSilentShownNeighborDown = "neighbor-signaled-session-down"
)

// bfdSilentPeer is the far end of the session. The scenario that makes it owns
// the socket and closes it.
type bfdSilentPeer struct {
	conn *net.UDPConn
	to   *net.UDPAddr
	seq  uint32
}

// bfdAuthSilentPeerScenario brings the session up, shows that a number outside
// the window is refused while Ze hears the peer, cuts the path, and requires the
// session to come up again although the peer counted far past the window.
//
// RFC 5880 Section 6.8.1: "This variable MUST be set to zero after no packets
// have been received on this session for at least twice the Detection Time."
func bfdAuthSilentPeerScenario(ctx context.Context, plugin *sdk.Plugin) error {
	conn, err := listenBFDUDP03(net.JoinHostPort(addrLoopbackSecond, "0"))
	if err != nil {
		return fmt.Errorf("open the socket of the peer: %w", err)
	}
	defer conn.Close() //nolint:errcheck // fixture teardown
	peer := &bfdSilentPeer{
		conn: conn,
		to:   net.UDPAddrFromAddrPort(netip.AddrPortFrom(netip.MustParseAddr(addrLoopback), bfdPktinfoSingleHop)),
		seq:  5_000,
	}

	if err := peer.bringUp(ctx, plugin); err != nil {
		return fmt.Errorf("first handshake: %w", err)
	}
	if err := peer.requireWindow(ctx, plugin); err != nil {
		return err
	}

	// The path is cut: the peer sends nothing until Ze says the session is down.
	if _, err := bfdSilentAwait(ctx, plugin, "the session goes down on a silent peer", func(session map[string]any) (bool, error) {
		return session[fieldState] == bfdSilentShownDown, nil
	}); err != nil {
		return err
	}

	// The path is back at once, before Ze has forgotten the number.
	peer.seq += bfdSilentJump
	if err := peer.bringUp(ctx, plugin); err != nil {
		return fmt.Errorf("the peer counted %d numbers while its path was cut, and the session does not come back: %w", bfdSilentJump, err)
	}
	fmt.Fprintln(os.Stderr, "OK: the session of a silent peer came back on a number outside its old window")
	return nil
}

// bringUp answers the state that Ze shows, one packet at a time, until the
// session is up.
func (p *bfdSilentPeer) bringUp(ctx context.Context, plugin *sdk.Plugin) error {
	_, err := bfdSilentAwait(ctx, plugin, "the session is up", func(session map[string]any) (bool, error) {
		state := packet.StateDown
		switch session[fieldState] {
		case bfdSilentShownUp:
			return true, nil
		case bfdSilentShownInit:
			state = packet.StateInit
		}
		return false, p.send(session, state, p.next())
	})
	return err
}

// requireWindow sends one authentic Down packet whose number is far outside the
// window, then one inside it, and waits until Ze has counted both. Ze handles
// the packets of a socket in order, so the first one has then been judged. Had
// Ze accepted it, the diagnostic would name the neighbor's Down.
func (p *bfdSilentPeer) requireWindow(ctx context.Context, plugin *sdk.Plugin) error {
	before, err := bfdSessionDetail(ctx, plugin, addrLoopbackSecond)
	if err != nil {
		return err
	}
	counted, ok := before["rx-packets"].(float64)
	if !ok {
		return fmt.Errorf("rx-packets is %#v, not a number", before["rx-packets"])
	}
	if err := p.send(before, packet.StateDown, p.seq+bfdSilentJump); err != nil {
		return err
	}
	if err := p.send(before, packet.StateUp, p.next()); err != nil {
		return err
	}
	after, err := bfdSilentAwait(ctx, plugin, "both packets are counted", func(session map[string]any) (bool, error) {
		seen, held := session["rx-packets"].(float64)
		return held && seen >= counted+2, nil
	})
	if err != nil {
		return err
	}
	if after["diag"] == bfdSilentShownNeighborDown {
		return fmt.Errorf("a Down packet %d numbers ahead was accepted while the peer was heard: %v", bfdSilentJump, after)
	}
	return nil
}

// next answers the number of the next packet. Meticulous authentication wants a
// new one in each.
func (p *bfdSilentPeer) next() uint32 {
	p.seq++
	return p.seq
}

// send writes one Control packet with the Meticulous Keyed SHA1 section of RFC
// 5880 Section 4.4. The digest covers the packet with the key, padded with zero
// octets, in the place of the digest (Section 6.7.4).
func (p *bfdSilentPeer) send(session map[string]any, state packet.State, seq uint32) error {
	discriminator, ok := session["local-discriminator"].(float64)
	if !ok {
		return fmt.Errorf("local-discriminator is %#v, not a number", session["local-discriminator"])
	}
	const sectionLen = 8 + sha1.Size
	var raw [packet.MandatoryLen + sectionLen]byte
	control := packet.Control{
		Version:               packet.Version,
		State:                 state,
		Auth:                  true,
		DetectMult:            3,
		Length:                uint8(len(raw)),
		MyDiscriminator:       bfdSilentDiscr,
		YourDiscriminator:     uint32(discriminator),
		DesiredMinTxInterval:  bfdSilentIntervalUs,
		RequiredMinRxInterval: bfdSilentIntervalUs,
	}
	section := raw[control.WriteTo(raw[:], 0):]
	section[0] = packet.AuthTypeMeticulousKeyedSHA1
	section[1] = sectionLen
	section[2] = bfdSilentKeyID
	binary.BigEndian.PutUint32(section[4:], seq)
	copy(section[8:], bfdSilentSecret)
	digest := sha1.Sum(raw[:]) //nolint:gosec // RFC 5880 Section 6.7.4
	copy(section[8:], digest[:])
	if _, err := p.conn.WriteToUDP(raw[:], p.to); err != nil {
		return fmt.Errorf("send to %s: %w", p.to, err)
	}
	return nil
}

// bfdSilentAwait reads the session until done answers true, and returns it. An
// error of done ends the wait. The error of a wait that ends without an answer
// names what was awaited and the session.
func bfdSilentAwait(ctx context.Context, plugin *sdk.Plugin, awaited string, done func(map[string]any) (bool, error)) (map[string]any, error) {
	var session map[string]any
	var failure error
	reached := false
	Poll(ctx, WaitAttempts(bfdSilentWaitPercent, bfdSilentDelay, 200), bfdSilentDelay, func() bool {
		session, failure = bfdSessionDetail(ctx, plugin, addrLoopbackSecond)
		if failure == nil {
			reached, failure = done(session)
		}
		if failure != nil {
			return true
		}
		return reached
	})
	if failure != nil {
		return nil, fmt.Errorf("wait until %s: %w", awaited, failure)
	}
	if !reached {
		return nil, fmt.Errorf("%s: not reached, the session is %v", awaited, session)
	}
	return session, nil
}
