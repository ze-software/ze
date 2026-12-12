// Design: docs/architecture/api/birdwatcher-compat.md -- the fixture follows the engine
// Related: server_test.go -- mockDispatch answers every `show bgp rib` command through this file

package lg

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/asn"
)

// The bgp-rib answers this package's tests are fed.
//
// Each answer is the shape the plugin produces, and each one names the producer
// it copies. A fixture written for what the looking glass wished the engine said
// hid two defects at once: the fake answered `show bgp rib best <family>` with
// `{"routes":[...]}`, while the plugin refused that spelling and, given the right
// one, answers under `best-path`. The best-routes table was empty on every router
// and green in every test. `test/plugin/lg-best-table.ci` drives the real plugin
// and is the check that these copies still match it.

// fakeBestPathAnswer is what `show bgp rib | best | limit family ipv4/unicast` answers:
// rows under bestPathEnvelopeKey, each one bestResult
// (internal/component/bgp/plugins/rib/rib_pipeline_best.go), its attributes
// rendered by enrichRouteMapFromEntry.
const fakeBestPathAnswer = `{"best-path":[{"family":"ipv4/unicast","prefix":"10.0.0.0/24",` +
	`"best-peer":"10.0.0.1","attributes":{"next-hop":"10.0.0.1","origin":"igp",` +
	`"as-path":[65001],"local-preference":100}}]}`

// fakeReceivedRow and fakeSentRow are one row each of what `show bgp rib`
// answers with no terminal: rows under showRowsEnvelopeKey, each one
// serializeRouteItem (internal/component/bgp/plugins/rib/rib_pipeline.go),
// naming its own peer and direction as fields and nesting its path
// attributes under `attributes`. The received row is a route 10.0.0.1 sent
// Ze; the sent row is a route Ze sent 10.0.0.1, under a prefix the received
// side does not hold, so an answer that mixes the two scopes shows.
const (
	fakeReceivedRow = `{"peer":"10.0.0.1","direction":"received",` +
		`"family":"ipv4/unicast","prefix":"10.0.0.0/24","attributes":{"next-hop":"10.0.0.1","origin":"igp",` +
		`"as-path":[65001,65002],"local-preference":100,"med":0,` +
		`"community":["65000:100","65001:200"],"large-community":["65000:0:100"]}}`
	fakeSentRow = `{"peer":"10.0.0.1","direction":"sent",` +
		`"family":"ipv4/unicast","prefix":"192.0.2.0/24","attributes":{"next-hop":"10.0.0.254","origin":"igp",` +
		`"as-path":[],"local-preference":100}}`
)

// fakeRouteRowsAnswer is the `received` scope: the rows 10.0.0.1 sent Ze.
const fakeRouteRowsAnswer = `{"routes":[` + fakeReceivedRow + `]}`

// fakeSentRowsAnswer is the `sent` scope: the rows Ze sent 10.0.0.1.
const fakeSentRowsAnswer = `{"routes":[` + fakeSentRow + `]}`

// fakeBothRowsAnswer is the default scope, `sent-received`, which
// parsePipelineOperations applies when no scope operation is given: both
// directions.
const fakeBothRowsAnswer = `{"routes":[` + fakeReceivedRow + `,` + fakeSentRow + `]}`

// The `count` terminal per scope: showPipeline answers jsonKeyCount, counting
// the rows the scope selected. The default scope counts both directions.
const (
	fakeCountAnswer         = `{"count":100}`
	fakeSentCountAnswer     = `{"count":50}`
	fakeBothCountAnswer     = `{"count":150}`
	fakeHistogramAnswer     = `{"histogram":{"ipv4/unicast":{"24":100}},"count":100}`
	fakeSentHistogramAnswer = `{"histogram":{"ipv4/unicast":{"24":50}},"count":50}`
	fakeBothHistogramAnswer = `{"histogram":{"ipv4/unicast":{"24":150}},"count":150}`
)

