//go:build linux

// Design: docs/architecture/l2tp/bng-5-pppoe.md -- Linux PPPoE dataplane functional fixtures

package fixture

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/textbuf"
)

func init() {
	Register("pppoe/basic", tunnelPPPoEBasic)
	Register("pppoe/concurrent-l2tp", tunnelPPPoEConcurrent)
	Register("pppoe/vlan", tunnelPPPoEVLAN)
}

// tunnelPPPoEDefaultInterface is the veth end every PPPoE fixture personality
// reads from when TEST_IFACE is unset, matching test/pppoe's own veth-sub name.
const tunnelPPPoEDefaultInterface = "veth-sub"

// Socket operations can be interrupted by the runtime under stress. Bound the
// immediate retries so the caller can still check its context and phase budget.
const tunnelPPPoESocketAttempts = 4

type tunnelPPPoEWire struct {
	fd        int
	ifindex   int
	mac       net.HardwareAddr
	etherType uint16
}

// tunnelPPPoEOpen opens the discovery stage socket (RFC 2516 Section 4,
// ETHER_TYPE 0x8863).
func tunnelPPPoEOpen(interfaceName string) (*tunnelPPPoEWire, error) {
	return tunnelPPPoEOpenEtherType(interfaceName, tunnelPPPoEEtherType)
}

// tunnelPPPoEOpenEtherType opens a packet socket on interfaceName that sends
// and receives only frames of etherType: 0x8863 for discovery, 0x8864 for the
// session stage.
func tunnelPPPoEOpenEtherType(interfaceName string, etherType uint16) (*tunnelPPPoEWire, error) {
	link, err := net.InterfaceByName(interfaceName)
	if err != nil {
		return nil, err
	}
	protocol := tunnelNetwork16(etherType)
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_RAW|unix.SOCK_CLOEXEC, int(protocol))
	if err != nil {
		return nil, fmt.Errorf("open PPPoE packet socket: %w", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: protocol, Ifindex: link.Index}); err != nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("bind PPPoE packet socket to %s: %w", interfaceName, err)
	}
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &unix.Timeval{Sec: 1}); err != nil {
		_ = unix.Close(fd)
		return nil, err
	}
	return &tunnelPPPoEWire{fd: fd, ifindex: link.Index, mac: append(net.HardwareAddr(nil), link.HardwareAddr...), etherType: etherType}, nil
}

func tunnelNetwork16(value uint16) uint16 { return value<<8 | value>>8 }

func (wire *tunnelPPPoEWire) close() { _ = unix.Close(wire.fd) }

func (wire *tunnelPPPoEWire) send(destination net.HardwareAddr, payload []byte) error {
	frame := make([]byte, 14+len(payload))
	copy(frame[:6], destination)
	copy(frame[6:12], wire.mac)
	binary.BigEndian.PutUint16(frame[12:14], wire.etherType)
	copy(frame[14:], payload)
	var address [8]byte
	copy(address[:], destination)
	target := &unix.SockaddrLinklayer{
		Protocol: tunnelNetwork16(wire.etherType), Ifindex: wire.ifindex,
		Halen: 6, Addr: address,
	}
	for range tunnelPPPoESocketAttempts {
		err := unix.Sendto(wire.fd, frame, 0, target)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
	return fmt.Errorf("send PPPoE frame interrupted repeatedly: %w", unix.EINTR)
}

func (wire *tunnelPPPoEWire) readFrame(buffer []byte) (int, error) {
	for range tunnelPPPoESocketAttempts {
		n, _, err := unix.Recvfrom(wire.fd, buffer, 0)
		if !errors.Is(err, unix.EINTR) {
			return n, err
		}
	}
	return 0, fmt.Errorf("read PPPoE frame interrupted repeatedly: %w", unix.EINTR)
}

func (wire *tunnelPPPoEWire) read() (net.HardwareAddr, byte, uint16, map[uint16][]byte, error) {
	buffer := make([]byte, 1518)
	for {
		n, err := wire.readFrame(buffer)
		if err != nil {
			return nil, 0, 0, nil, err
		}
		frame := buffer[:n]
		if len(frame) < 20 || bytes.Equal(frame[6:12], wire.mac) {
			continue
		}
		payload := frame[14:]
		length := int(binary.BigEndian.Uint16(payload[4:6]))
		if 6+length > len(payload) {
			continue
		}
		return append(net.HardwareAddr(nil), frame[6:12]...), payload[1], binary.BigEndian.Uint16(payload[2:4]), tunnelPPPoEParseTags(payload[6 : 6+length]), nil
	}
}

func (wire *tunnelPPPoEWire) exchange(ctx context.Context, destination net.HardwareAddr, payload []byte, wanted byte, attempts int) (net.HardwareAddr, uint16, map[uint16][]byte, error) {
	for range attempts {
		if err := ctx.Err(); err != nil {
			return nil, 0, nil, err
		}
		if err := wire.send(destination, payload); err != nil {
			return nil, 0, nil, err
		}
		source, code, sid, tags, err := wire.read()
		if err != nil {
			if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EWOULDBLOCK) {
				continue
			}
			return nil, 0, nil, err
		}
		if code == wanted {
			return source, sid, tags, nil
		}
		fmt.Fprintf(os.Stderr, "ignoring unexpected code 0x%02x\n", code)
	}
	return nil, 0, nil, errors.New("exchange attempt budget exhausted")
}

