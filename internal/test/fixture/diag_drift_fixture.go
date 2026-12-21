// Design: docs/guide/command-reference.md -- show system, request support archive
// Overview: register_diag_drift.go -- the fixture name this file serves
// Related: live_answer_fixture.go -- askLiveJSON and the claims
// Related: diag_correlation_fixture.go -- diagSnapshot, the diagnostics answer
// Related: login_service_helpers.go -- the MCP endpoint, revision and header names

package fixture

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	diagDriftUsage      = "usage: plugin/diag-drift <bgp-port> <mcp-port> <mcp-secret>"
	diagBadPackets      = "show system bad-packets"
	diagBadPacketsLimit = 16
	diagnosticsURI      = "ze://diagnostics"
	diagnosticsTTL      = 5000
	diagResourcesTTL    = 3600000
	diagMCPTimeout      = 15 * time.Second
	diagToolExecute     = "ze_execute"
)

// diagBadHeader is a whole BGP header that no peer may send: each marker octet
// is 0x11 where RFC 4271 asks for 0xff. Its length is 19 and its type OPEN.
var diagBadHeader = append(bytes.Repeat([]byte{0x11}, 16), 0x00, 0x13, 0x01)

// diagCoreModules are the runtime modules any ze process can collect, and
// diagDaemonModules those only a running daemon holds.
var (
	diagCoreModules   = []string{"log-ring", "report", "health", "watchdog", "bad-packets", "drift", "goroutines"}
	diagDaemonModules = []string{"event-ring", "plugins", "reload-history"}
)

type diagDriftAnswer struct {
	Status     string            `json:"status"`
	Subsystems []json.RawMessage `json:"subsystems"`
	Count      *int              `json:"count"`
}

type diagPacket struct {
	Protocol    string `json:"protocol"`
	MessageType string `json:"message-type"`
	Action      string `json:"action"`
	Length      int    `json:"length"`
	Hex         string `json:"hex"`
}

type diagPackets struct {
	Packets       []diagPacket `json:"packets"`
	Count         *int         `json:"count"`
	TotalRecorded int          `json:"total-recorded"`
	Capacity      int          `json:"capacity"`
}

// allBGP answers whether there is a record and every record is BGP's.
func (p *diagPackets) allBGP() bool {
	for index := range p.Packets {
		if p.Packets[index].Protocol != namespaceBGP {
			return false
		}
	}
	return len(p.Packets) > 0
}

// diagArchive is the manifest of one support archive.
type diagArchive struct {
	Modules map[string]struct {
		Collected bool   `json:"collected"`
		Error     string `json:"error"`
	} `json:"modules"`
	Key    string `json:"archive-key"`
	Octets int64  `json:"archive-octets"`
	Path   string `json:"archive-path"`
}

// collected fails unless the archive holds each module, collected with no
// error.
func (a *diagArchive) collected(route string, modules []string) error {
	for _, name := range modules {
		module, held := a.Modules[name]
		if !held {
			return fmt.Errorf("the %s support archive has no module %s", route, name)
		}
		if module.Error != "" {
			return fmt.Errorf("the %s support archive failed on module %s: %s", route, name, module.Error)
		}
		if !module.Collected {
			return fmt.Errorf("the %s support archive did not collect module %s", route, name)
		}
	}
	return nil
}

// diagCheckDrift checks the shape of the drift answer and the refusal of a
// subsystem nobody registered. It answers the number of subsystems.
func diagCheckDrift(ctx context.Context) (int, error) {
	var drift diagDriftAnswer
	answer, err := askLiveJSON(ctx, "show system drift", &drift)
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"status is clean, drifted or error", slices.Contains([]string{dynDriftStatusClean, "drifted", statusError}, drift.Status)},
		liveClaim{"subsystems is a list", drift.Subsystems != nil},
		liveClaim{"count is the number of subsystems", isValue(drift.Count, len(drift.Subsystems))},
	); err != nil {
		return 0, err
	}
	if err := requireLiveRefusal(ctx, "show system drift | limit subsystem nonexistent-dp", "nonexistent-dp"); err != nil {
		return 0, err
	}
	return len(drift.Subsystems), nil
}

