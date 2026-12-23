package bgp

import (
	"context"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	bgpHeaderLength = 19
	bgpOpen         = 1
	bgpUpdate       = 2
	bgpNotification = 3
	bgpKeepalive    = 4
	// RFC 2918 Section 3: the ROUTE-REFRESH message type.
	bgpRouteRefresh = 5
	mpReach         = 14
	mpUnreach       = 15
)

type pathAttribute struct {
	flags byte
	code  byte
	value []byte
}

type speakerUpdate struct {
	withdrawn  []byte
	attributes []pathAttribute
	nlri       []byte
	raw        []byte
	decodeErr  error
}

type speakerVerdict struct {
	plugin   string
	failures []string
	notes    []string
	evpnNLRI int
	// largeCommunityUpdates counts the UPDATEs that carried a LARGE_COMMUNITY,
	// and largeCommunityDistinct the most distinct values one of them carried,
	// so the no-repeated-large-community verdict cannot pass on a run where the
	// attribute never arrived.
	largeCommunityUpdates  int
	largeCommunityDistinct int
}

func (v *speakerVerdict) fail(message string) {
	v.failures = append(v.failures, "["+v.plugin+"] "+message)
}

func decodeSpeakerUpdate(body []byte) speakerUpdate {
	update, err := parsedEmptyMPUpdate(body)
	if err != nil {
		return speakerUpdate{raw: body, decodeErr: err}
	}
	return update
}

// decodeSpeakerUpdateFields is called only after parsedEmptyMPUpdate has
// validated both section lengths. That caller MUST also account for every
// attribute octet before publishing the decoded UPDATE.
func decodeSpeakerUpdateFields(body []byte) speakerUpdate {
	result := speakerUpdate{raw: body}
	withdrawnLength := int(binary.BigEndian.Uint16(body))
	result.withdrawn = body[2 : 2+withdrawnLength]
	attributeLengthOffset := 2 + withdrawnLength
	attributeStart := attributeLengthOffset + 2
	attributeLength := int(binary.BigEndian.Uint16(body[attributeLengthOffset:]))
	attributeEnd := attributeStart + attributeLength
	result.attributes = decodeSpeakerAttributes(body[attributeStart:attributeEnd])
	result.nlri = body[attributeEnd:]
	return result
}

func decodeSpeakerAttributes(data []byte) []pathAttribute {
	attributes := make([]pathAttribute, 0, 8)
	for position := 0; position+2 <= len(data); {
		flags, code := data[position], data[position+1]
		headerLength := 3
		if position+headerLength > len(data) {
			break
		}
		length := int(data[position+2])
		if flags&0x10 != 0 {
			headerLength = 4
			if position+headerLength > len(data) {
				break
			}
			length = int(binary.BigEndian.Uint16(data[position+2:]))
		}
		end := position + headerLength + length
		if end > len(data) {
			break
		}
		attributes = append(attributes, pathAttribute{flags: flags, code: code, value: data[position+headerLength : end]})
		position = end
	}
	return attributes
}

func speakerCarriesRoutes(update speakerUpdate) bool {
	if len(update.nlri) > 0 || len(update.withdrawn) > 0 {
		return true
	}
	for _, attribute := range update.attributes {
		switch attribute.code {
		case mpReach:
			if len(attribute.value) >= 4 && len(attribute.value) > 5+int(attribute.value[3]) {
				return true
			}
		case mpUnreach:
			if len(attribute.value) > 3 {
				return true
			}
		}
	}
	return false
}

type bgpFamily struct {
	afi  uint16
	safi byte
}

type familyFlags []bgpFamily

func (f *familyFlags) String() string {
	values := make([]string, len(*f))
	for index, family := range *f {
		values[index] = fmt.Sprintf("%d:%d", family.afi, family.safi)
	}
	return strings.Join(values, ",")
}

