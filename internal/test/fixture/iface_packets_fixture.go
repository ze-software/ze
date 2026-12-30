// Design: docs/architecture/iface/management.md -- which network instance a packet reaches, seen from the hosts
// Related: register_iface_packets.go -- the registration of these fixtures
// Related: iface_packets_source_linux.go -- the router that sent an ICMP error

package fixture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	packetServeUsage  = "usage: iface/packet-serve <name> <port>|raw [<port>|raw]"
	packetSendUsage   = "usage: iface/packet-send udp|tcp|raw <address> <port>|- answer <name>|no-listener|unreachable <router>"
	packetStreamUsage = "usage: iface/packet-stream <address> <port>"

	// packetRawProtocol is an IP protocol number for experiments (RFC 3692).
	packetRawProtocol = ":253"
	packetNoPort      = "-"

	// packetQuestion is what a UDP or raw packet carries. It MUST hold 8 bytes or more:
	// Linux drops an ICMP error that quotes fewer than 8 bytes after the IP header
	// (icmp_socket_deliver, icmpv6_notify), so a raw socket would never see the refusal of
	// a shorter packet. A UDP packet has 8 bytes of header, so its text can be any length.
	packetQuestion = "who is there"

	packetWait     = time.Second
	packetRetry    = 100 * time.Millisecond
	packetInterval = 5 * time.Millisecond

	packetNoListener  = "no-listener"
	packetAnswer      = "answer"
	packetUnreachable = "unreachable"
)

// packetServer answers each packet it gets with the name of its host. It says once for
// each protocol and port that a packet came. Safe for concurrent use.
type packetServer struct {
	name string

	mu      sync.Mutex
	arrived map[string]bool
	out     io.Writer
}

// note says that a packet of kind came, the first time one does.
func (s *packetServer) note(kind string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.arrived[kind] {
		return nil
	}
	s.arrived[kind] = true
	_, err := io.WriteString(s.out, s.name+": got "+kind+"\n")
	return err
}

// packets answers what comes to socket until the socket is closed.
func (s *packetServer) packets(socket net.PacketConn, kind string) error {
	received := make([]byte, 512)
	for {
		_, sender, err := socket.ReadFrom(received)
		if err != nil {
			return fmt.Errorf("read %s: %w", kind, err)
		}
		if err := s.note(kind); err != nil {
			return err
		}
		// A sender that is gone, or that no route reaches, is not this host's failure:
		// the sender reports that it got no answer.
		_, _ = socket.WriteTo([]byte(s.name), sender) //nolint:errcheck // the sender judges the answer
	}
}

// connections answers each connection to listener until the listener is closed.
func (s *packetServer) connections(listener net.Listener, kind string) error {
	for {
		conn, err := listener.Accept()
		if err != nil {
			return fmt.Errorf("accept %s: %w", kind, err)
		}
		if err := s.note(kind); err != nil {
			return errors.Join(err, conn.Close())
		}
		_, _ = conn.Write([]byte(s.name)) //nolint:errcheck // the sender judges the answer
		_ = conn.Close()                  //nolint:errcheck // the sender judges the answer
	}
}

// packetService is one open socket and the work it does.
type packetService struct {
	close func() error
	serve func() error
}

// work serves until the socket is closed or fails, and says so on ended.
func (s packetService) work(ended chan<- error) { ended <- s.serve() }

// open opens the sockets of one port, or of the raw protocol, for both IP versions. No
// socket is bound to a device or an address.
func (s *packetServer) open(ctx context.Context, port string) ([]packetService, error) {
	var services []packetService
	fail := func(err error) ([]packetService, error) { return nil, errors.Join(err, closePacketServices(services)) }
	var config net.ListenConfig
	for _, version := range []string{"4", "6"} {
		network, address, kind := protocolUDP+version, ":"+port, protocolUDP+version+" "+port
		if port == renderRaw {
			network, address, kind = "ip"+version+packetRawProtocol, "", renderRaw+version
		}
		socket, err := config.ListenPacket(ctx, network, address)
		if err != nil {
			return fail(fmt.Errorf("open %s: %w", kind, err))
		}
		services = append(services, packetService{socket.Close, func() error { return s.packets(socket, kind) }})
		if port == renderRaw {
			continue
		}
		stream := protocolTCP + version + " " + port
		listener, err := config.Listen(ctx, protocolTCP+version, address)
		if err != nil {
			return fail(fmt.Errorf("open %s: %w", stream, err))
		}
		services = append(services, packetService{listener.Close, func() error { return s.connections(listener, stream) }})
	}
	return services, nil
}

