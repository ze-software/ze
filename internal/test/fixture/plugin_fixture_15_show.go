// Design: docs/architecture/bgp/fanout-dedup.md -- route-reflector show functional fixtures

package fixture

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func plugin15EORSent(r plugin15Result) bool {
	if !plugin15Done(r) {
		return false
	}
	// `show bgp peer` answers the peer rows themselves, a list, which a piped
	// form carries in its data/pipe envelope.
	peers, err := plugin15PeerRows(r)
	if err != nil {
		return false
	}
	for _, row := range peers {
		if plugin15Number(row["eor-sent"]) >= 1 {
			return true
		}
	}
	return false
}

func plugin15WaitEOR(ctx context.Context, p *sdk.Plugin, selector string) error {
	r := plugin15PollCommand(ctx, p, "show bgp peer | limit name "+selector, 40, 250*time.Millisecond, plugin15EORSent)
	if !plugin15EORSent(r) {
		return fmt.Errorf("ze never sent its End-of-RIB to %s", selector)
	}
	return nil
}

func plugin15RRBasic(ctx context.Context, p *sdk.Plugin) error {
	if err := plugin15WaitEOR(ctx, p, "peer-src"); err != nil {
		return err
	}
	if err := bestNextHopCover.install(ctx, p); err != nil {
		return err
	}
	detail := plugin15Dispatch(ctx, p, "show bgp peer | limit name peer-src")
	if !plugin15Done(detail) {
		return fmt.Errorf("peer detail failed: status=%s data=%s", detail.status, detail.text())
	}
	if !strings.Contains(detail.text(), "route-reflector-client") {
		return fmt.Errorf("missing route-reflector-client: %.300s", detail.text())
	}
	if !strings.Contains(detail.text(), "cluster-id") {
		return fmt.Errorf("missing cluster-id: %.300s", detail.text())
	}
	rib := plugin15PollCommand(ctx, p, "show rib | limit protocol bgp | best", 40, 250*time.Millisecond, func(r plugin15Result) bool {
		m, err := plugin15Map(r)
		if err != nil {
			return false
		}
		entries, _ := m["routes"].([]any)
		for _, value := range entries {
			row, _ := value.(map[string]any)
			if row["prefix"] == prefixTenOne {
				return true
			}
		}
		return false
	})
	if !plugin15Done(rib) {
		return fmt.Errorf("rib show best failed: status=%s data=%s", rib.status, rib.text())
	}
	m, err := plugin15Map(rib)
	if err != nil {
		return err
	}
	found := false
	entries, _ := m["routes"].([]any)
	for _, value := range entries {
		row, _ := value.(map[string]any)
		found = found || row["prefix"] == prefixTenOne
	}
	if !found {
		return fmt.Errorf("route 10.1.0.0/24 not in RIB")
	}
	fmt.Fprintln(os.Stderr, "OK: RR client and cluster-id visible in peer detail, route in RIB")
	return plugin15WaitEOR(ctx, p, "peer-src")
}

func plugin15RRIPv6(ctx context.Context, p *sdk.Plugin) error {
	if err := plugin15WaitEOR(ctx, p, "peer-src"); err != nil {
		return err
	}
	detail := plugin15Dispatch(ctx, p, "show bgp peer | limit name peer-src")
	if !plugin15Done(detail) {
		return fmt.Errorf("peer detail failed: status=%s data=%s", detail.status, detail.text())
	}
	if !strings.Contains(detail.text(), "route-reflector-client") {
		return fmt.Errorf("missing route-reflector-client: %.300s", detail.text())
	}
	fmt.Fprintln(os.Stderr, "OK: IPv6 RR client config accepted, peer detail shows RR fields")
	return plugin15WaitEOR(ctx, p, "peer-src")
}

