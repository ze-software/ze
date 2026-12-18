// Design: docs/architecture/testing/interop.md -- unit tests for BIRD 3 Graceful Restart retention predicates and preparation.
// Related: check_gr_retention_bird_predicate.go -- the predicates these tests exercise in both polarities.
// Related: prepare_gr_retention_bird.go -- the peer preparation verified here.
package bgp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const grRetentionTestBIRDAddr = "172.30.0.4"

// grRetentionBIRDCheckerBranches drives every predicate branch of
// bgp-gr-retention-bird in both polarities.
// VALIDATES: peer detail decoding rejects missing counters and NOTIFICATION
// closes; Ze log verification requires tcp-failure close and rejects any
// NOTIFICATION line; RIB status rejects wrong routes-in, stale-routes, per-peer
// count, or gr-state presence/absence; received RIB rows require exact stale
// marking during restart and exact fresh set with the 3rd route purged after
// End-of-RIB.
// PREVENTS: vacuous passes where BIRD closed with NOTIFICATION, routes were
// dropped instead of marked stale, the 3rd route survived End-of-RIB, or stale
// flags remained set after re-announcement.
func grRetentionBIRDCheckerBranches(t *testing.T) {
	t.Run("peer-detail", grRetentionPeerDetailBranches)
	t.Run("clean-drop-logs", grRetentionCleanDropLogsBranches)
	t.Run("rib-status", grRetentionRIBStatusBranches)
	t.Run("received-routes", grRetentionReceivedRoutesBranches)
	t.Run("prepare", grRetentionPrepareBranches)
}

