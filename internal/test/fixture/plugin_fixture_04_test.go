package fixture

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"strconv"
	"testing"
	"time"
)

func TestPluginFixture04BMPClientFrames(t *testing.T) {
	initiation := bmpInitiation04()
	if initiation[0] != 3 || initiation[5] != 4 || int(binary.BigEndian.Uint32(initiation[1:5])) != len(initiation) {
		t.Fatalf("invalid initiation header: %x", initiation[:6])
	}
	// RFC 7854 Section 4.3: "The sysDescr and sysName Information TLVs MUST be
	// sent". Walk the TLVs and require both types.
	seen := map[uint16]bool{}
	for off := 6; off+4 <= len(initiation); {
		kind := binary.BigEndian.Uint16(initiation[off : off+2])
		size := int(binary.BigEndian.Uint16(initiation[off+2 : off+4]))
		seen[kind] = true
		off += 4 + size
	}
	if !seen[1] || !seen[2] {
		t.Fatalf("initiation TLV types %v, want sysDescr (1) and sysName (2)", seen)
	}
	peerUp := bmpPeerUp04()
	if peerUp[0] != 3 || peerUp[5] != 3 || len(peerUp) != 6+42+16+4+29+29 {
		t.Fatalf("invalid peer-up frame: type=%d len=%d", peerUp[5], len(peerUp))
	}
	route := bmpRouteMonitoring04()
	if route[5] != 0 || !validateMonitoring04(route[6:]) {
		t.Fatalf("invalid route-monitoring frame: %x", route)
	}
	peerDown := bmpPeerDown04()
	if peerDown[5] != 2 || len(peerDown) != 6+42+1 || peerDown[len(peerDown)-1] != 5 {
		t.Fatalf("invalid peer-down frame: %x", peerDown)
	}
}

func TestPluginFixture04CollectorValidators(t *testing.T) {
	update := bgpUpdate04()
	mirror := make([]byte, 42+4+len(update))
	binary.BigEndian.PutUint16(mirror[42:44], 0)
	binary.BigEndian.PutUint16(mirror[44:46], uint16(len(update)))
	copy(mirror[46:], update)
	if !validateMirroring04(mirror) {
		t.Fatal("valid route-mirroring payload rejected")
	}

	realOpen := func(asn uint16) []byte {
		open := append(bgpOpen04(asn), 0)
		binary.BigEndian.PutUint16(open[16:18], uint16(len(open)))
		return open
	}
	peerUp := make([]byte, 42+16+4)
	peerUp = append(peerUp, realOpen(65000)...)
	peerUp = append(peerUp, realOpen(65001)...)
	if !validatePeerUp04(peerUp) {
		t.Fatal("real peer-up OPEN payloads rejected")
	}
	peerUp[len(peerUp)-1] = 1
	binary.BigEndian.PutUint16(peerUp[42+16+4+30+16:42+16+4+30+18], 29)
	if validatePeerUp04(peerUp) {
		t.Fatal("malformed received OPEN accepted")
	}
}

func TestPluginFixture04CollectorDriver(t *testing.T) {
	t.Chdir(t.TempDir())
	reservation, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address, ok := reservation.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("a tcp listener answered %T, want *net.TCPAddr", reservation.Addr())
	}
	port := address.Port
	if err := reservation.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- bmpCollector04("monitoring")(context.Background(), []string{strconv.Itoa(port)})
	}()
	var conn net.Conn
	deadline := time.Now().Add(5 * time.Second)
	for conn == nil && time.Now().Before(deadline) {
		dialer := net.Dialer{Timeout: 100 * time.Millisecond}
		conn, _ = dialer.DialContext(t.Context(), "tcp", "127.0.0.1:"+strconv.Itoa(port))
	}
	if conn == nil {
		t.Fatal("collector did not listen")
	}
	frame := bmpRouteMonitoring04()
	copy(frame[len(frame)-4:], []byte{24, 10, 20, 30})
	if _, err := conn.Write(frame); err != nil {
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("collector did not finish")
	}
}