func plugin15RRStatus(ctx context.Context, p *sdk.Plugin) error {
	r := plugin15PollCommand(ctx, p, "show rr | status", 40, 250*time.Millisecond, func(r plugin15Result) bool {
		m, _ := plugin15Map(r)
		running, _ := m["running"].(bool)
		return plugin15Done(r) && running
	})
	m, err := plugin15Map(r)
	if err != nil || !plugin15Done(r) || m["running"] != true {
		return fmt.Errorf("expected {running:true}, status=%s data=%s", r.status, r.text())
	}
	bare := plugin15Dispatch(ctx, p, "show rr")
	if !plugin15Done(bare) {
		return fmt.Errorf("show rr failed: status=%s data=%s", bare.status, bare.text())
	}
	bareMap, err := plugin15Map(bare)
	if err != nil {
		return fmt.Errorf("show rr expected map: %w", err)
	}
	if bareMap["running"] != true {
		return fmt.Errorf("show rr expected {running:true}, data=%s", bare.text())
	}
	// `status` typed alone is a view word of `show rr`: the line runs as its
	// pipe form and answers what the pipe form answers
	// (spec-cli-command-rationalization-families AC-9, Choice B). peers-up may
	// move while the peer comes up, so the pair is read until both agree. A
	// refusal is not a state that settles, so it fails on the first answer.
	viewWord := plugin15Dispatch(ctx, p, "show rr status")
	if !plugin15Done(viewWord) {
		return fmt.Errorf("show rr status must run as show rr | status: status=%s data=%s", viewWord.status, viewWord.text())
	}
	var viewPipe plugin15Result
	var viewWordMap, viewPipeMap map[string]any
	Poll(ctx, 8, 250*time.Millisecond, func() bool {
		viewWord = plugin15Dispatch(ctx, p, "show rr status")
		viewPipe = plugin15Dispatch(ctx, p, "show rr | status")
		if !plugin15Done(viewWord) {
			return false
		}
		if !plugin15Done(viewPipe) {
			return false
		}
		var wordErr, pipeErr error
		viewWordMap, wordErr = plugin15Map(viewWord)
		if wordErr != nil {
			return false
		}
		viewPipeMap, pipeErr = plugin15Map(viewPipe)
		if pipeErr != nil {
			return false
		}
		return reflect.DeepEqual(viewWordMap, viewPipeMap)
	})
	if !plugin15Done(viewWord) {
		return fmt.Errorf("show rr status must run as show rr | status: status=%s data=%s", viewWord.status, viewWord.text())
	}
	if !reflect.DeepEqual(viewWordMap, viewPipeMap) {
		return fmt.Errorf("show rr status answered %s, want what show rr | status answers: %s", viewWord.text(), viewPipe.text())
	}
	fmt.Fprintln(os.Stderr, "PASS: show rr returned running=true")
	peersResult := plugin15Dispatch(ctx, p, "show rr peers")
	if !plugin15Done(peersResult) {
		return fmt.Errorf("show rr peers status=%s data=%s", peersResult.status, peersResult.text())
	}
	var decoded any
	if err := peersResult.value(&decoded); err != nil {
		return err
	}
	if object, ok := decoded.(map[string]any); ok {
		decoded = object["peers"]
	}
	peers, ok := decoded.([]any)
	if !ok {
		return fmt.Errorf("expected peer list, got: %s", peersResult.text())
	}
	fmt.Fprintf(os.Stderr, "PASS: show rr peers returned %d peer(s)\n", len(peers))
	return nil
}

func plugin15RuntimeMemory(ctx context.Context, p *sdk.Plugin) error {
	if err := plugin15WaitEOR(ctx, p, "*"); err != nil {
		return err
	}
	r := plugin15Dispatch(ctx, p, "show runtime memory")
	if !plugin15Done(r) {
		return fmt.Errorf("runtime-memory: status=%s data=%s", r.status, r.text())
	}
	m, err := plugin15Map(r)
	if err != nil {
		return fmt.Errorf("runtime-memory: expected dict: %w", err)
	}
	for _, key := range []string{"alloc", "heap-in-use", "num-gc"} {
		if _, ok := m[key]; !ok {
			return fmt.Errorf("runtime-memory: missing key %q", key)
		}
	}
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	fmt.Fprintf(os.Stderr, "OK: runtime memory returned %v\n", keys)
	return nil
}

func plugin15PeerGotRoute(r plugin15Result) bool {
	// `show bgp peer` answers the peer rows themselves, a list, which a piped
	// form carries in its data/pipe envelope.
	peers, err := plugin15PeerRows(r)
	if err != nil || !plugin15Done(r) {
		return false
	}
	for _, row := range peers {
		if plugin15Number(row["updates-sent"])-plugin15Number(row["eor-sent"]) >= 1 {
			return true
		}
	}
	return false
}

