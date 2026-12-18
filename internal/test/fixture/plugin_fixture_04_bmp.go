// RFC: standards/rfc/short/rfc7854.md
// Related: internal/component/bgp/plugins/bmp/msg.go -- the encoder whose bytes
// the collector modes below read back
//
// The BMP fixtures of the test/plugin suite: the driver plugins that watch a
// running ze, and the collector that accepts ze's sender connection and decodes
// one message type per mode.

package fixture

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func bmpHeader04(kind byte, payload []byte) []byte {
	out := make([]byte, 6+len(payload))
	out[0] = 3
	binary.BigEndian.PutUint32(out[1:5], uint32(len(out)))
	out[5] = kind
	copy(out[6:], payload)
	return out
}

// bmpInitiation04 builds the Initiation a monitored router opens with.
//
// RFC 7854 Section 4.3: "The sysDescr and sysName Information TLVs MUST be
// sent, any others are optional." ze's receiver closes a session whose
// Initiation lacks either (decodeInitiation, plugins/bmp/msg.go), so every
// fixture session carries both.
func bmpInitiation04() []byte {
	name := []byte("test-router")
	desc := []byte("ze ci test")
	payload := make([]byte, 0, 8+len(name)+len(desc))
	payload = binary.BigEndian.AppendUint16(payload, 2) // sysName
	payload = binary.BigEndian.AppendUint16(payload, uint16(len(name)))
	payload = append(payload, name...)
	payload = binary.BigEndian.AppendUint16(payload, 1) // sysDescr
	payload = binary.BigEndian.AppendUint16(payload, uint16(len(desc)))
	payload = append(payload, desc...)
	return bmpHeader04(4, payload)
}

func bgpOpen04(asn uint16) []byte {
	out := make([]byte, 29)
	for i := range 16 {
		out[i] = 0xff
	}
	binary.BigEndian.PutUint16(out[16:18], uint16(len(out)))
	out[18] = 1
	out[19] = 4
	binary.BigEndian.PutUint16(out[20:22], asn)
	binary.BigEndian.PutUint16(out[22:24], 90)
	binary.BigEndian.PutUint32(out[24:28], 0x01020304)
	return out
}

func bmpPeerHeader04() []byte {
	return bmpPeerHeaderFor04(1, 0)
}

// BMP per-peer header flags (RFC 7854 Section 4.2, RFC 8671 Section 4).
const (
	bmpFlagL04 = 0x40 // post-policy
	bmpFlagA04 = 0x20 // legacy two-octet AS_PATH
	bmpFlagO04 = 0x10 // Adj-RIB-Out
)

// bmpPeerHeaderFor04 builds the per-peer header of the Global Instance Peer
// 10.0.0.<lastOctet>, BGP ID 1.2.3.<lastOctet+3> (1.2.3.4 for 10.0.0.1), with
// the given flags octet.
func bmpPeerHeaderFor04(lastOctet, flags byte) []byte {
	out := make([]byte, 42)
	out[1] = flags
	copy(out[20:26], []byte{0xff, 0xff, 10, 0, 0, lastOctet})
	binary.BigEndian.PutUint32(out[26:30], 65001)
	binary.BigEndian.PutUint32(out[30:34], 0x01020300|uint32(lastOctet+3))
	binary.BigEndian.PutUint32(out[34:38], uint32(time.Now().Unix()))
	return out
}

func bmpPeerUp04() []byte {
	return bmpPeerUpFor04(bmpPeerHeader04())
}

func bmpPeerUpFor04(peerHeader []byte) []byte {
	payload := peerHeader
	local := make([]byte, 16)
	copy(local[10:], []byte{0xff, 0xff, 10, 0, 0, 100})
	payload = append(payload, local...)
	ports := make([]byte, 4)
	binary.BigEndian.PutUint16(ports[0:2], 179)
	binary.BigEndian.PutUint16(ports[2:4], 54321)
	payload = append(payload, ports...)
	payload = append(payload, bgpOpen04(65000)...)
	payload = append(payload, bgpOpen04(65001)...)
	return bmpHeader04(3, payload)
}

func bgpUpdate04() []byte {
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 10, 0, 0, 100}
	body := make([]byte, 0, 4+len(attrs)+4)
	body = append(body, 0, 0, 0, byte(len(attrs)))
	body = append(body, attrs...)
	body = append(body, 24, 10, 0, 0)
	out := bytes.Repeat([]byte{0xff}, 16)
	length := 19 + len(body)
	out = append(out, byte(length>>8), byte(length), 2)
	return append(out, body...)
}

func bmpRouteMonitoring04() []byte {
	return bmpRouteMonitoringFor04(bmpPeerHeader04(), bgpUpdate04())
}