func grRetentionPeerDetailBranches(t *testing.T) {
	const valid = `{"data":[{"address":"172.30.0.4","state":"established","peer-state":"established","connections-established":1,"connections-dropped":0,"eor-received":1,"messages":{"received":{"notifications":0},"sent":{"notifications":0}},"capabilities":{"graceful-restart":{"restart-time":120}}}],"pipe":[{"op":"limit","arg":"peer 172.30.0.4"}]}`
	detail, err := decodeGRRetentionPeerDetail(valid, grRetentionTestBIRDAddr)
	if err != nil {
		t.Fatalf("valid peer detail refused: %v", err)
	}
	if detail.state != peerStateEstablished || detail.established != 1 || detail.dropped != 0 || detail.eorReceived != 1 || !detail.hasGR || detail.grRestartTime != 120 {
		t.Fatalf("decoded peer detail = %+v", detail)
	}
	if err := requireGRRetentionNoNotification(detail); err != nil {
		t.Fatalf("zero-notification peer detail refused: %v", err)
	}

	// Legacy shape without peer-state (only state) still decodes.
	legacy := strings.Replace(valid, `"peer-state":"established",`, "", 1)
	if got, err := decodeGRRetentionPeerDetail(legacy, grRetentionTestBIRDAddr); err != nil || got.state != peerStateEstablished {
		t.Fatalf("legacy peer detail = %+v, %v", got, err)
	}

	// NOTIFICATION received, sent, or recorded in last-notification must fail.
	for _, tc := range []struct {
		name   string
		output string
		reason string
	}{
		{"received notification", strings.Replace(valid, `"received":{"notifications":0}`, `"received":{"notifications":1}`, 1), "received 1 NOTIFICATION"},
		{"sent notification", strings.Replace(valid, `"sent":{"notifications":0}`, `"sent":{"notifications":1}`, 1), "sent 1 NOTIFICATION"},
		{"last-notification present", strings.Replace(valid, `"capabilities":`, `"last-notification":{"direction":"received","code":6,"subcode":2},"capabilities":`, 1), "last-notification"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, decErr := decodeGRRetentionPeerDetail(tc.output, grRetentionTestBIRDAddr)
			if decErr != nil {
				t.Fatalf("decode failed: %v", decErr)
			}
			err := requireGRRetentionNoNotification(got)
			if err == nil {
				t.Fatal("accepted NOTIFICATION close")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}

	// Omitted required fields fail closed.
	for _, tc := range []struct {
		name   string
		output string
		reason string
	}{
		{"wrong peer", strings.Replace(valid, grRetentionTestBIRDAddr, "172.30.0.9", 1), "omits peer"},
		{"missing data list", `{}`, "neither a list of peer rows"},
		{"retired peers record", strings.Replace(valid, `{"data":`, `{"peers":`, 1), "neither a list of peer rows"},
		{"missing state", strings.Replace(strings.Replace(valid, `"state":"established",`, "", 1), `"peer-state":"established",`, "", 1), "omits state"},
		{"missing connections-established", strings.Replace(valid, `"connections-established":1,`, "", 1), "connections-established"},
		{"missing connections-dropped", strings.Replace(valid, `"connections-dropped":0,`, "", 1), "connections-dropped"},
		{"missing eor-received", strings.Replace(valid, `"eor-received":1,`, "", 1), "eor-received"},
		{"missing messages", strings.Replace(valid, `"messages":{"received":{"notifications":0},"sent":{"notifications":0}},`, "", 1), "omits messages"},
		{"missing received notifications", strings.Replace(valid, `"notifications":0`, `"opens":1`, 1), "messages.received.notifications"},
		{"not JSON", "peer detail error", "decode ze peer detail JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := decodeGRRetentionPeerDetail(tc.output, grRetentionTestBIRDAddr)
			if err == nil {
				t.Fatal("accepted malformed peer detail")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

func grRetentionCleanDropLogsBranches(t *testing.T) {
	const clean = "level=INFO msg=\"session established\" peer=172.30.0.4 localAS=65001 peerAS=65002\n" +
		"level=INFO msg=\"session closed\" peer=172.30.0.4 reason=tcp-failure\n"
	if err := requireGRRetentionCleanTCPDropLogs(clean, grRetentionTestBIRDAddr); err != nil {
		t.Fatalf("clean tcp-failure close was refused: %v", err)
	}
	quoted := strings.Replace(clean, "reason=tcp-failure", `reason="tcp-failure"`, 1)
	if err := requireGRRetentionCleanTCPDropLogs(quoted, grRetentionTestBIRDAddr); err != nil {
		t.Fatalf("quoted clean tcp-failure close was refused: %v", err)
	}
	for _, tc := range []struct {
		name   string
		logs   string
		reason string
	}{
		{"no session closed line", "level=INFO msg=\"session established\" peer=172.30.0.4\n", "no tcp-failure session closed"},
		{"wrong peer closed", "level=INFO msg=\"session closed\" peer=172.30.0.9 reason=tcp-failure\n", "no tcp-failure session closed"},
		{"closed with notification reason", "level=INFO msg=\"session closed\" peer=172.30.0.4 reason=notification\n", "with NOTIFICATION"},
		{"received notification logged", "level=WARN msg=\"notification received\" peer=172.30.0.4\n" + clean, "received NOTIFICATION"},
		{"sent notification logged", "level=WARN msg=\"notification sent\" peer=172.30.0.4\n" + clean, "sent NOTIFICATION"},
		{"sent NOTIFICATION uppercase logged", "level=INFO msg=\"sent NOTIFICATION\" code=Cease\n" + clean, "sent NOTIFICATION"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := requireGRRetentionCleanTCPDropLogs(tc.logs, grRetentionTestBIRDAddr)
			if err == nil {
				t.Fatal("accepted invalid close logs")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

func grRetentionRIBStatusBranches(t *testing.T) {
	const staleStatus = `{"running":true,"peers":0,"routes-in":3,"routes-out":0,"stale-routes":3,"route-counts":[{"address":"172.30.0.4","in":3,"out":0}],"gr-state":[{"address":"172.30.0.4","restart-time":120}]}`
	status, err := decodeGRRetentionRIBStatus(staleStatus, grRetentionTestBIRDAddr)
	if err != nil {
		t.Fatalf("stale rib status refused: %v", err)
	}
	if err := requireGRRetentionRIBStatus(status, 3, 3, true, 120); err != nil {
		t.Fatalf("valid stale rib status refused: %v", err)
	}

	const afterStatus = `{"running":true,"peers":1,"routes-in":2,"routes-out":0,"stale-routes":0,"route-counts":[{"address":"172.30.0.4","in":2,"out":0}]}`
	after, err := decodeGRRetentionRIBStatus(afterStatus, grRetentionTestBIRDAddr)
	if err != nil {
		t.Fatalf("post-EOR rib status refused: %v", err)
	}
	if err := requireGRRetentionRIBStatus(after, 2, 0, false, 0); err != nil {
		t.Fatalf("valid post-EOR rib status refused: %v", err)
	}

	for _, tc := range []struct {
		name            string
		output          string
		wantRoutes      int
		wantStale       int
		wantGR          bool
		wantRestartTime uint16
		reason          string
	}{
		{"routes dropped on TCP loss", strings.Replace(strings.Replace(staleStatus, `"routes-in":3`, `"routes-in":0`, 1), `"stale-routes":3`, `"stale-routes":0`, 1), 3, 3, true, 120, "routes-in = 0, want 3"},
		{"stale count zero during GR", strings.Replace(staleStatus, `"stale-routes":3`, `"stale-routes":0`, 1), 3, 3, true, 120, "stale-routes = 0, want 3"},
		{"missing gr-state during GR", strings.Replace(staleStatus, `,"gr-state":[{"address":"172.30.0.4","restart-time":120}]`, "", 1), 3, 3, true, 120, "omits gr-state"},
		{"wrong restart-time in gr-state", strings.Replace(staleStatus, `"restart-time":120`, `"restart-time":60`, 1), 3, 3, true, 120, "restart-time = 60, want 120"},
		{"stale remaining after EOR", strings.Replace(afterStatus, `"stale-routes":0`, `"stale-routes":1`, 1), 2, 0, false, 0, "stale-routes = 1, want 0"},
		{"gr-state still present after EOR", strings.Replace(afterStatus, `}]}`, `}],"gr-state":[{"address":"172.30.0.4","restart-time":120}]}`, 1), 2, 0, false, 0, "still holds gr-state"},
		{"per-peer count mismatch", strings.Replace(afterStatus, `"in":2`, `"in":1`, 1), 2, 0, false, 0, "route-counts[bird].in = 1, want 2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			decoded, decErr := decodeGRRetentionRIBStatus(tc.output, grRetentionTestBIRDAddr)
			if decErr != nil {
				t.Fatalf("decode failed: %v", decErr)
			}
			err := requireGRRetentionRIBStatus(decoded, tc.wantRoutes, tc.wantStale, tc.wantGR, tc.wantRestartTime)
			if err == nil {
				t.Fatal("accepted bad rib status")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

func grRetentionReceivedRoutesBranches(t *testing.T) {
	const chain = `{"pipe":[{"op":"limit","arg":"protocol bgp"},{"op":"received"}],"routes":[`
	const staleRow1 = `{"prefix":"10.47.1.0/24","family":"ipv4/unicast","attributes":{"peer":"172.30.0.4","direction":"received","stale":true,"stale-level":1}}`
	const staleRow2 = `{"prefix":"10.47.2.0/24","family":"ipv4/unicast","attributes":{"peer":"172.30.0.4","direction":"received","stale":true,"stale-level":1}}`
	const staleRow3 = `{"prefix":"10.47.3.0/24","family":"ipv4/unicast","attributes":{"peer":"172.30.0.4","direction":"received","stale":true,"stale-level":1}}`
	const freshRow1 = `{"prefix":"10.47.1.0/24","family":"ipv4/unicast","attributes":{"peer":"172.30.0.4","direction":"received"}}`
	const freshRow2 = `{"prefix":"10.47.2.0/24","family":"ipv4/unicast","attributes":{"peer":"172.30.0.4","direction":"received"}}`
	const freshRow3 = `{"prefix":"10.47.3.0/24","family":"ipv4/unicast","attributes":{"peer":"172.30.0.4","direction":"received"}}`
	const staleRows = chain + staleRow1 + `,` + staleRow2 + `,` + staleRow3 + `]}`
	if err := requireGRRetentionReceivedRoutes(staleRows, grRetentionTestBIRDAddr, grRetentionInitialPrefixes, true, nil); err != nil {
		t.Fatalf("3 stale routes refused: %v", err)
	}

	const afterRows = chain + freshRow1 + `,` + freshRow2 + `]}`
	if err := requireGRRetentionReceivedRoutes(afterRows, grRetentionTestBIRDAddr, grRetentionAfterPrefixes, false, []string{grRetentionPrefix3}); err != nil {
		t.Fatalf("2 fresh routes with 3rd purged refused: %v", err)
	}

	for _, tc := range []struct {
		name       string
		output     string
		want       []string
		wantStale  bool
		wantAbsent []string
		reason     string
	}{
		{"missing stale mark during GR", strings.Replace(staleRows, `,"stale":true,"stale-level":1`, "", 1), grRetentionInitialPrefixes, true, nil, "not marked stale"},
		{"wrong stale-level during GR", strings.Replace(staleRows, `"stale-level":1`, `"stale-level":2`, 1), grRetentionInitialPrefixes, true, nil, "stale-level=2, want 1"},
		{"missing 3rd route during GR", chain + staleRow1 + `,` + staleRow2 + `]}`, grRetentionInitialPrefixes, true, nil, "missing 10.47.3.0/24"},
		{"un-purged 3rd route after EOR", chain + freshRow1 + `,` + freshRow2 + `,` + freshRow3 + `]}`, grRetentionAfterPrefixes, false, []string{grRetentionPrefix3}, "un-purged route 10.47.3.0/24"},
		{"route still stale after EOR", strings.Replace(afterRows, freshRow1, staleRow1, 1), grRetentionAfterPrefixes, false, []string{grRetentionPrefix3}, "still marked stale"},
		{"unchained bare array rejected", `[` + freshRow1 + `]`, grRetentionAfterPrefixes, false, []string{grRetentionPrefix3}, "not the"},
		// A stale mark outside `attributes` is not read as a fresh route.
		{"facts at the top of the row", chain + `{"peer":"172.30.0.4","direction":"received","prefix":"10.47.1.0/24","family":"ipv4/unicast","stale":true,"stale-level":1}]}`, grRetentionAfterPrefixes, false, nil, "carries no attributes.peer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := requireGRRetentionReceivedRoutes(tc.output, grRetentionTestBIRDAddr, tc.want, tc.wantStale, tc.wantAbsent)
			if err == nil {
				t.Fatal("accepted invalid received routes")
			}
			if !strings.Contains(err.Error(), tc.reason) {
				t.Fatalf("refused for %q, want %q", err, tc.reason)
			}
		})
	}
}

func grRetentionPrepareBranches(t *testing.T) {
	rendered := t.TempDir()
	afterPath := filepath.Join(rendered, grRetentionBIRDAfterFile)
	if err := os.WriteFile(afterPath, []byte("protocol device {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	peers := []interoplab.PeerConfig{
		{Name: "ze", Host: zeHostNumber},
		{Name: peerBIRD, Host: grRetentionBIRDHost},
	}
	prepared, err := prepareGRRetentionBIRD(peers, rendered)
	if err != nil {
		t.Fatalf("prepareGRRetentionBIRD failed: %v", err)
	}
	bird := prepared[1]
	if len(bird.Mounts) != 1 || bird.Mounts[0].Target != grRetentionBIRDMountedAfter || !bird.Mounts[0].ReadOnly {
		t.Fatalf("BIRD mounts = %+v, want read-only %s", bird.Mounts, grRetentionBIRDMountedAfter)
	}
	if len(bird.Command) != 2 || !strings.Contains(bird.Command[1], "exec bird -f -R -c "+grRetentionBIRDRunningConfig) {
		t.Fatalf("BIRD command = %v, want -R recovery wrapper", bird.Command)
	}
	if _, err := prepareGRRetentionBIRD([]interoplab.PeerConfig{{Name: "ze", Host: zeHostNumber}}, rendered); err == nil {
		t.Fatal("missing BIRD peer was accepted")
	}
	if _, err := prepareGRRetentionBIRD(peers, t.TempDir()); err == nil {
		t.Fatal("missing bird-after.conf was accepted")
	}
}

// TestGRRetentionBIRDReplaysTheLabRecording runs the registered
// bgp-gr-retention-bird checker over the passing BIRD 3.4.0 lab recording
// captured on claude. Replay matches every call in order, including peer
// establishment, SIGKILL staging, clean tcp-failure logs, stale RIB status and
// received-route verification, recovery restart, post-EOR refresh, and gr-state
// clearing.
// VALIDATES: the whole checker reaches the recorded passing verdict without
// skipping or inventing a lab call. Predicate polarity stays in its unit tests.
// PREVENTS: a checker change judged only through its isolated predicates.
func TestGRRetentionBIRDReplaysTheLabRecording(t *testing.T) {
	checkout, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	directory := filepath.Join("testdata", scenarioGRRetentionBIRD)
	recordings, err := filepath.Glob(filepath.Join(directory, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(recordings) != 1 {
		t.Fatalf("%s holds %d recordings, want exactly one passing lab recording", directory, len(recordings))
	}
	result, err := interoplab.ReplayScenario(t.Context(), checkout, projectGRRetentionPeerDetail(t, recordings[0]))
	if err != nil {
		t.Fatalf("replay of %s: %v", recordings[0], err)
	}
	if !result.Lab.Passed {
		t.Fatalf("the committed recording is of a failed lab run: %s", result.Lab.Error)
	}
	if result.Replay != result.Lab {
		t.Errorf("replayed verdict %#v differs from the recorded lab verdict %#v", result.Replay, result.Lab)
	}
}

// projectGRRetentionPeerDetail maps the pre-migration `show bgp peer <bird> detail`
// and `show bgp rib status` argvs and map-shaped envelopes recorded in the
// committed BIRD lab capture onto the converted `show bgp peer | limit peer <bird>`
// and `show rib bgp | status` argvs and row-array envelopes, and the recorded
// `show bgp rib | received` argv and rows onto `show rib bgp | received` and the
// row bgp-rib writes now (prepending `limit protocol bgp` ahead of the recorded
// `pipe` steps), while leaving the checked-in recording, all other answers, and
// the verdict unchanged.
func projectGRRetentionPeerDetail(t *testing.T, recording string) string {
	t.Helper()
	raw, err := os.ReadFile(recording)
	if err != nil {
		t.Fatal(err)
	}
	oldPeerArgv := zeCommand("show bgp peer " + grRetentionTestBIRDAddr + " detail")
	newPeerArgv, err := json.Marshal(zeCommand("show bgp peer | limit peer " + grRetentionTestBIRDAddr))
	if err != nil {
		t.Fatal(err)
	}
	oldRIBArgv := zeCommand("show bgp rib status")
	newRIBArgv, err := json.Marshal(zeCommand(zeShowBGPRIBStatus))
	if err != nil {
		t.Fatal(err)
	}
	oldReceivedArgv := zeCommand("show bgp rib | received")
	newReceivedArgv, err := json.Marshal(zeCommand(grRetentionShowReceived))
	if err != nil {
		t.Fatal(err)
	}
	var projected bytes.Buffer
	peerQueries := 0
	ribStatusQueries := 0
	receivedQueries := 0
	for line := range bytes.Lines(raw) {
		var call struct {
			Method string   `json:"method"`
			Peer   string   `json:"peer"`
			Argv   []string `json:"argv"`
		}
		if err := json.Unmarshal(line, &call); err != nil {
			t.Fatal(err)
		}
		switch {
		case call.Method == "query" && call.Peer == "ze" && slices.Equal(call.Argv, oldPeerArgv):
			projected.Write(projectGRRetentionPeerDetailLine(t, line, newPeerArgv))
			projected.WriteByte('\n')
			peerQueries++
		case call.Method == "query" && call.Peer == "ze" && slices.Equal(call.Argv, oldRIBArgv):
			projected.Write(projectGRRetentionRIBStatusLine(t, line, newRIBArgv))
			projected.WriteByte('\n')
			ribStatusQueries++
		case call.Method == "query" && call.Peer == "ze" && slices.Equal(call.Argv, oldReceivedArgv):
			projected.Write(projectGRRetentionReceivedLine(t, line, newReceivedArgv))
			projected.WriteByte('\n')
			receivedQueries++
		default:
			projected.Write(line)
		}
	}
	if receivedQueries != 3 {
		t.Fatalf("projected %d Ze received-route queries, want all 3 recorded queries", receivedQueries)
	}
	if peerQueries != 3 {
		t.Fatalf("projected %d Ze peer-detail queries, want all 3 recorded queries", peerQueries)
	}
	if ribStatusQueries != 3 {
		t.Fatalf("projected %d Ze rib-status queries, want all 3 recorded queries", ribStatusQueries)
	}
	path := filepath.Join(t.TempDir(), filepath.Base(recording))
	staging := path + ".tmp"
	if err := os.WriteFile(staging, projected.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(staging, path); err != nil {
		t.Fatal(err)
	}
	return path
}

func projectGRRetentionPeerDetailLine(t *testing.T, line []byte, newArgv json.RawMessage) []byte {
	t.Helper()
	var record map[string]json.RawMessage
	if err := json.Unmarshal(line, &record); err != nil {
		t.Fatal(err)
	}
	var stdout string
	if err := json.Unmarshal(record["stdout"], &stdout); err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Peers map[string]map[string]json.RawMessage `json:"peers"`
	}
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatal(err)
	}
	rows := make([]map[string]json.RawMessage, 0, len(answer.Peers))
	for address, row := range answer.Peers {
		encodedAddr, err := json.Marshal(address)
		if err != nil {
			t.Fatal(err)
		}
		row["address"] = encodedAddr
		rows = append(rows, row)
	}
	// `show bgp peer` answers the rows as a list, and the `| limit` the check
	// types makes the pipe layer wrap it with the chain it ran
	// (command.injectPipeMeta).
	limit := []map[string]string{{"op": "limit", "arg": "peer " + grRetentionTestBIRDAddr}}
	encodedStdout, err := json.Marshal(map[string]any{"data": rows, "pipe": limit})
	if err != nil {
		t.Fatal(err)
	}
	record["argv"] = newArgv
	record["stdout"], err = json.Marshal(string(encodedStdout))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// projectGRRetentionReceivedLine moves every recorded fact of a received row to
// where bgp-rib writes it now: the core keys of a show rib row stay at the top,
// and every other key goes under `attributes` (showRow). It decodes the
// recorded `pipe` chain, requires it to hold a `received` step, and prepends
// `limit protocol bgp` ahead of those recorded steps. That limit step is the
// one thing added, so a stale mark or scope the lab did not see stays absent.
func projectGRRetentionReceivedLine(t *testing.T, line []byte, newArgv json.RawMessage) []byte {
	t.Helper()
	var record map[string]json.RawMessage
	if err := json.Unmarshal(line, &record); err != nil {
		t.Fatal(err)
	}
	var stdout string
	if err := json.Unmarshal(record["stdout"], &stdout); err != nil {
		t.Fatal(err)
	}
	var answer struct {
		Routes []map[string]json.RawMessage `json:"routes"`
		Pipe   []json.RawMessage            `json:"pipe"`
	}
	if err := json.Unmarshal([]byte(stdout), &answer); err != nil {
		t.Fatal(err)
	}
	if len(answer.Routes) == 0 {
		t.Fatalf("recorded received answer holds no route: %s", stdout)
	}
	if len(answer.Pipe) == 0 {
		t.Fatalf("recorded received answer holds no %q chain: %s", zePipeChainKey, stdout)
	}
	hasReceived := false
	for _, rawStep := range answer.Pipe {
		var step zePipeStep
		if err := json.Unmarshal(rawStep, &step); err != nil {
			t.Fatalf("recorded received answer %q step %s: %v", zePipeChainKey, rawStep, err)
		}
		if step.names(zePipeReceived) {
			hasReceived = true
		}
	}
	if !hasReceived {
		t.Fatalf("recorded received answer %q chain holds no %q step: %s", zePipeChainKey, zePipeReceived, stdout)
	}
	rows := make([]map[string]any, 0, len(answer.Routes))
	for _, recorded := range answer.Routes {
		attributes := make(map[string]json.RawMessage, len(recorded))
		row := map[string]any{"attributes": attributes}
		for key, value := range recorded {
			if slices.Contains([]string{"prefix", "family", "next-hop", "age"}, key) {
				row[key] = value
				continue
			}
			attributes[key] = value
		}
		rows = append(rows, row)
	}
	limitStep, err := json.Marshal(zePipeStep{Op: zePipeLimit, Arg: "protocol bgp"})
	if err != nil {
		t.Fatal(err)
	}
	chain := make([]json.RawMessage, 0, 1+len(answer.Pipe))
	chain = append(chain, limitStep)
	chain = append(chain, answer.Pipe...)
	encodedStdout, err := json.Marshal(map[string]any{zeRIBRowsKey: rows, zePipeChainKey: chain})
	if err != nil {
		t.Fatal(err)
	}
	record["argv"] = newArgv
	record["stdout"], err = json.Marshal(string(encodedStdout))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func projectGRRetentionRIBStatusLine(t *testing.T, line []byte, newArgv json.RawMessage) []byte {
	t.Helper()
	var record map[string]json.RawMessage
	if err := json.Unmarshal(line, &record); err != nil {
		t.Fatal(err)
	}
	var stdout string
	if err := json.Unmarshal(record["stdout"], &stdout); err != nil {
		t.Fatal(err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &doc); err != nil {
		t.Fatal(err)
	}
	if rawCounts, ok := doc["route-counts"]; ok {
		var countsMap map[string]map[string]json.RawMessage
		if err := json.Unmarshal(rawCounts, &countsMap); err != nil {
			t.Fatal(err)
		}
		countRows := make([]map[string]json.RawMessage, 0, len(countsMap))
		for address, row := range countsMap {
			encodedAddr, err := json.Marshal(address)
			if err != nil {
				t.Fatal(err)
			}
			row["address"] = encodedAddr
			countRows = append(countRows, row)
		}
		encodedCounts, err := json.Marshal(countRows)
		if err != nil {
			t.Fatal(err)
		}
		doc["route-counts"] = encodedCounts
	}
	if rawGR, ok := doc["gr-state"]; ok {
		var grMap map[string]map[string]json.RawMessage
		if err := json.Unmarshal(rawGR, &grMap); err != nil {
			t.Fatal(err)
		}
		grRows := make([]map[string]json.RawMessage, 0, len(grMap))
		for _, row := range grMap {
			if peerAddr, hasPeerAddr := row["peer-address"]; hasPeerAddr {
				row["address"] = peerAddr
				delete(row, "peer-address")
			}
			grRows = append(grRows, row)
		}
		encodedGR, err := json.Marshal(grRows)
		if err != nil {
			t.Fatal(err)
		}
		doc["gr-state"] = encodedGR
	}
	encodedStdout, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	record["argv"] = newArgv
	record["stdout"], err = json.Marshal(string(encodedStdout))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
