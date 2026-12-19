// Design: docs/architecture/rib/unified-locrib.md -- BGP RIB best-selection and AS-notation functional fixtures

package fixture

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func init() {
	Register("plugin/bgp-as-notation", bgpASNotation13, StopsDaemon)
	Register("plugin/rib-advertised-user-path", ribAdvertisedUserPath13, StopsDaemon)
	Register("plugin/rib-best-selection", ribBestSelection13, StopsDaemon)
	Register("plugin/rib-clear-out-family", ribClearOutFamily13, StopsDaemon)
	Register("plugin/rib-filter-show", ribFilterShow13, StopsDaemon)
	Register("plugin/rib-forward-handle-observed", ribForwardObserved13, StopsDaemon)
	Register("plugin/rib-graph-best", ribGraphBest13, StopsDaemon)
	Register("plugin/rib-graph-filtered", ribGraphFiltered13, StopsDaemon)
	Register("plugin/rib-graph", ribGraph13, StopsDaemon)
	Register("plugin/rib-inject-rfc5549", ribInjectRFC5549, StopsDaemon)
	Register("plugin/rib-pipe-filter", ribPipeFilter13, StopsDaemon)
}

func ribReady13(ctx context.Context, plugin *sdk.Plugin) error {
	result := pollCommand13(ctx, plugin, "show rib | limit protocol bgp | status", 20, 250*time.Millisecond, done13)
	return requireDone13("rib plugin readiness", result)
}

func countFrom13(result commandResult13) (int, bool) {
	value, ok := result.object()["count"]
	if !ok {
		return 0, false
	}
	return number13(value), true
}

// bgpASNotation13 proves the bgp/as-notation leaf reaches the route rows an
// operator reads. It also proves an AS number is accepted in the asdot form on
// the way in. The scenario injects a route whose AS path is typed "1.10,100".
// It then reads the route back through `show rib | limit protocol bgp | received`.
//
// The daemon config sets as-notation asdot, and writes its own local and
// remote AS in asdot. A config that refused the dotted spelling would never
// reach this function.
func bgpASNotation13(ctx context.Context, args []string) error {
	return observe13(ctx, "as-notation-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := ribReady13(ctx, plugin); err != nil {
			return err
		}
		a := &assertions13{}
		a.status("inject", command13(ctx, plugin, "request bgp rib inject 10.0.0.1 ipv4/unicast 10.10.1.0/24 aspath 1.10,100"))

		show := pollCommand13(ctx, plugin, "show rib | limit protocol bgp | limit prefix 10.10.1.0/24 | received", 20, 250*time.Millisecond, func(result commandResult13) bool {
			return done13(result) && strings.Contains(result.text(), "10.10.1.0/24")
		})
		a.status("show", show)
		// AS 65546 renders dotted because it is 65536 or more. AS 100 stays
		// plain, because asdot leaves a 2-byte AS number alone
		// (RFC 5396 Section 2).
		a.contains("show", show, `"1.10"`)
		a.contains("show", show, `"100"`)
		// The number itself must not reach the row: an as-notation that renders
		// beside the decimal form rather than instead of it is not a notation.
		a.notContains("show", show, "65546")
		// A second display surface, so the leaf is proven to reach more than one
		// row builder. `show bgp peer | limit name <ip>` writes remote-as and
		// local-as through a different producer (peer.go).
		detail := command13(ctx, plugin, "show bgp peer | limit name 127.0.0.1")
		a.status("detail", detail)
		a.contains("detail", detail, `"remote-as":"1.10"`)
		a.notContains("detail", detail, `"remote-as":65546`)

		if err := a.finish("as-notation"); err != nil {
			return err
		}
		// The .ci reads these lines back, so the rendering an operator would
		// see is asserted at the process boundary and not only in this fixture.
		fmt.Fprintln(os.Stderr, "AS-NOTATION OK as-path "+asPathText13(show))
		fmt.Fprintln(os.Stderr, "AS-NOTATION OK remote-as "+peerRemoteAS13(detail))
		return nil
	})
}

// peerRemoteAS13 answers the remote-as of the first peer row, exactly as the
// row carries it.
func peerRemoteAS13(result commandResult13) string {
	for _, value := range peerRows13(result) {
		row, _ := value.(map[string]any)
		if remote, ok := row["remote-as"]; ok {
			return fmt.Sprint(remote)
		}
	}
	return ""
}