func bmpRouteMonitoringFor04(peerHeader, update []byte) []byte {
	return bmpHeader04(0, append(peerHeader, update...))
}

// bgpUpdateTwoOctet04 is an UPDATE an OLD BGP speaker sends for 10.0.1.0/24,
// with an AS_PATH of 65002 65003 at two octets each (RFC 6793):
//
//	40 01 01 00               ORIGIN IGP
//	40 02 06 02 02 fdea fdeb  AS_PATH, AS_SEQUENCE of 2: 65002 65003
//	40 03 04 0a 00 00 64      NEXT_HOP 10.0.0.100
//	18 0a 00 01               NLRI 10.0.1.0/24
func bgpUpdateTwoOctet04() []byte {
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 6, 2, 2, 0xfd, 0xea, 0xfd, 0xeb, 0x40, 3, 4, 10, 0, 0, 100}
	body := make([]byte, 0, 4+len(attrs)+4)
	body = append(body, 0, 0, 0, byte(len(attrs)))
	body = append(body, attrs...)
	body = append(body, 24, 10, 0, 1)
	out := bytes.Repeat([]byte{0xff}, 16)
	length := 19 + len(body)
	out = append(out, byte(length>>8), byte(length), 2)
	return append(out, body...)
}

func bmpPeerDown04() []byte {
	return bmpHeader04(2, append(bmpPeerHeader04(), 5))
}

func connectBMP04(ctx context.Context, args []string) (net.Conn, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("usage: fixture requires BMP port")
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	return dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", args[0]))
}

func withBMP04(fn func(context.Context, *sdk.Plugin, net.Conn) error) Driver {
	return func(ctx context.Context, args []string) error {
		return Observe(ctx, "fixture-bmp-04", &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
			conn, err := connectBMP04(ctx, args)
			if err != nil {
				return err
			}
			defer conn.Close() //nolint:errcheck // fixture teardown
			return fn(ctx, p, conn)
		})
	}
}

func writeBMP04(conn net.Conn, messages ...[]byte) error {
	for _, message := range messages {
		if _, err := conn.Write(message); err != nil {
			return err
		}
	}
	return nil
}

// injectedPrefix04 is the prefix these BMP fixtures announce and then look for.
const injectedPrefix04 = "10.0.0.0"

// injectedNetwork04 is that prefix as the looking glass names the route.
const injectedNetwork04 = injectedPrefix04 + "/24"

func containsPrefix04(value any) bool {
	encoded, _ := json.Marshal(value)
	return strings.Contains(string(encoded), injectedPrefix04)
}

func hasRoute04(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		if prefix, ok := v["prefix"].(string); ok && prefix != "" {
			return true
		}
		for _, child := range v {
			if hasRoute04(child) {
				return true
			}
		}
	case []any:
		if slices.ContainsFunc(v, hasRoute04) {
			return true
		}
	}
	return false
}

var bmpIngest04 = withBMP04(func(ctx context.Context, p *sdk.Plugin, conn net.Conn) error {
	if err := writeBMP04(conn, bmpInitiation04(), bmpPeerUp04(), bmpRouteMonitoring04()); err != nil {
		return err
	}
	_, value, err := pollCommand04(ctx, p, 100, "show bmp | rib", func(status string, value any) bool {
		return status == statusDone && containsPrefix04(value)
	})
	if err != nil {
		return err
	}
	if !containsPrefix04(value) {
		return fmt.Errorf("route 10.0.0.0/24 not found in show bmp | rib: %v", value)
	}
	fmt.Fprintln(os.Stderr, "PASS: BMP route 10.0.0.0/24 found in show bmp | rib")
	if err := bmpIngestStreams04(ctx, p, conn); err != nil {
		return err
	}
	return bmpIngestTwoOctet04(ctx, p, conn)
})

