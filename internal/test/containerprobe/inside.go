// Design: docs/architecture/container/network.md -- the container network a container dials out of
// Related: hostcheck.go -- the table that names the inside, peer-line and peer-source modes
// Related: netns_linux.go -- enterNetwork, which moves the probe's thread into the container's namespace
// Related: serve.go -- dialWithin, readAnswer and answerLine, which these modes dial and answer with
// Related: policy.go -- blocked, which the inside mode runs from the container's namespace

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The bounds of the inside modes: one connection attempt, and the resolve
// mode's queries, each awaited for resolveWait.
const (
	insideDialTimeout = 5 * time.Second
	resolveAttempts   = 30
	resolveWait       = 500 * time.Millisecond
	resolveIDBase     = 0x1200
	// dnsAnswerOctetsMax is the largest answer read: an EDNS-sized buffer,
	// far above an answer of a few A records.
	dnsAnswerOctetsMax = 4096
	dnsPort            = 53
	dnsHeaderOctets    = 12
	dnsLabelOctetsMax  = 63
)

// inside runs one action from the network namespace of container name, as a
// program in the container would: it moves its own thread there first.
//
//   - read ADDRESS PORT: one connection, and the one line the peer answers.
//   - blocked ADDRESS PORT: one connection attempt that gets no answer.
//   - resolve SERVER QNAME ADDRESS: an A query to SERVER, whose answer must
//     hold ADDRESS.
func inside(args []string) bool {
	name, action := args[0], args[1]
	pid, err := containerPID(name)
	if err != nil {
		return judge("the process of "+name+" is found", false, err.Error())
	}
	if err := enterNetwork(filepath.Join(procRoot, pid, "ns", "net")); err != nil {
		return judge("the probe enters the network namespace of "+name, false, err.Error())
	}
	switch action {
	case "read":
		if len(args) == 4 {
			return insideRead(args[2], args[3])
		}
	case "blocked":
		if len(args) == 4 {
			return blocked(args[2], args[3])
		}
	case "resolve":
		if len(args) == 5 {
			return resolve(args[2], args[3], args[4])
		}
	}
	fail("probe inside: no action " + strconv.Quote(action) + " with " + strconv.Itoa(len(args)-2) + " arguments: read|blocked ADDRESS PORT, resolve SERVER QNAME ADDRESS")
	return false
}

// insideRead makes one connection to ADDRESS:PORT and prints the one line
// the peer answers.
func insideRead(address, port string) bool {
	target := net.JoinHostPort(address, port)
	connection, err := dialWithin(target, insideDialTimeout)
	if err != nil {
		return judge("a connection to "+target+" opens", false, err.Error())
	}
	defer connection.Close() //nolint:errcheck // the line read is the verdict, not the close
	fmt.Println("probe: connected to " + target)
	line, err := readAnswer(connection)
	if err != nil {
		return judge("the peer at "+target+" answers a line", false, err.Error())
	}
	fmt.Println("probe: read " + line)
	return true
}

// resolve sends an A query for qname to server, port 53, until an answer to
// it holds want, at most resolveAttempts times. Each attempt is a new query
// with its own identifier, so a late answer to an earlier one is not taken.
func resolve(server, qname, want string) bool {
	serverAddress, err := netip.ParseAddr(server)
	if err != nil {
		fail("probe inside resolve: SERVER " + strconv.Quote(server) + " is not an address")
	}
	wantAddress, err := netip.ParseAddr(want)
	if err != nil {
		fail("probe inside resolve: ADDRESS " + strconv.Quote(want) + " is not an address")
	}
	var config net.ListenConfig
	socket, err := config.ListenPacket(context.Background(), "udp4", "0.0.0.0:0")
	if err != nil {
		return judge("a UDP socket opens", false, err.Error())
	}
	defer socket.Close() //nolint:errcheck // the answer read is the verdict, not the close
	destination := net.UDPAddrFromAddrPort(netip.AddrPortFrom(serverAddress, dnsPort))
	buffer := make([]byte, dnsAnswerOctetsMax)
	last := "no attempt"
	for attempt := range resolveAttempts {
		id := uint16(resolveIDBase + attempt)
		query, err := dnsQuery(id, qname)
		if err != nil {
			fail("probe inside resolve: " + err.Error())
		}
		if _, err := socket.WriteTo(query, destination); err != nil {
			last = err.Error()
			continue
		}
		if err := socket.SetReadDeadline(time.Now().Add(resolveWait)); err != nil {
			return judge("the read of the answer is bounded", false, err.Error())
		}
		octets, _, err := socket.ReadFrom(buffer)
		if err != nil {
			last = err.Error()
			continue
		}
		rcode, addresses, err := dnsAnswers(buffer[:octets], id)
		if err != nil {
			last = err.Error()
			continue
		}
		texts := make([]string, 0, len(addresses))
		for _, address := range addresses {
			texts = append(texts, address.String())
		}
		if rcode == 0 && slices.Contains(addresses, wantAddress) {
			fmt.Println("probe: " + server + " answered " + qname + " with [" + strings.Join(texts, " ") + "] at attempt " + strconv.Itoa(attempt+1))
			return true
		}
		last = "rcode " + strconv.Itoa(rcode) + ", addresses [" + strings.Join(texts, " ") + "]"
	}
	return judge(server+" answered "+qname+" with "+want, false, last)
}