func plugin15SendCommunity(ctx context.Context, p *sdk.Plugin) error {
	if err := plugin15WaitEOR(ctx, p, "source-peer"); err != nil {
		return err
	}
	if r := plugin15Dispatch(ctx, p, "request quiesce"); !plugin15Done(r) {
		return fmt.Errorf("quiesce failed: %s", r.text())
	}
	if err := plugin15SendCommunityPeer(ctx, p, "dest-none-peer"); err != nil {
		return err
	}
	return plugin15SendCommunityPeer(ctx, p, "dest-standard-peer")
}

// plugin15SendCommunityPeer names the destination whose forwarded route the
// scenario needs on the wire, without requiring an EOR sent to a closing peer.
func plugin15SendCommunityPeer(ctx context.Context, p *sdk.Plugin, name string) error {
	r := plugin15PollCommand(ctx, p, "show bgp peer | limit name "+name, 24, 250*time.Millisecond, plugin15PeerGotRoute)
	if !plugin15PeerGotRoute(r) {
		return fmt.Errorf("%s was never sent the forwarded route: %s", name, r.text())
	}
	fmt.Fprintf(os.Stderr, "OK: %s was sent the forwarded route\n", name)
	return nil
}

func plugin15ShowBGPBare(ctx context.Context, p *sdk.Plugin) error {
	if err := plugin15WaitEOR(ctx, p, "peer1"); err != nil {
		return err
	}
	bare := plugin15Dispatch(ctx, p, "show bgp")
	if !plugin15Done(bare) {
		return fmt.Errorf("show bgp status=%s data=%s", bare.status, bare.text())
	}
	data, err := plugin15Map(bare)
	if err != nil {
		return err
	}
	// Bare `show bgp` answers the whole BGP data: the speaker figures and
	// every configured peer's row under "peers" (docs/architecture/api/commands.md,
	// Design decisions, the second 2026-12-14 row).
	for _, key := range []string{fieldRouterID, fieldLocalAS, columnUptime, fieldPeersConfigured, fieldPeersEstablished, fieldPeers} {
		if _, ok := data[key]; !ok {
			return fmt.Errorf("show bgp is not the whole BGP data, %s is missing", key)
		}
	}
	if rows, _ := data[fieldPeers].([]any); len(rows) != 1 {
		return fmt.Errorf("show bgp must carry the row of its one configured peer under %s: %v", fieldPeers, data[fieldPeers])
	}
	// One word after `show bgp peer` that names no view is the value of its
	// default key, `peer`: the line runs as `show bgp peer | limit name
	// nonsense`, which no configured peer matches, so it is refused naming the
	// peers there are, and it answers what the pipe form answers. It is never
	// the summary and never a family typo.
	unmatched := plugin15Dispatch(ctx, p, "show bgp peer nonsense")
	message := unmatched.text()
	if unmatched.status != statusError {
		return fmt.Errorf("show bgp peer nonsense must be refused as an unmatched peer; status=%s data=%q", unmatched.status, message)
	}
	if !strings.Contains(message, `no BGP peer matches "nonsense"`) {
		return fmt.Errorf("show bgp peer nonsense must be refused as an unmatched peer; status=%s data=%q", unmatched.status, message)
	}
	if !strings.Contains(message, "fix: show bgp peer | limit name peer1") {
		return fmt.Errorf("show bgp peer nonsense must name the configured peer in its fix; got %q", message)
	}
	if strings.Contains(message, "invalid family") || strings.Contains(message, "afi/safi") {
		return fmt.Errorf("an unmatched peer word is not a family typo; got %q", message)
	}
	piped := plugin15Dispatch(ctx, p, "show bgp peer | limit name nonsense")
	if piped.status != unmatched.status {
		return fmt.Errorf("show bgp peer nonsense answered status %s, show bgp peer | limit name nonsense answered %s",
			unmatched.status, piped.status)
	}
	if piped.text() != message {
		return fmt.Errorf("show bgp peer nonsense answered differently from show bgp peer | limit name nonsense: %q against %q",
			message, piped.text())
	}
	var tb textbuf.Buffer
	_ = tb.Str("OK: show bgp answers the whole BGP data\n").StdErr() //nolint:errcheck // best-effort diagnostic line for runner stderr
	return nil
}