// fakeScopeAnswers maps the scope a command selects to its answer for each
// terminal, "" being the route rows. Scope "" is the default, sent-received.
var fakeScopeAnswers = map[string]map[string]string{
	"received":      {"": fakeRouteRowsAnswer, "count": fakeCountAnswer, "histogram": fakeHistogramAnswer},
	"sent":          {"": fakeSentRowsAnswer, "count": fakeSentCountAnswer, "histogram": fakeSentHistogramAnswer},
	"advertised":    {"": fakeSentRowsAnswer, "count": fakeSentCountAnswer, "histogram": fakeSentHistogramAnswer},
	"sent-received": {"": fakeBothRowsAnswer, "count": fakeBothCountAnswer, "histogram": fakeBothHistogramAnswer},
	"":              {"": fakeBothRowsAnswer, "count": fakeBothCountAnswer, "histogram": fakeBothHistogramAnswer},
}

// The pipe operations parsePipelineOperations and parseBestPipelineOperations
// accept (rib_pipeline.go and rib_pipeline_best.go). Stage 3 routes keyed
// filters through `| limit <key> <value>` and selects the best-path view via
// `| best`. Legacy bare filters and positional subcommands after `show bgp rib`
// are refused.
var (
	fakeRIBScopes    = map[string]bool{"advertised": true, "sent": true, "received": true, "sent-received": true, "candidates": true}
	fakeRIBFilters   = map[string]bool{"match": true, "first": true, "last": true}
	fakeRIBTerminals = map[string]bool{"count": true, "histogram": true, "graph": true}
)

// fakeRIBOperation is one pipe operation of a `show bgp rib` line: its name
// and its argument words, as the engine's partition hands them to the plugin
// (sdk.PipeOperation).
type fakeRIBOperation struct {
	name string
	args []string
}

// The selectors and filters the fake applies rather than only parses, each
// with the meaning the plugin gives it. Every other limit key is parsed and
// ignored, which a test cannot mistake for a result, because the fixed rows
// carry only one prefix per direction.
const (
	// fakeRIBBest selects the best-path view via `| best`.
	fakeRIBBest = "best"
	// fakeRIBLimit selects keyed filters via `| limit <key> <value>`.
	fakeRIBLimit = "limit"
	// fakeRIBCovering keeps the rows whose prefix contains one address, the
	// most specific first within each peer.
	fakeRIBCovering = "covering"
	// fakeRIBExact keeps the rows of exactly one prefix.
	fakeRIBExact = "exact"
	// fakeRIBPrefix keeps a row whose prefix text starts with the value
	// (prefixFilter in rib_pipeline.go).
	fakeRIBPrefix = "prefix"
	// fakeRIBPath is validated as aspathmatch.ParsePattern does and keeps the
	// rows aspathmatch.Pattern.Matches keeps (internal/core/bgp/aspathmatch).
	fakeRIBPath = "path"
)

// fakeRIBQuery is what fakeRIBPipeline read from one command.
type fakeRIBQuery struct {
	scope    string
	terminal string
	covering netip.Addr   // valid only when the command carried `limit covering`
	exact    netip.Prefix // valid only when the command carried `limit exact`
	prefixes []string     // the value of every `limit prefix` text filter
	paths    []string     // the value of every `limit path` filter
}

// selects reports whether the query keeps only some of the fixed rows.
func (q fakeRIBQuery) selects() bool {
	if q.covering.IsValid() || q.exact.IsValid() {
		return true
	}
	return len(q.prefixes) > 0 || len(q.paths) > 0
}