// diagSendBadHeader sends diagBadHeader and reads until the daemon closes. The
// daemon records the packet before it closes, so the record exists once this
// returns. A connection the daemon holds open proves neither.
func diagSendBadHeader(ctx context.Context, port string) error {
	dialer := net.Dialer{Timeout: 5 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(lsLoopbackHost, port))
	if err != nil {
		return fmt.Errorf("connect to the BGP listener: %w", err)
	}
	defer conn.Close() //nolint:errcheck // the read below carries the verdict
	if err := conn.SetDeadline(time.Now().Add(WaitBudget(15, 10*time.Second))); err != nil {
		return fmt.Errorf("bound the BGP connection: %w", err)
	}
	if _, err := conn.Write(diagBadHeader); err != nil {
		return fmt.Errorf("send the bad header: %w", err)
	}
	if _, err := io.Copy(io.Discard, conn); err != nil && !errors.Is(err, syscall.ECONNRESET) {
		return fmt.Errorf("the daemon did not close the connection that sent a bad header: %w", err)
	}
	return nil
}

// diagCheckBadPackets sends one bad header and reads its record through each
// spelling of the command. It answers the number of packets recorded.
func diagCheckBadPackets(ctx context.Context, port string) (int, error) {
	if err := diagSendBadHeader(ctx, port); err != nil {
		return 0, err
	}
	var all diagPackets
	answer, err := askLiveJSON(ctx, diagBadPackets, &all)
	if err != nil {
		return 0, err
	}
	want := diagPacket{
		Protocol: namespaceBGP, MessageType: "HEADER", Action: "header-error",
		Length: len(diagBadHeader), Hex: hex.EncodeToString(diagBadHeader),
	}
	first := slices.IndexFunc(all.Packets, func(p diagPacket) bool { return p.Hex == want.Hex })
	if err := answer.require(
		liveClaim{"capacity is 16", all.Capacity == diagBadPacketsLimit},
		liveClaim{"a packet holds the octets sent", first >= 0},
	); err != nil {
		return 0, err
	}
	if err := answer.require(liveClaim{
		"that packet is a bgp HEADER of 19 octets with action header-error", all.Packets[first] == want,
	}); err != nil {
		return 0, err
	}

	var onlyBGP diagPackets
	answer, err = askLiveJSON(ctx, diagBadPackets+" | limit protocol bgp", &onlyBGP)
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"count is at least 1", onlyBGP.Count != nil && *onlyBGP.Count >= 1},
		liveClaim{"every packet is bgp", onlyBGP.allBGP()},
	); err != nil {
		return 0, err
	}
	var onlyOSPF diagPackets
	answer, err = askLiveJSON(ctx, diagBadPackets+" | limit protocol ospf", &onlyOSPF)
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"count is 0", isValue(onlyOSPF.Count, 0)},
		liveClaim{"packets is a list", onlyOSPF.Packets != nil},
		liveClaim{"packets is empty", len(onlyOSPF.Packets) == 0},
	); err != nil {
		return 0, err
	}
	var one diagPackets
	answer, err = askLiveJSON(ctx, diagBadPackets+" | first 1", &one)
	if err != nil {
		return 0, err
	}
	if err := answer.require(
		liveClaim{"count is 1", isValue(one.Count, 1)},
		liveClaim{"there is one packet", len(one.Packets) == 1},
	); err != nil {
		return 0, err
	}
	if err := requireLiveRefusal(ctx, diagBadPackets+" | first 17", "16"); err != nil {
		return 0, err
	}

	var snapshot diagSnapshot
	answer, err = askLiveJSON(ctx, "show system diagnostics", &snapshot)
	if err != nil {
		return 0, err
	}
	if err := answer.require(liveClaim{"runtime bad-packet-count is at least 1", snapshot.Runtime.BadPacketCount >= 1}); err != nil {
		return 0, err
	}
	return all.TotalRecorded, nil
}

// diagMCP is the daemon's MCP listener and the secret it asks for.
type diagMCP struct {
	port   string
	secret string
}

