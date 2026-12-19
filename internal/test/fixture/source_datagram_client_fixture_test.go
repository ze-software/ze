package fixture

import (
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"
)

// datagramService is a UDP service on the loopback. It keeps what it received.
type datagramService struct {
	address string
	mu      sync.Mutex
	packets [][]byte
}

// received answers the packets that reached the service so far.
func (s *datagramService) received() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.packets...)
}

// serveDatagrams answers each packet with what answer returns for it, and drops
// it when that is nil. The first packet is number 1.
func serveDatagrams(t *testing.T, answer func(number int, packet []byte) []byte) *datagramService {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	service := &datagramService{address: conn.LocalAddr().String()}
	var served sync.WaitGroup
	served.Go(func() {
		buffer := make([]byte, sourceDatagramOctetsMax)
		for {
			octets, sender, err := conn.ReadFromUDPAddrPort(buffer)
			if err != nil {
				return
			}
			packet := append([]byte(nil), buffer[:octets]...)
			service.mu.Lock()
			service.packets = append(service.packets, packet)
			number := len(service.packets)
			service.mu.Unlock()
			if reply := answer(number, packet); reply != nil {
				conn.WriteToUDPAddrPort(reply, sender) //nolint:errcheck // the client's read is the assertion
			}
		}
	})
	t.Cleanup(func() {
		conn.Close() //nolint:errcheck // test teardown
		served.Wait()
	})
	return service
}

// alwaysAnswer answers every packet with reply, and drops every one when reply
// is nil.
func alwaysAnswer(reply []byte) func(int, []byte) []byte {
	return func(int, []byte) []byte { return reply }
}

// l2tpMessage builds a control message whose first AVP is a message type.
func l2tpMessage(kind uint16) []byte {
	return plugin16L2TPCtrl(0, 0, 0, 1, plugin16L2TPAVP(true, 0, plugin16L2TPU16(kind)))
}

// radiusAnswer builds a 20-octet RADIUS header.
func radiusAnswer(code, identifier byte) []byte {
	answer := make([]byte, 20)
	answer[0], answer[1], answer[3] = code, identifier, 20
	return answer
}

// VALIDATES: an SCCRP alone counts as an L2TP admission.
// PREVENTS: a StopCCN, or any other packet, read as an admission.
func TestJudgeSourceL2TPAnswer(t *testing.T) {
	cases := []struct {
		name   string
		answer []byte
		want   string
	}{
		{"SCCRP", l2tpMessage(2), ""},
		{"StopCCN", l2tpMessage(4), "the message type is 4"},
		{"another first AVP", plugin16L2TPCtrl(0, 0, 0, 1, plugin16L2TPAVP(true, 9, plugin16L2TPU16(2))), "attribute type 9"},
		{"a bare acknowledgement", plugin16L2TPCtrl(0, 0, 0, 1, nil), "12 octets are too short"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantSourceJudgment(t, judgeSourceL2TPAnswer(c.answer), c.want) })
	}
}

// VALIDATES: a Disconnect-NAK to the request alone counts as a CoA admission.
// PREVENTS: a Disconnect-ACK, or the answer to another request, read as one.
func TestJudgeSourceCoAAnswer(t *testing.T) {
	cases := []struct {
		name   string
		answer []byte
		want   string
	}{
		{"Disconnect-NAK", radiusAnswer(42, sourceCoAIdentifier), ""},
		{"Disconnect-ACK", radiusAnswer(41, sourceCoAIdentifier), "the code is 41"},
		{"another request", radiusAnswer(42, 9), "the Identifier is 9"},
		{"cut short", radiusAnswer(42, sourceCoAIdentifier)[:19], "19 octets are too short"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { wantSourceJudgment(t, judgeSourceCoAAnswer(c.answer), c.want) })
	}
}

// VALIDATES: DATA block 1 with the text, and an ERROR with the code, are the
// only answers each expectation accepts.
// PREVENTS: an ERROR for another reason, such as file not found, read as the
// refusal of the source.
func TestJudgeSourceTFTPAnswer(t *testing.T) {
	const payload = "\x00\x03\x00\x01access payload\n"
	cases := []struct {
		name   string
		words  [2]string
		packet string
		want   string
	}{
		{"the file", [2]string{"data", "payload"}, payload, ""},
		{"another file", [2]string{"data", "other"}, payload, `want "other"`},
		{"block 2", [2]string{"data", "payload"}, "\x00\x03\x00\x02access payload\n", "sent block 2"},
		{"an error for the file", [2]string{"data", "payload"}, "\x00\x05\x00\x02payload\x00", "answered ERROR 2"},
		{"the error", [2]string{"error", "2"}, "\x00\x05\x00\x02Access violation\x00", ""},
		{"another error", [2]string{"error", "2"}, "\x00\x05\x00\x01File not found\x00", "ERROR 1 came back"},
		{"the file for an error", [2]string{"error", "2"}, "\x00\x03\x00\x02payload", "opcode 3 came back"},
		{"an error cut short", [2]string{"error", "2"}, "\x00\x05\x00", "a 3-octet packet"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			expectation, err := parseSourceTFTPExpectation(c.words[0], c.words[1])
			if err != nil {
				t.Fatal(err)
			}
			wantSourceJudgment(t, expectation.judge([]byte(c.packet)), c.want)
		})
	}
}