// fakeRIBAnswer answers one `show bgp rib ...` line as bgp-rib would.
//
// It refuses what the plugin refuses, with the plugin's error envelope: any
// positional word on the command path after `show bgp rib` (including retired
// `best`, `status`, `protocol`), legacy bare filter names outside `| limit`,
// an operation it does not know, and anything after a terminal. A fake that
// answers every spelling cannot catch a caller that sends the wrong one.
func fakeRIBAnswer(cmd string) string {
	query, best, refusal := fakeRIBRead(cmd)
	if refusal != "" {
		return `{"error":` + strconv.Quote(refusal) + `}`
	}
	scope, terminal := query.scope, query.terminal

	if query.selects() {
		if best {
			return fakeSelectedAnswer(fakeBestPathAnswer, "best-path", "", query)
		}
		return fakeSelectedAnswer(fakeScopeAnswers[scope][""], "routes", "peer", query)
	}

	if best {
		switch terminal {
		case "count":
			return fakeCountAnswer
		case "histogram":
			return fakeHistogramAnswer
		}
		return fakeBestPathAnswer
	}
	switch terminal {
	case "count", "histogram":
	default:
		// The fake has no shape of its own for `graph`, so it answers the
		// route rows, as it did before scopes were told apart.
		terminal = ""
	}
	return fakeScopeAnswers[scope][terminal]
}

// fakeRIBRead splits one `show bgp rib` line the way the engine's partition
// and the plugin's command lookup do: the command part before the first `|`
// must be exactly `show bgp rib`, and each `|` after it starts one pipe
// operation, its first word the name and the rest its argument words.
// It answers what fakeRIBPipeline reads from those operations, whether the
// line carried `| best`, or the reason the plugin refuses it. Any word on
// the command path past `show bgp rib` (such as retired `best` or `protocol`)
// is refused.
func fakeRIBRead(cmd string) (fakeRIBQuery, bool, string) {
	segments := strings.Split(cmd, "|")
	path := strings.Fields(strings.TrimPrefix(strings.TrimSpace(segments[0]), "show bgp rib"))
	if len(path) > 0 {
		return fakeRIBQuery{}, false, "show bgp rib takes its selection after a pipe, and was given the argument " + path[0]
	}

	operations := make([]fakeRIBOperation, 0, len(segments)-1)
	for _, segment := range segments[1:] {
		words := strings.Fields(segment)
		if len(words) == 0 {
			return fakeRIBQuery{}, false, "empty pipe operation"
		}
		operations = append(operations, fakeRIBOperation{name: words[0], args: words[1:]})
	}
	return fakeRIBPipeline(operations)
}

// fakeRIBAfterTerminal is the refusal of an operation, keyword, typed after
// the terminal it names, in the words afterTerminalProblem gives it
// (rib_pipeline.go). A terminal is a view that replaces the routes with its
// answer, so through the daemon the dispatcher's partition refuses such a line
// before bgp-rib is asked; the fake, which stands in for both, refuses it with
// the plugin's words, and refuses a `| best` typed there too, as the partition
// does.
func fakeRIBAfterTerminal(terminal, keyword string) string {
	return "internal fault: the RIB was handed | " + keyword + " after the terminal | " + terminal +
		", and the dispatcher hands nothing typed after a terminal"
}

// fakeRIBValue reads the one value of a value-taking operation as
// operationValue does: `match` joins its words with one space, every other
// operation takes exactly one word.
func fakeRIBValue(operation fakeRIBOperation, missing string) (string, string) {
	if len(operation.args) == 0 {
		return "", missing
	}
	if operation.name == "match" {
		return strings.Join(operation.args, " "), ""
	}
	if len(operation.args) == 1 {
		return operation.args[0], ""
	}
	return "", operation.name + " takes one value: quote a value that holds a space, as in | " +
		operation.name + ` "` + strings.Join(operation.args, " ") + `"`
}

// fakeRIBNoValue refuses an argument word on a scope, `best`, or a terminal,
// as operationTakesNoValue does.
func fakeRIBNoValue(operation fakeRIBOperation) string {
	if len(operation.args) == 0 {
		return ""
	}
	return operation.name + " takes no value, and was given " + operation.args[0]
}