// asPathText13 answers the as-path of the first route row, space separated,
// exactly as the row carries it.
func asPathText13(result commandResult13) string {
	rows, _ := result.object()["routes"].([]any)
	for _, value := range rows {
		row, _ := value.(map[string]any)
		attrs, ok := row["attributes"].(map[string]any)
		if !ok {
			continue
		}
		attr, ok := attrs["as-path"].(map[string]any)
		if !ok {
			continue
		}
		path, _ := attr["value"].([]any)
		parts := make([]string, 0, len(path))
		for _, number := range path {
			parts = append(parts, fmt.Sprint(number))
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func ribAdvertisedUserPath13(ctx context.Context, args []string) error {
	return observe13(ctx, "rib-advertised-user-path", func(ctx context.Context, plugin *sdk.Plugin) error {
		update := command13(ctx, plugin, "send bgp * update text origin igp local-preference 100 nhop 101.1.101.1 nlri add 1.1.0.0/24")
		if err := requireDone13("user update", update); err != nil {
			return err
		}
		if err := requireDone13("wait for update acknowledgement", command13(ctx, plugin, "request quiesce")); err != nil {
			return err
		}
		result := pollCommand13(ctx, plugin, "show rib | limit protocol bgp | limit prefix 1.1.0.0/24 | advertised | count", 20, 250*time.Millisecond, func(result commandResult13) bool {
			count, ok := countFrom13(result)
			return done13(result) && ok && count == 1
		})
		if err := requireDone13("show advertised count", result); err != nil {
			return err
		}
		if count, ok := countFrom13(result); !ok || count != 1 {
			return fmt.Errorf("advertised count did not reach 1: %s", result.raw)
		}
		result = command13(ctx, plugin, "show rib | limit protocol bgp | limit prefix 1.1.0.0/24 | received | count")
		if err := requireDone13("show received count", result); err != nil {
			return err
		}
		if count, ok := countFrom13(result); !ok || count != 0 {
			return fmt.Errorf("expected received count 0, got %s", result.raw)
		}
		fmt.Fprintln(os.Stderr, "OK: show rib | limit protocol bgp | advertised selects Adj-RIB-Out from user update")
		return waitEORSent13(ctx, plugin, "*")
	})
}

type assertions13 struct{ failures []error }

func (a *assertions13) status(label string, result commandResult13) {
	if err := requireDone13(label, result); err != nil {
		a.failures = append(a.failures, err)
		fmt.Fprintln(os.Stderr, "FAIL", err)
		return
	}
	fmt.Fprintf(os.Stderr, "OK %s: status=%s\n", label, result.status)
}

// refused records a failure unless the command was refused (refusal13).
func (a *assertions13) refused(label string, result commandResult13, parts ...string) {
	var line textbuf.Buffer
	if err := refusal13(label, result, parts); err != nil {
		a.failures = append(a.failures, err)
		line.Str("FAIL ").Err(err).Byte('\n').StdErr() //nolint:errcheck // fixture output; the .ci reads it
		return
	}
	line.Str("OK ").Str(label).Str(": status=").Str(result.status).Byte('\n').StdErr() //nolint:errcheck // fixture output; the .ci reads it
}

// refusal13 answers nil when the command was refused (refusalRoute13) with a
// reason that holds every part.
func refusal13(label string, result commandResult13, parts []string) error {
	if err := refusalRoute13(label, result); err != nil {
		return err
	}
	reason := result.err.Error()
	for _, part := range parts {
		if !strings.Contains(reason, part) {
			return fmt.Errorf("%s: refusal does not contain %q: %w", label, part, result.err)
		}
	}
	return nil
}

// refusalRoute13 answers nil when result is a refusal on one of the two routes
// a plugin receives one by. A handler that refuses answers an error verdict,
// its reason the Go error. The dispatcher, which judges the line before any
// handler runs (a word the command does not take), refuses the dispatch-command request itself: the engine writes an RPC error
// line in place of an answer (dispatchCommandPeerResponse,
// internal/component/plugin/server/dispatch.go), so the SDK answers no status
// and an *rpc.RPCCallError holding the refusal.
//
// A refusal answered as status done with an error inside its data is a
// failure, because a caller that reads the status alone would take it for an
// answer. So is an empty status whose error is not the engine's refusal (a
// connection that failed), whatever its text says.
func refusalRoute13(label string, result commandResult13) error {
	if result.err == nil {
		return fmt.Errorf("%s: status=%s, refused with no reason: %.200s", label, result.status, result.raw)
	}
	if result.status == rpc.StatusError {
		return nil
	}
	if result.status != "" {
		return fmt.Errorf("%s: status=%s, want error: %.200s: %w", label, result.status, result.raw, result.err)
	}
	if _, engineRefused := errors.AsType[*rpc.RPCCallError](result.err); engineRefused {
		return nil
	}
	return fmt.Errorf("%s: no status, and the error is not the engine's refusal: %w", label, result.err)
}

func (a *assertions13) contains(label string, result commandResult13, substring string) {
	if !strings.Contains(result.text(), substring) {
		err := fmt.Errorf("%s: output does not contain %q: %.200s", label, substring, result.raw)
		a.failures = append(a.failures, err)
		fmt.Fprintln(os.Stderr, "FAIL", err)
		return
	}
	fmt.Fprintf(os.Stderr, "OK %s: contains %q\n", label, substring)
}

func (a *assertions13) notContains(label string, result commandResult13, substring string) {
	if strings.Contains(result.text(), substring) {
		err := fmt.Errorf("%s: output contains forbidden %q", label, substring)
		a.failures = append(a.failures, err)
		fmt.Fprintln(os.Stderr, "FAIL", err)
		return
	}
	fmt.Fprintf(os.Stderr, "OK %s: does not contain %q\n", label, substring)
}

func (a *assertions13) finish(label string) error {
	if len(a.failures) == 0 {
		return nil
	}
	return fmt.Errorf("%d %s assertions failed: %w", len(a.failures), label, errors.Join(a.failures...))
}

func bestPathFor13(result commandResult13, prefix string) map[string]any {
	rows, _ := result.object()["routes"].([]any)
	for _, value := range rows {
		row, _ := value.(map[string]any)
		if row["prefix"] == prefix {
			return row
		}
	}
	return nil
}

func bestPeerFor13(row map[string]any) any {
	if row == nil {
		return nil
	}
	attrs, _ := row[fieldAttributes].(map[string]any)
	return attrs[fieldPeer]
}

func ribBestSelection13(ctx context.Context, args []string) error {
	return observe13(ctx, "best-selection-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := ribReady13(ctx, plugin); err != nil {
			return err
		}
		a := &assertions13{}
		injections := []struct{ label, command string }{
			{"inject-lp100", "request bgp rib inject 10.0.0.1 ipv4/unicast 10.10.1.0/24 localpref 100"},
			{"inject-lp200", "request bgp rib inject 10.0.0.2 ipv4/unicast 10.10.1.0/24 localpref 200"},
		}
		for _, injection := range injections {
			a.status(injection.label, command13(ctx, plugin, injection.command))
		}
		best := command13(ctx, plugin, "show rib | limit protocol bgp | best")
		a.status("best-localpref", best)
		if row := bestPathFor13(best, "10.10.1.0/24"); bestPeerFor13(row) != addrPeerTwo {
			a.failures = append(a.failures, fmt.Errorf("localpref winner=%v want 10.0.0.2", row))
		}
		for _, injection := range []struct{ label, command string }{
			{"inject-short-path", "request bgp rib inject 10.0.0.3 ipv4/unicast 10.20.1.0/24 aspath 64501"},
			{"inject-long-path", "request bgp rib inject 10.0.0.4 ipv4/unicast 10.20.1.0/24 aspath 64501,64502,64503"},
		} {
			a.status(injection.label, command13(ctx, plugin, injection.command))
		}
		best = command13(ctx, plugin, "show rib | limit protocol bgp | best")
		a.status("best-aspath", best)
		if row := bestPathFor13(best, "10.20.1.0/24"); bestPeerFor13(row) != addrPeerThree {
			a.failures = append(a.failures, fmt.Errorf("aspath winner=%v want 10.0.0.3", row))
		}
		for _, injection := range []struct{ label, command string }{
			{"inject-peer6", "request bgp rib inject 10.0.0.6 ipv4/unicast 10.30.1.0/24 origin igp"},
			{"inject-peer5", "request bgp rib inject 10.0.0.5 ipv4/unicast 10.30.1.0/24 origin igp"},
		} {
			a.status(injection.label, command13(ctx, plugin, injection.command))
		}
		best = command13(ctx, plugin, "show rib | limit protocol bgp | best")
		a.status("best-tiebreak", best)
		if row := bestPathFor13(best, "10.30.1.0/24"); bestPeerFor13(row) != "10.0.0.5" {
			a.failures = append(a.failures, fmt.Errorf("tiebreak winner=%v want 10.0.0.5", row))
		}
		count := command13(ctx, plugin, "show rib | limit protocol bgp | best | count")
		a.status("best-count", count)
		if value, ok := countFrom13(count); !ok || value != 3 {
			a.failures = append(a.failures, fmt.Errorf("best count=%d valid=%v want 3", value, ok))
		}
		if err := ribWholeSetMED13(ctx, plugin); err != nil {
			a.failures = append(a.failures, err)
		}
		return a.finish("best-path")
	})
}

// ribWholeSetMED13 exercises conditional MED through the real daemon's inject,
// best-path and reason commands. All six insertion orders must give the same
// winner, and an earlier-criteria loser must not suppress another path at MED.
func ribWholeSetMED13(ctx context.Context, plugin *sdk.Plugin) error {
	orders := [6][3]int{{0, 1, 2}, {0, 2, 1}, {1, 0, 2}, {1, 2, 0}, {2, 0, 1}, {2, 1, 0}}
	paths := [3]string{
		"10.0.0.3 ipv4/unicast %s aspath 65001 med 0 localpref 100",
		"10.0.0.2 ipv4/unicast %s aspath 65002 med 50 localpref 100",
		"10.0.0.1 ipv4/unicast %s aspath 65001 med 100 localpref 100",
	}
	for i, order := range orders {
		prefix := fmt.Sprintf("10.40.%d.0/24", i)
		for _, path := range order {
			command := "request bgp rib inject " + fmt.Sprintf(paths[path], prefix)
			if err := requireDone13("whole-set MED inject", command13(ctx, plugin, command)); err != nil {
				return err
			}
		}
		// RFC 4271 Section 9.1.2.2(c,g): A removes C at MED, then B beats A.
		best := command13(ctx, plugin, "show rib | limit protocol bgp | best")
		if err := requireDone13("whole-set MED best", best); err != nil {
			return err
		}
		row := bestPathFor13(best, prefix)
		if row == nil {
			return fmt.Errorf("MED order %v: no best path for %s, want 10.0.0.2", order, prefix)
		}
		if bestPeerFor13(row) != addrPeerTwo {
			return fmt.Errorf("MED order %v: best=%v, want 10.0.0.2", order, row)
		}
		reason := command13(ctx, plugin, "show rib | limit protocol bgp | limit prefix "+prefix+" | best | reason")
		if err := requireDone13("whole-set MED reason", reason); err != nil {
			return err
		}
		var explanation struct {
			Entries []struct {
				Prefix     string   `json:"prefix"`
				Winner     string   `json:"winner-peer"`
				Candidates []string `json:"candidates"`
				Steps      []struct {
					Step       string `json:"step"`
					Incumbent  string `json:"incumbent"`
					Challenger string `json:"challenger"`
					Winner     string `json:"winner"`
					Reason     string `json:"reason"`
				} `json:"steps"`
			} `json:"best-path-reason"`
		}
		if err := decodeJSON13(reason.raw, &explanation); err != nil {
			return fmt.Errorf("whole-set MED explanation: %w", err)
		}
		if len(explanation.Entries) != 1 {
			return fmt.Errorf("whole-set MED explanation entries=%+v, want one", explanation.Entries)
		}
		entry := explanation.Entries[0]
		if entry.Prefix != prefix || entry.Winner != addrPeerTwo || len(entry.Candidates) != 3 || len(entry.Steps) != 2 {
			return fmt.Errorf("whole-set MED explanation=%+v, want B from three paths", entry)
		}
		const bestPathStepMED = "med" // The best-path explanation step, not an attribute field.
		for step, want := range [2]struct{ name, winner, loser string }{
			{bestPathStepMED, addrPeerThree, addrPeerOne},
			{"peer-address", addrPeerTwo, addrPeerThree},
		} {
			got := entry.Steps[step]
			loser := got.Challenger
			if loser == got.Winner {
				loser = got.Incumbent
			}
			if got.Step != want.name || got.Winner != want.winner || loser != want.loser || got.Reason == "" {
				return fmt.Errorf("whole-set MED explanation step=%+v, want %+v", got, want)
			}
		}
		// RFC 4271 Section 9.1.2.2: A's lower preference removes it before MED.
		command := "request bgp rib inject 10.0.0.3 ipv4/unicast " + prefix + " aspath 65001 med 0 localpref 90"
		if err := requireDone13("whole-set MED earlier-criterion update", command13(ctx, plugin, command)); err != nil {
			return err
		}
		best = command13(ctx, plugin, "show rib | limit protocol bgp | best")
		if err := requireDone13("whole-set MED earlier-criterion best", best); err != nil {
			return err
		}
		row = bestPathFor13(best, prefix)
		if row == nil {
			return fmt.Errorf("MED earlier-criterion order %v: no best path for %s, want 10.0.0.1", order, prefix)
		}
		if bestPeerFor13(row) != addrPeerOne {
			return fmt.Errorf("MED earlier-criterion order %v: best=%v, want 10.0.0.1", order, row)
		}
	}
	return nil
}

func ribClearOutFamily13(ctx context.Context, args []string) error {
	return observe13(ctx, "rib-clear-out-family-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := requireDone13("clear out family", command13(ctx, plugin, "clear bgp rib out * family ipv4/unicast")); err != nil {
			return err
		}
		// The dispatcher refuses the bare prefix before the forwarder runs
		// (RequiresSelector), so no peer's Adj-RIB-Out is replayed, and the
		// refusal is an operator error: its problem names the command, its why
		// names * as the form that says every peer, and its last line is the fix.
		for _, part := range []string{"clear bgp rib out requires a selector\n", "* for every peer", "\nfix: clear bgp rib out <selector>"} {
			if err := routingRefused(ctx, plugin, "clear bgp rib out", part); err != nil {
				return err
			}
		}
		// The family is typed after its keyword. The positional form is refused,
		// and the refusal names the keyword form, rather than the token being
		// dropped and every family replayed.
		if err := routingRefused(ctx, plugin, "clear bgp rib out * ipv4/unicast", "clear bgp rib out * family ipv4/unicast"); err != nil {
			return err
		}
		return waitEORSent13(ctx, plugin, "peer1")
	})
}