// wantSourceJudgment fails unless err is nil for an empty text, or holds it.
func wantSourceJudgment(t *testing.T, err error, text string) {
	t.Helper()
	if text != "" {
		wantSourceError(t, err, text)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
}

// VALIDATES: each client refuses a command line it cannot run and prints its
// usage.
// PREVENTS: a mistyped .ci line whose silence passes because nothing that the
// service could answer was sent.
func TestSourceDatagramClientsRefuseTheirArguments(t *testing.T) {
	const server = "127.0.0.1:1"
	cases := []struct {
		name   string
		driver Driver
		args   []string
		want   string
	}{
		{"l2tp, two words", sourceL2TP, []string{"silent", "127.0.0.1"}, "2 arguments"},
		{"l2tp, unknown mode", sourceL2TP, []string{"refused", "127.0.0.1", server}, `"refused" is not a mode`},
		{"l2tp, source by name", sourceL2TP, []string{"silent", "localhost", server}, "source: "},
		{"l2tp, server without a port", sourceL2TP, []string{"silent", "127.0.0.1", "127.0.0.1"}, "server: "},
		{"coa, no secret", sourceCoA, []string{"silent", "127.0.0.1", server}, "3 arguments"},
		{"coa, empty secret", sourceCoA, []string{"silent", "127.0.0.1", server, ""}, "the secret is empty"},
		{"coa, unknown mode", sourceCoA, []string{"admitted", "127.0.0.1", server, "s"}, `"admitted" is not a mode`},
		{"tftp, four words", sourceTFTP, []string{"127.0.0.1", server, "f", "data"}, "4 arguments"},
		{"tftp, no file", sourceTFTP, []string{"127.0.0.1", server, "", "data", "x"}, "the file name is empty"},
		{"tftp, unknown answer", sourceTFTP, []string{"127.0.0.1", server, "f", "oack", "x"}, `"oack" is not an answer`},
		{"tftp, empty text", sourceTFTP, []string{"127.0.0.1", server, "f", "data", ""}, "the expected text is empty"},
		{"tftp, code by name", sourceTFTP, []string{"127.0.0.1", server, "f", "error", "access"}, "error code: "},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := c.driver(t.Context(), c.args)
			wantSourceError(t, err, c.want)
			wantSourceError(t, err, "usage: client/")
		})
	}
}

// VALIDATES: each driver prints the line a .ci asserts when the service behaves
// as the mode says, and prints nothing when it does not.
// PREVENTS: a refused source that the service answers passing as silent.
func TestSourceDatagramClientsPrintTheirVerdict(t *testing.T) {
	sccrp := serveDatagrams(t, alwaysAnswer(l2tpMessage(2))).address
	nak := serveDatagrams(t, alwaysAnswer(radiusAnswer(42, sourceCoAIdentifier))).address
	refusal := serveDatagrams(t, alwaysAnswer([]byte("\x00\x05\x00\x02Access violation\x00"))).address
	dropping := serveDatagrams(t, alwaysAnswer(nil)).address
	cases := []struct {
		name   string
		driver Driver
		args   []string
		want   string
	}{
		{"l2tp admitted", sourceL2TP, []string{"admitted", "127.0.0.1", sccrp}, "OK: 127.0.0.1 got an SCCRP\n"},
		{"l2tp admitted, another answer", sourceL2TP, []string{"admitted", "127.0.0.1", nak}, ""},
		{"l2tp silent", sourceL2TP, []string{"silent", "127.0.0.1", dropping}, "OK: 127.0.0.1 got no answer\n"},
		{"l2tp silent, answered", sourceL2TP, []string{"silent", "127.0.0.1", sccrp}, ""},
		{"coa nak", sourceCoA, []string{"nak", "127.0.0.1", nak, "s"}, "OK: 127.0.0.1 got a Disconnect-NAK\n"},
		{"coa silent", sourceCoA, []string{"silent", "127.0.0.1", dropping, "s"}, "OK: 127.0.0.1 got no answer\n"},
		{"coa silent, answered", sourceCoA, []string{"silent", "127.0.0.1", nak, "s"}, ""},
		{"tftp error", sourceTFTP, []string{"127.0.0.1", refusal, "f", "error", "2"}, "OK: 127.0.0.1 got ERROR 2\n"},
		{"tftp data, refused", sourceTFTP, []string{"127.0.0.1", refusal, "f", "data", "x"}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			printed, err := sourceDriverStdout(t, c.driver, c.args)
			if printed != c.want {
				t.Errorf("printed %q, want %q (error: %v)", printed, c.want, err)
			}
			if passed := err == nil; passed != (c.want != "") {
				t.Errorf("error %v beside %q", err, c.want)
			}
		})
	}
}