func (f *familyFlags) Set(value string) error {
	afiText, safiText, ok := strings.Cut(value, ":")
	if !ok || afiText == "" || safiText == "" {
		return fmt.Errorf("--family wants AFI:SAFI, got %q", value)
	}
	afi, err := strconv.ParseUint(afiText, 10, 16)
	if err != nil {
		return fmt.Errorf("parse AFI %q: %w", afiText, err)
	}
	safi, err := strconv.ParseUint(safiText, 10, 8)
	if err != nil {
		return fmt.Errorf("parse SAFI %q: %w", safiText, err)
	}
	*f = append(*f, bgpFamily{afi: uint16(afi), safi: byte(safi)})
	return nil
}

func speakerMessage(messageType byte, body []byte) []byte {
	message := make([]byte, bgpHeaderLength+len(body))
	for index := range 16 {
		message[index] = 0xff
	}
	binary.BigEndian.PutUint16(message[16:18], uint16(len(message)))
	message[18] = messageType
	copy(message[bgpHeaderLength:], body)
	return message
}

func speakerOpen(asn uint32, holdTime uint16, routerID net.IP, families []bgpFamily, addPath, bfdStrict bool) ([]byte, error) {
	if len(families) == 0 {
		families = []bgpFamily{{afi: 1, safi: 1}}
	}
	routerID = routerID.To4()
	if routerID == nil {
		return nil, errors.New("speaker router-id must be IPv4")
	}
	capabilities := make([]byte, 0, 32)
	for _, family := range families {
		capabilities = append(capabilities, 1, 4, byte(family.afi>>8), byte(family.afi), 0, family.safi)
	}
	capabilities = append(capabilities, 65, 4, byte(asn>>24), byte(asn>>16), byte(asn>>8), byte(asn))
	if addPath {
		valueLength := len(families) * 4
		if valueLength > 255 {
			return nil, errors.New("ADD-PATH family capability is too large")
		}
		capabilities = append(capabilities, 69, byte(valueLength))
		for _, family := range families {
			capabilities = append(capabilities, byte(family.afi>>8), byte(family.afi), family.safi, 1)
		}
	}
	if bfdStrict {
		// draft-ietf-idr-bgp-bfd-strict-mode Section 5: "Capability code: 74"
		// and "Capability length: 0 octets". Section 6 makes advertising it a
		// MUST for a speaker with strict-mode enabled, and Section 6 again is
		// what makes ze's BfdStrictNegotiated attribute TRUE: "If both the
		// local and remote BGP speakers include the BFD Strict-Mode
		// Capability, the BfdStrictNegotiated session attribute ... is set to
		// TRUE." Written from the draft, not from ze's encoder.
		capabilities = append(capabilities, 74, 0)
	}
	if len(capabilities) > 255 {
		return nil, errors.New("speaker capability parameter is too large")
	}
	myAS := uint16(asn)
	if asn > 0xffff {
		myAS = 23456
	}
	body := make([]byte, 10+len(capabilities))
	body[0] = 4
	binary.BigEndian.PutUint16(body[1:3], myAS)
	binary.BigEndian.PutUint16(body[3:5], holdTime)
	copy(body[5:9], routerID)
	body[9] = byte(2 + len(capabilities))
	body = append(body[:10], 2, byte(len(capabilities)))
	body = append(body, capabilities...)
	return speakerMessage(bgpOpen, body), nil
}

func speakerEOR() []byte       { return speakerMessage(bgpUpdate, []byte{0, 0, 0, 0}) }
func speakerKeepalive() []byte { return speakerMessage(bgpKeepalive, nil) }

type speakerOptions struct {
	connect          string
	asn              uint
	routerID         string
	test             string
	result           string
	holdTime         uint
	duration         time.Duration
	stopAfter        int
	connectDelay     time.Duration
	families         familyFlags
	addPath          bool
	bfdStrict        bool
	bfdDelay         time.Duration
	bfdAdminDown     bool
	relayPeer        string
	relayExtended    bool
	relayTransparent bool
	sourceNextHopV6  string
}

