// Design: docs/architecture/api/birdwatcher-compat.md -- the fixture follows the engine
// Related: server_test.go -- mockDispatch answers every `show rib` command through this file

package lg

import (
	"cmp"
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/asn"
)

// The `show rib` answers this package's tests are fed.
//
// Each answer matches the unified D-3 `routes` envelope and `ribrows.Histogram`
// shape `bgp-rib` and `show rib`'s finisher produce
// (internal/component/bgp/plugins/rib/rib_pipeline_row.go,
// internal/core/rib/ribrows/answer.go). `test/plugin/lg-best-table.ci` and
// `test/plugin/lg-received-sent.ci` drive the real plugin and verify that
// these copies still match it.

// fakeBestPathAnswer is what
// `show rib | limit protocol bgp | limit family ipv4/unicast | best` answers:
// one flat D-3 row per member path of BGP's selection under `routes`, with
// `age: null`, `selected: true`, `attributes.peer`, `attributes.best: true`,
// and the envelope counters.
const fakeBestPathAnswer = `{"routes":[{"prefix":"10.0.0.0/24","family":"ipv4/unicast","protocol":"bgp",` +
	`"selected":true,"next-hop":"10.0.0.1","interface":null,"distance":null,"metric":null,` +
	`"age":null,"table":"default","route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,` +
	`"attributes":{"peer":"10.0.0.1","direction":"received","best":true,"origin":"igp",` +
	`"as-path":[65001],"local-preference":100}}],` +
	`"routes-total":1,"prefixes-total":1,"routes-selected":1}`

// fakeReceivedRow, fakeAdvertisedRow and fakeBMPRow are one D-3 row each of
// what `show rib | limit protocol bgp` and `show rib | limit protocol bmp`
// answer (showRow, internal/component/bgp/plugins/rib/rib_pipeline_row.go):
// the fourteen core keys at the top of the row and BGP metadata (`peer`,
// `direction`, `best`) beside path attributes under `attributes`. The received
// row is a route 10.0.0.1 sent Ze; the advertised row is a route Ze sent
// 10.0.0.1 under a distinct prefix so mixing the two scopes shows.
const (
	fakeReceivedRow = `{"prefix":"10.0.0.0/24","family":"ipv4/unicast","protocol":"bgp",` +
		`"selected":false,"next-hop":"10.0.0.1","interface":null,"distance":null,"metric":0,` +
		`"age":null,"table":"default","route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,` +
		`"attributes":{"peer":"10.0.0.1","direction":"received","best":false,"origin":"igp",` +
		`"as-path":[65001,65002],"local-preference":100,"med":0,` +
		`"community":["65000:100","65001:200"],"large-community":["65000:0:100"]}}`
	fakeAdvertisedRow = `{"prefix":"192.0.2.0/24","family":"ipv4/unicast","protocol":"bgp",` +
		`"selected":true,"next-hop":"10.0.0.254","interface":null,"distance":null,"metric":null,` +
		`"age":null,"table":"default","route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,` +
		`"attributes":{"peer":"10.0.0.1","direction":"advertised","origin":"igp",` +
		`"as-path":[],"local-preference":100}}`
	fakeBMPRow = `{"prefix":"10.0.0.0/24","family":"ipv4/unicast","protocol":"bmp",` +
		`"selected":false,"next-hop":"10.0.0.1","interface":null,"distance":null,"metric":0,` +
		`"age":null,"table":null,"route-type":null,"hidden":false,"hidden-reason":null,"ecmp-paths":null,` +
		`"attributes":{"peer":"10.0.0.1","direction":"received","origin":"igp",` +
		`"as-path":[65001,65002],"local-preference":100,"med":0,` +
		`"community":["65000:100","65001:200"],"large-community":["65000:0:100"]}}`
)

// fakeRouteRowsAnswer is the `received` view: the rows 10.0.0.1 sent Ze.
const fakeRouteRowsAnswer = `{"routes":[` + fakeReceivedRow + `],"routes-total":1,"prefixes-total":1,"routes-selected":0}`

// fakeAdvertisedRowsAnswer is the `advertised` view: the rows Ze sent 10.0.0.1.
const fakeAdvertisedRowsAnswer = `{"routes":[` + fakeAdvertisedRow + `],"routes-total":1,"prefixes-total":1,"routes-selected":1}`