// call sends one MCP request and decodes its result. name is the resource or
// the tool the request is about, empty when it is about neither.
func (m diagMCP) call(ctx context.Context, method, name string, params map[string]any, result any) error {
	body := map[string]any{"_meta": map[string]any{
		"io.modelcontextprotocol/protocolVersion":    lsMCPVersion,
		"io.modelcontextprotocol/clientCapabilities": map[string]any{},
	}}
	maps.Copy(body, params)
	encoded, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, fieldParams: body})
	if err != nil {
		return fmt.Errorf("encode MCP %s: %w", method, err)
	}
	callCtx, cancel := context.WithTimeout(ctx, diagMCPTimeout)
	defer cancel()
	var tb textbuf.Buffer
	endpoint := tb.Str("http://").Str(net.JoinHostPort(lsLoopbackHost, m.port)).Str(lsMCPEndpointPath).String()
	request, err := http.NewRequestWithContext(callCtx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return fmt.Errorf("build MCP %s: %w", method, err)
	}
	request.Header.Set(lsHeaderCT, mediaTypeJSON)
	request.Header.Set(lsHeaderAuth, lsBearerPrefix+m.secret)
	request.Header.Set("Mcp-Protocol-Version", lsMCPVersion)
	request.Header.Set("Mcp-Method", method)
	if name != "" {
		request.Header.Set("Mcp-Name", name)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("send MCP %s: %w", method, err)
	}
	defer response.Body.Close() //nolint:errcheck // the body is read whole below
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		return fmt.Errorf("read MCP %s: %w", method, err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("MCP %s answered HTTP %d: %q", method, response.StatusCode, awaitAnswerTail(string(raw)))
	}
	var reply struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(raw, &reply); err != nil {
		return fmt.Errorf("decode MCP %s: %w", method, err)
	}
	if reply.Result == nil {
		return fmt.Errorf("MCP %s answered no result: %q", method, awaitAnswerTail(string(raw)))
	}
	if err := json.Unmarshal(reply.Result, result); err != nil {
		return fmt.Errorf("decode the result of MCP %s: %w", method, err)
	}
	return nil
}

// diagCheckMCPDiagnostics checks that the diagnostics resource is listed, then that it
// reads the daemon's live state.
func diagCheckMCPDiagnostics(ctx context.Context, mcp diagMCP) error {
	var listed struct {
		TTL       int `json:"ttlMs"`
		Resources []struct {
			URI string `json:"uri"`
		} `json:"resources"`
	}
	if err := mcp.call(ctx, "resources/list", "", nil, &listed); err != nil {
		return err
	}
	if listed.TTL != diagResourcesTTL {
		return fmt.Errorf("MCP resources/list has ttlMs %d, want %d", listed.TTL, diagResourcesTTL)
	}
	held := false
	for _, resource := range listed.Resources {
		if resource.URI == diagnosticsURI {
			held = true
		}
	}
	if !held {
		return fmt.Errorf("MCP resources/list does not list %s: %v", diagnosticsURI, listed.Resources)
	}

	var read struct {
		ResultType string `json:"resultType"`
		TTL        int    `json:"ttlMs"`
		CacheScope string `json:"cacheScope"`
		Contents   []struct {
			URI  string `json:"uri"`
			Text string `json:"text"`
		} `json:"contents"`
	}
	if err := mcp.call(ctx, "resources/read", diagnosticsURI, map[string]any{"uri": diagnosticsURI}, &read); err != nil {
		return err
	}
	if read.ResultType != "complete" {
		return fmt.Errorf("%s has resultType %q, want complete", diagnosticsURI, read.ResultType)
	}
	if read.TTL != diagnosticsTTL {
		return fmt.Errorf("%s has ttlMs %d, want %d", diagnosticsURI, read.TTL, diagnosticsTTL)
	}
	if read.CacheScope != "private" {
		return fmt.Errorf("%s has cacheScope %q, want private", diagnosticsURI, read.CacheScope)
	}
	if len(read.Contents) != 1 {
		return fmt.Errorf("%s has %d contents, want 1", diagnosticsURI, len(read.Contents))
	}
	if read.Contents[0].URI != diagnosticsURI {
		return fmt.Errorf("%s answered the content of %q", diagnosticsURI, read.Contents[0].URI)
	}
	var snapshot diagSnapshot
	if err := json.Unmarshal([]byte(read.Contents[0].Text), &snapshot); err != nil {
		return fmt.Errorf("decode the text of %s: %w", diagnosticsURI, err)
	}
	if snapshot.Runtime.BadPacketCount < 1 {
		return fmt.Errorf("%s has runtime bad-packet-count %d, want at least 1", diagnosticsURI, snapshot.Runtime.BadPacketCount)
	}
	return nil
}