// peerAddress is the host half of --connect. A single-hop BFD session goes to
// the same address the BGP session does (RFC 5881 Section 2), so one flag names
// both.
func (o speakerOptions) peerAddress() string {
	host, _, err := net.SplitHostPort(o.connect)
	if err != nil {
		return o.connect
	}
	return host
}

func parseSpeakerOptions(args []string) (speakerOptions, error) {
	options := speakerOptions{}
	flags := flag.NewFlagSet("interop-bgp speaker", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&options.connect, "connect", "", "Ze address")
	flags.UintVar(&options.asn, "asn", 0, "local ASN")
	flags.StringVar(&options.routerID, "router-id", "", "BGP router ID")
	flags.StringVar(&options.test, "test", "", "native oracle")
	flags.StringVar(&options.result, "result", "", "result path")
	flags.UintVar(&options.holdTime, "hold-time", 90, "hold time")
	duration := flags.Float64("duration", 45, "duration in seconds")
	flags.IntVar(&options.stopAfter, "stop-after-updates", 0, "route-bearing update limit")
	connectDelay := flags.Float64("connect-delay", 0, "connect delay in seconds")
	flags.Var(&options.families, "family", "AFI:SAFI")
	flags.BoolVar(&options.addPath, "add-path", false, "receive ADD-PATH")
	flags.BoolVar(&options.bfdStrict, "bfd-strict", false,
		"advertise BGP capability 74 and answer BFD (draft-ietf-idr-bgp-bfd-strict-mode)")
	bfdDelay := flags.Float64("bfd-delay", 0,
		"seconds to stay silent before answering BFD, which is the window ze must hold its BGP session for")
	flags.BoolVar(&options.bfdAdminDown, "bfd-admin-down", false,
		"with --bfd-strict, send BFD AdminDown after --bfd-delay instead of answering (RFC 5882 Section 4.1)")
	flags.StringVar(&options.relayPeer, "relay-peer", "", "FRR address for OPEN-only capability relay")
	flags.BoolVar(&options.relayExtended, "relay-extended", false, "deliver capability 6 to Ze")
	flags.BoolVar(&options.relayTransparent, "relay-transparent", false, "forward original OPEN and all subsequent frames unchanged")
	flags.StringVar(&options.sourceNextHopV6, "source-next-hop-v6", "", "native source IPv6 next hop")
	if err := flags.Parse(args); err != nil {
		return options, err
	}
	if options.relayPeer != "" {
		if options.test == "local-pref-strip" && !options.relayTransparent {
			return options, errors.New("local-pref-strip requires --relay-transparent")
		}
		options.duration = time.Duration(*duration * float64(time.Second))
		if options.connect == "" {
			return options, errors.New("relay requires --connect")
		}
		if options.result == "" {
			return options, errors.New("relay requires --result capture path")
		}
		if options.duration <= 0 {
			return options, errors.New("relay duration must be positive")
		}
		if options.duration > 300*time.Second {
			return options, errors.New("relay duration must not exceed 300 seconds")
		}
		return options, nil
	}
	if options.connect == "" || options.asn == 0 || options.routerID == "" || options.test == "" {
		return options, errors.New("speaker requires --connect, --asn, --router-id, and --test")
	}
	options.duration = time.Duration(*duration * float64(time.Second))
	options.connectDelay = time.Duration(*connectDelay * float64(time.Second))
	options.bfdDelay = time.Duration(*bfdDelay * float64(time.Second))
	return options, nil
}

func runSpeakerHelper(args []string, output io.Writer) error {
	options, err := parseSpeakerOptions(args)
	if err != nil {
		return err
	}
	if options.relayPeer != "" {
		if runner, ok := speakerRelayRunners[filepath.Base(options.test)]; ok {
			return runner(options, output)
		}
		// RFC 8654 Sections 3 and 4: change only the remote OPEN capability.
		return runExtendedRelay(options)
	}
	runner, ok := speakerRunners[filepath.Base(options.test)]
	if !ok {
		return fmt.Errorf("unknown native speaker oracle %q", options.test)
	}
	return runner(options, output)
}

