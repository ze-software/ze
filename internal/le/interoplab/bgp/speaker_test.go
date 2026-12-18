package bgp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var compiledProcessScenarios = []string{
	"as112-community-frr", "as112-origin-as-frr", "bgp-addpath-frr",
	"bgp-community-frr", "bgp-evpn-frr", "bgp-evpn-gobgp",
	"bgp-extended-community-frr", "bgp-flowspec-frr", "bgp-flowspec-gobgp",
	"bgp-graceful-restart-frr", "bgp-ipv6-ebgp-bird", "bgp-ipv6-ebgp-frr",
	"bgp-ipv6-ebgp-gobgp", "bgp-med-across-as-gobgp", "bgp-multihop-ebgp-bird",
	"bgp-multihop-ebgp-frr", "bgp-multihop-ebgp-gobgp",
	"bgp-route-refresh-frr", "bgp-route-withdrawal-frr", "bgp-routes-gobgp",
	"bgp-routes-to-frr", "bgp-vpn-frr", "bgp-vpn-gobgp",
	"bgp-wire-edit-api-origin-bird", "shutdown-cease-frr",
}

func TestAnnouncementPlansPreserveEveryProcessProducer(t *testing.T) {
	for _, scenario := range compiledProcessScenarios {
		plan, err := announcementPlan(scenario)
		if err != nil {
			t.Errorf("%s: %v", scenario, err)
			continue
		}
		if scenario != "bgp-wire-edit-api-origin-bird" && len(plan.updates) == 0 {
			t.Errorf("%s has no ordered updates", scenario)
		}
	}
	if _, err := announcementPlan("not-a-scenario"); err == nil {
		t.Fatal("unknown process helper did not fail closed")
	}
}

// TestAnnouncementPlanOrderAndTimingFixture pins the order, the timing and the
// text of every compiled announcement plan. The digest covers one line for each
// scenario and one line for each of its updates, so a reordered scenario, a
// retimed delay, a dropped quiesce and a reworded command each break it. The
// digest input is kept beside the hash and printed on a mismatch, because two
// hex strings do not say which line moved.
func TestAnnouncementPlanOrderAndTimingFixture(t *testing.T) {
	digest := sha256.New()
	var input strings.Builder
	plans := io.MultiWriter(digest, &input)
	for _, scenario := range compiledProcessScenarios {
		plan, err := announcementPlan(scenario)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(plans, "%s|%d|%d|%t\n", scenario, plan.startup, plan.life, plan.stop) //nolint:errcheck // neither hash.Hash nor strings.Builder returns a write error
		for _, update := range plan.updates {
			fmt.Fprintf(plans, "%s|%s|%d|%t\n", update.selector, update.command, update.delay, update.quiesce) //nolint:errcheck // neither hash.Hash nor strings.Builder returns a write error
		}
	}
	const want = "0bdd12e6924a5fe04c842772d007d33a450a2ec564128358817d6c8fedda2931"
	if got := hex.EncodeToString(digest.Sum(nil)); got != want {
		t.Fatalf("compiled announcement order/timing digest = %s, want %s\ndigest input:\n%s", got, want, input.String())
	}
}

func TestDispatchDocumentAcceptsObjectAndEncodedObject(t *testing.T) {
	for _, data := range [][]byte{
		[]byte(`{"sessions":1}`),
		[]byte(`"{\"sessions\":1}"`),
	} {
		document, err := decodeDispatchDocument(data)
		if err != nil || recursiveNumber(document, "sessions") != 1 {
			t.Fatalf("dispatch document %s = %#v, %v", data, document, err)
		}
	}
}

const rpkiRetainedObservation = `{"status":"ok","detail":{"rpki":{"sessions":1,"vrp-count-ipv4":171},"adj-rib-in":{"routes":[
	{"family":"ipv4/unicast","prefix":"9.43.0.0/24","attributes":{"address":"172.30.0.3","key":"ipv4/unicast:9.43.0.0/24","validation-state":1,"ineligible":false}},
	{"family":"ipv4/unicast","prefix":"10.43.0.0/24","attributes":{"address":"172.30.0.3","key":"ipv4/unicast:10.43.0.0/24","validation-state":3,"ineligible":true}},
	{"family":"ipv4/unicast","prefix":"11.43.0.0/24","attributes":{"address":"172.30.0.3","key":"ipv4/unicast:11.43.0.0/24","validation-state":2,"ineligible":false}}
]}}}`