// VALIDATES: a source that expects an answer sends one request, waits 5 s for
// the answer, and fails when the service drops that request.
// PREVENTS: a daemon that says it runs and then drops its first requests passing
// because it answers a later one.
func TestSourceDatagramAskFailsOnADroppedRequest(t *testing.T) {
	const request, last = "request", "the last packet"
	drained := make(chan struct{})
	service := serveDatagrams(t, func(number int, packet []byte) []byte {
		if string(packet) == last {
			close(drained)
			return nil
		}
		if number == 1 {
			return nil
		}
		return []byte("late")
	})
	call, err := parseSourceDatagramCall("127.0.0.1", service.address)
	if err != nil {
		t.Fatal(err)
	}
	if call.timeout != sourceClientExchangeTimeout {
		t.Errorf("the source waits %s, want %s", call.timeout, sourceClientExchangeTimeout)
	}
	call.timeout = sourceTestHold
	answer, err := call.ask(t.Context(), []byte(request))
	if err == nil {
		t.Errorf("the source was answered %q after its request was dropped", answer)
	} else {
		wantSourceError(t, err, "no answer within "+sourceTestHold.String())
	}

	// The service reads its packets in order, so once it has read this one it has
	// read every request of the source.
	conn, err := call.open()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close() //nolint:errcheck // test teardown
	if _, err := conn.WriteToUDPAddrPort([]byte(last), call.server); err != nil {
		t.Fatal(err)
	}
	select {
	case <-drained:
	case <-time.After(sourceTestOnce):
		t.Fatal("the last packet did not reach the service")
	}
	packets := service.received()
	if len(packets) != 2 {
		t.Fatalf("the service received %d requests, want 1", len(packets)-1)
	}
	if string(packets[0]) != request {
		t.Errorf("the request is %q, want %q", packets[0], request)
	}
}

// VALIDATES: a silent source sends one request, so the refusal counter that the
// .ci reads afterwards is exactly 1.
// PREVENTS: a repeated request counted twice.
func TestSourceDatagramSilentSendsOnce(t *testing.T) {
	service := serveDatagrams(t, alwaysAnswer(nil))
	if err := sourceL2TP(t.Context(), []string{"silent", "127.0.0.1", service.address}); err != nil {
		t.Fatal(err)
	}
	packets := service.received()
	if len(packets) != 1 {
		t.Fatalf("the service received %d requests, want 1", len(packets))
	}
	if kind := binary.BigEndian.Uint16(packets[0][sourceL2TPMessageTypeIndex:]); kind != 1 {
		t.Errorf("the message type is %d, want SCCRQ (1)", kind)
	}
}

// VALIDATES: the TFTP client sends one octet-mode RRQ and acknowledges block 1.
// PREVENTS: a transfer left open, which the server sends again after the test.
func TestSourceTFTPAcknowledges(t *testing.T) {
	acknowledged := make(chan struct{})
	service := serveDatagrams(t, func(number int, _ []byte) []byte {
		if number == 1 {
			return []byte("\x00\x03\x00\x01payload")
		}
		close(acknowledged)
		return nil
	})
	if err := sourceTFTP(t.Context(), []string{"127.0.0.1", service.address, "hello.txt", "data", "payload"}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-acknowledged:
	case <-time.After(sourceTestOnce):
		t.Fatal("no acknowledgement reached the server")
	}
	packets := service.received()
	if got, want := string(packets[0]), "\x00\x01hello.txt\x00octet\x00"; got != want {
		t.Errorf("the request is %q, want %q", got, want)
	}
	if got, want := string(packets[1]), "\x00\x04\x00\x01"; got != want {
		t.Errorf("the acknowledgement is %q, want %q", got, want)
	}
}