func runOracleSpeaker(options speakerOptions, output io.Writer) error {
	verdict := &speakerVerdict{plugin: filepath.Base(options.test)}
	if err := runSpeakerSession(options, verdict); err != nil {
		verdict.fail("engine crashed: " + err.Error())
	}
	status := speakerResultPass
	if len(verdict.failures) > 0 {
		status = "FAIL"
	}
	var report textbuf.Buffer
	_, _ = fmt.Fprintf(&report, "result: %s\nplugin: %s\n", status, verdict.plugin)
	for _, failure := range verdict.failures {
		_, _ = fmt.Fprintf(&report, "fail: %s\n", failure)
	}
	for _, note := range verdict.notes {
		_, _ = fmt.Fprintf(&report, "note: %s\n", note)
	}
	rendered := report.String()
	if _, err := io.WriteString(output, rendered); err != nil {
		return err
	}
	if options.result != "" {
		if err := os.WriteFile(options.result, []byte(rendered), 0o600); err != nil {
			return err
		}
	}
	if status == "FAIL" {
		return errors.New("native speaker oracle failed")
	}
	return nil
}

// speakerDialSpacing is the pause between two dials of a peer that refused
// or could not be reached. The --duration deadline bounds the retries.
const speakerDialSpacing = 250 * time.Millisecond

// dialSpeakerPeer dials address until it connects or deadline passes. A
// scenario may start the speaker with no --connect-delay while Ze's listener
// is still coming up, so a refused or unreachable dial is retried every
// speakerDialSpacing; any other dial error returns at once. When the deadline
// passes, the last dial error is returned, never the context's, so the
// verdict names what the peer answered. It never redials once connected.
func dialSpeakerPeer(address string, deadline time.Time) (net.Conn, error) {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()

	dialer := net.Dialer{Timeout: 10 * time.Second}
	var refusal error
	for {
		connection, err := dialer.DialContext(ctx, "tcp", address)
		if err == nil {
			return connection, nil
		}
		if speakerDialRetryable(err) || speakerDialAttemptTimedOut(ctx, err) {
			refusal = err
			if sleepContext(ctx, speakerDialSpacing) != nil {
				return nil, refusal
			}
			continue
		}
		// A dial the deadline cut short reports the context, not the peer:
		// the refusal that came before it is the answer.
		if refusal == nil {
			return nil, err
		}
		if ctx.Err() == nil {
			return nil, err
		}
		return nil, refusal
	}
}

// speakerDialRetryable reports whether a dial error means the peer is not
// listening or not reachable yet, the states a late listener produces.
func speakerDialRetryable(err error) bool {
	if errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}
	if errors.Is(err, syscall.EHOSTUNREACH) {
		return true
	}
	return errors.Is(err, syscall.ENETUNREACH)
}

// speakerDialAttemptTimedOut reports whether one dial attempt timed out while
// the run's own deadline is still live. A peer whose address is not reachable
// yet drops the SYN instead of refusing it, so the attempt ends in an i/o
// timeout: the same not-yet-up state as a refusal. Once the run's deadline
// itself has passed, a timeout is the answer, not a reason to retry.
func speakerDialAttemptTimedOut(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		return false
	}
	var timeout interface{ Timeout() bool }
	if !errors.As(err, &timeout) {
		return false
	}
	return timeout.Timeout()
}