// The collector must wait past replay EOR and refuse outbound or unrelated routes.
func TestBMPMonitoringRequiresReceivedPrefix(t *testing.T) {
	prefix := []byte{24, 10, 20, 30}
	frame := bmpRouteMonitoring04()[6:]
	if monitoringPrefix04(frame, prefix) {
		t.Fatal("an unrelated announcement satisfied the collector")
	}
	copy(frame[len(frame)-4:], prefix)
	if !monitoringPrefix04(frame, prefix) {
		t.Fatal("the received test prefix did not satisfy the collector")
	}
	frame[1] = 0x10
	if monitoringPrefix04(frame, prefix) {
		t.Fatal("Adj-RIB-Out monitoring satisfied received-route evidence")
	}
	frame[1] = 0
	eor := append(append([]byte(nil), frame[:42+19]...), 0, 0, 0, 0)
	binary.BigEndian.PutUint16(eor[42+16:42+18], 23)
	if !validateMonitoring04(eor) {
		t.Fatal("a valid End-of-RIB was reported malformed")
	}
	if monitoringPrefix04(eor, prefix) {
		t.Fatal("End-of-RIB satisfied the route observation")
	}
	if monitoringPrefix04(frame[:len(frame)-1], prefix) {
		t.Fatal("a truncated prefix satisfied the route observation")
	}
}

// VALIDATES: the Loc-RIB collector behind test/plugin/bmp-locrib.ci answers
// success only for a Loc-RIB Route Monitoring that carries the peer's route.
// PREVENTS: the .ci passing on the End-of-RIB that closes a Loc-RIB dump taken
// before the route reached the RIB (a well-formed 23-octet UPDATE), on an
// unrelated route, or on a per-peer (Peer Type 0) copy of the right route.
func TestBMPLocRIBCollectorRequiresThePeerRoute(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir()) // the collector writes its marker under os.TempDir
	locRIB := func(frame []byte) []byte {
		frame[6] = 3 // RFC 9069 Section 4.1: Peer Type 3 is Loc-RIB.
		return frame
	}
	route := func(prefix []byte) []byte {
		frame := bmpRouteMonitoring04()
		copy(frame[len(frame)-4:], prefix)
		return frame
	}
	// RFC 4724 Section 2: the IPv4 unicast End-of-RIB is an UPDATE with no
	// withdrawn routes, no path attributes and no NLRI.
	endOfRIB := append(bytes.Repeat([]byte{0xff}, 16), 0, 23, 2, 0, 0, 0, 0)
	eor := locRIB(bmpHeader04(0, append(bmpPeerHeader04(), endOfRIB...)))

	cases := []struct {
		name   string
		frames [][]byte
		accept bool
	}{
		{"end-of-rib alone", [][]byte{eor}, false},
		{"unrelated route", [][]byte{locRIB(route([]byte{24, 10, 0, 0}))}, false},
		{"per-peer copy of the route", [][]byte{route(scenarioPrefix04())}, false},
		{"end-of-rib then the route", [][]byte{eor, locRIB(route(scenarioPrefix04()))}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := collect04(t, "locrib", tc.frames...)
			if tc.accept {
				if err != nil {
					t.Fatalf("the peer's Loc-RIB route was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("the collector accepted a feed that carries no Loc-RIB route for the peer's prefix")
			}
		})
	}
}

// collect04 runs the collector in mode on a free port, writes frames to it over
// one connection, closes the connection, and returns the collector's verdict.
func collect04(t *testing.T, mode string, frames ...[]byte) error {
	t.Helper()
	reservation, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address, ok := reservation.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("a tcp listener answered %T, want *net.TCPAddr", reservation.Addr())
	}
	port := strconv.Itoa(address.Port)
	if err := reservation.Close(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- bmpCollector04(mode)(context.Background(), []string{port})
	}()
	var conn net.Conn
	deadline := time.Now().Add(5 * time.Second)
	for conn == nil && time.Now().Before(deadline) {
		dialer := net.Dialer{Timeout: 100 * time.Millisecond}
		conn, _ = dialer.DialContext(t.Context(), "tcp", "127.0.0.1:"+port)
	}
	if conn == nil {
		t.Fatal("collector did not listen")
	}
	for _, frame := range frames {
		if _, err := conn.Write(frame); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("collector did not finish")
	}
	return nil
}