// An observer verdict cannot hide a missing or eligible Invalid path.
func TestRPKIResultRequiresRetainedIneligibleInvalid(t *testing.T) {
	if err := requireRPKIResult(rpkiRetainedObservation); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*testing.T, map[string]any, []any)
	}{
		{"invalid removed", func(_ *testing.T, adjRIBIn map[string]any, routes []any) {
			adjRIBIn["routes"] = []any{routes[0], routes[2]}
		}},
		{"invalid eligible", func(t *testing.T, _ map[string]any, routes []any) {
			jsonObject(t, jsonObject(t, routes[1])["attributes"])["ineligible"] = false
		}},
		{"invalid state lost", func(t *testing.T, _ map[string]any, routes []any) {
			jsonObject(t, jsonObject(t, routes[1])["attributes"])["validation-state"] = float64(0)
		}},
		{"valid ineligible", func(t *testing.T, _ map[string]any, routes []any) {
			jsonObject(t, jsonObject(t, routes[0])["attributes"])["ineligible"] = true
		}},
		{"notfound ineligible", func(t *testing.T, _ map[string]any, routes []any) {
			jsonObject(t, jsonObject(t, routes[2])["attributes"])["ineligible"] = true
		}},
		{"eligibility missing", func(t *testing.T, _ map[string]any, routes []any) {
			delete(jsonObject(t, jsonObject(t, routes[0])["attributes"]), "ineligible")
		}},
		{"eligible invalid sibling", func(_ *testing.T, adjRIBIn map[string]any, routes []any) {
			adjRIBIn["routes"] = append(routes, map[string]any{
				"family": "ipv4/unicast",
				"prefix": "10.43.0.0/24",
				"attributes": map[string]any{
					"address": "172.30.0.3", "key": "ipv4/unicast:10.43.0.0/24:1", "validation-state": float64(3), "ineligible": false,
				},
			})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var result map[string]any
			if err := json.Unmarshal([]byte(rpkiRetainedObservation), &result); err != nil {
				t.Fatal(err)
			}
			detail := jsonObject(t, result["detail"])
			adjRIBIn := jsonObject(t, detail["adj-rib-in"])
			routes, ok := adjRIBIn["routes"].([]any)
			if !ok {
				t.Fatalf("adj-rib-in routes = %T, want []any", adjRIBIn["routes"])
			}
			test.mutate(t, adjRIBIn, routes)
			output, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if err := requireRPKIResult(string(output)); err == nil {
				t.Fatal("incorrect route retention or eligibility accepted")
			}
		})
	}
}

func TestDropMEDPreservesExactUpdateSections(t *testing.T) {
	body := []byte{
		0, 0, // withdrawn length
		0, 18, // path attribute length
		0x40, 1, 1, 0, // ORIGIN
		0x80, 4, 4, 0, 0, 0, 100, // MULTI_EXIT_DISC
		0x40, 3, 4, 10, 0, 0, 9, // NEXT_HOP
		24, 10, 99, 0, // NLRI
	}
	got, changed, err := dropMED(body)
	if err != nil || !changed {
		t.Fatalf("drop MED = changed %v, error %v", changed, err)
	}
	want := []byte{0, 0, 0, 11, 0x40, 1, 1, 0, 0x40, 3, 4, 10, 0, 0, 9, 24, 10, 99, 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("MED-stripped body = %x, want %x", got, want)
	}
	if unchanged, changed, err := dropMED(got); err != nil || changed || !bytes.Equal(unchanged, got) {
		t.Fatalf("MED-free body changed: %x, %v, %v", unchanged, changed, err)
	}
}