func runSpeakerSession(options speakerOptions, verdict *speakerVerdict) error {
	// The BFD responder starts BEFORE the TCP dial and outlives the BGP
	// session, which is what draft-ietf-idr-bgp-bfd-strict-mode Section 7 asks
	// of both ends: "Implementations SHOULD start the BFD session associated
	// with the BGP BFD strict-mode session prior to the BGP FSM starting."
	var responder *bfdResponder
	stopBFD := make(chan struct{})
	bfdNotes := make(chan []string, 1)
	if options.bfdStrict {
		responder = newBFDResponder(net.ParseIP(options.peerAddress()), options.bfdDelay)
		responder.adminDown = options.bfdAdminDown
		go runBFDResponder(responder, stopBFD, bfdNotes)
		defer func() {
			close(stopBFD)
			select {
			case notes := <-bfdNotes:
				verdict.notes = append(verdict.notes, notes...)
			case <-time.After(2 * time.Second):
				verdict.notes = append(verdict.notes, "bfd-error: responder did not stop")
			}
		}()
	}

	if options.connectDelay > 0 {
		time.Sleep(options.connectDelay)
	}
	// One deadline bounds the whole run, the dial included: a peer whose
	// listener is not yet up costs dial retries out of the same --duration.
	deadline := time.Now().Add(options.duration)
	connection, err := dialSpeakerPeer(options.connect, deadline)
	if err != nil {
		return err
	}
	defer func() { _ = connection.Close() }()
	open, err := speakerOpen(uint32(options.asn), uint16(options.holdTime), net.ParseIP(options.routerID), options.families, options.addPath, options.bfdStrict)
	if err != nil {
		return err
	}
	if _, err := connection.Write(open); err != nil {
		return err
	}
	captureDeadline := deadline
	nextKeepalive := time.Now().Add(time.Duration(options.holdTime) * time.Second / 3)
	established, routes := false, 0
	sawOpen := false
	var zeOpen, firstKeepalive time.Time
	captureComplete := false
	for {
		if !time.Now().Before(deadline) {
			captureComplete = deadline.Equal(captureDeadline)
			break
		}
		if !time.Now().Before(nextKeepalive) {
			if _, err := connection.Write(speakerKeepalive()); err != nil {
				break
			}
			nextKeepalive = time.Now().Add(time.Duration(options.holdTime) * time.Second / 3)
		}
		messageType, body, idle, err := readSpeakerMessage(connection, captureDeadline)
		if idle {
			continue
		}
		if err != nil {
			verdict.fail("BGP capture interrupted: " + err.Error())
			if !established {
				verdict.notes = append(verdict.notes, "peer closed before establishment")
			}
			break
		}
		switch messageType {
		case bgpOpen:
			if sawOpen {
				verdict.fail("received a second OPEN on the captured session")
				deadline = time.Time{}
				break
			}
			if openErr := validateSpeakerOpen(body); openErr != nil {
				verdict.fail("invalid OPEN: " + openErr.Error())
				deadline = time.Time{}
				break
			}
			// The speaker answers ze's OPEN with its KEEPALIVE at once, even
			// under --bfd-strict. draft-ietf-idr-bgp-bfd-strict-mode Section
			// 8.5.6 is written for exactly that: "the remote BFD speaker's BFD
			// session can transition to the Up state prior to the local BFD
			// session making a similar transition. When that occurs, the remote
			// BGP speaker will send its KEEPALIVE message and transition to the
			// OpenConfirm state." So this drives ze into the
			// OpenSentConfirmedBfdUpPending sub-state, which is the harder of
			// the two release paths and the one no other test reaches.
			sawOpen = true
			zeOpen = time.Now()
			_, err = connection.Write(speakerKeepalive())
		case bgpKeepalive:
			if !sawOpen {
				verdict.fail("KEEPALIVE received before a valid OPEN")
				deadline = time.Time{}
				break
			}
			// The FIRST KEEPALIVE ze sends is the whole strict-mode
			// observable. draft-ietf-idr-bgp-bfd-strict-mode Section 8.5.5
			// withholds it while the BFD session is neither Up nor AdminDown,
			// and Section 8.5.1 releases it once BFD comes Up, so WHEN it
			// arrives, relative to this end's BFD session reaching Up, is what
			// the oracle judges.
			if firstKeepalive.IsZero() {
				firstKeepalive = time.Now()
			}
			if !established {
				established = true
				_, err = connection.Write(speakerEOR())
			}
			if err == nil {
				_, err = connection.Write(speakerKeepalive())
			}
		case bgpUpdate:
			if !established {
				verdict.fail("UPDATE received before OPEN and initial KEEPALIVE")
				deadline = time.Time{}
				break
			}
			update := decodeSpeakerUpdate(body)
			applySpeakerOracle(update, verdict)
			if speakerCarriesRoutes(update) {
				routes++
				verdict.notes = append(verdict.notes, fmt.Sprintf("update-hex: %x", body))
				if options.stopAfter > 0 && routes >= options.stopAfter {
					deadline = time.Time{}
				}
			}
		case bgpNotification:
			verdict.notes = append(verdict.notes, fmt.Sprintf("received NOTIFICATION: %x", body))
			deadline = time.Time{}
		default:
			verdict.fail(fmt.Sprintf("unexpected BGP message type %d", messageType))
			deadline = time.Time{}
		}
		if err != nil {
			verdict.notes = append(verdict.notes, "send failed, peer closed")
			break
		}
	}
	// A consumer that reconstructs a final inventory must distinguish the full
	// requested capture from an early EOF, notification, or update-count stop.
	if captureComplete {
		verdict.notes = append(verdict.notes, "capture-complete: yes")
	} else {
		verdict.notes = append(verdict.notes, "capture-complete: no")
	}
	verdict.notes = append(verdict.notes, fmt.Sprintf("route-bearing-updates: %d", routes))
	if established {
		verdict.notes = append(verdict.notes, "established: yes")
	} else {
		verdict.notes = append(verdict.notes, "established: no")
	}
	if sawOpen {
		verdict.notes = append(verdict.notes, "ze-open: yes")
	} else {
		verdict.notes = append(verdict.notes, "ze-open: no")
	}
	if responder != nil {
		if responder.adminDown {
			judgeBFDAdminDown(responder, zeOpen, firstKeepalive, verdict)
		} else {
			applyBFDStrictOracle(responder, firstKeepalive, verdict)
		}
	}
	if verdict.plugin == speakerOracleNoUnrecognizedEVPNType {
		verdict.notes = append(verdict.notes, fmt.Sprintf("evpn-nlri: %d", verdict.evpnNLRI))
	}
	if verdict.plugin == speakerOracleNoRepeatedLargeCommunity {
		verdict.notes = append(verdict.notes,
			fmt.Sprintf("%s: %d", speakerFieldLargeCommunityUpdates, verdict.largeCommunityUpdates),
			fmt.Sprintf("%s: %d", speakerFieldLargeCommunityDistinct, verdict.largeCommunityDistinct))
	}
	return nil
}