func ribFilterShow13(ctx context.Context, args []string) error {
	return observe13(ctx, "filter-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		pollCommand13(ctx, plugin, "show rib | limit protocol bgp | sent-received | count", 20, 250*time.Millisecond, done13)
		checks := []struct {
			label, command string
			refused        bool
		}{
			{fieldCommunity, "show rib | limit protocol bgp | limit community 65000:100 | received", false},
			{fieldPath, "show rib | limit protocol bgp | limit path 64501 | received", false},
			{pipeCount, "show rib | limit protocol bgp | sent-received | count", false},
			{"family+community", "show rib | limit protocol bgp | limit family ipv4/unicast | limit community 65000:100 | received", false},
			{"prefix-text", "show rib | limit protocol bgp | limit prefix 10.0. | sent-received", false},
			{"two-words", "show rib bogus extra", true},
		}
		for _, check := range checks {
			result := command13(ctx, plugin, check.command)
			if check.refused {
				// The dispatcher echoes the words the line carried, says the
				// command does not take them, and gives the pipe form of the
				// default selector's first key (longest-match), ending in its
				// kind's example value, as the fix.
				parts := []string{`"show rib bogus extra" holds the words bogus extra, which show rib does not take`, "\nfix: show rib | limit longest-match 192.0.2.1"}
				if err := refusal13(check.label, result, parts); err != nil {
					return err
				}
				continue
			}
			if err := requireDone13(check.label, result); err != nil {
				return err
			}
		}
		return waitEORSent13(ctx, plugin, "peer1")
	})
}