// fakeRIBPipeline walks the operations the way the Stage 3 plugin parser does
// and answers the scope, the terminal it ends in, the rows it selects, and
// whether `| best` was requested, or the reason it refuses them. The best-path
// walk takes no scope operation and accepts the `reason` terminal. Keyed
// filters (`peer`, `family`, `prefix`, `exact`, `covering`, `path`, `regexp`,
// `community`, `community-list`, `as-path-list`, `protocol`) must be written
// as `| limit <key> <value>`.
func fakeRIBPipeline(operations []fakeRIBOperation) (fakeRIBQuery, bool, string) {
	best := false
	for _, operation := range operations {
		if operation.name == fakeRIBBest {
			best = true
			break
		}
	}

	var query fakeRIBQuery
	peerSelected := false
	for _, operation := range operations {
		keyword := operation.name
		if keyword == fakeRIBBest {
			if refusal := fakeRIBNoValue(operation); refusal != "" {
				return fakeRIBQuery{}, best, refusal
			}
			if query.terminal != "" {
				return fakeRIBQuery{}, best, fakeRIBAfterTerminal(query.terminal, keyword)
			}
			continue
		}
		if !best && fakeRIBScopes[keyword] {
			if refusal := fakeRIBNoValue(operation); refusal != "" {
				return fakeRIBQuery{}, best, refusal
			}
			if query.terminal != "" {
				return fakeRIBQuery{}, best, fakeRIBAfterTerminal(query.terminal, keyword)
			}
			if query.scope != "" {
				return fakeRIBQuery{}, best, "multiple route direction filters: " + query.scope + " and " + keyword
			}
			query.scope = keyword
			continue
		}
		if fakeRIBTerminals[keyword] || (best && keyword == "reason") {
			if refusal := fakeRIBNoValue(operation); refusal != "" {
				return fakeRIBQuery{}, best, refusal
			}
			if query.terminal != "" {
				return fakeRIBQuery{}, best, fakeRIBAfterTerminal(query.terminal, keyword)
			}
			query.terminal = keyword
			continue
		}
		if keyword == fakeRIBLimit {
			if query.terminal != "" {
				return fakeRIBQuery{}, best, fakeRIBAfterTerminal(query.terminal, keyword)
			}
			if refusal := fakeRIBLimitFilter(&query, operation, best, &peerSelected); refusal != "" {
				return fakeRIBQuery{}, best, refusal
			}
			continue
		}
		if !fakeRIBFilters[keyword] {
			return fakeRIBQuery{}, best, "unknown keyword: " + keyword
		}
		if query.terminal != "" {
			return fakeRIBQuery{}, best, fakeRIBAfterTerminal(query.terminal, keyword)
		}
		if _, refusal := fakeRIBValue(operation, keyword+" requires a value"); refusal != "" {
			return fakeRIBQuery{}, best, refusal
		}
	}
	if query.covering.IsValid() && query.scope != "received" {
		return fakeRIBQuery{}, best, "covering reads received routes only, not sent routes"
	}
	if query.exact.IsValid() && query.scope != "received" {
		return fakeRIBQuery{}, best, "exact reads received routes only, not sent routes"
	}
	return query, best, ""
}