func plugin15ShowBGPChildren(ctx context.Context, p *sdk.Plugin) error {
	if err := plugin15WaitEOR(ctx, p, "peer1"); err != nil {
		return err
	}
	var failures []string
	for _, command := range []string{
		cmdShowBGPRPKIStatus,
		commandShowRSPeers,
		"show rib | limit protocol bgp | adj-rib-in",
		"show bgp healthcheck",
	} {
		r := plugin15Dispatch(ctx, p, command)
		if !plugin15Done(r) {
			failures = append(failures, fmt.Sprintf("%s status=%s data=%s", command, r.status, r.text()))
			continue
		}
		data, _ := plugin15Map(r)
		if _, swallowed := data["peers-configured"]; swallowed {
			failures = append(failures, command+" reached the summary handler")
			continue
		}
		fmt.Fprintf(os.Stderr, "OK: %s reached its own handler\n", command)
	}
	// Bare `show bgp` still answers beside its children, and so does its peer
	// child `show bgp peer`.
	for _, command := range []string{cmdShowBGPData, cmdShowBGP} {
		if r := plugin15Dispatch(ctx, p, command); !plugin15Done(r) {
			failures = append(failures, command+" status="+r.status)
		}
	}
	if len(failures) != 0 {
		return fmt.Errorf("%s", strings.Join(failures, "; "))
	}
	return nil
}

func plugin15ShowBGPFamily(ctx context.Context, p *sdk.Plugin) error {
	if err := plugin15WaitEOR(ctx, p, "*"); err != nil {
		return err
	}
	// The EOR event can reach the observer before the successful socket flush
	// credits the exact sent-frame counter.
	flushed := func(result plugin15Result) bool {
		if !plugin15Done(result) {
			return false
		}
		rows, _ := plugin15PeerRows(result) //nolint:errcheck // an unreadable answer reads as no row, which the poll waits past and the caller refuses
		if len(rows) != 1 {
			return false
		}
		return plugin15Number(rows[0]["session-messages-sent"]) >= 3
	}
	ready := plugin15PollCommand(ctx, p, "show bgp peer | limit family ipv4/unicast", 40, 25*time.Millisecond, flushed)
	if !flushed(ready) {
		return fmt.Errorf("IPv4 family peer rows did not report the flushed EOR frame: %s", ready.text())
	}
	// `| limit family` narrows the peer rows `show bgp peer` answers, a list,
	// to the peers that carry the family, and with one family selected each
	// row says whether the session negotiated it (docs/architecture/api/commands.md,
	// Design decisions, the second and third 2026-12-14 rows). Bare `show bgp`
	// takes no `| limit` key.
	for _, command := range []string{"show bgp peer | limit family ipv4/unicast"} {
		r := plugin15Dispatch(ctx, p, command)
		if !plugin15Done(r) {
			return fmt.Errorf("%s status=%s data=%s", command, r.status, r.text())
		}
		peers, err := plugin15PeerRows(r)
		if err != nil {
			return fmt.Errorf("%s did not answer the peer rows: %w: %s", command, err, r.text())
		}
		if len(peers) != 1 {
			return fmt.Errorf("%s did not include one configured peer: %s", command, r.text())
		}
		peer := peers[0]
		if peer["family-negotiated"] != true {
			return fmt.Errorf("%s did not scope to ipv4/unicast, the row does not say the session negotiated it: %v", command, peer)
		}
		establishedAt, _ := peer["established-at"].(string)
		badEstablished := func() error {
			return fmt.Errorf("%s did not report the established session and complete frame counts: %v", command, peer)
		}
		if _, err := time.Parse(time.RFC3339Nano, establishedAt); err != nil {
			return badEstablished()
		}
		if peer[fieldState] != stateEstablished {
			return badEstablished()
		}
		if plugin15Number(peer["messages-received"]) < 2 {
			return badEstablished()
		}
		if plugin15Number(peer["messages-sent"]) < 3 {
			return badEstablished()
		}
		if plugin15Number(peer["session-messages-received"]) < 2 {
			return fmt.Errorf("%s did not report current connection frame counts: %v", command, peer)
		}
		if plugin15Number(peer["session-messages-sent"]) < 3 {
			return fmt.Errorf("%s did not report current connection frame counts: %v", command, peer)
		}
	}
	// A family typed as the one word after `show bgp peer` gets no special
	// case (docs/architecture/api/commands.md, the 2026-12-13 row): it is the
	// value of the default key, `peer`, so the line runs as
	// `show bgp peer | limit name <word>`, which no configured peer matches. It is
	// refused naming the configured peer, never read as a family.
	for _, check := range []struct{ command, word string }{
		{"show bgp peer ipv4", "ipv4"},
		{"show bgp peer ipv4/unicast | summary", familyIPv4Unicast},
	} {
		former := plugin15Dispatch(ctx, p, check.command)
		message := former.text()
		if former.status != statusError {
			return fmt.Errorf("%s must be refused as an unmatched peer: status=%s data=%q", check.command, former.status, message)
		}
		if !strings.Contains(message, `no BGP peer matches "`+check.word+`"`) {
			return fmt.Errorf("%s must be refused as an unmatched peer: status=%s data=%q", check.command, former.status, message)
		}
		if !strings.Contains(message, "fix: show bgp peer | limit name peer1") {
			return fmt.Errorf("%s must name the configured peer in its fix: status=%s data=%q", check.command, former.status, message)
		}
		if strings.Contains(message, "limit family") {
			return fmt.Errorf("%s must get no family special case: status=%s data=%q", check.command, former.status, message)
		}
	}
	// A registered family no peer carries selects no row: the answer is the
	// empty list, never a refusal and never the unnarrowed rows.
	unconfigured := plugin15Dispatch(ctx, p, "show bgp peer | limit family ipv6/unicast")
	if !plugin15Done(unconfigured) {
		return fmt.Errorf("registered unconfigured family must give no peer rows: %s", unconfigured.text())
	}
	peers, err := plugin15PeerRows(unconfigured)
	if err != nil {
		return fmt.Errorf("unconfigured IPv6 unicast family did not answer the peer rows: %w: %s", err, unconfigured.text())
	}
	if len(peers) != 0 {
		return fmt.Errorf("unconfigured IPv6 unicast family reported peer rows: %s", unconfigured.text())
	}
	fmt.Fprintln(os.Stderr, "OK: the family argument narrows the peer rows")
	return nil
}