func ribForwardObserved13(ctx context.Context, args []string) error {
	// Seed the terminal /32 cover for NEXT_HOP 10.0.0.1 in OnStarted before
	// BGP peers dial, so handleReceivedStructured admits 192.168.1.0/24 on its
	// live wire arrival with a non-nil ribForwardHandle rather than deferring
	// to a handle-less reselection walk.
	setup := func(plugin *sdk.Plugin) error {
		plugin.OnStarted(func(startCtx context.Context) error {
			return bestNextHopCover.seed(startCtx, plugin)
		})
		return nil
	}
	return observeConfigured(ctx, "shutdown-after-update", &sdk.Registration{}, setup, func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := bestNextHopCover.install(ctx, plugin); err != nil {
			return err
		}
		if err := waitEORSent13(ctx, plugin, "peer1"); err != nil {
			return err
		}
		result := pollCommand13(ctx, plugin, "show rib | limit protocol bgp | best", 40, 100*time.Millisecond, func(result commandResult13) bool { return strings.Contains(result.text(), "192.168.1.0/24") })
		if !strings.Contains(result.text(), "192.168.1.0/24") {
			return errors.New("192.168.1.0/24 never appeared in bgp rib show best")
		}
		return waitEORSent13(ctx, plugin, "peer1")
	})
}

