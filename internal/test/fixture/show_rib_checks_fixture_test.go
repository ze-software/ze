package fixture

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// installShowRIBZe puts a `ze` on PATH that answers each `ze cli -c <command>`
// with the text given for it, and refuses any other command. It answers the path
// of the argument lines that ze received.
func installShowRIBZe(t *testing.T, answers map[string]string) (argv string) {
	t.Helper()
	dir := t.TempDir()
	var script strings.Builder
	script.WriteString("case \"$3\" in\n")
	for command, answer := range answers {
		path := filepath.Join(dir, strconv.Itoa(script.Len()))
		require.NoError(t, os.WriteFile(path, []byte(answer), 0o600))
		fmt.Fprintf(&script, "'%s') cat '%s' ;;\n", command, path)
	}
	script.WriteString("*) echo \"no answer for $3\" >&2; exit 1 ;;\nesac")
	return installAwaitAnswerZe(t, script.String())
}

// ndjsonTestRow is one route line of prefix number index.
func ndjsonTestRow(index int) string {
	return fmt.Sprintf(`{"prefix":"10.10.%d.0/24","protocol":"bgp","selected":true}`, index)
}

func ndjsonTestCounters(count int) string {
	return fmt.Sprintf(`{"prefixes-total":%d,"routes-selected":%d,"routes-total":%d}`, count, count, count)
}

// ndjsonTestAnswer is a well-formed answer of count routes.
func ndjsonTestAnswer(count int) string {
	var answer strings.Builder
	for index := range count {
		answer.WriteString(ndjsonTestRow(index) + "\n")
	}
	answer.WriteString(ndjsonTestCounters(count) + "\n")
	return answer.String()
}

func ndjsonTestFirst(routes int) string {
	rows := make([]string, 0, routes)
	for index := range routes {
		rows = append(rows, ndjsonTestRow(index))
	}
	return fmt.Sprintf(`{"pipe":[{"op":"first","arg":"5"}],"routes":[%s],"routes-total":%d}`, strings.Join(rows, ","), routes)
}

// ndjsonTestAnswers is every answer a correct daemon gives the check.
func ndjsonTestAnswers() map[string]string {
	return map[string]string{
		showRIBNDJSONEmpty:  ndjsonTestAnswer(0),
		showRIBNDJSONSmall:  ndjsonTestAnswer(4),
		showRIBNDJSONWhole:  ndjsonTestAnswer(260),
		showRIBNDJSONFirst:  ndjsonTestFirst(5),
		showRIBNDJSONSorted: ndjsonTestAnswer(4),
		showRIBNDJSONCount:  `{"count":260}`,
		showRIBNDJSONLast:   ndjsonTestRow(3),
	}
}