// fakeRIBLimitFilter reads one keyed `| limit <key> <value>` operation into
// query, refusing duplicate selectors, covering/exact on `| best`, unknown
// keys, and invalid values.
func fakeRIBLimitFilter(query *fakeRIBQuery, operation fakeRIBOperation, best bool, peerSelected *bool) string {
	if len(operation.args) < 2 || operation.args[1] == "" {
		return "limit requires <key> <value>"
	}
	if len(operation.args) > 2 {
		return "limit takes one key and one value"
	}
	key, value := operation.args[0], operation.args[1]
	switch key {
	case "peer":
		if *peerSelected {
			return "duplicate limit peer filter"
		}
		*peerSelected = true
	case fakeRIBCovering:
		if best {
			return "covering is not available on show bgp rib | best: " +
				"it reads received routes, so use show bgp rib | received | limit covering <address>"
		}
		if query.covering.IsValid() {
			return "duplicate covering filter: one address per lookup"
		}
		addr, refusal := fakeCoveringAddress(value)
		if refusal != "" {
			return refusal
		}
		if query.exact.IsValid() {
			return fakeWalkConflictRefusal(addr, query.exact)
		}
		query.covering = addr
	case fakeRIBExact:
		if best {
			return "exact is not available on show bgp rib | best: " +
				"it reads received routes, so use show bgp rib | received | limit exact <prefix>"
		}
		if query.exact.IsValid() {
			return "duplicate exact filter: one prefix per lookup"
		}
		prefix, refusal := fakeExactPrefix(value)
		if refusal != "" {
			return refusal
		}
		if query.covering.IsValid() {
			return fakeWalkConflictRefusal(query.covering, prefix)
		}
		query.exact = prefix
	case fakeRIBPrefix:
		query.prefixes = append(query.prefixes, value)
	case fakeRIBPath:
		if refusal := fakePathPatternRefusal(value); refusal != "" {
			return refusal
		}
		query.paths = append(query.paths, value)
	case "family", "community", "regexp", "community-list", "as-path-list", "protocol":
	default:
		return "limit does not accept key " + strconv.Quote(key)
	}
	return ""
}

// fakeWalkConflictRefusal words the refusal of a command naming both covering
// and exact as walkConflictRefusal does.
func fakeWalkConflictRefusal(addr netip.Addr, prefix netip.Prefix) string {
	return "covering and exact select different routes, so one lookup takes one of them: " +
		"drop exact to list the routes containing " + addr.String() +
		", or drop covering to list the routes of " + prefix.String()
}

// fakeCoveringAddress reads a covering value as parseCoveringAddress and
// coveringValueRefusal do: one address, no mask, no zone.
func fakeCoveringAddress(value string) (netip.Addr, string) {
	addr, err := netip.ParseAddr(value)
	if err != nil {
		if prefix, prefixErr := netip.ParsePrefix(value); prefixErr == nil {
			return netip.Addr{}, "covering takes an IP address with no mask, such as " + prefix.Addr().String() +
				": " + strconv.Quote(value) + " carries a mask; for the routes of that prefix itself, use exact " +
				prefix.Masked().String()
		}
		example := "192.0.2.1"
		if strings.Contains(value, ":") {
			example = "2001:db8::1"
		}
		return netip.Addr{}, "covering takes an IP address with no mask, such as " + example + ": " +
			strconv.Quote(value) + " is not an IP address"
	}
	if addr.Zone() != "" {
		return netip.Addr{}, "covering takes an IP address with no zone, such as " + addr.WithZone("").String() +
			": " + strconv.Quote(value) + " names a zone"
	}
	return addr, ""
}

// fakeExactPrefix reads an exact value as parseExactPrefix and
// exactValueRefusal do: one prefix with its mask, no host bits set and no
// zone.
func fakeExactPrefix(value string) (netip.Prefix, string) {
	prefix, err := netip.ParsePrefix(value)
	if err != nil {
		if strings.Contains(value, "%") {
			return netip.Prefix{}, "exact takes a prefix with no zone, such as " + fakeExactZonelessExample(value) +
				": " + strconv.Quote(value) + " names a zone"
		}
		if addr, addrErr := netip.ParseAddr(value); addrErr == nil {
			return netip.Prefix{}, "exact takes a prefix with its mask, such as " +
				netip.PrefixFrom(addr, addr.BitLen()).String() + ": " + strconv.Quote(value) +
				" is an address with no mask; for the routes containing that address, use covering " + value
		}
		return netip.Prefix{}, "exact takes a prefix with its mask, such as " + fakeExactExample(value) + ": " +
			strconv.Quote(value) + " is not a prefix"
	}
	if prefix.Masked() != prefix {
		return netip.Prefix{}, "exact takes a prefix with no host bits set, such as " + prefix.Masked().String() +
			": " + strconv.Quote(value) + " sets bits past its mask"
	}
	return prefix, ""
}