// bmpIngestStreams04 sends the prefix the ingest scenario already stored, on
// the post-policy Adj-RIB-In and the post-policy Adj-RIB-Out streams of the
// same peer, and requires the RIB to keep all three copies, each under the
// key `show bmp | peers` lists for its stream.
//
// RFC 7854 Section 5: "The streams are distinguished by their L flags." RFC
// 8671 Section 4: "The O flag indicates Adj-RIB-In if set to 0 and Adj-RIB-Out
// if set to 1."
func bmpIngestStreams04(ctx context.Context, p *sdk.Plugin, conn net.Conn) error {
	if err := writeBMP04(conn,
		bmpRouteMonitoringFor04(bmpPeerHeaderFor04(1, bmpFlagL04), bgpUpdate04()),
		bmpRouteMonitoringFor04(bmpPeerHeaderFor04(1, bmpFlagO04|bmpFlagL04), bgpUpdate04()),
	); err != nil {
		return err
	}
	wantFeeds := []string{"adj-rib-in-pre-policy", "adj-rib-in-post-policy", "adj-rib-out-post-policy"}
	var keys []string
	_, value, err := pollCommand04(ctx, p, 100, "show bmp | peers", func(status string, value any) bool {
		keys = bmpFeedKeys04(value, ":10.0.0.1", wantFeeds)
		return status == statusDone && keys != nil
	})
	if err != nil {
		return err
	}
	if keys == nil {
		return fmt.Errorf("show bmp | peers did not list the streams %q of 10.0.0.1: %v", wantFeeds, value)
	}
	for _, key := range keys {
		if _, _, err := pollCommand04(ctx, p, 100, "show rib | limit protocol bmp | limit peer "+key,
			func(status string, value any) bool {
				return status == statusDone && containsPrefix04(value)
			}); err != nil {
			return fmt.Errorf("stream %s lost route 10.0.0.0/24: %w", key, err)
		}
	}
	fmt.Fprintln(os.Stderr, "PASS: BMP keeps 10.0.0.0/24 on each stream", keys)
	return nil
}

// bmpFeedKeys04 answers the RIB key of each wanted stream of the peer whose
// rib-peer ends in peerSuffix, in the order wanted, or nil while `show bmp
// peers` does not list exactly those streams.
func bmpFeedKeys04(value any, peerSuffix string, wanted []string) []string {
	answer, _ := value.(map[string]any)
	for _, peer := range mapSlice04(answer["peers"]) {
		ribPeer, _ := peer["rib-peer"].(string)
		if !strings.HasSuffix(ribPeer, peerSuffix) {
			continue
		}
		feeds := mapSlice04(peer["rib-feeds"])
		if len(feeds) != len(wanted) {
			return nil
		}
		keys := make([]string, 0, len(wanted))
		for i, feed := range feeds {
			if feed["feed"] != wanted[i] {
				return nil
			}
			key, _ := feed["rib-peer"].(string)
			if key == "" {
				return nil
			}
			keys = append(keys, key)
		}
		return keys
	}
	return nil
}

// bmpIngestTwoOctet04 reports the peer 10.0.0.2 with the A flag set and sends
// a route whose AS_PATH is written at two octets, then requires the RIB to
// hold it with the path 65002 65003.
//
// RFC 7854 Section 4.2: "The A flag, if set to 1, indicates that the message
// is formatted using the legacy 2-byte AS_PATH format." Read as four-octet,
// the path fails the RIB's RFC 7606 check and the route is never stored.
func bmpIngestTwoOctet04(ctx context.Context, p *sdk.Plugin, conn net.Conn) error {
	if err := writeBMP04(conn,
		bmpPeerUpFor04(bmpPeerHeaderFor04(2, bmpFlagA04)),
		bmpRouteMonitoringFor04(bmpPeerHeaderFor04(2, bmpFlagA04), bgpUpdateTwoOctet04()),
	); err != nil {
		return err
	}
	var keys []string
	if _, _, err := pollCommand04(ctx, p, 100, "show bmp | peers", func(status string, value any) bool {
		keys = bmpFeedKeys04(value, ":10.0.0.2", []string{"adj-rib-in-pre-policy"})
		return status == statusDone && keys != nil
	}); err != nil {
		return fmt.Errorf("show bmp | peers never listed the stream of the two-octet AS peer 10.0.0.2: %w", err)
	}
	key := keys[0]
	// The answer of the last poll, kept as JSON: on success it is the answer
	// that held the route, and the AS_PATH is checked in it below.
	var encoded []byte
	var encodeErr error
	_, _, err := pollCommand04(ctx, p, 100, "show rib | limit protocol bmp | limit peer "+key,
		func(status string, value any) bool {
			encoded, encodeErr = json.Marshal(value)
			return status == statusDone && bytes.Contains(encoded, []byte("10.0.1.0"))
		})
	if encodeErr != nil {
		return fmt.Errorf("show rib answer for %s is not JSON-encodable: %w", key, encodeErr)
	}
	if err != nil {
		return fmt.Errorf("two-octet AS route 10.0.1.0/24 not stored under %s: %w", key, err)
	}
	for _, asn := range []string{"65002", "65003"} {
		if !bytes.Contains(encoded, []byte(asn)) {
			return fmt.Errorf("two-octet AS route 10.0.1.0/24 lost AS %s of its AS_PATH 65002 65003: %s", asn, encoded)
		}
	}
	fmt.Fprintln(os.Stderr, "PASS: BMP two-octet AS_PATH 65002 65003 stored for 10.0.1.0/24 under", key)
	return nil
}