// graph13 is the AS topology `show rib | limit protocol bgp ... | graph`
// answers: the AS numbers of its nodes and its edges as "from>to".
type graph13 struct {
	nodes []uint32
	edges []string
}

// decodeGraph13 reads the structured graph answer. A pre-rendered text answer,
// or any document that is not exactly
// `{"graph":{"nodes":[...],"edges":[...]},"pipe":[...,{"op":"graph"}]}`, is an
// error. The `pipe` key is the chain metadata the command engine adds to a
// piped JSON answer (`injectPipeMeta`, internal/component/command/pipe.go);
// since the RIB takes `graph` as a pipe operation, the answer carries it, and
// its last operation must be `graph`.
func decodeGraph13(result commandResult13) (graph13, error) {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(result.raw, &envelope); err != nil {
		return graph13{}, fmt.Errorf("graph answer is not a JSON object: %w: %.200s", err, result.raw)
	}
	if len(envelope) != 2 {
		return graph13{}, fmt.Errorf("graph answer carries other keys than \"graph\" and \"pipe\": %.200s", result.raw)
	}
	if err := requireGraphPipeMeta13(envelope["pipe"]); err != nil {
		return graph13{}, fmt.Errorf("%w: %.200s", err, result.raw)
	}
	inner, ok := envelope["graph"]
	if !ok {
		return graph13{}, fmt.Errorf("graph answer has no \"graph\" key: %.200s", result.raw)
	}
	var answer struct {
		Nodes *[]struct {
			ASN uint32 `json:"asn"`
		} `json:"nodes"`
		Edges *[]struct {
			From uint32 `json:"from"`
			To   uint32 `json:"to"`
		} `json:"edges"`
	}
	if err := json.Unmarshal(inner, &answer); err != nil {
		return graph13{}, fmt.Errorf("graph answer: %w: %.200s", err, inner)
	}
	if answer.Nodes == nil {
		return graph13{}, fmt.Errorf("graph answer has no nodes list: %.200s", inner)
	}
	if answer.Edges == nil {
		return graph13{}, fmt.Errorf("graph answer has no edges list: %.200s", inner)
	}
	var g graph13
	for _, n := range *answer.Nodes {
		g.nodes = append(g.nodes, n.ASN)
	}
	for _, e := range *answer.Edges {
		g.edges = append(g.edges, strconv.FormatUint(uint64(e.From), 10)+">"+strconv.FormatUint(uint64(e.To), 10))
	}
	slices.Sort(g.nodes)
	slices.Sort(g.edges)
	return g, nil
}