// TestShowRIBNDJSONShape runs the whole check over a ze that answers correctly,
// then over one wrong answer at a time.
//
// VALIDATES: the check passes on one shape at every size, and asks each command
// once.
// PREVENTS: a check that passes when a row, the counters line or the key set of
// one answer size differs, which is the defect the .ci exists for.
func TestShowRIBNDJSONShape(t *testing.T) {
	t.Run("one shape", func(t *testing.T) {
		argv := installShowRIBZe(t, ndjsonTestAnswers())
		require.NoError(t, showRIBNDJSONShape(t.Context(), nil))
		assert.Equal(t, []string{
			"cli -c " + showRIBNDJSONEmpty, "cli -c " + showRIBNDJSONSmall, "cli -c " + showRIBNDJSONWhole,
			"cli -c " + showRIBNDJSONFirst, "cli -c " + showRIBNDJSONSorted, "cli -c " + showRIBNDJSONCount,
			"cli -c " + showRIBNDJSONLast,
		}, awaitAnswerCalls(t, argv))
	})
	extraKey := strings.ReplaceAll(ndjsonTestAnswer(4), `"selected":true`, `"selected":true,"table":null`)
	unsorted := strings.Join([]string{
		ndjsonTestRow(1), ndjsonTestRow(0), ndjsonTestRow(2), ndjsonTestRow(3), ndjsonTestCounters(4),
	}, "\n")
	for name, wrong := range map[string]struct{ command, answer, cause string }{
		"no line for zero rows":      {showRIBNDJSONEmpty, "", "got 0 lines, want 1"},
		"one document":               {showRIBNDJSONSmall, ndjsonTestFirst(4), "got 1 lines, want 5"},
		"streamed keys differ":       {showRIBNDJSONSmall, extraKey, "the row keys differ between the small answer"},
		"streamed without counters":  {showRIBNDJSONWhole, strings.TrimSuffix(ndjsonTestAnswer(260), ndjsonTestCounters(260)+"\n"), "got 260 lines, want 261"},
		"first answers lines":        {showRIBNDJSONFirst, ndjsonTestAnswer(5), "got 6 lines, want one document"},
		"first answers four":         {showRIBNDJSONFirst, ndjsonTestFirst(4), "the document holds 4 routes"},
		"first has no pipe":          {showRIBNDJSONFirst, strings.Replace(ndjsonTestFirst(5), `"pipe"`, `"note"`, 1), "no pipe metadata"},
		"unsorted":                   {showRIBNDJSONSorted, unsorted, "out of order"},
		"sorted keys differ":         {showRIBNDJSONSorted, extraKey, "the row keys differ between the sorted answer"},
		"count reads the counters":   {showRIBNDJSONCount, `{"count":261}`, "count is not 260"},
		"last is the counters line":  {showRIBNDJSONLast, ndjsonTestCounters(4), "is the counters line"},
		"last answers several lines": {showRIBNDJSONLast, ndjsonTestAnswer(1), "got 2 lines, want 1"},
	} {
		t.Run(name, func(t *testing.T) {
			answers := ndjsonTestAnswers()
			answers[wrong.command] = wrong.answer
			installShowRIBZe(t, answers)
			err := showRIBNDJSONShape(t.Context(), nil)
			require.ErrorContains(t, err, wrong.cause)
		})
	}
	t.Run("the client fails", func(t *testing.T) {
		installAwaitAnswerZe(t, `echo "connection refused" >&2; exit 1`)
		require.ErrorContains(t, showRIBNDJSONShape(t.Context(), nil), "connection refused")
	})
}

// TestJudgeNDJSONRows pins what one route line and the counters line must hold.
func TestJudgeNDJSONRows(t *testing.T) {
	rows, err := judgeNDJSONRows(ndjsonTestAnswer(2), 2)
	require.NoError(t, err)
	assert.Equal(t, []string{"10.10.0.0/24", "10.10.1.0/24"}, rows.prefixes)
	assert.Equal(t, []string{"prefix", "protocol", "selected"}, rows.keys)

	good := ndjsonTestAnswer(1)
	for name, wrong := range map[string]struct{ old, replacement, cause string }{
		"wrapped":       {`{"prefix":"10.10.0.0/24"`, `{"routes":[],"prefix":"10.10.0.0/24"`, "wraps routes"},
		"protocol":      {`"bgp"`, `"bmp"`, "protocol bgp"},
		"not selected":  {`"selected":true`, `"selected":false`, "not selected"},
		"selected text": {`"selected":true`, `"selected":"true"`, "not selected"},
		"no prefix":     {`"prefix":`, `"network":`, "no prefix"},
		"counter value": {`"routes-selected":1`, `"routes-selected":0`, "routes-selected 0, want 1"},
		"counter more":  {`"routes-total":1`, `"routes-total":1,"pipe":[]`, "want the counters"},
		"counter less":  {`"prefixes-total":1,`, ``, "want the counters"},
		"not JSON":      {`{"prefix"`, `"prefix"`, "decode line 0"},
	} {
		t.Run(name, func(t *testing.T) {
			answer := strings.Replace(good, wrong.old, wrong.replacement, 1)
			require.NotEqual(t, good, answer)
			_, err := judgeNDJSONRows(answer, 1)
			require.ErrorContains(t, err, wrong.cause)
		})
	}
	_, err = judgeNDJSONRows(strings.Replace(ndjsonTestAnswer(2), `10.10.1.0/24"`, `10.10.1.0/24","metric":1`, 1), 2)
	require.ErrorContains(t, err, "line 1 has the keys")
}