// fakeBothRowsAnswer is the `sent-received` view: both directions.
const fakeBothRowsAnswer = `{"routes":[` + fakeReceivedRow + `,` + fakeAdvertisedRow + `],"routes-total":2,"prefixes-total":2,"routes-selected":1}`

// fakeBMPRowsAnswer is the BMP provider answer: injected routes (`table: null`, `selected: false`).
const fakeBMPRowsAnswer = `{"routes":[` + fakeBMPRow + `],"routes-total":1,"prefixes-total":1,"routes-selected":0}`

// fakeEmptyRowsAnswer is an empty unified `show rib` envelope.
const fakeEmptyRowsAnswer = `{"routes":[],"routes-total":0,"prefixes-total":0,"routes-selected":0}`

// The `count` and `histogram` terminals per scope. `| histogram` answers
// ribrows.Histogram rows with no top-level `count` key.
const (
	fakeCountAnswer               = `{"count":100}`
	fakeAdvertisedCountAnswer     = `{"count":50}`
	fakeBothCountAnswer           = `{"count":150}`
	fakeHistogramAnswer           = `{"histogram":[{"family":"ipv4/unicast","prefix-length":24,"prefixes":100}]}`
	fakeAdvertisedHistogramAnswer = `{"histogram":[{"family":"ipv4/unicast","prefix-length":24,"prefixes":50}]}`
	fakeBothHistogramAnswer       = `{"histogram":[{"family":"ipv4/unicast","prefix-length":24,"prefixes":150}]}`
)

// fakeScopeAnswers maps the BGP scope a command selects to its answer for each
// terminal, "" being the route rows. Scope "" defaults to `received`.
var fakeScopeAnswers = map[string]map[string]string{
	"received":      {"": fakeRouteRowsAnswer, "count": fakeCountAnswer, "histogram": fakeHistogramAnswer},
	"advertised":    {"": fakeAdvertisedRowsAnswer, "count": fakeAdvertisedCountAnswer, "histogram": fakeAdvertisedHistogramAnswer},
	"sent-received": {"": fakeBothRowsAnswer, "count": fakeBothCountAnswer, "histogram": fakeBothHistogramAnswer},
	"":              {"": fakeRouteRowsAnswer, "count": fakeCountAnswer, "histogram": fakeHistogramAnswer},
}

// The pipe operations `show rib` and its `bgp`/`bmp` providers accept.
// `| sent` is deleted and refused. Every `| limit` must precede every view
// (`received`, `advertised`, `sent-received`, `candidates`, `best`, `hidden`,
// `ecmp`) and every terminal (`count`, `histogram`, `graph`, `reason`).
var (
	fakeRIBScopes    = map[string]bool{"advertised": true, "received": true, "sent-received": true, "candidates": true}
	fakeRIBFilters   = map[string]bool{"match": true, "first": true, "last": true}
	fakeRIBTerminals = map[string]bool{"count": true, "histogram": true, "graph": true}
)

// fakeRIBOperation is one pipe operation of a `show rib` line: its name
// and its argument words, as the engine's partition hands them to the provider
// (sdk.PipeOperation).
type fakeRIBOperation struct {
	name string
	args []string
}

// The selectors and views the fake applies rather than only parses, each with
// the meaning the engine and `bgp-rib` give it.
const (
	fakeRIBBest     = "best"
	fakeRIBHidden   = "hidden"
	fakeRIBECMP     = "ecmp"
	fakeRIBLimit    = "limit"
	fakeRIBCovering = "covering"
	fakeRIBExact    = "exact"
	fakeRIBPrefix   = "prefix"
	fakeRIBPath     = "path"
)

