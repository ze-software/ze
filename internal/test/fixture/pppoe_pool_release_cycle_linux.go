//go:build linux

// Design: docs/architecture/l2tp/subscriber-session-model.md -- pool release on the subscriber teardown topic.
// Related: register_pppoe_pool_release_cycle_linux.go -- registers this driver and its RADIUS server.
// Related: pppoe_redistribute_subscriber_linux.go -- the PPPoE admission and IPCP peer it reuses.
package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// poolCycleRounds is more connect and disconnect rounds than the configured
// pool holds addresses (10.99.24.100 to 10.99.24.101), so a release that
// never returns an address exhausts the pool before the last round.
const poolCycleRounds = 5

var (
	poolCycleFirst = netip.MustParseAddr("10.99.24.100")
	poolCycleLast  = netip.MustParseAddr("10.99.24.101")
)

func poolCyclePPPoEDriver(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("pool release cycle fixture needs the veth peer")
	}
	return Observe(ctx, "pppoe-pool-release-cycle", &sdk.Registration{}, func(ctx context.Context, plugin *sdk.Plugin) error {
		return poolCyclePPPoEScenario(ctx, plugin, args[0])
	})
}

// poolCyclePPPoEScenario brings one subscriber up and down poolCycleRounds
// times on one veth. Each round must be offered a pool address, and each
// teardown must leave no live session before the next round starts, so the
// next round's address can only come from a released one.
func poolCyclePPPoEScenario(ctx context.Context, plugin *sdk.Plugin, access string) error {
	discovery, err := tunnelPPPoEOpen(access)
	if err != nil {
		return err
	}
	defer discovery.close()
	sessionWire, err := tunnelPPPoEOpenEtherType(access, tunnelPPPoESessionEtherType)
	if err != nil {
		return err
	}
	defer sessionWire.close()
	var previousCookie []byte
	for round := range poolCycleRounds {
		number := byte(round + 1)
		peer, cookie, err := redistPPPoEAdmit(ctx, discovery, sessionWire, number, previousCookie)
		if err != nil {
			return fmt.Errorf("round %d: discover PPPoE subscriber: %w", number, err)
		}
		previousCookie = cookie
		address, err := poolCyclePPPoEIPCP(ctx, peer, number)
		if err != nil {
			return fmt.Errorf("round %d of %d (pool holds 2 addresses): %w", number, poolCycleRounds, err)
		}
		if address.Less(poolCycleFirst) {
			return fmt.Errorf("round %d: IPCP assigned %s, below the configured pool start %s", number, address, poolCycleFirst)
		}
		if poolCycleLast.Less(address) {
			return fmt.Errorf("round %d: IPCP assigned %s, above the configured pool end %s", number, address, poolCycleLast)
		}
		if err := redistPPPoEWaitSessions(ctx, plugin, peer.sid); err != nil {
			return fmt.Errorf("round %d: %w", number, err)
		}
		// RFC 2516 Section 5.5: the PADT carries the exact admitted session ID.
		packet := []byte{0x11, 0xa7, 0, 0, 0, 0}
		binary.BigEndian.PutUint16(packet[2:4], peer.sid)
		if err := discovery.send(peer.server, packet); err != nil {
			return fmt.Errorf("round %d: send PADT: %w", number, err)
		}
		if err := redistPPPoEWaitSessions(ctx, plugin); err != nil {
			return fmt.Errorf("round %d: teardown: %w", number, err)
		}
	}
	_, err = fmt.Fprintln(os.Stderr, "OK: every PPPoE teardown returned its pool address across more rounds than the pool holds")
	return err
}