// requireGraphPipeMeta13 answers an error unless meta is the pipe chain
// metadata of a chain whose last operation is `graph`. An absent key, a chain
// that never ran `graph`, or one that ran another operation after it is an
// error.
func requireGraphPipeMeta13(meta json.RawMessage) error {
	if meta == nil {
		return errors.New("graph answer has no \"pipe\" metadata")
	}
	var chain []struct {
		Op string `json:"op"`
	}
	if err := json.Unmarshal(meta, &chain); err != nil {
		return fmt.Errorf("graph answer \"pipe\" metadata is not a chain: %w", err)
	}
	if len(chain) == 0 {
		return errors.New("graph answer \"pipe\" metadata is an empty chain")
	}
	if last := chain[len(chain)-1].Op; last != "graph" {
		return fmt.Errorf("graph answer \"pipe\" metadata ends in %q, want \"graph\"", last)
	}
	return nil
}

// graphIs records a failure unless the graph answer holds exactly nodes and
// edges ("from>to"), in any order.
func (a *assertions13) graphIs(label string, result commandResult13, nodes []uint32, edges []string) {
	g, err := decodeGraph13(result)
	if err != nil {
		err = fmt.Errorf("%s: %w", label, err)
		a.failures = append(a.failures, err)
		fmt.Fprintln(os.Stderr, "FAIL", err)
		return
	}
	nodes = slices.Clone(nodes)
	edges = slices.Clone(edges)
	slices.Sort(nodes)
	slices.Sort(edges)
	if !slices.Equal(g.nodes, nodes) {
		a.graphMismatch(label, g, nodes, edges)
		return
	}
	if !slices.Equal(g.edges, edges) {
		a.graphMismatch(label, g, nodes, edges)
		return
	}
	fmt.Fprintf(os.Stderr, "OK %s: graph nodes %v edges %v\n", label, g.nodes, g.edges)
}

// graphMismatch records that the graph answer g is not the one wanted.
func (a *assertions13) graphMismatch(label string, g graph13, nodes []uint32, edges []string) {
	err := fmt.Errorf("%s: graph nodes %v edges %v, want nodes %v edges %v", label, g.nodes, g.edges, nodes, edges)
	a.failures = append(a.failures, err)
	fmt.Fprintln(os.Stderr, "FAIL", err)
}

func ribGraphBest13(ctx context.Context, args []string) error {
	return observe13(ctx, "graph-best-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := ribReady13(ctx, plugin); err != nil {
			return err
		}
		a := &assertions13{}
		a.status("inject", command13(ctx, plugin, "request bgp rib inject 10.0.0.1 ipv4/unicast 10.10.1.0/24 aspath 64501,64502"))
		graph := command13(ctx, plugin, "show rib | limit protocol bgp | best | graph")
		a.status("best-graph", graph)
		a.graphIs("best-graph", graph, []uint32{64501, 64502}, []string{ribGraphEdge64501To64502})
		return a.finish("best-graph")
	})
}

// ribGraphEdge64501To64502 is the AS graph edge every injected path through
// 64501 then 64502 draws.
const ribGraphEdge64501To64502 = "64501>64502"

func ribGraphFiltered13(ctx context.Context, args []string) error {
	return observe13(ctx, "graph-filtered-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := ribReady13(ctx, plugin); err != nil {
			return err
		}
		a := &assertions13{}
		a.status("inject-1", command13(ctx, plugin, "request bgp rib inject 10.0.0.1 ipv4/unicast 10.10.1.0/24 aspath 64501,64502"))
		a.status("inject-2", command13(ctx, plugin, "request bgp rib inject 10.0.0.2 ipv4/unicast 10.20.1.0/24 aspath 64601,64602"))
		graph := command13(ctx, plugin, "show rib | limit protocol bgp | limit prefix 10.10 | received | graph")
		a.status("filtered-graph", graph)
		// 64601 and 64602 ride only on the route the prefix filter excludes.
		a.graphIs("filtered-graph", graph, []uint32{64501, 64502}, []string{ribGraphEdge64501To64502})
		return a.finish("filtered-graph")
	})
}