func plugin15ShowBGPSummaryGone(ctx context.Context, p *sdk.Plugin) error {
	bare := plugin15Dispatch(ctx, p, "show bgp")
	bareMap, _ := plugin15Map(bare)
	if !plugin15Done(bare) {
		return fmt.Errorf("show bgp status=%s data=%s", bare.status, bare.text())
	}
	if _, ok := bareMap["peers-configured"]; !ok {
		return fmt.Errorf("show bgp did not answer the whole BGP data")
	}
	// `summary` typed alone is a view word of bare `show bgp`, which declares
	// `| summary` (docs/architecture/api/commands.md, Design decisions, the third
	// 2026-12-14 row): the line runs as `show bgp | summary` and answers what
	// the pipe form answers (spec-cli-command-rationalization-families AC-9,
	// Choice B). It is no child command, so nothing answers it as one. The
	// summary carries uptime and message counters that may tick between the two
	// dispatches, so the pair is read until both agree. A refusal is not a state
	// that settles, so it fails on the first answer.
	viewWord := plugin15Dispatch(ctx, p, "show bgp summary")
	if !plugin15Done(viewWord) {
		return fmt.Errorf("show bgp summary status=%s data=%s, want the | summary view", viewWord.status, viewWord.text())
	}
	var pipeForm plugin15Result
	var viewWordAnswer, pipeFormAnswer any
	var parseErr error
	Poll(ctx, 8, 250*time.Millisecond, func() bool {
		viewWord = plugin15Dispatch(ctx, p, "show bgp summary")
		pipeForm = plugin15Dispatch(ctx, p, "show bgp | summary")
		if !plugin15Done(viewWord) {
			return false
		}
		if !plugin15Done(pipeForm) {
			return false
		}
		viewWordAnswer, pipeFormAnswer = nil, nil
		parseErr = viewWord.value(&viewWordAnswer)
		if parseErr != nil {
			return false
		}
		parseErr = pipeForm.value(&pipeFormAnswer)
		if parseErr != nil {
			return false
		}
		return reflect.DeepEqual(viewWordAnswer, pipeFormAnswer)
	})
	if !plugin15Done(viewWord) {
		return fmt.Errorf("show bgp summary status=%s data=%s, want the | summary view", viewWord.status, viewWord.text())
	}
	if !plugin15Done(pipeForm) {
		return fmt.Errorf("show bgp | summary status=%s data=%s", pipeForm.status, pipeForm.text())
	}
	if parseErr != nil {
		return fmt.Errorf("show bgp summary or show bgp | summary did not parse: %w", parseErr)
	}
	if !reflect.DeepEqual(viewWordAnswer, pipeFormAnswer) {
		return fmt.Errorf("show bgp summary answered %s, want what show bgp | summary answers: %s", viewWord.text(), pipeForm.text())
	}
	var failures []string
	for _, check := range []struct {
		command string
		typed   string
		wantFix string
	}{
		// Two words after bare `show bgp` are refused by the dispatcher: it
		// takes no argument and no peer word (the first and second 2026-12-14
		// rows), and `summary` followed by another word is no view typed alone
		// (tail_judgment.go pipeOperationWordAt), so the leftover-word refusal
		// answers the line and keeps the view the operator named as its fix.
		{"show bgp summary ipv4", `"show bgp summary ipv4" holds the words summary ipv4, which show bgp does not take`, "fix: show bgp | summary"},
		// `show bgp peer` declares no `| summary` of BGP's own (the third
		// 2026-12-14 row), so one word after it is the value of its default
		// selector: the line runs as `show bgp peer | limit name summary`,
		// which no configured peer matches (selector_refusal.go).
		{"show bgp peer summary", `no BGP peer matches "summary"`, "fix: show bgp peer | limit name peer1"},
	} {
		r := plugin15Dispatch(ctx, p, check.command)
		message := r.text()
		var tb textbuf.Buffer
		switch {
		case r.status != statusError:
			failures = append(failures, tb.Str(check.command).Str(" status=").Str(r.status).Str(" want error").String())
		case !strings.Contains(message, check.typed):
			failures = append(failures, tb.Str(check.command).Str(" must name what was typed, ").Quoted(check.typed).Str("; got ").Quoted(message).String())
		case !strings.Contains(message, check.wantFix):
			failures = append(failures, tb.Str(check.command).Str(" must name the fix ").Quoted(check.wantFix).Str("; got ").Quoted(message).String())
		case strings.Contains(message, "invalid family") || strings.Contains(message, "afi/safi") || strings.Contains(message, "negotiated"):
			failures = append(failures, tb.Str(check.command).Str(" is not a family typo; got ").Quoted(message).String())
		default:
			_ = tb.Str("OK: ").Str(check.command).Str(" answers ").Quoted(message).Byte('\n').StdErr() //nolint:errcheck // best-effort diagnostic line for runner stderr
		}
	}
	if len(failures) != 0 {
		return fmt.Errorf("%s", strings.Join(failures, "; "))
	}
	return plugin15WaitEOR(ctx, p, "peer1")
}