const (
	selectedTestWinner = `{"selected":true,"attributes":{"peer":"127.0.0.1","best":true}}`
	selectedTestLoser  = `{"selected":false,"attributes":{"peer":"127.0.0.2","best":false}}`
	selectedTestBoth   = `{"routes":[` + selectedTestLoser + `,` + selectedTestWinner + `],"routes-total":2,"routes-selected":1}`
	selectedTestBest   = `{"routes":[` + selectedTestWinner + `],"routes-total":1,"routes-selected":1}`
)

// TestShowRIBSelectedEveryFamily runs the whole check, then one wrong family at
// a time.
//
// VALIDATES: the received rows, `| candidates` and `| best` of every family are
// each judged.
// PREVENTS: a check that stops at the families routed by prefix, where the
// winner was always marked.
func TestShowRIBSelectedEveryFamily(t *testing.T) {
	answers := func() map[string]string {
		all := make(map[string]string)
		for _, family := range []string{"ipv4/unicast", "ipv4/mpls-vpn", "l2vpn/evpn", "ipv4/flow"} {
			scope := "show rib bgp | limit family " + family
			all[scope+" | json compact"] = selectedTestBoth
			all[scope+" | candidates | json compact"] = selectedTestBoth
			all[scope+" | best | json compact"] = selectedTestBest
		}
		return all
	}
	argv := installShowRIBZe(t, answers())
	require.NoError(t, showRIBSelectedEveryFamily(t.Context(), nil))
	assert.Len(t, awaitAnswerCalls(t, argv), 12)

	for command := range answers() {
		t.Run(command, func(t *testing.T) {
			wrong := answers()
			wrong[command] = strings.Replace(wrong[command], `"best":true`, `"best":false`, 1)
			installShowRIBZe(t, wrong)
			err := showRIBSelectedEveryFamily(t.Context(), nil)
			require.ErrorContains(t, err, "attributes.best=true")
			require.ErrorContains(t, err, command)
		})
	}
}

// TestJudgeSelectedPaths pins both judges on one wrong fact at a time.
func TestJudgeSelectedPaths(t *testing.T) {
	require.NoError(t, judgeBothPaths(selectedTestBoth))
	require.NoError(t, judgeWinnerAlone(selectedTestBest))
	for name, wrong := range map[string]struct{ old, replacement, cause string }{
		"winner not selected": {`"selected":true`, `"selected":false`, "selected=true"},
		"winner unmarked":     {`"best":true`, `"rank":1`, "attributes.best=true"},
		"loser selected":      {`"selected":false`, `"selected":true`, "selected=false"},
		"loser unmarked":      {`"selected":false,`, ``, "selected=false"},
		"loser best":          {`"best":false`, `"best":true`, "attributes.best=false"},
		"one peer twice":      {`127.0.0.2`, `127.0.0.1`, "no route of peer 127.0.0.2"},
		"another peer":        {`127.0.0.1`, `127.0.0.9`, "no route of peer 127.0.0.1"},
		"total":               {`"routes-total":2`, `"routes-total":1`, "routes-total is not 2"},
		"two selected":        {`"routes-selected":1`, `"routes-selected":2`, "routes-selected is not 1"},
	} {
		t.Run(name, func(t *testing.T) {
			answer := strings.Replace(selectedTestBoth, wrong.old, wrong.replacement, 1)
			require.NotEqual(t, selectedTestBoth, answer)
			require.ErrorContains(t, judgeBothPaths(answer), wrong.cause)
		})
	}
	require.ErrorContains(t, judgeBothPaths(selectedTestBest), "got 1 routes, want 2")
	require.ErrorContains(t, judgeWinnerAlone(selectedTestBoth), "got 2 routes, want 1")
	require.ErrorContains(t, judgeWinnerAlone(strings.Replace(selectedTestBest, "127.0.0.1", "127.0.0.2", 1)),
		"the winner is the route of peer 127.0.0.2")
}

