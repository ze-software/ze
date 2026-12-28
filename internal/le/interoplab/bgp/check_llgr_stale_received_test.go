// Design: docs/architecture/testing/interop.md -- the decisions of the received-LLGR_STALE scenario, in both directions.
// Related: check_llgr_stale_received_predicate.go -- the predicates judged here.
package bgp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const llgrStaleTestZe = "172.30.0.2"

// llgrStaleChanged answers good with from replaced once, and fails the test when
// good holds no from, so a case can never judge the unchanged answer.
func llgrStaleChanged(t *testing.T, good, from, to string) string {
	t.Helper()
	if !strings.Contains(good, from) {
		t.Fatalf("the answer holds no %q to change", from)
	}
	return strings.Replace(good, from, to, 1)
}

// VALIDATES: a neighbor passes as one without LLGR only when FRR lists the
// capabilities of an Established session and neither GR nor LLGR is among them.
// PREVENTS: a sink that did send LLGR, or an answer that measured nothing,
// turning the withhold assertions into a proof of nothing.
func TestLLGRStaleNeighborWithoutGracefulRestart(t *testing.T) {
	const (
		exchanged = `"multiprotocolExtensions":{"ipv4Unicast":{"advertisedAndReceived":true}}`
		good      = `{"172.30.0.2":{"bgpState":"Established","neighborCapabilities":{` + exchanged + `}}}`
	)
	judge := func(output string) error { return requireFRRWithoutGracefulRestart(output, llgrStaleTestZe) }
	changed := func(from, to string) error { return judge(llgrStaleChanged(t, good, from, to)) }
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"neither capability", judge(good), true},
		{"GR advertised by FRR", changed(exchanged, exchanged+`,"gracefulRestart":"advertised"`), false},
		{"GR received from Ze", changed(exchanged, exchanged+`,"gracefulRestart":"received"`), false},
		{"LLGR advertised by FRR", changed(exchanged, exchanged+`,"longLivedGracefulRestart":"advertised"`), false},
		{"LLGR in both directions", changed(exchanged, exchanged+`,"longLivedGracefulRestart":"advertisedAndReceived"`), false},
		{"session down", changed("Established", "Active"), false},
		{"no capabilities", changed(`"neighborCapabilities"`, `"otherCapabilities"`), false},
		{"no multiprotocol control", changed(exchanged, ""), false},
		{"control not exchanged", changed(":true", ":false"), false},
		{"another neighbor", changed(llgrStaleTestZe, "172.30.0.3"), false},
		{"null neighbor", judge(`{"172.30.0.2":null}`), false},
		{"empty document", judge(`{}`), false},
		{"no answer", judge(""), false},
	})
}

// VALIDATES: the stale route passes only with the AS_PATH, the LOCAL_PREF and the
// two communities of RFC 9494 Section 4.6, learned from Ze, and a route wanted
// with no community only when it carries none.
// PREVENTS: a delivery without NO_EXPORT or LLGR_STALE, a LOCAL_PREF FRR did not
// print read as 0, and a community that slipped past `send none`.
func TestLLGRStaleRouteVerdict(t *testing.T) {
	const (
		communities = `"community":{"string":"llgr-stale no-export","list":["llgrStale","noExport"]},`
		good        = `{"prefix":"198.51.100.0/24","paths":[{"aspath":{"string":"65001"},"locPrf":0,"valid":true,` +
			communities + `"peer":{"peerId":"172.30.0.2"}}]}`
	)
	zero := uint32(0)
	stale := &llgrStaleRouteWant{
		prefix: llgrStaleSubject, asPath: llgrStaleSourcePath, localPref: &zero,
		communities: []string{frrCommunityNoExport, frrCommunityLLGRStale},
	}
	plain := &llgrStaleRouteWant{prefix: llgrStaleSubject, asPath: llgrStaleSourcePath}
	judge := func(output string) error { return requireLLGRStaleRoute(output, llgrStaleTestZe, stale) }
	changed := func(from, to string) error { return judge(llgrStaleChanged(t, good, from, to)) }
	bare := llgrStaleChanged(t, good, communities, "")
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"the stale route", judge(good), true},
		{"no NO_EXPORT", changed(`,"noExport"`, ""), false},
		{"no LLGR_STALE", changed(`"llgrStale",`, ""), false},
		{"an ordinary community beside them", changed(`"llgrStale",`, `"65001:100","llgrStale",`), false},
		{"no community at all", judge(bare), false},
		{"LOCAL_PREF 100", changed(`"locPrf":0`, `"locPrf":100`), false},
		{"no LOCAL_PREF printed", changed(`"locPrf":0,`, ""), false},
		{"the backup's AS_PATH", changed(`"string":"65001"`, `"string":"65002 65002 65002"`), false},
		{"no AS_PATH", changed(`"aspath"`, `"other"`), false},
		{"learned from another peer", changed(`"peerId":"172.30.0.2"`, `"peerId":"172.30.0.3"`), false},
		{"not valid", changed(`"valid":true`, `"valid":false`), false},
		{"no validity", changed(`"valid":true,`, ""), false},
		{"two paths", changed(`"paths":[`, `"paths":[{"valid":true},`), false},
		{"another prefix", changed(llgrStaleSubject, llgrStaleControl), false},
		{"no route", judge(`{}`), false},
		{"no answer", judge(""), false},
		{"no community, as wanted", requireLLGRStaleRoute(bare, llgrStaleTestZe, plain), true},
		{"a community where none is wanted", requireLLGRStaleRoute(good, llgrStaleTestZe, plain), false},
	})
}