func ribGraph13(ctx context.Context, args []string) error {
	return observe13(ctx, "graph-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := ribReady13(ctx, plugin); err != nil {
			return err
		}
		a := &assertions13{}
		a.status("inject-1", command13(ctx, plugin, "request bgp rib inject 10.0.0.1 ipv4/unicast 10.10.1.0/24 aspath 64501,64502,64503"))
		a.status("inject-2", command13(ctx, plugin, "request bgp rib inject 10.0.0.2 ipv4/unicast 10.10.2.0/24 aspath 64504,64502,64503"))
		graph := command13(ctx, plugin, "show rib | limit protocol bgp | received | graph")
		a.status("graph", graph)
		a.graphIs("graph", graph, []uint32{64501, 64502, 64503, 64504}, []string{ribGraphEdge64501To64502, "64502>64503", "64504>64502"})
		empty := command13(ctx, plugin, "show rib | limit protocol bgp | limit prefix 99.99.99.0/24 | received | graph")
		a.status("empty-graph", empty)
		a.graphIs("empty-graph", empty, nil, nil)
		return a.finish("graph")
	})
}

// rfc5549NextHopCover13 gives the RFC 5549 extended next hop (2001:db8::1) a
// terminal /128 cover in the system RIB so RFC 4271 Section 9.1.2 admits the
// injected IPv4 route to best-path selection.
var rfc5549NextHopCover13 = terminalCovers{label: "RFC 5549", device: "rfc5549-fixture0",
	instance: 4271, addresses: []string{"2001:db8::1"}}

func ribInjectRFC5549(ctx context.Context, args []string) error {
	return observe13(ctx, "rib-inject-rfc5549", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := rfc5549NextHopCover13.install(ctx, plugin); err != nil {
			return err
		}
		inject := command13(ctx, plugin, "request bgp rib inject 10.0.0.99 ipv4/unicast 192.168.1.0/24 origin igp nexthop 2001:db8::1")
		if err := requireDone13("rib inject", inject); err != nil {
			return err
		}
		best := command13(ctx, plugin, "show rib | limit protocol bgp | best")
		if err := requireDone13("rib best show", best); err != nil {
			return err
		}
		if !strings.Contains(best.text(), "192.168.1.0/24") || !strings.Contains(best.text(), "2001:db8::1") {
			return fmt.Errorf("extended next-hop missing from best show: %.300s", best.raw)
		}
		fmt.Fprintln(os.Stderr, "OK: RFC 5549 extended next-hop stored and recovered")
		if err := waitEORSent13(ctx, plugin, "peer1"); err != nil {
			return err
		}
		var state string
		result := pollCommand13(ctx, plugin, "show bgp peer | limit name peer1", 60, 250*time.Millisecond, func(result commandResult13) bool {
			value, ok := peerField13(result, fieldPeerState)
			state, _ = value.(string)
			return ok && state != "" && state != stateEstablished
		})
		value, _ := peerField13(result, fieldPeerState)
		state, _ = value.(string)
		if state == "" || state == stateEstablished {
			return fmt.Errorf("peer1 never consumed End-of-RIB (peer-state=%q)", state)
		}
		return nil
	})
}

func directionCount13(result commandResult13, direction string) (int, bool, bool) {
	rows, ok := result.object()["routes"].([]any)
	if !ok {
		return 0, false, false
	}
	count, allPeer := 0, true
	for _, value := range rows {
		row, isRow := value.(map[string]any)
		if !isRow {
			continue
		}
		attrs, isAttrs := row[fieldAttributes].(map[string]any)
		if !isAttrs {
			continue
		}
		if attrs["direction"] != direction {
			continue
		}
		count++
		if _, ok := attrs["peer"]; !ok {
			allPeer = false
		}
	}
	return count, true, allPeer
}