func plugin15RIBBestWalk(ctx context.Context, p *sdk.Plugin) error {
	const routes = 12
	var failures []string
	ready := plugin15PollCommand(ctx, p, "show rib | limit protocol bgp | status", 40, 250*time.Millisecond, plugin15Done)
	if !plugin15Done(ready) {
		failures = append(failures, "rib plugin did not become ready")
	}
	// Every injected route names the next hop 10.0.0.1, and a route whose next
	// hop does not resolve is left out of the best table (bestNextHopCover).
	// A cover that cannot be read back ends the scenario here, so the walk is
	// never read empty for a reason this test does not name.
	if err := bestNextHopCover.install(ctx, p); err != nil {
		return err
	}
	for i := range routes {
		command := fmt.Sprintf("request bgp rib inject 10.0.0.1 ipv4/unicast 10.10.%d.0/24 aspath 64501,%d nhop 10.0.0.1 localpref 100", i, 64600+i)
		r := plugin15Dispatch(ctx, p, command)
		if !plugin15Done(r) {
			failures = append(failures, fmt.Sprintf("inject-%d: expected status=done, got=%s data=%s", i, r.status, r.text()))
			break
		}
		fmt.Fprintf(os.Stderr, "OK inject-%d: status=done\n", i)
	}
	best := plugin15Dispatch(ctx, p, "show rib | limit protocol bgp | best")
	if plugin15Done(best) {
		fmt.Fprintln(os.Stderr, "OK best: status=done")
		data, err := plugin15Map(best)
		if err != nil {
			failures = append(failures, "best: invalid document: "+err.Error())
		} else {
			entries, ok := data["routes"].([]any)
			if ok {
				if len(entries) == routes {
					fmt.Fprintf(os.Stderr, "OK best: %d rows\n", len(entries))
				} else {
					failures = append(failures, fmt.Sprintf("best: expected %d rows, got %d", routes, len(entries)))
				}
				gotPrefixes := make([]string, 0, len(entries))
				for _, value := range entries {
					row, _ := value.(map[string]any)
					prefix, _ := row["prefix"].(string)
					gotPrefixes = append(gotPrefixes, prefix)
				}
				wantPrefixes := make([]string, routes)
				for i := range routes {
					wantPrefixes[i] = fmt.Sprintf("10.10.%d.0/24", i)
				}
				slices.Sort(gotPrefixes)
				slices.Sort(wantPrefixes)
				if reflect.DeepEqual(gotPrefixes, wantPrefixes) {
					fmt.Fprintln(os.Stderr, "OK best: every injected prefix is a row")
				} else {
					failures = append(failures, fmt.Sprintf("best: prefixes %v != %v", gotPrefixes, wantPrefixes))
				}
				if len(entries) != 0 {
					first, _ := entries[0].(map[string]any)
					for _, field := range []string{fieldFamily, columnPrefix, columnNextHop, fieldAttributes} {
						if _, ok := first[field]; !ok {
							failures = append(failures, fmt.Sprintf("best: row is missing %q", field))
						}
					}
					attributes, _ := first[fieldAttributes].(map[string]any)
					if _, ok := attributes[fieldPeer]; !ok {
						failures = append(failures, "best: attributes is missing peer: "+fmt.Sprint(attributes))
					}
					if first[columnNextHop] == addrPeerOne {
						fmt.Fprintln(os.Stderr, "OK best: the row carries the attributes it was selected with")
					} else {
						failures = append(failures, "best: row lost its next-hop: "+fmt.Sprint(first))
					}
				}
			} else {
				failures = append(failures, "best: no routes envelope")
			}
		}
	} else {
		failures = append(failures, fmt.Sprintf("best: expected status=done, got=%s data=%s", best.status, best.text()))
	}
	first := plugin15Dispatch(ctx, p, "show rib | limit protocol bgp | best | first 2")
	if plugin15Done(first) {
		fmt.Fprintln(os.Stderr, "OK best-first: status=done")
		data, _ := plugin15Map(first)
		entries, _ := data["routes"].([]any)
		if len(entries) == 2 {
			fmt.Fprintln(os.Stderr, "OK best-first: the walk stopped at two rows")
		} else {
			failures = append(failures, fmt.Sprintf("best-first: expected 2 rows, got %d", len(entries)))
		}
	} else {
		failures = append(failures, fmt.Sprintf("best-first: expected status=done, got=%s", first.status))
	}
	count := plugin15Dispatch(ctx, p, "show rib | limit protocol bgp | best | count")
	if plugin15Done(count) {
		fmt.Fprintln(os.Stderr, "OK best-count: status=done")
		data, _ := plugin15Map(count)
		if plugin15Number(data["count"]) == routes {
			fmt.Fprintf(os.Stderr, "OK best-count: count=%d\n", routes)
		} else {
			failures = append(failures, fmt.Sprintf("best-count: expected count=%d, got %v", routes, data))
		}
	} else {
		failures = append(failures, fmt.Sprintf("best-count: expected status=done, got=%s", count.status))
	}
	if len(failures) != 0 {
		return fmt.Errorf("%d best-path walk assertions failed: %s", len(failures), strings.Join(failures, "; "))
	}
	return nil
}