func readSpeakerMessage(connection net.Conn, deadline time.Time) (byte, []byte, bool, error) {
	header, idle, err := readSpeakerExact(connection, bgpHeaderLength, deadline, true)
	if idle || err != nil {
		return 0, nil, idle, err
	}
	length, err := validateSpeakerMessageHeader(header)
	if err != nil {
		return 0, nil, false, err
	}
	if length == bgpHeaderLength {
		return header[18], nil, false, nil
	}
	body, _, err := readSpeakerExact(connection, length-bgpHeaderLength, deadline, false)
	return header[18], body, false, err
}

func readSpeakerExact(connection net.Conn, size int, deadline time.Time, allowIdle bool) ([]byte, bool, error) {
	buffer := make([]byte, size)
	position := 0
	for position < size {
		readDeadline := time.Now().Add(time.Second)
		if deadline.Before(readDeadline) {
			readDeadline = deadline
		}
		if err := connection.SetReadDeadline(readDeadline); err != nil {
			return nil, false, err
		}
		count, err := connection.Read(buffer[position:])
		position += count
		if err == nil {
			continue
		}
		if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
			if position == 0 && allowIdle {
				return nil, true, nil
			}
			if !time.Now().Before(deadline) {
				return nil, false, err
			}
			continue
		}
		return nil, false, err
	}
	return buffer, false, nil
}

