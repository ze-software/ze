// Design: docs/architecture/diagnostics/packet-capture.md -- portable types and helpers

//go:build linux

package cmd

import (
	"encoding/binary"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/pcap"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	defaultCaptureCount   = 100
	maxCaptureCount       = 10000
	defaultCaptureDur     = 10 * time.Second
	maxCaptureDur         = 60 * time.Second
	minCaptureDur         = time.Second
	defaultCaptureSnapLen = 65535
	maxCaptureSnapLen     = 65535

	// The leaves of show capture interface (ze-diag-cmd), with
	// captureFormatKey.
	leafCaptureIface    = "iface"
	leafCaptureDuration = "duration"
	leafCaptureSnapLen  = "snap-len"
	leafCaptureFilter   = "filter"

	captureFormatPcap = "pcap"
	captureFormatText = "text"
	captureFormatKey  = "format"

	linkTypeEthernet uint32 = pcap.LinkTypeEthernet
)

var activeCaptures sync.Map

type captureArgs struct {
	iface   string
	filter  string
	count   int
	dur     time.Duration
	snapLen int
	format  string
}

// parseCaptureArgs reads the leaves of show capture interface as the model
// bound them, the interface and the filter the same whether typed bare or after
// their keyword. The filter leaf takes the rest of the line (ze:rest-of-line),
// so an option typed after it is a word of the expression, and is refused: the
// filter compiler drops some words it does not know, and the capture would run
// without the option the operator typed.
func parseCaptureArgs(validated command.ValidatedArgs) (captureArgs, *opererr.Error) {
	iface, given := validated.Value(leafCaptureIface)
	if !given {
		return captureArgs{}, opererr.New(cmdCaptureInterface+": no interface given",
			"a capture reads the frames of one interface", fixShowInterface)
	}
	ca := captureArgs{
		iface:   iface,
		count:   defaultCaptureCount,
		dur:     defaultCaptureDur,
		snapLen: defaultCaptureSnapLen,
		format:  captureFormatPcap,
	}
	if value, typed := validated.Value(leafCaptureDuration); typed {
		dur, err := time.ParseDuration(value)
		if err != nil {
			return ca, captureDurationRefusal(iface, value)
		}
		if dur < minCaptureDur {
			return ca, captureDurationRefusal(iface, value)
		}
		if dur > maxCaptureDur {
			return ca, captureDurationRefusal(iface, value)
		}
		ca.dur = dur
	}
	if value, typed := validated.Value(leafCaptureSnapLen); typed {
		// The model judged the range (64 to 65535) before the handler ran.
		octets, err := strconv.Atoi(value)
		if err != nil {
			return ca, opererr.Wrap(err, cmdCaptureInterface+": invalid snap-len "+value,
				"snap-len is the number of bytes kept from the start of each packet",
				cmdCaptureInterface+" "+iface+" snap-len 128")
		}
		ca.snapLen = octets
	}
	if value, typed := validated.Value(captureFormatKey); typed {
		ca.format = value
	}
	if value, typed := validated.Value(leafCaptureFilter); typed {
		if refusal := captureOptionInFilter(validated, iface, value); refusal != nil {
			return ca, refusal
		}
		ca.filter = value
	}
	return ca, nil
}

// captureDurationRefusal answers the refusal of a duration outside the time one
// capture may hold its socket.
func captureDurationRefusal(iface, value string) *opererr.Error {
	return opererr.New(cmdCaptureInterface+": invalid duration "+value,
		"a capture runs for 1s to 60s, written with its unit",
		cmdCaptureInterface+" "+iface+" duration 10s")
}

// captureOptionLeaves are the options of show capture interface, in the order a
// fix line prints them.
var captureOptionLeaves = []string{leafCaptureDuration, leafCaptureSnapLen, captureFormatKey}