// silentStoreZe is a `ze` that reports pid as the forked adj-rib-in, and whose
// `show rib` answer depends on that process: while it is stopped the client
// runs refusal, and while it runs the client prints answer.
func silentStoreZe(pid int, refusal, answer string) string {
	const body = `state() { ps -o state= -p %[1]d; }
awaits() { n=0; while [ $n -lt 100 ]; do case "$(state)" in T*) s=stopped ;; *) s=running ;; esac
  [ $s = "$1" ] && return 0; n=$((n + 1)); sleep 0.05; done; echo "the store is $s, want $1" >&2; exit 3; }
case "$3" in
'show system subsystem list | json') echo '{"subsystems":[{"name":"adj-rib-in","process-mode":"external","pid":%[1]d}]}' ;;
'show rib bgp | limit rpki invalid') awaits stopped; %[2]s ;;
'show rib bgp | limit rpki invalid | json compact') awaits running; echo '%[3]s' ;;
*) echo "no answer for $3" >&2; exit 1 ;;
esac`
	return fmt.Sprintf(body, pid, refusal, answer)
}

// TestShowRIBSilentStore stops and resumes a real process through the check.
//
// VALIDATES: the client asks while the store is stopped, and the store runs
// again before the recovery question and after every failure.
// PREVENTS: a check that judges a store that still answers, and a store left
// stopped by a failed check.
func TestShowRIBSilentStore(t *testing.T) {
	const (
		refuses = `echo "the RFC 6811 validation state could not be read: request bgp adj-rib-in eligibility; run ze doctor" >&2; exit 1`
		route   = `{"routes":[{"prefix":"10.0.3.0/24"}]}`
	)
	for name, run := range map[string]struct{ refusal, answer, cause string }{
		"refused then recovered": {refuses, route, ""},
		"answered empty":         {`echo '{"routes":[]}'`, route, "exited 0, want a refusal"},
		"refused with routes":    {`echo '{"routes":[]}'; ` + refuses, route, "carries a routes list"},
		"another refusal":        {`echo "connection refused" >&2; exit 1`, route, "does not say"},
		"never recovers":         {refuses, `{"routes":[]}`, "still lacks"},
	} {
		t.Run(name, func(t *testing.T) {
			pid, _ := startSignalTarget(t)
			installAwaitAnswerZe(t, silentStoreZe(pid, run.refusal, run.answer))
			err := showRIBSilentStore(t.Context(), nil)
			if run.cause == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, run.cause)
			}
			awaitTargetState(t, pid, "T", false)
		})
	}
}

// TestJudgeSilentStoreRefusal pins the bound and each text of the refusal.
func TestJudgeSilentStoreRefusal(t *testing.T) {
	good := silentStoreRefusal{code: 1, elapsed: showRIBSilentStoreBound, stderr: strings.Join(showRIBSilentStoreTexts[:], "; ")}
	require.NoError(t, judgeSilentStoreRefusal(&good))

	late := good
	late.elapsed += time.Millisecond
	require.ErrorContains(t, judgeSilentStoreRefusal(&late), "the refusal took")
	killed := good
	killed.code = -1
	require.ErrorContains(t, judgeSilentStoreRefusal(&killed), "a signal ended the client")
	for _, text := range showRIBSilentStoreTexts {
		silent := good
		silent.stderr = strings.Replace(good.stderr, text, "", 1)
		require.ErrorContains(t, judgeSilentStoreRefusal(&silent), strconv.Quote(text))
	}
}