func tunnelPPPoEDiscover(ctx context.Context, wire *tunnelPPPoEWire, hostUniq []byte) (net.HardwareAddr, map[uint16][]byte, error) {
	return tunnelPPPoEDiscoverService(ctx, wire, hostUniq, "")
}

// tunnelPPPoEDiscoverService sends a PADI carrying the given Service-Name (RFC
// 2516 Section 5.1: an empty string is the "any service" tag) and waits for the
// matching PADO.
func tunnelPPPoEDiscoverService(
	ctx context.Context,
	wire *tunnelPPPoEWire,
	hostUniq []byte,
	service string,
) (net.HardwareAddr, map[uint16][]byte, error) {
	broadcast := net.HardwareAddr{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	packet := tunnelPPPoEPacket(tunnelPPPoEPADI, nil, hostUniq, service)
	server, _, tags, err := wire.exchange(ctx, broadcast, packet, tunnelPPPoEPADO, 15)
	return server, tags, err
}

func tunnelPPPoEBasic(ctx context.Context, _ []string) error {
	interfaceName := os.Getenv("TEST_IFACE")
	if interfaceName == "" {
		interfaceName = tunnelPPPoEDefaultInterface
	}
	wire, err := tunnelPPPoEOpen(interfaceName)
	if err != nil {
		return err
	}
	defer wire.close()
	server, tags, err := tunnelPPPoEDiscover(ctx, wire, []byte{0x42, 0x42})
	if err != nil {
		return errors.New("no PADO received")
	}
	if tags[tunnelPPPoEACName] == nil {
		return errors.New("PADO missing AC-Name")
	}
	if tags[tunnelPPPoEACCookie] == nil {
		return errors.New("PADO missing AC-Cookie")
	}
	fmt.Printf("OK: PADO received, AC-Name=%s\n", tags[tunnelPPPoEACName])
	var sid uint16
	for range 6 {
		_, sid, _, err = wire.exchange(ctx, server, tunnelPPPoEPacket(tunnelPPPoEPADR, tags[tunnelPPPoEACCookie], []byte{0x42, 0x42}, ""), tunnelPPPoEPADS, 2)
		if err == nil {
			break
		}
		server, tags, err = tunnelPPPoEDiscover(ctx, wire, []byte{0x42, 0x42})
		if err != nil {
			return errors.New("AC stopped answering PADI while retrying PADR")
		}
	}
	if err != nil {
		return errors.New("no PADS received for valid AC-Cookie")
	}
	if sid == 0 {
		return errors.New("PADS session ID is 0")
	}
	fmt.Printf("OK: PADS received, session-id=%d\n", sid)
	forged := tunnelPPPoEPacket(tunnelPPPoEPADR, make([]byte, 32), []byte{0x43, 0x43}, "")
	if err := wire.send(server, forged); err != nil {
		return err
	}
	_, code, badSID, _, readErr := wire.read()
	if readErr == nil {
		return fmt.Errorf("forged cookie answered with code 0x%02x sid=%d", code, badSID)
	}
	if !errors.Is(readErr, unix.EAGAIN) && !errors.Is(readErr, unix.EWOULDBLOCK) {
		return readErr
	}
	fmt.Println("OK: forged AC-Cookie PADR silently dropped")
	return nil
}

func tunnelPPPoEVLAN(ctx context.Context, _ []string) error {
	interfaceName := os.Getenv("TEST_IFACE")
	if interfaceName == "" {
		interfaceName = "veth-sub.100"
	}
	wire, err := tunnelPPPoEOpen(interfaceName)
	if err != nil {
		return err
	}
	defer wire.close()
	server, tags, err := tunnelPPPoEDiscover(ctx, wire, []byte{0x44, 0x44})
	if err != nil {
		return fmt.Errorf("no PADO received on %s", interfaceName)
	}
	if tags[tunnelPPPoEACCookie] == nil {
		return errors.New("PADO missing AC-Cookie")
	}
	fmt.Println("OK: PADO received on VLAN interface")
	var sid uint16
	for range 6 {
		_, sid, _, err = wire.exchange(ctx, server, tunnelPPPoEPacket(tunnelPPPoEPADR, tags[tunnelPPPoEACCookie], []byte{0x44, 0x44}, ""), tunnelPPPoEPADS, 2)
		if err == nil {
			break
		}
		server, tags, err = tunnelPPPoEDiscover(ctx, wire, []byte{0x44, 0x44})
		if err != nil {
			return errors.New("AC stopped answering PADI while retrying PADR")
		}
	}
	if err != nil {
		return errors.New("no PADS received on VLAN interface")
	}
	if sid == 0 {
		return errors.New("PADS session ID is 0")
	}
	fmt.Printf("OK: PADS received on VLAN, session-id=%d\n", sid)
	return nil
}

// tunnelPPPoEServiceName dials Ze's AC twice over one PADI/PADO exchange: once
// with the service the AC is configured to accept, and once with a different,
// unconfigured one. RFC 2516 Section 5.3/5.4 requires the AC to accept the
// first and refuse the second with a Service-Name-Error tag and session id
// 0x0000 (server.go, handlePADR, reasonServiceNameMismatch).
func tunnelPPPoEServiceName(ctx context.Context, _ []string) error {
	interfaceName := os.Getenv("TEST_IFACE")
	if interfaceName == "" {
		interfaceName = tunnelPPPoEDefaultInterface
	}
	wire, err := tunnelPPPoEOpen(interfaceName)
	if err != nil {
		return err
	}
	defer wire.close()

	const matchService = "internet"
	server, tags, err := tunnelPPPoEDiscoverService(ctx, wire, []byte{0x50, 0x50}, matchService)
	if err != nil {
		return fmt.Errorf("no PADO received for service %q: %w", matchService, err)
	}
	cookie := tags[tunnelPPPoEACCookie]
	if cookie == nil {
		return errors.New("PADO missing AC-Cookie")
	}

	_, sid, padsTags, err := wire.exchange(
		ctx, server,
		tunnelPPPoEPacket(tunnelPPPoEPADR, cookie, []byte{0x50, 0x50}, matchService),
		tunnelPPPoEPADS, 6,
	)
	if err != nil {
		return fmt.Errorf("no PADS received for matching service %q: %w", matchService, err)
	}
	if sid == 0 {
		return fmt.Errorf("matching service %q was refused (PADS session id 0)", matchService)
	}
	if string(padsTags[tunnelPPPoEService]) != matchService {
		return fmt.Errorf("PADS Service-Name = %q, want %q", padsTags[tunnelPPPoEService], matchService)
	}
	var tb textbuf.Buffer
	tb.Str("OK: matching service ").Quoted(matchService).Str(" accepted, session-id=").Uint(uint64(sid)).Byte('\n')
	if err := tb.StdOut(); err != nil {
		return err
	}

	const mismatchService = "voice"
	_, badSID, badTags, err := wire.exchange(
		ctx, server,
		tunnelPPPoEPacket(tunnelPPPoEPADR, cookie, []byte{0x51, 0x51}, mismatchService),
		tunnelPPPoEPADS, 6,
	)
	if err != nil {
		return fmt.Errorf("no PADS received for mismatched service %q: %w", mismatchService, err)
	}
	if badSID != 0 {
		return fmt.Errorf("mismatched service %q was accepted with session id %d", mismatchService, badSID)
	}
	if _, ok := badTags[tunnelPPPoEServiceNameError]; !ok {
		return fmt.Errorf("PADS for mismatched service %q carries no Service-Name-Error tag: %#v", mismatchService, badTags)
	}
	tb.Reset().Str("OK: mismatched service ").Quoted(mismatchService).Str(" refused with Service-Name-Error\n")
	return tb.StdOut()
}

func tunnelPPPoEConcurrent(ctx context.Context, args []string) error {
	port, err := tunnelArgPort(args, 0)
	if err != nil {
		return err
	}
	conn, target, err := tunnelL2TPDial(port)
	if err != nil {
		return err
	}
	reply, _, err := tunnelL2TPExchange(ctx, conn, target, tunnelL2TPSCCRQ(0x0abc, "concurrent-test", nil), 15, time.Second)
	_ = conn.Close()
	if err != nil {
		return errors.New("no L2TP SCCRP received")
	}
	avps, err := tunnelL2TPParseAVPs(reply)
	if err != nil || tunnelL2TPMessageType(avps) != 2 {
		return errors.New("no L2TP SCCRP received")
	}
	fmt.Println("OK: L2TP SCCRP received")
	interfaceName := os.Getenv("TEST_IFACE")
	if interfaceName == "" {
		interfaceName = tunnelPPPoEDefaultInterface
	}
	wire, err := tunnelPPPoEOpen(interfaceName)
	if err != nil {
		return err
	}
	defer wire.close()
	if _, _, err := tunnelPPPoEDiscover(ctx, wire, []byte{0x45, 0x45}); err != nil {
		return errors.New("no PPPoE PADO received")
	}
	fmt.Println("OK: PPPoE PADO received")
	fmt.Println("OK: both subsystems active concurrently")
	return nil
}