// captureOptionInFilter refuses a filter that holds the keyword of an option,
// with every option of the line in front of the filter as the fix. It answers
// nil for a filter that holds none. An option given twice keeps the value typed
// last. No option keyword is a word of a pcap filter.
func captureOptionInFilter(validated command.ValidatedArgs, iface, filter string) *opererr.Error {
	words := strings.Fields(filter)
	var option string
	var expression []string
	chosen := make(map[string]string)
	for _, leaf := range captureOptionLeaves {
		if value, typed := validated.Value(leaf); typed {
			chosen[leaf] = value
		}
	}
	for i := 0; i < len(words); i++ {
		switch words[i] {
		case leafCaptureDuration, leafCaptureSnapLen, captureFormatKey:
			if option == "" {
				option = words[i]
			}
			if i+1 < len(words) {
				chosen[words[i]] = words[i+1]
				i++
			}
		default:
			expression = append(expression, words[i])
		}
	}
	if option == "" {
		return nil
	}
	fix := []string{cmdCaptureInterface, iface}
	for _, leaf := range captureOptionLeaves {
		if value, typed := chosen[leaf]; typed {
			fix = append(fix, leaf, value)
		}
	}
	fix = append(fix, expression...)
	return opererr.New(cmdCaptureInterface+": "+option+" is typed after the filter",
		"the filter takes every word to the end of the line, so an option goes before it", joinFilterParts(fix))
}

// joinFilterParts joins the words of a filter, or of a line that holds one,
// with one space.
func joinFilterParts(parts []string) string {
	var b textbuf.Buffer
	for i, p := range parts {
		if i > 0 {
			b.Byte(' ')
		}
		b.Str(p)
	}
	return b.String()
}

func formatPacketLine(ts time.Time, data []byte) string {
	tsStr := ts.Format("15:04:05.000")
	if len(data) < 14 {
		var b textbuf.Buffer
		b.Str(tsStr).Str(" ??? len=").Int(int64(len(data))).Byte(' ').Hex(truncateBytes(data))
		return b.String()
	}

	etherType := binary.BigEndian.Uint16(data[12:14])
	payload := data[14:]

	if etherType == 0x8100 && len(payload) >= 4 {
		etherType = binary.BigEndian.Uint16(payload[2:4])
		payload = payload[4:]
	}

	switch etherType {
	case 0x0800:
		return formatIPv4Packet(tsStr, payload, data)
	case 0x86DD:
		return formatIPv6Packet(tsStr, payload, data)
	default:
		var ethBytes [2]byte
		binary.BigEndian.PutUint16(ethBytes[:], etherType)
		var b textbuf.Buffer
		b.Str(tsStr).Str(" ETH:0x").Hex(ethBytes[:]).Str(" len=").Int(int64(len(data))).Byte(' ').Hex(truncateBytes(data))
		return b.String()
	}
}

func formatIPv4Packet(tsStr string, ip, raw []byte) string {
	if len(ip) < 20 {
		var b textbuf.Buffer
		b.Str(tsStr).Str(" IPv4 (truncated) len=").Int(int64(len(raw))).Byte(' ').Hex(truncateBytes(raw))
		return b.String()
	}

	proto := ip[9]
	ihl := int(ip[0]&0x0f) * 4
	if ihl < 20 || len(ip) < ihl {
		var b textbuf.Buffer
		b.Str(tsStr).Str(" IPv4 (truncated) len=").Int(int64(len(raw))).Byte(' ').Hex(truncateBytes(raw))
		return b.String()
	}
	srcIP := net.IP(ip[12:16]).String()
	dstIP := net.IP(ip[16:20]).String()

	transport := ip[ihl:]
	return formatTransport(tsStr, proto, srcIP, dstIP, transport, raw)
}

func formatIPv6Packet(tsStr string, ip, raw []byte) string {
	if len(ip) < 40 {
		var b textbuf.Buffer
		b.Str(tsStr).Str(" IPv6 (truncated) len=").Int(int64(len(raw))).Byte(' ').Hex(truncateBytes(raw))
		return b.String()
	}

	srcIP := net.IP(ip[8:24]).String()
	dstIP := net.IP(ip[24:40]).String()

	proto, transport := skipIPv6ExtHeaders(ip)
	return formatTransport(tsStr, proto, srcIP, dstIP, transport, raw)
}