// diagCheckDaemonArchive collects every runtime module through the daemon,
// which answers with the key it stored the archive under.
func diagCheckDaemonArchive(ctx context.Context, mcp diagMCP) error {
	modules := slices.Concat(diagCoreModules, diagDaemonModules)
	var called struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	params := map[string]any{
		fieldName:      diagToolExecute,
		fieldArguments: map[string]string{fieldCommand: "request support archive module " + strings.Join(modules, ",")},
	}
	if err := mcp.call(ctx, "tools/call", diagToolExecute, params, &called); err != nil {
		return err
	}
	if called.IsError {
		return fmt.Errorf("the daemon refused the support archive: %v", called.Content)
	}
	if len(called.Content) == 0 {
		return errors.New("the daemon answered the support archive with no content")
	}
	var archive diagArchive
	if err := json.Unmarshal([]byte(called.Content[0].Text), &archive); err != nil {
		return fmt.Errorf("decode the daemon support archive: %w", err)
	}
	if err := archive.collected("daemon", modules); err != nil {
		return err
	}
	if archive.Key == "" {
		return errors.New("the daemon support archive has no archive-key")
	}
	if archive.Octets <= 0 {
		return fmt.Errorf("the daemon support archive has archive-octets %d", archive.Octets)
	}
	return nil
}

// diagCheckLocalArchive collects the core modules in the client's own process,
// which answers with the file it wrote.
func diagCheckLocalArchive(ctx context.Context) error {
	askCtx, cancel := context.WithTimeout(ctx, WaitBudget(30, liveAskTimeout))
	defer cancel()
	code, stdout, stderr, err := runCaptured(askCtx, os.Environ(), "",
		"ze", "request", "support", "archive", "--module", strings.Join(diagCoreModules, ","), "--output", ".", "|", renderJSON)
	if err != nil {
		return fmt.Errorf("run `ze request support archive`: %w", err)
	}
	if code != 0 {
		return fmt.Errorf("`ze request support archive` exited %d; stderr: %q", code, awaitAnswerTail(stderr))
	}
	var archive diagArchive
	if err := json.Unmarshal([]byte(stdout), &archive); err != nil {
		return fmt.Errorf("decode the local support archive: %w", err)
	}
	if err := archive.collected("local", diagCoreModules); err != nil {
		return err
	}
	if archive.Path == "" {
		return errors.New("the local support archive has no archive-path")
	}
	return nil
}

// diagDrift implements `le test fixture plugin/diag-drift <bgp-port> <mcp-port>
// <mcp-secret>`.
func diagDrift(ctx context.Context, args []string) error {
	if len(args) != 3 {
		return errors.New(diagDriftUsage)
	}
	mcp := diagMCP{port: args[1], secret: args[2]}
	subsystems, err := diagCheckDrift(ctx)
	if err != nil {
		return err
	}
	recorded, err := diagCheckBadPackets(ctx, args[0])
	if err != nil {
		return err
	}
	if err := requireLiveRefusal(ctx, "show firewall trace table nonexistent protocol tcp source-address 192.0.2.1"+
		" destination-address 198.51.100.1 destination-port 443", "not found"); err != nil {
		return err
	}
	if err := diagCheckMCPDiagnostics(ctx, mcp); err != nil {
		return err
	}
	if err := diagCheckDaemonArchive(ctx, mcp); err != nil {
		return err
	}
	if err := diagCheckLocalArchive(ctx); err != nil {
		return err
	}
	if err := requireDiagnosticExplained(ctx, "doctor-dataplane-drift"); err != nil {
		return err
	}
	var tb textbuf.Buffer
	return tb.Str("OK: verified drift count=").Int(int64(subsystems)).Str(" bad_packets=").Int(int64(recorded)).
		Str(" mcp_diagnostics_ttl=").Int(diagnosticsTTL).Str(" daemon_support_modules=").Int(int64(len(diagCoreModules) + len(diagDaemonModules))).
		Str(" local_support_modules=").Int(int64(len(diagCoreModules))).Byte('\n').StdOut()
}