func ribPipeFilter13(ctx context.Context, args []string) error {
	return observe13(ctx, "pipe-test", func(ctx context.Context, plugin *sdk.Plugin) error {
		if err := ribReady13(ctx, plugin); err != nil {
			return err
		}
		if err := waitEORSent13(ctx, plugin, "peer1"); err != nil {
			return err
		}
		injected := command13(ctx, plugin, "send bgp * update text origin igp local-preference 100 nhop 10.0.0.1 nlri add 192.168.1.0/24")
		if err := requireDone13("inject sent RIB route", injected); err != nil {
			return err
		}
		if err := requireDone13("settle injected route", command13(ctx, plugin, "request quiesce")); err != nil {
			return err
		}
		settled := pollCommand13(ctx, plugin, "show rib | limit protocol bgp | sent-received | count", 40, 250*time.Millisecond, func(result commandResult13) bool {
			count, ok := countFrom13(result)
			return done13(result) && ok && count == 2
		})
		if count, ok := countFrom13(settled); !done13(settled) || !ok || count != 2 {
			received := command13(ctx, plugin, "show rib | limit protocol bgp | received | count")
			sent := command13(ctx, plugin, "show rib | limit protocol bgp | advertised | count")
			receivedCount, receivedOK := countFrom13(received)
			sentCount, sentOK := countFrom13(sent)
			return fmt.Errorf("RIB never contained both received and sent routes: total=%d valid=%v received=%d valid=%v sent=%d valid=%v", count, ok, receivedCount, receivedOK, sentCount, sentOK)
		}
		a := &assertions13{}
		for _, check := range []struct {
			label, command string
			directions     []string
		}{
			{"scope-received", cmdShowBGPRIBReceived, []string{directionReceived}},
			{"scope-advertised", "show rib | limit protocol bgp | advertised", []string{directionSent}},
			{"scope-sent-received", "show rib | limit protocol bgp | sent-received", []string{directionReceived, directionSent}},
			{"scope-default", cmdShowBGPRIB, []string{directionReceived}},
		} {
			result := command13(ctx, plugin, check.command)
			a.status(check.label, result)
			for _, direction := range check.directions {
				count, valid, allPeer := directionCount13(result, direction)
				if !valid || count == 0 || !allPeer {
					a.failures = append(a.failures, fmt.Errorf("%s: direction=%s count=%d valid=%v all-peer=%v", check.label, direction, count, valid, allPeer))
				}
			}
		}
		for _, check := range []struct {
			label, command string
			count          int
		}{
			{"count-total", "show rib | limit protocol bgp | sent-received | count", 2},
			{"count-received", "show rib | limit protocol bgp | received | count", 1},
			{"count-advertised", "show rib | limit protocol bgp | advertised | count", 1},
			{"path-filter", "show rib | limit protocol bgp | limit path 64501 | received | count", 0},
			{"community-filter", "show rib | limit protocol bgp | limit community 65000:100 | received | count", 0},
			{"family-filter", "show rib | limit protocol bgp | limit family ipv4/unicast | received | count", 1},
			{"prefix-filter", "show rib | limit protocol bgp | limit prefix 192.168.1.0/24 | advertised | count", 1},
			// `| limit prefix` is a text filter: leading text matches too.
			{"prefix-text-filter", "show rib | limit protocol bgp | limit prefix 192.168. | advertised | count", 1},
			// 203.0.113. begins no route's prefix, so it counts none.
			{"prefix-no-route", "show rib | limit protocol bgp | limit prefix 203.0.113. | sent-received | count", 0},
			{"combined-filter", "show rib | limit protocol bgp | limit family ipv4/unicast | limit community 65000:100 | received | count", 0},
		} {
			result := command13(ctx, plugin, check.command)
			a.status(check.label, result)
			if count, ok := countFrom13(result); !ok || count != check.count {
				a.failures = append(a.failures, fmt.Errorf("%s count=%d valid=%v want %d", check.label, count, ok, check.count))
			}
		}
		for _, check := range []struct{ label, command string }{
			{"best-path", "show rib | limit protocol bgp | best"},
			{"best-prefix", "show rib | limit protocol bgp | limit prefix 0.0.0.0/0 | best"},
		} {
			result := command13(ctx, plugin, check.command)
			a.status(check.label, result)
			if _, ok := result.object()["routes"]; !ok {
				a.failures = append(a.failures, fmt.Errorf("%s missing routes", check.label))
			}
		}
		// The former scope words `in` and `out` get no special case: each is
		// a word show rib does not take after the protocol bgp
		// (docs/architecture/api/commands.md, the 2026-12-13 row). The
		// dispatcher refuses it before any handler could count none, with or
		// without a pipe after it, and its fix types the word for the `| limit`
		// key a word that is no IP form is read as, `peer`, never for a view.
		for _, check := range []struct{ label, command, word string }{
			{"former-show-in", "show rib bgp in", "in"},
			{"former-show-in-count", "show rib bgp in | count", "in"},
			{"former-show-out", "show rib bgp out", "out"},
			{"former-show-out-count", "show rib bgp out | count", "out"},
		} {
			a.refused(check.label, command13(ctx, plugin, check.command),
				`"show rib bgp `+check.word+`" holds the word `+check.word+` after the protocol bgp, which show rib does not take`,
				"is read as a peer",
				"\nfix: show rib bgp | limit peer "+check.word)
		}
		// Two words left on the path of a route read are refused by the
		// dispatcher, never read as a selection: one word is an IP form or
		// registered protocol, never two. The refusal echoes the typed line and
		// names the pipe form of the default selector's first key
		// (longest-match), ending in its kind's example value, as the fix.
		a.refused("two-words", command13(ctx, plugin, "show rib in out"),
			`"show rib in out" holds the words in out, which show rib does not take`,
			"\nfix: show rib | limit longest-match 192.0.2.1")
		return a.finish("RIB pipeline")
	})
}