// TestBMPPeerKeys runs the whole check over the keys a daemon prints, then over
// one wrong answer at a time.
//
// VALIDATES: the keys come from `show bmp | peers`, which `| json` prints as a
// bare list of peer rows, and each one must select exactly the routes of its
// peer and feed.
// PREVENTS: a post-policy key that selects the pre-policy routes, and a check
// that takes a document Ze does not print.
func TestBMPPeerKeys(t *testing.T) {
	const (
		keyA     = "127.0.0.1:62155:10.0.0.1"
		keyAPost = "127.0.0.1:62155:10.0.0.1:adj-rib-in-post-policy"
		keyB     = "127.0.0.1:62155:10.0.0.2"
		// The two rows as Ze prints them, in either order.
		rowA = `{"ipv6":false,"peer-as":65001,"peer-bgp-id":"1.2.3.4","peer-up-strings":null,"rib-feeds":[` +
			`{"feed":"adj-rib-in-pre-policy","rib-peer":"` + keyA + `"},{"feed":"adj-rib-in-post-policy","rib-peer":"` + keyAPost + `"}],` +
			`"rib-peer":"` + keyA + `","router":"127.0.0.1:62155","up":true}`
		rowB = `{"ipv6":false,"peer-as":65002,"peer-bgp-id":"1.2.3.5","peer-up-strings":null,"rib-feeds":[` +
			`{"feed":"adj-rib-in-pre-policy","rib-peer":"` + keyB + `"}],` +
			`"rib-peer":"` + keyB + `","router":"127.0.0.1:62155","up":true}`
		peers      = `[` + rowB + `,` + rowA + `]` + "\n"
		routesA    = `{"routes":[{"prefix":"2001:db8:1::/48"},{"prefix":"10.1.1.0/24"},{"prefix":"10.1.0.0/24"}],"routes-total":3}`
		routesPost = `{"routes":[{"prefix":"10.1.0.0/24"}],"routes-total":1}`
		routesB    = `{"routes":[{"prefix":"10.2.0.0/24"}],"routes-total":1}`
	)
	limit := func(key string) string { return "show rib bmp | limit peer " + key + " | json compact" }
	answers := func() map[string]string {
		return map[string]string{
			bmpPeerKeysCommand: peers, limit(keyA): routesA, limit(keyAPost): routesPost, limit(keyB): routesB,
		}
	}
	installShowRIBZe(t, answers())
	require.NoError(t, bmpPeerKeys(t.Context(), nil))

	for name, wrong := range map[string]struct{ command, answer, cause string }{
		"an object around the list": {bmpPeerKeysCommand, `{"peers":` + peers + `}`, "not a JSON list of peer rows"},
		"null":                      {bmpPeerKeysCommand, "null\n", "not a JSON list of peer rows: it is null"},
		"no peer B":                 {bmpPeerKeysCommand, strings.ReplaceAll(peers, "10.0.0.2", "10.0.0.3"), "lists no peer 10.0.0.2"},
		"no post-policy feed":       {bmpPeerKeysCommand, strings.Replace(peers, "post-policy", "loc-rib", 1), "has no feed"},
		"a feed with no key":        {bmpPeerKeysCommand, strings.Replace(peers, keyAPost, "", 1), "with no key"},
		"post-policy selects three": {limit(keyAPost), routesA, "got the prefixes"},
		"a route of another peer":   {limit(keyB), routesPost, "got the prefixes"},
		"total":                     {limit(keyA), strings.Replace(routesA, `"routes-total":3`, `"routes-total":5`, 1), "routes-total is not 3"},
	} {
		t.Run(name, func(t *testing.T) {
			changed := answers()
			changed[wrong.command] = wrong.answer
			installShowRIBZe(t, changed)
			require.ErrorContains(t, bmpPeerKeys(t.Context(), nil), wrong.cause)
		})
	}
}

// TestShowRIBChecksTakeNoArguments pins the usage refusal of the four checks.
func TestShowRIBChecksTakeNoArguments(t *testing.T) {
	for name, check := range map[string]Driver{
		"plugin/show-rib-ndjson-shape":      showRIBNDJSONShape,
		"plugin/show-rib-selected-families": showRIBSelectedEveryFamily,
		"plugin/show-rib-silent-store":      showRIBSilentStore,
		"plugin/bmp-peer-keys":              bmpPeerKeys,
	} {
		require.EqualError(t, check(t.Context(), []string{"extra"}), "usage: "+name)
	}
}