func TestSpeakerWireAndIndependentOracles(t *testing.T) {
	openA, err := speakerOpen(65001, 90, net.ParseIP("1.2.3.4"), nil, false, false)
	if err != nil {
		t.Fatal(err)
	}
	openB, err := speakerOpen(65001, 90, net.ParseIP("5.6.7.8"), []bgpFamily{{1, 1}, {25, 70}}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(openA, []byte{74, 0}) || bytes.Contains(openB, []byte{74, 0}) {
		t.Fatalf("a speaker that was not asked for BFD strict mode advertised capability 74: %x %x", openA, openB)
	}
	if !bytes.Equal(openA[24:28], []byte{1, 2, 3, 4}) || !bytes.Equal(openB[24:28], []byte{5, 6, 7, 8}) {
		t.Fatalf("OPEN router IDs = %x and %x", openA[24:28], openB[24:28])
	}
	if !bytes.Contains(openB, []byte{1, 4, 0, 25, 0, 70}) || !bytes.Contains(openB, []byte{69, 8}) {
		t.Fatalf("OPEN omitted EVPN or receive-only ADD-PATH capability: %x", openB)
	}
	if got := speakerEOR(); len(got) != 23 || !bytes.Equal(got[19:], []byte{0, 0, 0, 0}) {
		t.Fatalf("EOR = %x", got)
	}

	duplicate := decodeSpeakerUpdate(buildSpeakerUpdate([]byte{
		0x40, 1, 1, 0,
		0x40, 3, 4, 10, 0, 0, 9,
		0x40, 3, 4, 10, 0, 0, 10,
	}, []byte{24, 10, 0, 0}))
	verdict := &speakerVerdict{plugin: "no-duplicate-attribute"}
	applySpeakerOracle(duplicate, verdict)
	if len(verdict.failures) != 1 || !strings.Contains(verdict.failures[0], "type 3") {
		t.Fatalf("duplicate attribute verdict = %v", verdict.failures)
	}

	value := []byte{0, 25, 70, 0, 0, 99, 2, 0xaa, 0xbb}
	attrs := append([]byte{0x80, mpReach, byte(len(value))}, value...)
	evpn := decodeSpeakerUpdate(buildSpeakerUpdate(attrs, nil))
	verdict = &speakerVerdict{plugin: "no-unrecognized-evpn-type"}
	applySpeakerOracle(evpn, verdict)
	if verdict.evpnNLRI != 1 || len(verdict.failures) != 1 || !strings.Contains(verdict.failures[0], "route type 99") {
		t.Fatalf("EVPN verdict = count %d failures %v", verdict.evpnNLRI, verdict.failures)
	}
}

func TestSpeakerDecodeSectionsAndExtendedAttributes(t *testing.T) {
	attributes := []byte{
		0x40, 1, 1, 0,
		0x40, 2, 0,
		0x40, 3, 4, 10, 0, 0, 9,
		0x90, mpReach, 0, 2, 0xaa, 0xbb,
	}
	update := decodeSpeakerUpdate(buildSpeakerUpdate(attributes, []byte{24, 10, 0, 0}))
	if len(update.attributes) != 4 || update.attributes[0].code != 1 ||
		update.attributes[3].flags != 0x90 || !bytes.Equal(update.attributes[3].value, []byte{0xaa, 0xbb}) {
		t.Fatalf("decoded attributes = %+v", update.attributes)
	}
	if !bytes.Equal(update.nlri, []byte{24, 10, 0, 0}) || len(update.withdrawn) != 0 {
		t.Fatalf("decoded sections = withdrawn %x nlri %x", update.withdrawn, update.nlri)
	}
	clean := &speakerVerdict{plugin: "no-duplicate-attribute"}
	applySpeakerOracle(update, clean)
	if len(clean.failures) != 0 {
		t.Fatalf("clean update failed strict oracle: %v", clean.failures)
	}
}

func TestSpeakerMultiprotocolRouteAndFamilyBoundaries(t *testing.T) {
	mpReachValue := []byte{0, 25, 70, 0, 0, 2, 2, 0xaa, 0xbb}
	mpReachAttribute := append([]byte{0x80, mpReach, byte(len(mpReachValue))}, mpReachValue...)
	if !speakerCarriesRoutes(decodeSpeakerUpdate(buildSpeakerUpdate(mpReachAttribute, nil))) {
		t.Fatal("MP_REACH-only UPDATE was not route-bearing")
	}
	mpUnreachAttribute := []byte{0x80, mpUnreach, 7, 0, 25, 70, 2, 2, 0xaa, 0xbb}
	if !speakerCarriesRoutes(decodeSpeakerUpdate(buildSpeakerUpdate(mpUnreachAttribute, nil))) {
		t.Fatal("MP_UNREACH with NLRI was not route-bearing")
	}

	options, err := parseSpeakerOptions([]string{
		"--connect", "127.0.0.1:179", "--asn", "65001", "--router-id", "1.2.3.4",
		"--test", "no-duplicate-attribute", "--family", "1:1", "--family", "25:70",
	})
	if err != nil || len(options.families) != 2 || options.families[1] != (bgpFamily{25, 70}) {
		t.Fatalf("family parsing = %+v, %v", options.families, err)
	}
	for _, malformed := range []string{"25", "", "l2vpn/evpn"} {
		_, err := parseSpeakerOptions([]string{
			"--connect", "127.0.0.1:179", "--asn", "65001", "--router-id", "1.2.3.4",
			"--test", "no-duplicate-attribute", "--family", malformed,
		})
		if err == nil {
			t.Errorf("malformed family %q passed", malformed)
		}
	}
}

func TestEVPNOracleAcceptsAssignedTypesAndIgnoresOtherFamilies(t *testing.T) {
	evpnNLRI := make([]byte, 0, 20)
	for routeType := byte(1); routeType <= 5; routeType++ {
		evpnNLRI = append(evpnNLRI, routeType, 2, 0xaa, 0xbb)
	}
	evpnValue := append([]byte{0, 25, 70, 0, 0}, evpnNLRI...)
	evpnAttribute := append([]byte{0x80, mpReach, byte(len(evpnValue))}, evpnValue...)
	verdict := &speakerVerdict{plugin: "no-unrecognized-evpn-type"}
	applySpeakerOracle(decodeSpeakerUpdate(buildSpeakerUpdate(evpnAttribute, nil)), verdict)
	if len(verdict.failures) != 0 || verdict.evpnNLRI != 5 {
		t.Fatalf("assigned EVPN types = count %d failures %v", verdict.evpnNLRI, verdict.failures)
	}

	ipv4Value := []byte{0, 1, 1, 4, 10, 0, 0, 1, 0, 24, 10, 0, 0}
	ipv4Attribute := append([]byte{0x80, mpReach, byte(len(ipv4Value))}, ipv4Value...)
	verdict = &speakerVerdict{plugin: "no-unrecognized-evpn-type"}
	applySpeakerOracle(decodeSpeakerUpdate(buildSpeakerUpdate(ipv4Attribute, nil)), verdict)
	if verdict.evpnNLRI != 0 || len(verdict.failures) != 0 {
		t.Fatalf("IPv4 MP_REACH was treated as EVPN: %+v", verdict)
	}
}

type scriptedSpeakerRead struct {
	data []byte
	err  error
}

type scriptedSpeakerConn struct {
	reads []scriptedSpeakerRead
}

func (c *scriptedSpeakerConn) Read(buffer []byte) (int, error) {
	if len(c.reads) == 0 {
		return 0, errors.New("closed")
	}
	current := c.reads[0]
	c.reads = c.reads[1:]
	return copy(buffer, current.data), current.err
}

func (*scriptedSpeakerConn) Write([]byte) (int, error)        { return 0, errors.New("unused") }
func (*scriptedSpeakerConn) Close() error                     { return nil }
func (*scriptedSpeakerConn) LocalAddr() net.Addr              { return nil }
func (*scriptedSpeakerConn) RemoteAddr() net.Addr             { return nil }
func (*scriptedSpeakerConn) SetDeadline(time.Time) error      { return nil }
func (*scriptedSpeakerConn) SetReadDeadline(time.Time) error  { return nil }
func (*scriptedSpeakerConn) SetWriteDeadline(time.Time) error { return nil }

type speakerTimeoutError struct{}

func (speakerTimeoutError) Error() string   { return "timeout" }
func (speakerTimeoutError) Timeout() bool   { return true }
func (speakerTimeoutError) Temporary() bool { return true }

func TestSpeakerReadDistinguishesIdleFromMidMessageTimeout(t *testing.T) {
	idle := &scriptedSpeakerConn{reads: []scriptedSpeakerRead{{err: speakerTimeoutError{}}}}
	if _, timedOut, err := readSpeakerExact(idle, 4, time.Now().Add(time.Second), true); err != nil || !timedOut {
		t.Fatalf("idle read = timeout %v, error %v", timedOut, err)
	}
	split := &scriptedSpeakerConn{reads: []scriptedSpeakerRead{
		{data: []byte{0xab}},
		{err: speakerTimeoutError{}},
		{data: []byte{0xcd, 0xef, 0x01}},
	}}
	data, timedOut, err := readSpeakerExact(split, 4, time.Now().Add(time.Second), true)
	if err != nil || timedOut || !bytes.Equal(data, []byte{0xab, 0xcd, 0xef, 0x01}) {
		t.Fatalf("split read = %x, timeout %v, error %v", data, timedOut, err)
	}
}

func TestSpeakerReadSeparatesQuietExpiryFromIncompleteFrame(t *testing.T) {
	deadline := time.Now().Add(-time.Second)
	idle := &scriptedSpeakerConn{reads: []scriptedSpeakerRead{{err: speakerTimeoutError{}}}}
	if _, _, quiet, err := readSpeakerMessage(idle, deadline); err != nil || !quiet {
		t.Fatalf("quiet capture expiry: quiet=%t err=%v", quiet, err)
	}
	partialHeader := &scriptedSpeakerConn{reads: []scriptedSpeakerRead{
		{data: []byte{0xff}},
		{err: speakerTimeoutError{}},
	}}
	if _, _, quiet, err := readSpeakerMessage(partialHeader, deadline); err == nil || quiet {
		t.Fatalf("incomplete header classified as quiet expiry: quiet=%t err=%v", quiet, err)
	}
	header := speakerMessage(bgpUpdate, []byte{0, 0, 0, 0})[:bgpHeaderLength]
	for _, fragment := range [][]byte{nil, {0, 0}} {
		reads := []scriptedSpeakerRead{{data: header}}
		if len(fragment) != 0 {
			reads = append(reads, scriptedSpeakerRead{data: fragment})
		}
		reads = append(reads, scriptedSpeakerRead{err: speakerTimeoutError{}})
		connection := &scriptedSpeakerConn{reads: reads}
		if _, _, quiet, err := readSpeakerMessage(connection, deadline); err == nil || quiet {
			t.Fatalf("incomplete body %x classified as quiet expiry: quiet=%t err=%v", fragment, quiet, err)
		}
	}
}

func TestSpeakerDecodeIsBoundedAndEORIsNotRouteBearing(t *testing.T) {
	for _, body := range [][]byte{nil, {0}, {0xff, 0xff}, {0, 10, 0}, {0, 0, 0xff, 0xff}} {
		_ = decodeSpeakerUpdate(body)
	}
	if speakerCarriesRoutes(decodeSpeakerUpdate([]byte{0, 0, 0, 0})) {
		t.Fatal("empty IPv4 UPDATE counted as route-bearing")
	}
	mpEOR := []byte{0, 0, 0, 6, 0x80, mpUnreach, 3, 0, 25, 70}
	if speakerCarriesRoutes(decodeSpeakerUpdate(mpEOR)) {
		t.Fatal("multiprotocol EOR counted as route-bearing")
	}
}

// bmpCollectorWaitUntil returns the instant at which a wait for the collector
// gives up. The test asserts that the collector reaches a state, never how fast
// a machine reaches it, so the budget is a generous fixed bound. The bound is
// shortened when the run's own deadline arrives first, so the assertion reports
// the failure before the harness kills the run.
func bmpCollectorWaitUntil(t *testing.T) time.Time {
	const bound = 30 * time.Second

	limit := time.Now().Add(bound)
	deadline, ok := t.Deadline()
	if !ok {
		return limit
	}
	report := deadline.Add(-time.Second)
	if report.Before(limit) {
		return report
	}
	return limit
}

// bmpCollectorDial connects to the collector, and retries until waitUntil
// because the collector opens its listener in another goroutine. It always
// makes one attempt, whatever waitUntil holds.
func bmpCollectorDial(t *testing.T, address string, waitUntil time.Time) (net.Conn, error) {
	t.Helper()

	dialer := net.Dialer{Timeout: time.Second}
	for {
		connection, err := dialer.DialContext(t.Context(), "tcp", address)
		if err == nil {
			return connection, nil
		}
		if !time.Now().Before(waitUntil) {
			return nil, err
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestBMPCollectorRecordsWireTypesAndStaysAlive proves that the collector
// records the type of every BMP message it reads, in arrival order and by its
// RFC 7854 Section 4.1 kind name, in the exact bytes the bmp-frr checker cats
// from the status file, and that it stays alive until its context is canceled.
// The status is compared as the file on disk, not decoded into []uint8, because
// a decode hid that json.Marshal wrote the types as base64 no checker could
// match. Both waits below are budgeted from the run deadline rather than from
// an iteration count: a cold process on a loaded machine needs longer to open
// the listener and to write the status file.
func TestBMPCollectorRecordsWireTypesAndStaysAlive(t *testing.T) {
	var config net.ListenConfig
	reservation, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := reservation.Addr().String()
	if err := reservation.Close(); err != nil {
		t.Fatal(err)
	}
	statusPath := filepath.Join(t.TempDir(), "status.json")
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() { result <- runBMPCollector(ctx, address, statusPath) }()

	connection, err := bmpCollectorDial(t, address, bmpCollectorWaitUntil(t))
	if err != nil {
		cancel()
		t.Fatalf("dial collector: %v", err)
	}
	for _, messageType := range []byte{3, 0, 4} {
		if _, err := connection.Write([]byte{3, 0, 0, 0, 6, messageType}); err != nil {
			t.Fatal(err)
		}
	}
	// Peer Up (3), Route Monitoring (0) and Initiation (4), in the order sent.
	const want = `{"types":["peer-up","route-monitoring","initiation"]}`
	var recorded []byte
	statusWaitUntil := bmpCollectorWaitUntil(t)
	for {
		data, readErr := os.ReadFile(statusPath)
		if readErr == nil {
			recorded = data
		}
		if string(recorded) == want {
			break
		}
		if !time.Now().Before(statusWaitUntil) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if string(recorded) != want {
		t.Fatalf("BMP collector status file = %s, want %s", recorded, want)
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("collector exit = %v, want context cancellation after retained status", err)
	}
	_ = connection.Close()
}

// VALIDATES: a BMP common header whose Message Length is shorter than the
// 6-octet header itself (RFC 7854 Section 4.1) ends the collector's read with
// the reason in the status file, beside the types read before it.
// Method: send one well-formed Initiation, then a header claiming 5 octets,
// and compare the status file on disk.
// PREVENTS: the collector stopping on a malformed header with no record of
// why, which leaves the checker's red naming only the kinds it lacks.
func TestBMPCollectorRecordsAShortMessageLength(t *testing.T) {
	var config net.ListenConfig
	reservation, err := config.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := reservation.Addr().String()
	if err := reservation.Close(); err != nil {
		t.Fatal(err)
	}
	statusPath := filepath.Join(t.TempDir(), "status.json")
	ctx, cancel := context.WithCancel(t.Context())
	result := make(chan error, 1)
	go func() { result <- runBMPCollector(ctx, address, statusPath) }()

	connection, err := bmpCollectorDial(t, address, bmpCollectorWaitUntil(t))
	if err != nil {
		cancel()
		t.Fatalf("dial collector: %v", err)
	}
	if _, err := connection.Write([]byte{3, 0, 0, 0, 6, 4, 3, 0, 0, 0, 5, 0}); err != nil {
		t.Fatal(err)
	}
	const want = `{"error":"BMP message length 5 is shorter than its 6-octet common header","types":["initiation"]}`
	var recorded []byte
	statusWaitUntil := bmpCollectorWaitUntil(t)
	for {
		data, readErr := os.ReadFile(statusPath)
		if readErr == nil {
			recorded = data
		}
		if string(recorded) == want {
			break
		}
		if !time.Now().Before(statusWaitUntil) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if string(recorded) != want {
		t.Fatalf("BMP collector status file = %s, want %s", recorded, want)
	}
	cancel()
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("collector exit = %v, want context cancellation after retained status", err)
	}
	_ = connection.Close()
}

func buildSpeakerUpdate(attributes, nlri []byte) []byte {
	body := []byte{0, 0, byte(len(attributes) >> 8), byte(len(attributes))}
	body = append(body, attributes...)
	return append(body, nlri...)
}

// jsonObject asserts that a decoded JSON value is an object.
func jsonObject(t *testing.T, value any) map[string]any {
	t.Helper()
	object, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("JSON value = %T, want object", value)
	}
	return object
}

// TestSpeakerNoRepeatedLargeCommunityOracle pins the RFC 8092 Section 3 oracle:
// a LARGE_COMMUNITY value transmitted twice fails the run, distinct values pass.
//
// VALIDATES: one failure naming the repeated value; none for three distinct
// values; a length that is not a multiple of 12 is reported, not panicked on.
// PREVENTS: the D2 interop scenario reading the wire through a receiver that
// removes repeats on receipt, as GoBGP does, and so never going red.
func TestSpeakerNoRepeatedLargeCommunityOracle(t *testing.T) {
	value := func(n byte) []byte { return []byte{0, 0, 0xfd, 0xe8, 0, 0, 0, n, 0, 0, 0, n} }
	attribute := func(values ...[]byte) []byte {
		var body []byte
		for _, v := range values {
			body = append(body, v...)
		}
		return append([]byte{0xc0, largeCommunityAttribute, byte(len(body))}, body...)
	}
	judge := func(attrs []byte) []string {
		verdict := &speakerVerdict{plugin: speakerOracleNoRepeatedLargeCommunity}
		applySpeakerOracle(decodeSpeakerUpdate(buildSpeakerUpdate(attrs, []byte{24, 10, 0, 0})), verdict)
		return verdict.failures
	}
	if failures := judge(attribute(value(1), value(3), value(1))); len(failures) != 1 || !strings.Contains(failures[0], "transmitted twice") {
		t.Fatalf("repeated value verdict = %v", failures)
	}
	if failures := judge(attribute(value(1), value(3), value(2))); len(failures) != 0 {
		t.Fatalf("distinct values failed: %v", failures)
	}
	counted := &speakerVerdict{plugin: speakerOracleNoRepeatedLargeCommunity}
	applySpeakerOracle(decodeSpeakerUpdate(buildSpeakerUpdate(attribute(value(1), value(3), value(2)), []byte{24, 10, 0, 0})), counted)
	applySpeakerOracle(decodeSpeakerUpdate(buildSpeakerUpdate([]byte{0x40, 1, 1, 0}, []byte{24, 10, 0, 0})), counted)
	if counted.largeCommunityUpdates != 1 || counted.largeCommunityDistinct != 3 {
		t.Fatalf("counts = updates %d distinct %d, want 1 and 3", counted.largeCommunityUpdates, counted.largeCommunityDistinct)
	}
	if failures := judge([]byte{0xc0, largeCommunityAttribute, 5, 1, 2, 3, 4, 5}); len(failures) != 1 {
		t.Fatalf("bad length verdict = %v", failures)
	}
}