// applySpeakerOracle judges one received UPDATE with the oracle the run named,
// looked up in speakerUpdateOracles. An oracle with no per-UPDATE judgement (the
// BFD strict-mode one judges ordering) has no entry and judges nothing here.
func applySpeakerOracle(update speakerUpdate, verdict *speakerVerdict) {
	if update.decodeErr != nil {
		verdict.fail("malformed UPDATE: " + update.decodeErr.Error())
		return
	}
	oracle, ok := speakerUpdateOracles[verdict.plugin]
	if !ok {
		return
	}
	oracle(update, verdict)
}

// applyNoDuplicateAttributeOracle fails a run whose UPDATE carries one path
// attribute type twice.
func applyNoDuplicateAttributeOracle(update speakerUpdate, verdict *speakerVerdict) {
	seen := make(map[byte]struct{}, len(update.attributes))
	for _, attribute := range update.attributes {
		if _, exists := seen[attribute.code]; exists {
			verdict.fail(fmt.Sprintf("path attribute type %d appears more than once in one UPDATE", attribute.code))
		}
		seen[attribute.code] = struct{}{}
	}
}

// largeCommunityAttribute is the LARGE_COMMUNITY path attribute type code and
// largeCommunityValueOctets the size of one of its values (RFC 8092 Section 3).
const (
	largeCommunityAttribute   = 32
	largeCommunityValueOctets = 12
)

// applyNoRepeatedLargeCommunityOracle fails a run whose UPDATE carries one
// LARGE_COMMUNITY value twice. RFC 8092 Section 3: "Duplicate BGP Large Community
// values MUST NOT be transmitted." It reads the wire as sent, before any
// receiver's own removal of repeats, which is what a daemon receiver cannot show.
func applyNoRepeatedLargeCommunityOracle(update speakerUpdate, verdict *speakerVerdict) {
	for _, attribute := range update.attributes {
		if attribute.code != largeCommunityAttribute {
			continue
		}
		if len(attribute.value)%largeCommunityValueOctets != 0 {
			verdict.fail(fmt.Sprintf("LARGE_COMMUNITY length %d is not a multiple of 12", len(attribute.value)))
			continue
		}
		verdict.largeCommunityUpdates++
		seen := make(map[string]struct{}, len(attribute.value)/largeCommunityValueOctets)
		for offset := 0; offset < len(attribute.value); offset += largeCommunityValueOctets {
			value := string(attribute.value[offset : offset+largeCommunityValueOctets])
			if _, repeated := seen[value]; repeated {
				verdict.fail(fmt.Sprintf("RFC 8092 Section 3: LARGE_COMMUNITY value %x transmitted twice in one UPDATE", value))
			}
			seen[value] = struct{}{}
		}
		verdict.largeCommunityDistinct = max(verdict.largeCommunityDistinct, len(seen))
	}
}

func applyEVPNOracle(update speakerUpdate, verdict *speakerVerdict) {
	for _, attribute := range update.attributes {
		value := attribute.value
		if (attribute.code != mpReach && attribute.code != mpUnreach) || len(value) < 3 ||
			binary.BigEndian.Uint16(value[:2]) != 25 || value[2] != 70 {
			continue
		}
		nlri := value[3:]
		if attribute.code == mpReach {
			if len(value) < 4 {
				continue
			}
			start := 5 + int(value[3])
			if start > len(value) {
				continue
			}
			nlri = value[start:]
		}
		for offset := 0; offset < len(nlri); {
			if offset+2 > len(nlri) {
				verdict.fail(fmt.Sprintf("EVPN NLRI section is not well framed: truncated EVPN header at offset %d", offset))
				break
			}
			length := int(nlri[offset+1])
			if offset+2+length > len(nlri) {
				verdict.fail(fmt.Sprintf("EVPN NLRI section is not well framed: EVPN NLRI at offset %d overruns the section", offset))
				break
			}
			routeType := nlri[offset]
			verdict.evpnNLRI++
			if routeType < 1 || routeType > 5 {
				verdict.fail(fmt.Sprintf("RFC 7606 Section 5.4: received EVPN route type %d, which is not assigned; it must have been discarded, not relayed", routeType))
			}
			offset += 2 + length
		}
	}
}