func plugin15RIBDocumentTotal(value any) (int, bool) {
	object, ok := value.(map[string]any)
	if !ok {
		return 0, false
	}
	routes, ok := object["routes"].([]any)
	if !ok {
		return 0, false
	}
	return len(routes), true
}

func plugin15RIBUnderLoad(ctx context.Context, p *sdk.Plugin) error {
	const (
		routes   = 200000
		walksMax = 4000
	)
	var totals []int
	walks := 0
	partial := 0
	var failures []string
	for walks < walksMax {
		walkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		r := plugin15Dispatch(walkCtx, p, "show rib | limit protocol bgp | sent-received | count")
		timedOut := walkCtx.Err() == context.DeadlineExceeded
		cancel()
		if r.err != nil && r.status == statusError {
			if timedOut {
				return fmt.Errorf("`show rib | limit protocol bgp | sent-received | count` did not answer within 20s at count-%d: the walk is wedged against the UPDATE path", walks)
			}
			continue
		}
		walks++
		if !plugin15Done(r) {
			failures = append(failures, fmt.Sprintf("count-%d: expected status=done, got=%s", walks, r.status))
			break
		}
		data, err := plugin15Map(r)
		if err != nil {
			failures = append(failures, fmt.Sprintf("count-%d: no count in the answer: %s", walks, r.text()))
			break
		}
		totalValue, ok := data["count"].(float64)
		if !ok {
			failures = append(failures, fmt.Sprintf("count-%d: no count in the answer: %v", walks, data))
			break
		}
		total := int(totalValue)
		totals = append(totals, total)
		if total > 0 && total < routes {
			partial++
			if partial == 1 {
				docCtx, docCancel := context.WithTimeout(ctx, 20*time.Second)
				doc := plugin15Dispatch(docCtx, p, "show rib | limit protocol bgp | sent-received")
				docTimedOut := docCtx.Err() == context.DeadlineExceeded
				docCancel()
				if docTimedOut {
					return fmt.Errorf("`show rib | limit protocol bgp | sent-received` did not answer within 20s at document: the walk is wedged against the UPDATE path")
				}
				if plugin15Done(doc) {
					var value any
					if err := doc.value(&value); err != nil {
						failures = append(failures, "document: no adj-rib-in map in the answer")
					} else if documentTotal, ok := plugin15RIBDocumentTotal(value); ok {
						fmt.Fprintf(os.Stderr, "OK document: dumped %d routes while the peer was still sending\n", documentTotal)
					} else {
						failures = append(failures, "document: no adj-rib-in map in the answer")
					}
				} else {
					failures = append(failures, fmt.Sprintf("document: expected status=done, got=%s", doc.status))
				}
			}
		}
		if total >= routes {
			break
		}
	}
	var first, last any
	if len(totals) != 0 {
		first, last = totals[0], totals[len(totals)-1]
	}
	fmt.Fprintf(os.Stderr, "OK walks: %d dumps answered, first=%v last=%v partial=%d\n", walks, first, last, partial)
	if len(totals) == 0 || totals[len(totals)-1] < routes {
		failures = append(failures, fmt.Sprintf("the table never reached %d routes: last=%v. The peer did not deliver its burst, so this test measured nothing", routes, last))
	}
	if partial == 0 {
		failures = append(failures, "no dump saw a partially filled table, so no walk overlapped the UPDATE path and this test measured nothing")
	}
	if len(failures) != 0 {
		return fmt.Errorf("%d rib-under-load assertions failed: %s", len(failures), strings.Join(failures, "; "))
	}
	return plugin15WaitEOR(ctx, p, "peer1")
}