// bmpLGHTTPRoutes04 walks the looking glass the way a birdwatcher client does:
// it lists the BMP protocols, takes the one name it is given, and asks for that
// peer's routes by it. Arguments: the BMP receiver port, the looking-glass port.
//
// The name must end with the monitored peer's ADDRESS (10.0.0.1), which is what
// the RIB keys BMP routes by, and not its BGP ID (1.2.3.4), which is what the
// looking glass used to build the name from.
func bmpLGHTTPRoutes04(ctx context.Context, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: fixture requires BMP port and looking-glass port")
	}
	return Observe(ctx, "fixture-bmp-04", &sdk.Registration{}, func(ctx context.Context, p *sdk.Plugin) error {
		conn, err := connectBMP04(ctx, args[:1])
		if err != nil {
			return err
		}
		defer conn.Close() //nolint:errcheck // fixture teardown
		if err := writeBMP04(conn, bmpInitiation04(), bmpPeerUp04(), bmpRouteMonitoring04()); err != nil {
			return err
		}
		if _, _, err := pollCommand04(ctx, p, 100, "show bmp | rib", func(status string, value any) bool {
			return status == statusDone && containsPrefix04(value)
		}); err != nil {
			return err
		}

		base := "http://" + net.JoinHostPort("127.0.0.1", args[1]) + "/api/looking-glass"
		var names []string
		var lastErr error
		Poll(ctx, 50, 200*time.Millisecond, func() bool {
			names, lastErr = lgBMPProtocolNames04(ctx, base+"/protocols/bmp")
			return lastErr == nil && len(names) > 0
		})
		if lastErr != nil {
			return lastErr
		}
		if len(names) != 1 {
			return fmt.Errorf("protocols/bmp listed %q, want one BMP peer", names)
		}
		name := names[0]
		if !strings.HasSuffix(name, ":10.0.0.1") {
			return fmt.Errorf("protocols/bmp named the peer %q, want the RIB key ending in its address 10.0.0.1", name)
		}

		status, body, err := lgGet04(ctx, base+"/routes/bmp/"+url.PathEscape(name))
		if err != nil {
			return err
		}
		if status != http.StatusOK {
			return fmt.Errorf("routes/bmp/%s answered %d: %s", name, status, body)
		}
		var routes struct {
			Routes []struct {
				Network string `json:"network"`
			} `json:"routes"`
		}
		if err := json.Unmarshal(body, &routes); err != nil {
			return fmt.Errorf("decode routes/bmp/%s: %w", name, err)
		}
		if len(routes.Routes) != 1 || routes.Routes[0].Network != injectedNetwork04 {
			return fmt.Errorf("routes/bmp/%s answered %s, want the one route 10.0.0.0/24", name, body)
		}
		fmt.Fprintln(os.Stderr, "PASS: looking glass routes/bmp answers 10.0.0.0/24 for", name)
		return nil
	})
}