// dnsQuery answers a recursive query (RFC 1035 section 4.1) with identifier
// id for the A record of name, class IN.
//
//	0       2       4         6         8         10        12
//	| ID    | flags | QDCOUNT | ANCOUNT | NSCOUNT | ARCOUNT | QNAME ... | QTYPE | QCLASS |
func dnsQuery(id uint16, name string) ([]byte, error) {
	query := make([]byte, dnsHeaderOctets, dnsHeaderOctets+len(name)+6)
	binary.BigEndian.PutUint16(query[0:], id)
	binary.BigEndian.PutUint16(query[2:], 0x0100) // RD
	binary.BigEndian.PutUint16(query[4:], 1)      // QDCOUNT
	for label := range strings.SplitSeq(strings.Trim(name, "."), ".") {
		if label == "" {
			return nil, errors.New("name " + strconv.Quote(name) + " has an empty label")
		}
		if len(label) > dnsLabelOctetsMax {
			return nil, errors.New("name " + strconv.Quote(name) + " has a label longer than 63 octets")
		}
		query = append(query, byte(len(label)))
		query = append(query, label...)
	}
	query = append(query, 0, 0, 1, 0, 1) // the root label, QTYPE A, QCLASS IN
	return query, nil
}

// dnsAnswers reads an answer to query id: its RCODE and the address of each
// A record of class IN in its answer section. Every read is bounded by the
// message's length, so a malformed message is an error, never a panic.
func dnsAnswers(message []byte, id uint16) (int, []netip.Addr, error) {
	if len(message) < dnsHeaderOctets {
		return 0, nil, errors.New("an answer of " + strconv.Itoa(len(message)) + " octets, shorter than its header")
	}
	if binary.BigEndian.Uint16(message[0:]) != id {
		return 0, nil, errors.New("an answer to another query")
	}
	flags := binary.BigEndian.Uint16(message[2:])
	if flags&0x8000 == 0 {
		return 0, nil, errors.New("a query, not an answer")
	}
	rcode := int(flags & 0x000f)
	questions := int(binary.BigEndian.Uint16(message[4:]))
	answers := int(binary.BigEndian.Uint16(message[6:]))
	offset := dnsHeaderOctets
	for range questions {
		end, err := skipName(message, offset)
		if err != nil {
			return 0, nil, err
		}
		offset = end + 4
	}
	var addresses []netip.Addr
	for range answers {
		end, err := skipName(message, offset)
		if err != nil {
			return 0, nil, err
		}
		if end+10 > len(message) {
			return 0, nil, errors.New("an answer record cut short")
		}
		recordType := binary.BigEndian.Uint16(message[end:])
		recordClass := binary.BigEndian.Uint16(message[end+2:])
		dataLength := int(binary.BigEndian.Uint16(message[end+8:]))
		data := end + 10
		if data+dataLength > len(message) {
			return 0, nil, errors.New("an answer record's data cut short")
		}
		if recordType == 1 && recordClass == 1 && dataLength == 4 {
			addresses = append(addresses, netip.AddrFrom4([4]byte(message[data:data+4])))
		}
		offset = data + dataLength
	}
	return rcode, addresses, nil
}

// skipName answers the offset after the name at offset: its labels and the
// root label, or a compression pointer, which ends the name. Each step moves
// forward, so the walk ends within the message's length.
func skipName(message []byte, offset int) (int, error) {
	for offset < len(message) {
		length := int(message[offset])
		if length == 0 {
			return offset + 1, nil
		}
		if length&0xc0 == 0xc0 {
			if offset+2 > len(message) {
				break
			}
			return offset + 2, nil
		}
		offset += 1 + length
	}
	return 0, errors.New("a name runs past the end of the answer")
}

// peer listens on ADDRESS:PORT, says so once the socket is bound, and answers
// each connection with the one line answerOf gives, until it is stopped. It
// is the process of a peer namespace a container dials, run there through
// `ip netns exec`, and its one loop is its only worker.
func peer(address, port string, answerOf func(net.Conn) string) bool {
	target := net.JoinHostPort(address, port)
	var config net.ListenConfig
	listener, err := config.Listen(context.Background(), "tcp", target)
	if err != nil {
		return judge("the peer listens on "+target, false, err.Error())
	}
	fmt.Println("probe: the peer listens on " + target)
	for {
		connection, err := listener.Accept()
		if err != nil {
			return judge("the peer accepts a connection", false, err.Error())
		}
		answerLine(connection, answerOf(connection))
	}
}

// fixedAnswer answers every connection with line.
func fixedAnswer(line string) func(net.Conn) string {
	return func(net.Conn) string { return line }
}

// sourceAnswer answers a connection with the address it came from, so the
// client learns what source address the peer saw.
func sourceAnswer(connection net.Conn) string {
	remote, isTCP := connection.RemoteAddr().(*net.TCPAddr)
	if !isTCP {
		return "no TCP source: " + connection.RemoteAddr().String()
	}
	return remote.AddrPort().Addr().Unmap().String()
}