// fakeExactZonelessExample is the example a zoned exact value is offered, as
// exactZonelessExample answers it: the value with its zone dropped and its
// mask kept, a zoned address's host prefix, or the generic example.
func fakeExactZonelessExample(value string) string {
	address, rest, _ := strings.Cut(value, "%")
	if _, mask, hasMask := strings.Cut(rest, "/"); hasMask {
		if prefix, err := netip.ParsePrefix(address + "/" + mask); err == nil {
			return prefix.Masked().String()
		}
		return fakeExactExample(value)
	}
	if addr, err := netip.ParseAddr(address); err == nil {
		return netip.PrefixFrom(addr, addr.BitLen()).String()
	}
	return fakeExactExample(value)
}

// fakeExactExample is the prefix an exact refusal offers when the value gives
// none, as exactExample answers it: of the IP version the value looks like.
func fakeExactExample(value string) string {
	if strings.Contains(value, ":") {
		return "2001:db8::/32"
	}
	return "10.0.0.0/8"
}

// fakePathPatternBody answers the AS numbers part of a path value, without
// its anchors, and whether a $ closed it. The engine reads the end anchor
// once, directly after the last AS number (aspathmatch.ParsePattern,
// internal/core/bgp/aspathmatch), so a $ anywhere else,
// or one that follows no digit, is the refusal.
func fakePathPatternBody(pattern string) (body string, endAnchored bool, refusal string) {
	body, endAnchored = strings.CutSuffix(strings.TrimPrefix(pattern, "^"), "$")
	if strings.Contains(body, "$") {
		return "", false, "invalid end anchor in path pattern: " + pattern
	}
	if !endAnchored {
		return body, false, ""
	}
	if body == "" {
		return "", false, "invalid end anchor in path pattern: " + pattern
	}
	if last := body[len(body)-1]; last < '0' || last > '9' {
		return "", false, "invalid end anchor in path pattern: " + pattern
	}
	return body, true, ""
}

// fakePathPatternRefusal checks a path value as aspathmatch.ParsePattern does:
// one optional leading ^, then AS numbers joined by commas, each read by
// asn.Parse, empty pieces skipped, then one optional $ directly after the
// last AS number.
func fakePathPatternRefusal(pattern string) string {
	body, _, refusal := fakePathPatternBody(pattern)
	if refusal != "" {
		return refusal
	}
	for piece := range strings.SplitSeq(body, ",") {
		piece = strings.TrimSpace(piece)
		if piece == "" {
			continue
		}
		if _, err := asn.Parse(piece); err != nil {
			return "invalid ASN in path pattern: " + piece
		}
	}
	return ""
}

// fakeMatchASPath keeps a row as aspathmatch.Pattern.Matches does: the
// pattern's AS numbers as a contiguous run anywhere in the path, at its start
// after a leading ^,
// at its end before a closing $, or as the whole path between both. A pattern
// holding no AS number keeps every row; one holding an AS number asn.Parse
// refuses, or a misplaced $, keeps none.
func fakeMatchASPath(path []uint32, pattern string) bool {
	anchored := strings.HasPrefix(pattern, "^")
	body, endAnchored, refusal := fakePathPatternBody(pattern)
	if refusal != "" {
		return false
	}
	var needles []uint32
	for piece := range strings.SplitSeq(body, ",") {
		piece = strings.TrimSpace(piece)
		if piece == "" {
			continue
		}
		number, err := asn.Parse(piece)
		if err != nil {
			return false
		}
		needles = append(needles, number)
	}
	if len(needles) == 0 {
		return true
	}
	if anchored && endAnchored {
		return slices.Equal(path, needles)
	}
	if anchored {
		return len(path) >= len(needles) && slices.Equal(path[:len(needles)], needles)
	}
	if endAnchored {
		return len(path) >= len(needles) && slices.Equal(path[len(path)-len(needles):], needles)
	}
	for start := 0; start+len(needles) <= len(path); start++ {
		if slices.Equal(path[start:start+len(needles)], needles) {
			return true
		}
	}
	return false
}