// VALIDATES: Ze's rows pass only when they come from exactly the wanted sources,
// and the winner only when one row won and it came from the wanted source.
// PREVENTS: phase 1 passing while the source's stale path never arrived, and a
// row set that no pipe operation narrowed being read as an answer.
func TestLLGRStaleZeRows(t *testing.T) {
	const source, backup = "172.30.0.3", "172.30.0.14"
	row := func(peer, best string) string {
		return `{"prefix":"198.51.100.0/24","family":"ipv4/unicast","next-hop":"` + peer +
			`","attributes":{"peer":"` + peer + `","direction":"received"` + best + `}}`
	}
	answer := func(operation string, rows ...string) string {
		return `{"pipe":[{"op":"limit","arg":"prefix 198.51.100.0/24"},{"op":"` + operation + `"}],"routes":[` + strings.Join(rows, ",") + `]}`
	}
	const won, lost = `,"best":true`, `,"best":false`
	both := answer(zePipeReceived, row(source, ""), row(backup, ""))
	winner := answer(zePipeBest, row(backup, won))
	judgeAggregateCases(t, []aggregateVerdictCase{
		{"both sources, in any order", requireLLGRStaleSources(both, llgrStaleSubject, backup, source), true},
		{"one source, as wanted", requireLLGRStaleSources(answer(zePipeReceived, row(source, "")), llgrStaleSubject, source), true},
		{"the stale path missing", requireLLGRStaleSources(answer(zePipeReceived, row(backup, "")), llgrStaleSubject, source, backup), false},
		{"one source too many", requireLLGRStaleSources(both, llgrStaleSubject, source), false},
		{"no row", requireLLGRStaleSources(answer(zePipeReceived), llgrStaleSubject, source), false},
		{"another prefix", requireLLGRStaleSources(both, llgrStaleControl, source, backup), false},
		{"not narrowed to received", requireLLGRStaleSources(answer(zePipeAdvertised, row(source, "")), llgrStaleSubject, source), false},
		{"sources with no answer", requireLLGRStaleSources("", llgrStaleSubject, source), false},

		{"the wanted winner", requireLLGRStaleWinner(winner, llgrStaleSubject, backup), true},
		{"the wanted winner beside a losing row", requireLLGRStaleWinner(answer(zePipeBest, row(source, lost), row(backup, won)), llgrStaleSubject, backup), true},
		{"the other source won", requireLLGRStaleWinner(winner, llgrStaleSubject, source), false},
		{"two winners", requireLLGRStaleWinner(answer(zePipeBest, row(source, won), row(backup, won)), llgrStaleSubject, backup), false},
		{"no winner", requireLLGRStaleWinner(answer(zePipeBest, row(backup, lost)), llgrStaleSubject, backup), false},
		{"a row that does not say", requireLLGRStaleWinner(answer(zePipeBest, row(backup, "")), llgrStaleSubject, backup), false},
		{"a winner of another prefix", requireLLGRStaleWinner(winner, llgrStaleControl, backup), false},
		{"no best row", requireLLGRStaleWinner(answer(zePipeBest), llgrStaleSubject, backup), false},
	})
}

// VALIDATES: the reload adds `advertise-llgr-stale enable` and changes nothing else.
// PREVENTS: phase 3 passing, or its session check failing, because of another edit.
func TestLLGRStaleReloadAddsTheSettingAlone(t *testing.T) {
	directory := filepath.Join("..", "..", "..", "..", "test", "interop", "scenarios", llgrStaleReceivedScenario)
	statements := func(file string) []string {
		body, err := os.ReadFile(filepath.Join(directory, file))
		if err != nil {
			t.Fatal(err)
		}
		var kept []string
		for line := range strings.SplitSeq(string(body), "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if strings.HasPrefix(line, "#") {
				continue
			}
			kept = append(kept, line)
		}
		return kept
	}
	const setting = "advertise-llgr-stale enable;"
	startup, reloaded := statements(zeConfigFile), statements(zeReloadConfigFile)
	if slices.Contains(startup, setting) {
		t.Fatalf("%s already holds %q", zeConfigFile, setting)
	}
	added := slices.Index(reloaded, setting)
	if added < 0 {
		t.Fatalf("%s holds no %q", zeReloadConfigFile, setting)
	}
	if !slices.Equal(slices.Delete(reloaded, added, added+1), startup) {
		t.Fatalf("%s differs from %s by more than %q", zeReloadConfigFile, zeConfigFile, setting)
	}
}