// lgBMPProtocolNames04 answers the protocol names a protocols/bmp GET lists.
func lgBMPProtocolNames04(ctx context.Context, target string) ([]string, error) {
	status, body, err := lgGet04(ctx, target)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("protocols/bmp answered %d: %s", status, body)
	}
	var listed struct {
		Protocols map[string]json.RawMessage `json:"protocols"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		return nil, fmt.Errorf("decode protocols/bmp: %w", err)
	}
	names := make([]string, 0, len(listed.Protocols))
	for name := range listed.Protocols {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// lgGet04 issues one GET and answers the status and the body.
func lgGet04(ctx context.Context, target string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		return 0, nil, err
	}
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close() //nolint:errcheck // read-only response body
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, body, nil
}

var bmpBestpath04 = withBMP04(func(ctx context.Context, p *sdk.Plugin, conn net.Conn) error {
	if err := writeBMP04(conn, bmpInitiation04(), bmpPeerUp04(), bmpRouteMonitoring04()); err != nil {
		return err
	}
	_, value, err := pollCommand04(ctx, p, 100, "show bmp | rib", func(status string, value any) bool {
		return status == statusDone && hasRoute04(value)
	})
	if err != nil {
		return err
	}
	if !hasRoute04(value) {
		return errors.New("no BMP routes found")
	}
	_, bgpRIB, err := command04(ctx, p, "show rib | limit protocol bgp | sent-received")
	if err != nil {
		return err
	}
	if containsPrefix04(bgpRIB) {
		return errors.New("BMP route leaked into bgp rib show")
	}
	_, best, err := command04(ctx, p, "show rib | limit protocol bgp | best")
	if err != nil {
		return err
	}
	if containsPrefix04(best) {
		return errors.New("BMP route appeared in best-path")
	}
	fmt.Fprintln(os.Stderr, "PASS: BMP routes isolated from best-path selection")
	return nil
})

var bmpDisconnect04 = withBMP04(func(ctx context.Context, p *sdk.Plugin, conn net.Conn) error {
	if err := writeBMP04(conn, bmpInitiation04(), bmpPeerUp04(), bmpRouteMonitoring04()); err != nil {
		return err
	}
	_, value, err := pollCommand04(ctx, p, 100, "show bmp | rib", func(status string, value any) bool {
		return status == statusDone && hasRoute04(value)
	})
	if err != nil || !hasRoute04(value) {
		return errors.Join(err, errors.New("no routes before disconnect"))
	}
	if err := conn.Close(); err != nil {
		return err
	}
	_, value, err = pollCommand04(ctx, p, 100, "show bmp | rib", func(status string, value any) bool {
		return status == statusDone && !hasRoute04(value)
	})
	if err != nil {
		return err
	}
	if hasRoute04(value) {
		return fmt.Errorf("routes still present after disconnect: %v", value)
	}
	fmt.Fprintln(os.Stderr, "PASS: BMP routes withdrawn after session disconnect")
	return nil
})

var bmpMessages04 = withBMP04(func(ctx context.Context, p *sdk.Plugin, conn net.Conn) error {
	if err := writeBMP04(conn, bmpInitiation04(), bmpPeerUp04(), bmpPeerDown04()); err != nil {
		return err
	}
	status, value, err := pollCommand04(ctx, p, 100, "show bmp | peers", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		for _, peer := range mapSlice04(data["peers"]) {
			up, _ := peer["up"].(bool)
			if number04(peer["peer-as"]) == 65001 && !up {
				return status == statusDone
			}
		}
		return false
	})
	if err != nil {
		return err
	}
	data, _ := value.(map[string]any)
	down := false
	for _, peer := range mapSlice04(data["peers"]) {
		up, _ := peer["up"].(bool)
		down = down || (number04(peer["peer-as"]) == 65001 && !up)
	}
	if status != statusDone || !down {
		return errors.New("bmp peer-down never reflected in show bmp | peers")
	}
	if err := conn.Close(); err != nil {
		return err
	}
	_, _, _ = pollCommand04(ctx, p, 100, "show bmp | sessions", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		return status == statusDone && len(mapSlice04(data["sessions"])) == 0
	})
	return nil
})

func bmpReceiverSessionDriver04(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: receiver-session <port>")
	}
	port := args[0]
	return Observe(ctx, "fixture-bmp-receiver-session-04", &sdk.Registration{}, func(ctx context.Context, _ *sdk.Plugin) error {
		if !Poll(ctx, 100, 200*time.Millisecond, func() bool {
			dialer := net.Dialer{Timeout: time.Second}
			conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort("127.0.0.1", port))
			if err != nil {
				return false
			}
			conn.Close() //nolint:errcheck // fixture teardown
			return true
		}) {
			return fmt.Errorf("BMP receiver never listened on port %s", port)
		}
		return nil
	})
}

var bmpSessions04 = withBMP04(func(ctx context.Context, p *sdk.Plugin, conn net.Conn) error {
	if err := writeBMP04(conn, bmpInitiation04(), bmpPeerUp04()); err != nil {
		return err
	}
	status, value, err := pollCommand04(ctx, p, 40, "show bmp | sessions", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		return status == statusDone && len(mapSlice04(data["sessions"])) > 0
	})
	if err != nil {
		return err
	}
	data, _ := value.(map[string]any)
	sessions := mapSlice04(data["sessions"])
	if status != statusDone || len(sessions) == 0 {
		return fmt.Errorf("expected non-empty session list: %v", value)
	}
	if _, a := sessions[0]["sys-name"]; !a {
		if _, b := sessions[0]["sys_name"]; !b {
			if _, c := sessions[0]["sysName"]; !c {
				return fmt.Errorf("session missing sys-name field: %v", sessions[0])
			}
		}
	}
	status, _, err = command04(ctx, p, "show bmp | collectors")
	if err != nil || status != statusDone {
		return fmt.Errorf("show bmp | collectors status=%s: %w", status, err)
	}
	var out textbuf.Buffer
	out.Str("PASS: show bmp | sessions returned ").Int(int64(len(sessions))).Str(" session(s)\n").StdErr() //nolint:errcheck // fixture diagnostics
	fmt.Fprintln(os.Stderr, "PASS: show bmp | collectors returned valid response")
	return nil
})

func bmpMarkerPath04(port string) string {
	return filepath.Join(os.TempDir(), "ze-fixture-bmp-"+port+".done")
}

func configuredBMPMarker04(ctx context.Context, p *sdk.Plugin) (string, error) {
	_, value, err := pollCommand04(ctx, p, 100, "show bmp | collectors", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		collectors := mapSlice04(data["collectors"])
		return status == statusDone && len(collectors) > 0 && number04(collectors[0]["port"]) > 0
	})
	if err != nil {
		return "", err
	}
	data, _ := value.(map[string]any)
	collectors := mapSlice04(data["collectors"])
	return bmpMarkerPath04(fmt.Sprintf("%.0f", number04(collectors[0]["port"]))), nil
}

// markerObserver04 waits for the BMP collector's completion marker, then for
// the test peer's End-of-RIB.
//
// The marker wait takes 80% of the test budget (WaitAttempts), not a fixed
// attempt count: ze's startup can stall on a saturated disk, and a fixed count
// then expires while the collector is still receiving. It is longer than the
// collector's own 70% deadline (bmpCollector04), so when ze never connects the
// collector's message, which names what it missed, is printed first.
// fallback is the attempt count when no runner published a budget.
func markerObserver04(fallback int, delay time.Duration) ObserverScenario {
	return func(ctx context.Context, p *sdk.Plugin) error {
		attempts := WaitAttempts(80, delay, fallback)
		marker, err := configuredBMPMarker04(ctx, p)
		if err != nil {
			return err
		}
		defer os.Remove(marker) //nolint:errcheck // scratch cleanup on exit, so a removal failure changes no assertion
		if !Poll(ctx, attempts, delay, func() bool {
			_, err := os.Stat(marker)
			return err == nil
		}) {
			return errors.New("bmp collector never wrote its completion marker")
		}
		if err := waitPeerEOR04(ctx, p); err != nil {
			return fmt.Errorf("test peer never sent its initial-sync End-of-RIB: %w", err)
		}
		return nil
	}
}

func bmpCollector04(mode string) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 1 {
			return fmt.Errorf("usage: collector <port>")
		}
		marker := bmpMarkerPath04(args[0])
		if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove stale collector marker: %w", err)
		}
		if err := os.Remove(marker + ".tmp"); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove stale collector temp marker: %w", err)
		}
		listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp", net.JoinHostPort("127.0.0.1", args[0]))
		if err != nil {
			return err
		}
		defer listener.Close() //nolint:errcheck // fixture teardown
		// One deadline bounds the whole exchange, the accept and every read,
		// and it is 70% of the test budget rather than a constant. ze connects
		// only after its own startup, which can stall on a saturated disk for
		// longer than any fixed accept window, and the budget is the one value
		// that already scales with the load the run is under. 70% leaves the
		// collector's own message room to be the one the operator reads.
		deadline := time.Now().Add(WaitBudget(70, 25*time.Second))
		// The runner holds ze until this line appears (the ready= key on the
		// collector's cmd=background line), so ze never dials a port that is
		// not yet listening and falls into the RFC 7854 reconnect backoff.
		fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: listening on %s\n", args[0])
		if tcp, ok := listener.(*net.TCPListener); ok {
			if err := tcp.SetDeadline(deadline); err != nil {
				return fmt.Errorf("set the collector accept deadline: %w", err)
			}
		}
		conn, err := listener.Accept()
		if err != nil {
			fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: invalid-pdu: no connection accepted before timeout")
			return err
		}
		defer conn.Close() //nolint:errcheck // fixture teardown
		_ = conn.SetDeadline(deadline)
		valid := false
		var dumpOrder locRIBDumpOrder04
		var modeErr error
		// Statistics Reports counted so far. RFC 7854 Section 4.8 asks for
		// "configuration control ... of the timer", so the mode is satisfied by
		// a STREAM of reports rather than by one: a router that emitted a single
		// report on a configuration change would pass a one-report collector.
		statistics := 0
		for {
			header := make([]byte, 6)
			if _, err := io.ReadFull(conn, header); err != nil {
				break
			}
			length := binary.BigEndian.Uint32(header[1:5])
			if header[0] != 3 || length < 6 || length > 65535 {
				fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: invalid-pdu: BMP version=%d length=%d\n", header[0], length)
				break
			}
			payload := make([]byte, int(length)-6)
			if _, err := io.ReadFull(conn, payload); err != nil {
				break
			}
			switch mode {
			case "monitoring":
				if header[5] == 0 {
					if validateMonitoring04(payload) {
						valid = monitoringPrefix04(payload, scenarioPrefix04())
						if valid {
							fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: valid-route-monitoring-pdu")
						}
					}
				}
			case "locrib":
				if len(payload) > 0 && payload[0] == 3 && header[5] == 3 {
					fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: locrib-peer-up")
				}
				// The Loc-RIB dump ends in an End-of-RIB, and a dump taken
				// before the peer's route reached the RIB is that marker alone:
				// a well-formed 23-octet UPDATE. Only the peer's route itself
				// is evidence that a best-path change reached the collector.
				if len(payload) > 0 && payload[0] == 3 && header[5] == 0 {
					if validateMonitoring04(payload) {
						valid = monitoringPrefix04(payload, scenarioPrefix04())
						if valid {
							fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: valid-locrib-route-monitoring")
						}
					}
				}
			case modeLocRIBDumpOrder04:
				valid, modeErr = dumpOrder.step(header[5], payload)
			case "mirroring":
				if header[5] == 6 {
					valid = validateMirroring04(payload)
				}
			case "peer-up":
				if header[5] == 3 {
					valid = validatePeerUp04(payload)
				}
			case "statistics":
				// BMP message type 1 is the Statistics Report (RFC 7854
				// Section 4.1).
				if header[5] == 1 && validateStatistics04(payload) {
					statistics++
					valid = statistics == 2
				}
			}
			if valid {
				break
			}
			if modeErr != nil {
				break
			}
		}
		if !valid && modeErr == nil && mode == modeLocRIBDumpOrder04 {
			modeErr = dumpOrder.incompleteErr()
		}
		fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: done")
		if mode == modeLocRIBDumpOrder04 {
			markerBody := collectorMarkerOK04 + "\n"
			if !valid {
				markerBody = "fail: " + modeErr.Error() + "\n"
			}
			if err := writeMarkerAtomic04(marker, markerBody); err != nil {
				return fmt.Errorf("write collector marker: %w", err)
			}
		} else if err := os.WriteFile(marker, []byte("1\n"), 0o600); err != nil {
			return fmt.Errorf("write collector marker: %w", err)
		}
		if modeErr != nil {
			return modeErr
		}
		if !valid {
			return fmt.Errorf("no valid %s PDU received", mode)
		}
		return nil
	}
}

func validateBGP04(pdu []byte, kind byte, minimum int) error {
	if len(pdu) < minimum {
		return fmt.Errorf("BGP PDU too short (%d bytes)", len(pdu))
	}
	if !bytes.Equal(pdu[:16], bytes.Repeat([]byte{0xff}, 16)) {
		return errors.New("BGP marker mismatch")
	}
	length := int(binary.BigEndian.Uint16(pdu[16:18]))
	if length != len(pdu) || length > 4096 {
		return fmt.Errorf("BGP length=%d but PDU has %d bytes", length, len(pdu))
	}
	if pdu[18] != kind {
		return fmt.Errorf("BGP type=%d, want %d", pdu[18], kind)
	}
	return nil
}

// validateMonitoring04 reports whether payload is a per-peer header followed by
// a well-formed BGP UPDATE. An End-of-RIB passes: whether the UPDATE carries a
// route is monitoringPrefix04's question.
func validateMonitoring04(payload []byte) bool {
	if len(payload) < 42+19 {
		fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: invalid-pdu: payload too short (%d bytes)\n", len(payload))
		return false
	}
	if err := validateBGP04(payload[42:], 2, 23); err != nil {
		fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: invalid-pdu: %v\n", err)
		return false
	}
	return true
}

// scenarioPrefix04 is the NLRI encoding (length 24, then 10.20.30) of the
// route the test peer announces in the two collector scenarios that look for
// it: `prefix=10.20.30.0/24` on the option=update line of
// test/plugin/bmp-sender-route-monitoring.ci (mode "monitoring") and of
// test/plugin/bmp-locrib.ci (mode "locrib"). Each mode serves that one .ci, so
// a change of prefix there changes it here.
func scenarioPrefix04() []byte { return []byte{24, 10, 20, 30} }

// monitoringPrefix04 requires an announcement in the received IPv4 NLRI field.
// An initial EOR, a withdrawal, or outbound monitoring cannot satisfy it.
func monitoringPrefix04(payload, prefix []byte) bool {
	if len(payload) < 42+23 {
		return false
	}
	// RFC 8671 Section 5: O=1 identifies Adj-RIB-Out monitoring.
	if payload[1]&0x10 != 0 {
		return false
	}
	body := payload[42+19:]
	attributes := 2 + int(binary.BigEndian.Uint16(body[:2]))
	if attributes+2 > len(body) {
		return false
	}
	offset := attributes + 2 + int(binary.BigEndian.Uint16(body[attributes:attributes+2]))
	if offset > len(body) {
		return false
	}
	found := false
	for offset < len(body) {
		bits := int(body[offset])
		if bits > 32 {
			return false
		}
		end := offset + 1 + (bits+7)/8
		if end > len(body) {
			return false
		}
		if bytes.Equal(body[offset:end], prefix) {
			found = true
		}
		offset = end
	}
	return found
}

// statisticsRefusal04 prints one reason the Statistics Report was refused, in
// the sentinel shape the .ci rejects on.
func statisticsRefusal04(why string) bool {
	var out textbuf.Buffer
	out.Str("BMP-COLLECTOR: invalid-pdu: ").Str(why).Byte('\n').StdErr() //nolint:errcheck // fixture diagnostics
	return false
}

// validateStatistics04 reads one BMP Statistics Report the way a collector
// does, and reports whether it carries the counter ze measures.
//
// RFC 7854 Section 4.8 defines the body: the per-peer header, "a 4-byte field
// that indicates the number of counters in the stats message where each counter
// is encoded as a TLV", and each TLV as Stat Type (2), Stat Len (2), Stat Data.
// Stat Type 13 is "(32-bit Counter) Number of duplicate update messages
// received", so its Stat Len is 4.
//
// Two refusals beyond a malformed body: a report carrying no statistic at all,
// which Section 4.8 forbids ("if an SR message is transmitted, at least one
// statistic MUST be carried in it"), and a per-peer header carrying the O flag,
// which RFC 8671 Section 6.2 forbids on this message type.
func validateStatistics04(payload []byte) bool {
	const peerHeader = 42
	if len(payload) < peerHeader+4 {
		return statisticsRefusal04("statistics payload too short")
	}
	// Per-peer header byte 1 is the flags byte; 0x10 is the RFC 8671 O flag.
	if payload[1]&0x10 != 0 {
		return statisticsRefusal04("statistics per-peer header carries the O flag")
	}
	count := binary.BigEndian.Uint32(payload[peerHeader : peerHeader+4])
	if count == 0 {
		return statisticsRefusal04("statistics report carries no statistic")
	}

	off := peerHeader + 4
	duplicates := false
	for range count {
		if len(payload) < off+4 {
			return statisticsRefusal04("statistics TLV header truncated")
		}
		kind := binary.BigEndian.Uint16(payload[off:])
		length := int(binary.BigEndian.Uint16(payload[off+2:]))
		off += 4
		if len(payload) < off+length {
			return statisticsRefusal04("statistics TLV value truncated")
		}
		if kind == 13 {
			if length != 4 {
				return statisticsRefusal04("stat type 13 is not a 4-byte counter")
			}
			duplicates = true
			var out textbuf.Buffer
			out.Str("BMP-COLLECTOR: valid-statistics-report: duplicate-updates=").
				Uint32(binary.BigEndian.Uint32(payload[off:])).Byte('\n').StdErr() //nolint:errcheck // fixture diagnostics
		}
		off += length
	}
	if !duplicates {
		return statisticsRefusal04("statistics report carries no stat type 13")
	}
	return true
}

func validateMirroring04(payload []byte) bool {
	if len(payload) < 46 {
		fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: invalid-pdu: mirroring payload too short")
		return false
	}
	kind := binary.BigEndian.Uint16(payload[42:44])
	length := int(binary.BigEndian.Uint16(payload[44:46]))
	if kind != 0 || length < 19 || len(payload) < 46+length {
		fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: invalid-pdu: invalid route-mirroring TLV")
		return false
	}
	pdu := payload[46 : 46+length]
	if err := validateBGP04(pdu, pdu[18], 19); err != nil {
		fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: invalid-pdu: %v\n", err)
		return false
	}
	fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: valid-route-mirroring: type=%d len=%d\n", pdu[18], len(pdu))
	return true
}

func validatePeerUp04(payload []byte) bool {
	const fixed = 42 + 16 + 2 + 2
	if len(payload) < fixed+29 {
		fmt.Fprintln(os.Stderr, "BMP-COLLECTOR: invalid-pdu: peer up too short")
		return false
	}
	off := fixed
	if len(payload) < off+19 {
		return false
	}
	sentLen := int(binary.BigEndian.Uint16(payload[off+16 : off+18]))
	if len(payload) < off+sentLen {
		return false
	}
	sent := payload[off : off+sentLen]
	off += sentLen
	if len(payload) < off+19 {
		return false
	}
	recvLen := int(binary.BigEndian.Uint16(payload[off+16 : off+18]))
	if len(payload) < off+recvLen {
		return false
	}
	received := payload[off : off+recvLen]
	if err := validateBGP04(sent, 1, 30); err != nil {
		fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: invalid-pdu: sent-open %v\n", err)
		return false
	}
	if err := validateBGP04(received, 1, 30); err != nil {
		fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: invalid-pdu: recv-open %v\n", err)
		return false
	}
	fmt.Fprintf(os.Stderr, "BMP-COLLECTOR: valid-peer-up-open: sent=%dB recv=%dB\n", len(sent), len(received))
	return true
}