// fakeRIBQuery is what fakeRIBPipeline read from one command.
type fakeRIBQuery struct {
	protocol string
	scope    string
	terminal string
	best     bool
	hidden   bool
	ecmp     bool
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

// fakeRIBAnswer answers one canonical `show rib | limit protocol <p> ...` line
// as the engine and `bgp-rib` would.
//
// It refuses what the engine refuses, with an error envelope: any `show bgp rib`
// line, any positional word after `show rib`, a missing or unknown protocol,
// deleted `| sent`, any `| limit` typed after a view, an unknown operation,
// and anything after a terminal. A fake that accepts deleted spellings or
// misordered pipes would hide a broken sender.
func fakeRIBAnswer(cmd string) string {
	query, refusal := fakeRIBRead(cmd)
	if refusal != "" {
		return `{"error":` + strconv.Quote(refusal) + `}`
	}

	if query.protocol == "bmp" {
		if query.best || query.hidden || query.ecmp {
			switch query.terminal {
			case "count":
				return `{"count":0}`
			case "histogram":
				return `{"histogram":[]}`
			default:
				return fakeEmptyRowsAnswer
			}
		}
		if query.selects() {
			return fakeSelectedAnswer(fakeBMPRowsAnswer, query)
		}
		switch query.terminal {
		case "count":
			return `{"count":1}`
		case "histogram":
			return `{"histogram":[{"family":"ipv4/unicast","prefix-length":24,"prefixes":1}]}`
		default:
			return fakeBMPRowsAnswer
		}
	}

	scope, terminal := query.scope, query.terminal
	if query.selects() {
		if query.best {
			return fakeSelectedAnswer(fakeBestPathAnswer, query)
		}
		return fakeSelectedAnswer(fakeScopeAnswers[scope][""], query)
	}

	if query.best {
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
		terminal = ""
	}
	return fakeScopeAnswers[scope][terminal]
}

// fakeRIBRead splits one `show rib` line the way the engine's partition does:
// the command part before the first `|` must be exactly `show rib`, and each
// `|` after it starts one pipe operation. Any other command path (including
// deleted `show bgp rib` or positional words after `show rib`) is refused.
func fakeRIBRead(cmd string) (fakeRIBQuery, string) {
	segments := strings.Split(cmd, "|")
	head := strings.TrimSpace(segments[0])
	if head != "show rib" {
		return fakeRIBQuery{}, "unknown command: " + head + " (use canonical show rib | limit protocol <bgp|bmp> ...)"
	}

	operations := make([]fakeRIBOperation, 0, len(segments)-1)
	for _, segment := range segments[1:] {
		words := strings.Fields(segment)
		if len(words) == 0 {
			return fakeRIBQuery{}, "empty pipe operation"
		}
		operations = append(operations, fakeRIBOperation{name: words[0], args: words[1:]})
	}
	return fakeRIBPipeline(operations)
}

// fakeRIBAfterTerminal is the refusal of an operation typed after a terminal.
func fakeRIBAfterTerminal(terminal, keyword string) string {
	return "internal fault: the RIB was handed | " + keyword + " after the terminal | " + terminal +
		", and the dispatcher hands nothing typed after a terminal"
}

// fakeRIBValue reads the one value of a value-taking operation.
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

// fakeRIBNoValue refuses an argument word on a view or terminal.
func fakeRIBNoValue(operation fakeRIBOperation) string {
	if len(operation.args) == 0 {
		return ""
	}
	return operation.name + " takes no value, and was given " + operation.args[0]
}

// fakeRIBPipeline walks the operations as the engine's partition and `bgp-rib`
// do. Every `| limit` must precede every view (`received`, `advertised`,
// `sent-received`, `candidates`, `best`, `hidden`, `ecmp`) and every terminal.
func fakeRIBPipeline(operations []fakeRIBOperation) (fakeRIBQuery, string) {
	var query fakeRIBQuery
	peerSelected := false
	viewSeen := false
	firstView := ""
	for _, operation := range operations {
		keyword := operation.name
		if keyword == fakeRIBBest || keyword == fakeRIBHidden || keyword == fakeRIBECMP {
			if refusal := fakeRIBNoValue(operation); refusal != "" {
				return fakeRIBQuery{}, refusal
			}
			if query.terminal != "" {
				return fakeRIBQuery{}, fakeRIBAfterTerminal(query.terminal, keyword)
			}
			if !viewSeen {
				viewSeen = true
				firstView = keyword
			}
			switch keyword {
			case fakeRIBBest:
				query.best = true
			case fakeRIBHidden:
				query.hidden = true
			case fakeRIBECMP:
				query.ecmp = true
			}
			continue
		}
		if fakeRIBScopes[keyword] {
			if refusal := fakeRIBNoValue(operation); refusal != "" {
				return fakeRIBQuery{}, refusal
			}
			if query.terminal != "" {
				return fakeRIBQuery{}, fakeRIBAfterTerminal(query.terminal, keyword)
			}
			if query.best {
				return fakeRIBQuery{}, "scope " + keyword + " cannot be combined with | best"
			}
			if query.scope != "" {
				return fakeRIBQuery{}, "multiple route direction filters: " + query.scope + " and " + keyword
			}
			if !viewSeen {
				viewSeen = true
				firstView = keyword
			}
			query.scope = keyword
			continue
		}
		if fakeRIBTerminals[keyword] || (query.best && keyword == "reason") {
			if refusal := fakeRIBNoValue(operation); refusal != "" {
				return fakeRIBQuery{}, refusal
			}
			if query.terminal != "" {
				return fakeRIBQuery{}, fakeRIBAfterTerminal(query.terminal, keyword)
			}
			query.terminal = keyword
			continue
		}
		if keyword == fakeRIBLimit {
			if query.terminal != "" {
				return fakeRIBQuery{}, fakeRIBAfterTerminal(query.terminal, keyword)
			}
			if viewSeen {
				return fakeRIBQuery{}, "| limit must precede view | " + firstView
			}
			if refusal := fakeRIBLimitFilter(&query, operation, &peerSelected); refusal != "" {
				return fakeRIBQuery{}, refusal
			}
			continue
		}
		if !fakeRIBFilters[keyword] {
			return fakeRIBQuery{}, "unknown keyword: " + keyword
		}
		if query.terminal != "" {
			return fakeRIBQuery{}, fakeRIBAfterTerminal(query.terminal, keyword)
		}
		if _, refusal := fakeRIBValue(operation, keyword+" requires a value"); refusal != "" {
			return fakeRIBQuery{}, refusal
		}
	}

	if query.protocol != "bgp" && query.protocol != "bmp" {
		return fakeRIBQuery{}, "show rib requires | limit protocol bgp or | limit protocol bmp"
	}
	if query.protocol == "bmp" {
		if query.scope != "" {
			return fakeRIBQuery{}, "scope " + query.scope + " is not available on show rib bmp"
		}
		return query, ""
	}
	if query.best && query.covering.IsValid() {
		return fakeRIBQuery{}, "covering is not available on show rib bgp | best: " +
			"it reads received routes, so use show rib bgp | limit covering <address> | received"
	}
	if query.best && query.exact.IsValid() {
		return fakeRIBQuery{}, "exact is not available on show rib bgp | best: " +
			"it reads received routes, so use show rib bgp | limit exact <prefix> | received"
	}
	effectiveScope := query.scope
	if effectiveScope == "" {
		effectiveScope = "received"
	}
	if query.covering.IsValid() && effectiveScope != "received" {
		return fakeRIBQuery{}, "covering reads received routes only, not advertised routes"
	}
	if query.exact.IsValid() && effectiveScope != "received" {
		return fakeRIBQuery{}, "exact reads received routes only, not advertised routes"
	}
	return query, ""
}

// fakeRIBLimitFilter reads one keyed `| limit <key> <value>` operation into
// query, refusing duplicate selectors, unknown keys, and invalid values.
func fakeRIBLimitFilter(query *fakeRIBQuery, operation fakeRIBOperation, peerSelected *bool) string {
	if len(operation.args) < 2 || operation.args[1] == "" {
		return "limit requires <key> <value>"
	}
	if len(operation.args) > 2 {
		return "limit takes one key and one value"
	}
	key, value := operation.args[0], operation.args[1]
	switch key {
	case "protocol":
		if query.protocol != "" {
			return "duplicate limit protocol filter"
		}
		if value != "bgp" && value != "bmp" {
			return "unknown protocol " + strconv.Quote(value)
		}
		query.protocol = value
	case "peer":
		if *peerSelected {
			return "duplicate limit peer filter"
		}
		*peerSelected = true
	case fakeRIBCovering:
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
	case "family", "community", "regexp", "community-list", "as-path-list", "longer", "next-hop", "table", "origin", "rpki", "stale":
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

// fakeExactZonelessExample is the example a zoned exact value is offered.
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
// none: of the IP version the value looks like.
func fakeExactExample(value string) string {
	if strings.Contains(value, ":") {
		return "2001:db8::/32"
	}
	return "10.0.0.0/8"
}

// fakePathPatternBody answers the AS numbers part of a path value, without
// its anchors, and whether a $ closed it.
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

// fakePathPatternRefusal checks a path value as aspathmatch.ParsePattern does.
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

// fakeMatchASPath keeps a row as aspathmatch.Pattern.Matches does.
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

// fakeRowPeer reads a row's peer from `attributes.peer` (the D-3 layout) or
// top-level `peer`.
func fakeRowPeer(row map[string]any) string {
	if attrs, ok := row["attributes"].(map[string]any); ok {
		if peer, ok := attrs["peer"].(string); ok {
			return peer
		}
	}
	peer, _ := row["peer"].(string)
	return peer
}

// fakeRowASPath is the AS path of one fixed row: under `attributes`, where
// every D-3 BGP row nests it, or top-level `as-path`.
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

// fakeSelectedAnswer answers a query over the rows of one fixed `routes`
// answer: the rows the query keeps (fakeRowSelected). A covering lookup lists
// them most specific first within each peer, the peers in the order they first
// appear; every other query keeps the fixed order within each peer. `count`
// and `histogram` answer in the shapes `bgp-rib` produces (`{"count": N}` and
// `ribrows.Histogram`).
func fakeSelectedAnswer(answer string, query fakeRIBQuery) string {
	decoder := json.NewDecoder(strings.NewReader(answer))
	decoder.UseNumber()
	var body struct {
		Routes []map[string]any `json:"routes"`
	}
	if err := decoder.Decode(&body); err != nil {
		panic("BUG: fixed rib answer does not decode: " + err.Error())
	}

	var peers []string
	groups := map[string][]map[string]any{}
	for _, row := range body.Routes {
		if !fakeRowSelected(row, query) {
			continue
		}
		peer := fakeRowPeer(row)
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
		type bucketKey struct {
			family string
			bits   int
		}
		seen := map[bucketKey]map[string]struct{}{}
		for _, row := range rows {
			fam, _ := row["family"].(string)
			pfx, _ := row["prefix"].(string)
			key := bucketKey{family: fam, bits: fakeRowBits(row)}
			if seen[key] == nil {
				seen[key] = map[string]struct{}{}
			}
			seen[key][pfx] = struct{}{}
		}
		type histRow struct {
			Family       string `json:"family"`
			PrefixLength int    `json:"prefix-length"`
			Prefixes     int    `json:"prefixes"`
		}
		hist := make([]histRow, 0, len(seen))
		for key, prefixes := range seen {
			hist = append(hist, histRow{
				Family:       key.family,
				PrefixLength: key.bits,
				Prefixes:     len(prefixes),
			})
		}
		slices.SortFunc(hist, func(a, b histRow) int {
			if c := cmp.Compare(a.Family, b.Family); c != 0 {
				return c
			}
			return cmp.Compare(a.PrefixLength, b.PrefixLength)
		})
		out = map[string]any{"histogram": hist}
	default:
		type pfxKey struct {
			family string
			prefix string
		}
		prefixes := map[pfxKey]struct{}{}
		selected := 0
		for _, row := range rows {
			fam, _ := row["family"].(string)
			pfx, _ := row["prefix"].(string)
			prefixes[pfxKey{family: fam, prefix: pfx}] = struct{}{}
			if sel, ok := row["selected"].(bool); ok && sel {
				selected++
			}
		}
		out = map[string]any{
			"routes":          rows,
			"routes-total":    len(rows),
			"prefixes-total":  len(prefixes),
			"routes-selected": selected,
		}
	}
	encoded, err := json.Marshal(out)
	if err != nil {
		panic("BUG: selected answer does not encode: " + err.Error())
	}
	return string(encoded)
}

// fakeRowBits is the prefix length of one fixed row. fakeRowSelected has
// already parsed every row it passes here.
func fakeRowBits(row map[string]any) int {
	text, _ := row["prefix"].(string)
	return netip.MustParsePrefix(text).Bits()
}

// TestLGTestDoubleRefusesDeletedSpelling proves the Looking Glass test double
// accepts canonical `show rib | limit protocol <bgp|bmp> ...` lines and refuses
// deleted spellings (`show bgp rib`, `| sent`) and `| limit` after a view.
//
// VALIDATES: spec-show-rib-12-bgp-product-senders AC-5 and D-5.
// PREVENTS: a sender left on a retired command spelling or wrong pipe order
// passing unit tests against a lenient fake.
func TestLGTestDoubleRefusesDeletedSpelling(t *testing.T) {
	dispatch := mockDispatch()

	// Canonical BGP and BMP lines succeed with unified D-3 rows.
	accepted := []struct {
		name      string
		cmd       string
		wantProto string
	}{
		{"bgp received", "show rib | limit protocol bgp | limit peer 10.0.0.1 | received", "bgp"},
		{"bgp advertised", "show rib | limit protocol bgp | limit peer 10.0.0.1 | advertised", "bgp"},
		{"bgp best", "show rib | limit protocol bgp | limit family ipv4/unicast | best", "bgp"},
		{"bmp peer", "show rib | limit protocol bmp | limit peer 192.0.2.8:12345:10.0.0.1", "bmp"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			res, err := dispatch.JSON(t.Context(), plugin.CallerIdentity{}, tc.cmd)
			defer res.TransportComplete()
			if err != nil {
				t.Fatalf("dispatch(%q) failed: %v", tc.cmd, err)
			}
			body := parseJSON(res.Output)
			if body == nil {
				t.Fatalf("dispatch(%q) returned unreadable JSON: %s", tc.cmd, res.Output)
			}
			if errMsg := getStr(body, "error"); errMsg != "" {
				t.Fatalf("dispatch(%q) refused: %s", tc.cmd, errMsg)
			}
			routes, ok := body["routes"].([]any)
			if !ok || len(routes) == 0 {
				t.Fatalf("dispatch(%q) routes = %v, want non-empty D-3 rows", tc.cmd, body["routes"])
			}
			row, _ := routes[0].(map[string]any)
			if got := getStr(row, "protocol"); got != tc.wantProto {
				t.Errorf("protocol = %q, want %q", got, tc.wantProto)
			}
		})
	}

	// Deleted `show bgp rib` spellings are refused by mockDispatch as unknown
	// commands and by fakeRIBAnswer with an error envelope.
	deletedSpellings := []string{
		"show bgp rib",
		"show bgp rib | received | limit peer 10.0.0.1",
		"show bgp rib | sent | limit peer 10.0.0.1",
		"show bgp rib | best | limit family ipv4/unicast",
		"show bgp rib | limit protocol bmp | limit peer peer1",
	}
	for _, cmd := range deletedSpellings {
		t.Run("deleted/"+cmd, func(t *testing.T) {
			if _, err := dispatch(t.Context(), plugin.CallerIdentity{}, cmd); err == nil {
				t.Errorf("mockDispatch accepted deleted spelling %q, want error", cmd)
			}
			ans := parseJSON(fakeRIBAnswer(cmd))
			if getStr(ans, "error") == "" {
				t.Errorf("fakeRIBAnswer(%q) = %v, want error envelope", cmd, ans)
			}
		})
	}

	// Deleted `| sent` scope and any `| limit` typed after a view are refused.
	refusedPipelines := []string{
		"show rib | limit protocol bgp | limit peer 10.0.0.1 | sent",
		"show rib | limit protocol bgp | received | limit peer 10.0.0.1",
		"show rib | limit protocol bgp | advertised | limit peer 10.0.0.1",
		"show rib | limit protocol bgp | best | limit family ipv4/unicast",
		"show rib | limit protocol bgp | received | limit exact 10.0.0.0/24",
		"show rib | limit protocol bgp | received | limit covering 10.0.0.1",
		"show rib | limit protocol bgp | received | limit path 65001",
	}
	for _, cmd := range refusedPipelines {
		t.Run("refused/"+cmd, func(t *testing.T) {
			res, err := dispatch.JSON(t.Context(), plugin.CallerIdentity{}, cmd)
			defer res.TransportComplete()
			if err != nil {
				return
			}
			ans := parseJSON(res.Output)
			if getStr(ans, "error") == "" {
				t.Errorf("mockDispatch(%q) = %v, want refusal error", cmd, ans)
			}
		})
	}
}