func plugin15SmartShow(ctx context.Context, p *sdk.Plugin) error {
	r := plugin15Dispatch(ctx, p, "show storage smart")
	if !plugin15Done(r) {
		return fmt.Errorf("show storage smart (configured): expected done, got status=%s data=%.200s", r.status, r.text())
	}
	data, err := plugin15Map(r)
	if err != nil {
		return fmt.Errorf("show storage smart: invalid JSON: %w", err)
	}
	devices, ok := data["devices"]
	if !ok {
		return fmt.Errorf("show storage smart: missing 'devices' key: %v", data)
	}
	if _, ok := devices.([]any); !ok {
		return fmt.Errorf("show storage smart: 'devices' is not a list")
	}
	return nil
}

func plugin15SmartUnconfigured(ctx context.Context, p *sdk.Plugin) error {
	r := plugin15Dispatch(ctx, p, "show storage smart")
	if r.status != statusError {
		return fmt.Errorf("show storage smart (unconfigured): expected error, got status=%s data=%.200s", r.status, r.text())
	}
	const want = "storage SMART management not configured"
	if !strings.Contains(r.text(), want) {
		return fmt.Errorf("show storage smart (unconfigured): expected error containing %q, got %.200q", want, r.text())
	}
	return nil
}

func plugin15DispatchUntilDone(ctx context.Context, p *sdk.Plugin, command string) plugin15Result {
	return plugin15PollCommand(ctx, p, command, 40, 250*time.Millisecond, plugin15Done)
}