func closePacketServices(services []packetService) error {
	var failed error
	for _, service := range services {
		failed = errors.Join(failed, service.close())
	}
	return failed
}

// packetServe implements `le test fixture iface/packet-serve <name> <port>|raw...`. It
// prints `<name>: serving` once every socket is open, and `<name>: got udp4 443` when the
// first such packet comes. It runs until it is stopped.
func packetServe(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New(packetServeUsage)
	}
	server := &packetServer{name: args[0], arrived: make(map[string]bool), out: os.Stdout}
	return server.run(ctx, args[1:])
}

// run serves ports until ctx ends. It returns once every worker it started has ended.
func (s *packetServer) run(ctx context.Context, ports []string) error {
	var services []packetService
	for _, port := range ports {
		opened, err := s.open(ctx, port)
		if err != nil {
			return errors.Join(err, closePacketServices(services))
		}
		services = append(services, opened...)
	}
	if _, err := io.WriteString(s.out, s.name+": serving\n"); err != nil {
		return errors.Join(err, closePacketServices(services))
	}
	ended := make(chan error, len(services))
	for _, service := range services {
		go service.work(ended)
	}
	left := len(services)
	var failed error
	select {
	case <-ctx.Done():
	case failed = <-ended:
		left--
	}
	failed = errors.Join(failed, closePacketServices(services))
	for range left {
		<-ended //nolint:errcheck // Each one ends because its socket is closed.
	}
	return failed
}

// packetSend implements `le test fixture iface/packet-send`. It sends one packet at a
// time until something definite comes back, and fails unless that is the result asked
// for: the answer of a host of that name, the word of the addressed host that nothing
// listens there, or an ICMP error of that router. When nothing comes back it sends
// again, so a neighbor or an address that is not ready yet decides nothing.
func packetSend(ctx context.Context, args []string) error {
	if len(args) < 4 {
		return errors.New(packetSendUsage)
	}
	protocol, address, port, want := args[0], args[1], args[2], strings.Join(args[3:], " ")
	if err := checkPacketRequest(protocol, address, port, args[3:]); err != nil {
		return err
	}
	var got string
	var failed error
	Poll(ctx, WaitAttempts(20, packetWait, 15), packetRetry, func() bool {
		got, failed = sendPacket(ctx, protocol, address, port)
		return failed != nil || got != ""
	})
	target := protocol + " " + address
	if port != packetNoPort {
		target += " " + port
	}
	if failed != nil {
		return fmt.Errorf("%s: %w", target, failed)
	}
	if got == "" {
		return fmt.Errorf("%s: nothing came back, want %s", target, want)
	}
	if got != want {
		return fmt.Errorf("%s: got %s, want %s", target, got, want)
	}
	_, err := os.Stdout.WriteString("OK: " + target + ": " + got + "\n")
	return err
}

func checkPacketRequest(protocol, address, port string, want []string) error {
	if net.ParseIP(address) == nil {
		return fmt.Errorf("%q is no IP address; %s", address, packetSendUsage)
	}
	switch protocol {
	case protocolUDP, protocolTCP:
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return fmt.Errorf("read the port: %w; %s", err, packetSendUsage)
		}
	case renderRaw:
		if port != packetNoPort {
			return fmt.Errorf("a raw packet has no port, so write %s; %s", packetNoPort, packetSendUsage)
		}
	default:
		return fmt.Errorf("unknown protocol %q; %s", protocol, packetSendUsage)
	}
	words := map[string]int{packetNoListener: 1, packetAnswer: 2, packetUnreachable: 2}[want[0]]
	if words != len(want) {
		return fmt.Errorf("cannot expect %q; %s", strings.Join(want, " "), packetSendUsage)
	}
	// Only the UDP socket is asked which router an error came from.
	if want[0] == packetUnreachable && protocol != protocolUDP {
		return fmt.Errorf("only a udp packet can expect %s; %s", packetUnreachable, packetSendUsage)
	}
	return nil
}