func skipIPv6ExtHeaders(ip []byte) (byte, []byte) {
	nextHdr := ip[6]
	off := 40
	for {
		if off >= len(ip) {
			return nextHdr, nil
		}
		switch nextHdr {
		case 0, 43, 60:
			if off+2 > len(ip) {
				return nextHdr, nil
			}
			extLen := int(ip[off+1])*8 + 8
			nextHdr = ip[off]
			off += extLen
		case 44:
			if off+8 > len(ip) {
				return nextHdr, nil
			}
			nextHdr = ip[off]
			off += 8
		default:
			return nextHdr, ip[off:]
		}
	}
}

func formatTransport(tsStr string, proto byte, srcIP, dstIP string, transport, raw []byte) string {
	switch proto {
	case 6:
		if len(transport) < 14 {
			var b textbuf.Buffer
			b.Str(tsStr).Str(" TCP ").Str(srcIP).Str(" -> ").Str(dstIP).Str(" (truncated) ").Int(int64(len(raw))).Byte(' ').Hex(truncateBytes(raw))
			return b.String()
		}
		srcPort := binary.BigEndian.Uint16(transport[0:2])
		dstPort := binary.BigEndian.Uint16(transport[2:4])
		flags := formatTCPFlags(transport[13])

		var b textbuf.Buffer
		b.Str(tsStr).Str(" TCP ").Str(srcIP).Byte(':').Uint16(srcPort).Str(" -> ").Str(dstIP).Byte(':').Uint16(dstPort).Byte(' ').Str(flags).Byte(' ').Int(int64(len(raw))).Byte(' ').Hex(truncateBytes(raw))
		return b.String()

	case 17:
		if len(transport) < 8 {
			var b textbuf.Buffer
			b.Str(tsStr).Str(" UDP ").Str(srcIP).Str(" -> ").Str(dstIP).Str(" (truncated) ").Int(int64(len(raw))).Byte(' ').Hex(truncateBytes(raw))
			return b.String()
		}
		srcPort := binary.BigEndian.Uint16(transport[0:2])
		dstPort := binary.BigEndian.Uint16(transport[2:4])

		var b textbuf.Buffer
		b.Str(tsStr).Str(" UDP ").Str(srcIP).Byte(':').Uint16(srcPort).Str(" -> ").Str(dstIP).Byte(':').Uint16(dstPort).Byte(' ').Int(int64(len(raw))).Byte(' ').Hex(truncateBytes(raw))
		return b.String()

	default:
		protoName := "PROTO:" + textbuf.StringInt(int64(proto))
		switch proto {
		case 1:
			protoName = "ICMP"
		case 58:
			protoName = "ICMPv6"
		case 47:
			protoName = "GRE"
		case 89:
			protoName = "OSPF"
		}

		var b textbuf.Buffer
		b.Str(tsStr).Byte(' ').Str(protoName).Byte(' ').Str(srcIP).Str(" -> ").Str(dstIP).Byte(' ').Int(int64(len(raw))).Byte(' ').Hex(truncateBytes(raw))
		return b.String()
	}
}

func formatTCPFlags(b byte) string {
	var buf textbuf.Buffer
	buf.Byte('[')
	first := true
	add := func(name string) {
		if !first {
			buf.Byte(',')
		}
		buf.Str(name)
		first = false
	}
	if b&0x02 != 0 {
		add("SYN")
	}
	if b&0x10 != 0 {
		add("ACK")
	}
	if b&0x01 != 0 {
		add("FIN")
	}
	if b&0x04 != 0 {
		add("RST")
	}
	if b&0x08 != 0 {
		add("PSH")
	}
	if b&0x20 != 0 {
		add("URG")
	}
	buf.Byte(']')
	return buf.String()
}

const maxHexBytes = 64

func truncateBytes(data []byte) []byte {
	if len(data) > maxHexBytes {
		return data[:maxHexBytes]
	}
	return data
}