// poolCyclePPPoEIPCP authenticates by PAP, then asks IPCP for an address and
// accepts the one Ze offers in its Configure-Nak. It answers the address Ze
// acknowledged; a pool that has none left answers no usable offer and the
// round fails.
func poolCyclePPPoEIPCP(ctx context.Context, peer *tunnelRealmPeer, number byte) (netip.Addr, error) {
	if err := peer.sendConfigureRequest(); err != nil {
		return netip.Addr{}, err
	}
	deadline := time.Now().Add(30 * time.Second)
	var papSent, ipcpSent, remoteAck bool
	var acked, requested netip.Addr
	var ipcpID byte
	sendIPCP := func(address netip.Addr) error {
		ipcpID++
		requested = address
		option := append([]byte{3, 6}, address.AsSlice()...)
		return peer.sendPPP(redistPPPoEIPCP, tunnelPPPControl(1, ipcpID, option))
	}
	for time.Now().Before(deadline) {
		if err := ctx.Err(); err != nil {
			return netip.Addr{}, err
		}
		protocol, packet, err := peer.wire.readSession(peer.sid)
		if err != nil {
			if errors.Is(err, unix.EAGAIN) {
				continue
			}
			return netip.Addr{}, err
		}
		code, id, body, ok := tunnelPPPControlParse(packet)
		if !ok {
			continue
		}
		switch protocol {
		case tunnelPPPProtocolLCP:
			if err := peer.handleLCP(code, id, body); err != nil {
				return netip.Addr{}, err
			}
			if peer.opened && !papSent {
				const user = "pool-cycle"
				const password = "fixture-password"
				credentials := append([]byte{byte(len(user))}, user...)
				credentials = append(credentials, byte(len(password)))
				credentials = append(credentials, password...)
				if err := peer.sendPPP(redistPPPoEPAP, tunnelPPPControl(1, number, credentials)); err != nil {
					return netip.Addr{}, err
				}
				papSent = true
			}
		case redistPPPoEPAP:
			if !papSent {
				return netip.Addr{}, fmt.Errorf("PAP verdict code %d arrived before the fixture sent credentials", code)
			}
			if id != number {
				return netip.Addr{}, fmt.Errorf("PAP verdict for identifier %d, want %d", id, number)
			}
			if code != 2 {
				return netip.Addr{}, fmt.Errorf("PAP verdict code %d, want Authenticate-Ack (2)", code)
			}
			if !ipcpSent {
				if err := sendIPCP(netip.IPv4Unspecified()); err != nil {
					return netip.Addr{}, err
				}
				ipcpSent = true
			}
		case redistPPPoEIPCP:
			switch code {
			case 1:
				if err := peer.sendPPP(redistPPPoEIPCP, tunnelPPPControl(2, id, body)); err != nil {
					return netip.Addr{}, err
				}
				remoteAck = true
			case 2, 3:
				if !ipcpSent {
					continue
				}
				if id != ipcpID {
					// An answer to an earlier request, superseded by the last one.
					continue
				}
				address, ok := netip.AddrFromSlice(tunnelIPCPAddress(body))
				if !ok {
					return netip.Addr{}, fmt.Errorf("IPCP code %d carried no IP-Address option", code)
				}
				if address.Unmap().IsUnspecified() {
					return netip.Addr{}, fmt.Errorf("IPCP code %d offered 0.0.0.0: the pool gave no address", code)
				}
				if code == 3 {
					if err := sendIPCP(address.Unmap()); err != nil {
						return netip.Addr{}, err
					}
					continue
				}
				if address.Unmap() != requested {
					return netip.Addr{}, errors.New("IPCP Ack replaced the requested address instead of acknowledging it")
				}
				acked = requested
			default:
				return netip.Addr{}, fmt.Errorf("IPCP answered code %d: the pool offered no address", code)
			}
		}
		if acked.IsValid() && remoteAck {
			return acked, nil
		}
	}
	return netip.Addr{}, fmt.Errorf("PPP did not negotiate IPCP on sid %d (PAP sent %t, IPCP sent %t, acknowledged %s, peer acked %t)",
		peer.sid, papSent, ipcpSent, acked, remoteAck)
}

// poolCyclePPPoERadius accepts the pool-cycle user with no Framed-IP-Address,
// so every address comes from the configured local pool, and answers any
// accounting request.
func poolCyclePPPoERadius(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("pool release cycle RADIUS needs the port and shared key")
	}
	port, err := tunnelArgPort(args, 0)
	if err != nil {
		return err
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		return err
	}
	defer conn.Close() //nolint:errcheck // owned fixture socket
	var buffer [4096]byte
	for ctx.Err() == nil {
		if err := conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
			return err
		}
		n, remote, err := conn.ReadFromUDP(buffer[:])
		if err != nil {
			if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
				continue
			}
			return err
		}
		if n < 20 {
			return errors.New("RADIUS request shorter than its 20-octet header")
		}
		if n != int(binary.BigEndian.Uint16(buffer[2:4])) {
			return errors.New("RADIUS request length field disagrees with the datagram")
		}
		request := buffer[:n]
		var attributes []byte
		var code byte
		switch request[0] {
		case 1:
			username, _ := tunnelRadiusValue(tunnelRadiusDescribe(request), "User-Name")
			if username != "pool-cycle" {
				return fmt.Errorf("unexpected PPPoE RADIUS user %q", username)
			}
			code = 2
			attributes = tunnelRadiusUint32Attr(6, 2)
			attributes = append(attributes, tunnelRadiusUint32Attr(7, 1)...)
		case 4:
			code = 5
		default:
			return fmt.Errorf("unexpected RADIUS code %d", request[0])
		}
		if _, err := conn.WriteToUDP(tunnelRadiusAnswer(code, request, attributes, []byte(args[1])), remote); err != nil {
			return err
		}
	}
	return nil
}