// sendPacket sends one packet, or opens one connection, and answers what came back. An
// empty answer says that nothing definite did.
func sendPacket(ctx context.Context, protocol, address, port string) (string, error) {
	network, target := protocol, net.JoinHostPort(address, port)
	if protocol == renderRaw {
		network, target = "ip"+packetRawProtocol, address
	}
	dialer := net.Dialer{Timeout: packetWait}
	conn, err := dialer.DialContext(ctx, network, target)
	if err != nil {
		return packetResult(err, "", nil)
	}
	defer conn.Close() //nolint:errcheck // a probe socket
	if datagrams, isUDP := conn.(*net.UDPConn); isUDP {
		if err := watchPacketErrors(datagrams); err != nil {
			return "", err
		}
	}
	if err := conn.SetDeadline(time.Now().Add(packetWait)); err != nil {
		return "", fmt.Errorf("bound the wait: %w", err)
	}
	if protocol != protocolTCP {
		if _, err := conn.Write([]byte(packetQuestion)); err != nil {
			return packetFailure(conn, err)
		}
	}
	name, err := readPacketName(conn)
	if err != nil {
		return packetFailure(conn, err)
	}
	return packetAnswer + " " + name, nil
}

// readPacketName reads the name a host answered. ReadFrom leaves the IP header of a raw
// packet out, which Read does not.
func readPacketName(conn net.Conn) (string, error) {
	answer := make([]byte, 512)
	if raw, isRaw := conn.(*net.IPConn); isRaw {
		size, _, err := raw.ReadFrom(answer)
		return string(answer[:max(0, size)]), err
	}
	size, err := conn.Read(answer)
	return string(answer[:max(0, size)]), err
}

func packetFailure(conn net.Conn, err error) (string, error) {
	addresses, listErr := net.InterfaceAddrs()
	if listErr != nil {
		return "", fmt.Errorf("list the addresses of this host: %w", listErr)
	}
	var source string
	if datagrams, isUDP := conn.(*net.UDPConn); isUDP {
		router, readErr := packetErrorSource(datagrams)
		if readErr != nil {
			return "", errors.Join(err, readErr)
		}
		source = router
	}
	return packetResult(err, source, addresses)
}

// packetResult answers what err says about the packet. source is the address the ICMP
// error came from, and own holds the addresses of this host: an error the host made
// itself says nothing about the router.
func packetResult(err error, source string, own []net.Addr) (string, error) {
	for _, refused := range []error{syscall.ECONNREFUSED, syscall.ENOPROTOOPT, syscall.EPROTO} {
		if errors.Is(err, refused) {
			return packetNoListener, nil
		}
	}
	for _, lost := range []error{syscall.EHOSTUNREACH, syscall.ENETUNREACH} {
		if !errors.Is(err, lost) {
			continue
		}
		if source == "" {
			return "", nil
		}
		if holdsAddress(own, net.ParseIP(source)) {
			return "", nil
		}
		return packetUnreachable + " " + source, nil
	}
	if late, ok := errors.AsType[net.Error](err); ok && late.Timeout() {
		return "", nil
	}
	return "", err
}

func holdsAddress(addresses []net.Addr, wanted net.IP) bool {
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.Equal(wanted) {
			return true
		}
	}
	return false
}

// packetStream implements `le test fixture iface/packet-stream <address> <port>`. It
// sends a UDP packet every packetInterval until it is stopped, whatever comes back, and
// prints `answer <n> by <name>` each time another host answers than before, with n from 1.
func packetStream(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New(packetStreamUsage)
	}
	return streamPackets(ctx, net.JoinHostPort(args[0], args[1]), os.Stdout)
}

func streamPackets(ctx context.Context, target string, out io.Writer) error {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, protocolUDP, target)
	if err != nil {
		return fmt.Errorf("open a socket to %s: %w", target, err)
	}
	defer conn.Close() //nolint:errcheck // a probe socket
	tick := time.NewTicker(packetInterval)
	defer tick.Stop()
	answer := make([]byte, 512)
	var last string
	changes := 0
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		if err := conn.SetDeadline(time.Now().Add(packetInterval)); err != nil {
			return fmt.Errorf("bound the wait: %w", err)
		}
		// The router can drop the packet or refuse it while it changes. The next packet
		// finds out whether it still does, and the test waits for the answers it needs.
		if _, err := conn.Write([]byte(packetQuestion)); err != nil {
			continue
		}
		size, err := conn.Read(answer)
		if err != nil {
			continue
		}
		name := string(answer[:size])
		if name == last {
			continue
		}
		last = name
		changes++
		if _, err := io.WriteString(out, "answer "+strconv.Itoa(changes)+" by "+name+"\n"); err != nil {
			return err
		}
	}
}