// fakeRowASPath is the AS path of one fixed row: the row's own `as-path`, or
// the one under `attributes`, where every bgp-rib row nests it.
func fakeRowASPath(row map[string]any) []uint32 {
	raw, has := row["as-path"].([]any)
	if !has {
		attributes, _ := row["attributes"].(map[string]any)
		raw, _ = attributes["as-path"].([]any)
	}
	path := make([]uint32, 0, len(raw))
	for _, hop := range raw {
		text, isNumber := hop.(json.Number)
		if !isNumber {
			panic("BUG: fixed rib row carries an AS path hop that is not a number")
		}
		number, err := strconv.ParseUint(string(text), 10, 32)
		if err != nil {
			panic("BUG: fixed rib row carries an AS path hop that is not an AS number")
		}
		path = append(path, uint32(number))
	}
	return path
}

// fakeRowSelected reports whether the query keeps one fixed row.
func fakeRowSelected(row map[string]any, query fakeRIBQuery) bool {
	text, _ := row["prefix"].(string)
	prefix, err := netip.ParsePrefix(text)
	if err != nil {
		panic("BUG: fixed rib row carries no prefix: " + text)
	}
	if query.covering.IsValid() && !prefix.Contains(query.covering) {
		return false
	}
	if query.exact.IsValid() && prefix != query.exact {
		return false
	}
	for _, pattern := range query.prefixes {
		if !strings.HasPrefix(text, pattern) {
			return false
		}
	}
	for _, pattern := range query.paths {
		if !fakeMatchASPath(fakeRowASPath(row), pattern) {
			return false
		}
	}
	return true
}

// fakeSelectedAnswer answers a query over the rows of one fixed answer: the
// rows under key the query keeps (fakeRowSelected). A covering lookup lists
// them most specific first within each value of peerField (all rows are one
// group when peerField is ""), the peers in the order they first appear;
// every other query keeps the fixed order within each peer. The `count` and
// `histogram`
// terminals count those rows, in the shapes the fixed answers above use.
func fakeSelectedAnswer(answer, key, peerField string, query fakeRIBQuery) string {
	decoder := json.NewDecoder(strings.NewReader(answer))
	decoder.UseNumber()
	var body map[string][]map[string]any
	if err := decoder.Decode(&body); err != nil {
		panic("BUG: fixed rib answer does not decode: " + err.Error())
	}

	var peers []string
	groups := map[string][]map[string]any{}
	for _, row := range body[key] {
		if !fakeRowSelected(row, query) {
			continue
		}
		peer, _ := row[peerField].(string)
		if _, seen := groups[peer]; !seen {
			peers = append(peers, peer)
		}
		groups[peer] = append(groups[peer], row)
	}

	rows := []map[string]any{}
	for _, peer := range peers {
		group := groups[peer]
		if query.covering.IsValid() {
			slices.SortStableFunc(group, func(a, b map[string]any) int {
				return fakeRowBits(b) - fakeRowBits(a)
			})
		}
		rows = append(rows, group...)
	}

	var out any
	switch query.terminal {
	case "count":
		out = map[string]any{"count": len(rows)}
	case "histogram":
		histogram := map[string]map[string]int{}
		for _, row := range rows {
			family, _ := row["family"].(string)
			if histogram[family] == nil {
				histogram[family] = map[string]int{}
			}
			histogram[family][strconv.Itoa(fakeRowBits(row))]++
		}
		out = map[string]any{"histogram": histogram, "count": len(rows)}
	default:
		out = map[string]any{key: rows}
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		panic("BUG: covering answer does not encode: " + err.Error())
	}
	return string(encoded)
}

// fakeRowBits is the prefix length of one fixed row. fakeCoveringAnswer has
// already parsed every row it passes here.
func fakeRowBits(row map[string]any) int {
	text, _ := row["prefix"].(string)
	return netip.MustParsePrefix(text).Bits()
}
