// Design: docs/architecture/rib/unified-locrib.md -- the `| limit` keys and views every show rib producer applies
// Related: row.go -- the row the keys and views read
// Related: answer.go -- the views applied to the rows and the answers they build

package ribrows

import (
	"bytes"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// OperationLimit names the `| limit` operation, the one that carries show
// rib's keys (docs/architecture/cli/output-and-pipes.md: the path names the
// subject and stops; narrowing is a pipe).
const OperationLimit = "limit"

// The shared `| limit` keys of show rib. They are the base set the protocol
// provider registry merges a provider's keys into: a provider may not declare
// one of them again (command.ProtocolProvider).
const (
	KeyProtocol     = "protocol"
	KeyFamily       = "family"
	KeyLongestMatch = "longest-match"
	KeyCovering     = "covering"
	KeyNextHop      = "next-hop"
	KeyExact        = "exact"
	KeyLonger       = "longer"
	KeyPrefix       = "prefix"
	KeyTable        = "table"
	KeyTableID      = "table-id"
)

// The shared views of show rib, each a pipe operation that takes no argument.
// `| best`, `| hidden` and `| ecmp` narrow the rows; `| totals` and
// `| histogram` replace the answer.
const (
	ViewBest      = "best"
	ViewHidden    = "hidden"
	ViewECMP      = "ecmp"
	ViewTotals    = "totals"
	ViewHistogram = "histogram"
)

// keyExamples answers, for a show rib `| limit` key, a value the key's value
// kind accepts, and false for a key show rib does not declare. Each refusal
// below that names a key fixes the line with it, so the fix types the key the
// operator typed, with a value that key takes. The example belongs to the
// key's value kind, declared where the system RIB declares the key
// (sysrib showRIBPipeDecls) and read from the command registry; this core
// leaf cannot import that registry, so the system RIB hands the lookup in
// from init() (RegisterKeyExamples) rather than this package keeping a
// second copy of the examples. Written once during init and read-only after,
// so safe for concurrent use.
var keyExamples func(key string) (string, bool)

// RegisterKeyExamples installs the lookup of show rib's `| limit` key
// examples. MUST be called once, from the init() of the package that declares
// the keys' value kinds; a nil lookup or a second call is a Ze defect and
// panics.
func RegisterKeyExamples(examples func(key string) (string, bool)) {
	if examples == nil {
		panic("BUG: ribrows.RegisterKeyExamples: nil lookup")
	}
	if keyExamples != nil {
		panic("BUG: ribrows.RegisterKeyExamples: registered twice")
	}
	keyExamples = examples
}

// rowTest keeps a row when it answers true.
type rowTest func(row *Core) bool

// Query is a show rib line's own pipe operations, read once by Add. The
// `| limit` keys narrow the producer's read before any view runs (the
// 2026-12-12 row of docs/architecture/api/commands.md: `| limit` is
// pre-processing), the narrowing views then keep the rows they name, and an
// answer-replacing view ends the answer. The zero Query keeps every row.
// NOT safe for concurrent use: the `| limit prefix` test reuses one buffer.
type Query struct {
	// exact is the prefix of `| limit exact`; invalid when the line names
	// none.
	exact netip.Prefix
	// longestMatch is the address of `| limit longest-match`; invalid when
	// the line names none.
	longestMatch netip.Addr
	// tableID is the number of `| limit table-id`; 0 when the line names none.
	tableID uint32

	limits []rowTest
	views  []rowTest
	// replace is totals or histogram, the answer-replacing view the line
	// ends with; "" when it ends with none.
	replace string
	// keys are the `| limit` keys the line named so far.
	keys []string
}

// Add reads one pipe operation of the line: only the command's own, each
// value already judged by its key's kind and written in that kind's canonical
// spelling. A value that kind refuses is not judged again: where a key must
// parse the value it meets one only through a line that skipped the
// dispatcher, and that guard says so (unjudgedValue) rather than reading it
// as no narrowing. The dispatcher's partition hands the command only the
// operations it declares, and one view that replaces the answer at most, so
// an operation show rib does not declare and a second answer-replacing view
// are guards too (whyUnjudged).
func (q *Query) Add(name string, args []string) error {
	name = strings.ToLower(name)
	switch name {
	case OperationLimit:
		return q.addLimit(args)
	case ViewBest:
		q.views = append(q.views, func(row *Core) bool { return row.Selected })
	case ViewHidden:
		q.views = append(q.views, func(row *Core) bool { return row.Hidden })
	case ViewECMP:
		q.views = append(q.views, func(row *Core) bool { return row.Selected && row.ECMPPaths != 0 })
	case ViewTotals, ViewHistogram:
		if q.replace != "" {
			// A guard: both views are declared ReplacesAnswer
			// (sysrib showRIBPipeDecls), and the dispatcher's partition
			// refuses a second such view before any producer reads the line,
			// with the same fix, the line ending in the view typed last.
			return opererr.New("show rib answers one of | totals and | histogram",
				"Each replaces the rows with its own answer, so the second has no rows to count; "+whyUnjudged,
				"ze show rib | "+name)
		}
		q.replace = name
	default:
		// A guard: the dispatcher's partition hands show rib only the
		// operations it declares, and refuses an operation that is neither
		// declared nor generic.
		return opererr.New("show rib has no operation "+name,
			"show rib applies | limit, | best, | hidden, | ecmp, | totals and | histogram itself; "+whyUnjudged,
			"ze show rib | best")
	}
	return nil
}

// Exact answers the prefix of `| limit exact`, the one prefix a producer with
// an indexed read needs to read; invalid when the line names none.
func (q *Query) Exact() netip.Prefix {
	return q.exact
}

// TableID answers the number of `| limit table-id`, the one table a producer
// that reads by table needs to read; 0 when the line names none.
func (q *Query) TableID() uint32 {
	return q.tableID
}

// Keeps reports whether the row passes every `| limit` key of the line but
// longest-match, which is taken over every kept row (Narrow). A producer asks
// it as it builds each row, so a row the line excludes is never kept.
func (q *Query) Keeps(row *Core) bool {
	return rowPasses(q.limits, row)
}

// addLimit reads one `| limit <key> <value>` stage. One line names each key
// once: two values of one key would select nothing, never more.
func (q *Query) addLimit(args []string) error {
	if len(args) != 2 {
		// A guard: the dispatcher's partition refuses a `| limit` with no
		// key, a key typed with no value, and extra words. The fix types the
		// key the operator typed, when there is one, so `| limit exact` is
		// shown `| limit exact <prefix>`, never a line asking another
		// question.
		typed := KeyProtocol
		if len(args) > 0 {
			typed = strings.ToLower(args[0])
		}
		return opererr.New("show rib | limit takes one key and one value",
			"Each | limit stage narrows the routes by one key; "+whyUnjudged, limitFix(typed))
	}
	key, value := strings.ToLower(args[0]), args[1]
	if slices.Contains(q.keys, key) {
		return opererr.New("show rib | limit "+key+" is given twice",
			"One line narrows by one value of each key, and a route holds one value of each", limitLine(key, value))
	}
	q.keys = append(q.keys, key)
	switch key {
	case KeyProtocol:
		q.limits = append(q.limits, func(row *Core) bool { return row.Protocol == value })
	case KeyFamily:
		// The value is the address-family kind's canonical name, judged by
		// the dispatcher against the daemon's family registry, which also
		// holds the families plugins declare at Stage 1. A forked producer's
		// own registry holds only the families its init() registered, so the
		// value is not looked up again here: the row's family is written in
		// its canonical spelling, the one the answer's JSON carries
		// (family.Family.AppendTo), and compared with the judged name. A
		// family this process does not hold narrows to no rows, the truthful
		// answer, never a refusal of a value the dispatcher accepted.
		// Every registered name is `<afi>/<safi>`, both parts named
		// (family.RegisterFamilyBatch, and the Stage 1 declaration), so a
		// value of another shape, such as the shorthand `ipv4` the kind
		// refuses, reached the query unjudged; it is caught by its shape
		// alone, with no registry read.
		afiName, safiName, paired := strings.Cut(value, "/")
		if !paired {
			return unjudgedValue(key, value, limitFix(key))
		}
		if afiName == "" {
			return unjudgedValue(key, value, limitFix(key))
		}
		if safiName == "" {
			return unjudgedValue(key, value, limitFix(key))
		}
		judged := []byte(value)
		// The row's family is written into one reused buffer, the line being
		// read by one goroutine.
		var spelled []byte
		q.limits = append(q.limits, func(row *Core) bool {
			spelled = row.Family.AppendTo(spelled[:0])
			return bytes.Equal(spelled, judged)
		})
	case KeyLongestMatch:
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return unjudgedValue(key, value, limitFix(key))
		}
		q.longestMatch = addr
	case KeyCovering:
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return unjudgedValue(key, value, limitFix(key))
		}
		q.limits = append(q.limits, func(row *Core) bool { return row.Prefix.Contains(addr) })
	case KeyNextHop:
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return unjudgedValue(key, value, limitFix(key))
		}
		q.limits = append(q.limits, func(row *Core) bool { return netip.Addr(row.NextHop) == addr })
	case KeyExact:
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return unjudgedValue(key, value, limitFix(key))
		}
		if prefix != prefix.Masked() {
			// The operator's own prefix with its host bits cleared is the
			// line they meant, closer than the kind's example.
			return unjudgedValue(key, value, limitLine(key, prefix.Masked().String()))
		}
		q.exact = prefix
		q.limits = append(q.limits, func(row *Core) bool { return row.Prefix == prefix })
	case KeyLonger:
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return unjudgedValue(key, value, limitFix(key))
		}
		prefix = prefix.Masked()
		// The prefix itself is contained in it, so it is listed too.
		q.limits = append(q.limits, func(row *Core) bool {
			return row.Prefix.Bits() >= prefix.Bits() && prefix.Contains(row.Prefix.Addr())
		})
	case KeyPrefix:
		pattern := []byte(value)
		// The row's prefix is written into one reused buffer, the line being
		// read by one goroutine.
		var text []byte
		q.limits = append(q.limits, func(row *Core) bool {
			text = row.Prefix.AppendTo(text[:0])
			return bytes.HasPrefix(text, pattern)
		})
	case KeyTable:
		q.limits = append(q.limits, func(row *Core) bool { return string(row.Table) == value })
	case KeyTableID:
		id, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return unjudgedValue(key, value, limitFix(key))
		}
		// No table has the number 0, which is what a row in no table answers.
		if id == 0 {
			return unjudgedValue(key, value, limitFix(key))
		}
		table := uint32(id)
		q.tableID = table
		q.limits = append(q.limits, func(row *Core) bool { return tableIDOf(row) == table })
	default:
		// A guard: the dispatcher's partition refuses a key show rib does
		// not declare.
		return opererr.New("show rib has no | limit key "+key,
			"show rib narrows by protocol, family, longest-match, covering, next-hop, exact, longer, prefix, table and table-id; "+whyUnjudged,
			limitFix(KeyProtocol))
	}
	return nil
}

// whyUnjudged ends the why of every guard below: what the guard met is
// refused by the dispatcher before a producer reads the line, so meeting it
// here means the line skipped that judgment.
const whyUnjudged = "the dispatcher refuses it before show rib reads the line, so its reaching show rib is a defect in Ze"

// unjudgedValue is the guard of a value the key's value kind refuses, which
// the dispatcher judges with the same parse before any producer runs
// (the 2026-12-13 row of docs/architecture/api/commands.md forbids a second
// operator refusal of the value beside the key's type). Only a line that
// skipped the dispatcher reaches it, and it says so rather than reading the
// value as no narrowing. fix is the line that corrects the value.
func unjudgedValue(key, value, fix string) error {
	var problem textbuf.Buffer
	problem.Str("show rib | limit ").Str(key).Str(" was handed ").Str(value).Str(", which its value kind refuses")
	var why textbuf.Buffer
	why.Str("Every | limit value is judged by its key's value kind, and ").Str(whyUnjudged)
	return opererr.New(problem.String(), why.String(), fix)
}

// limitFix answers the line that fixes a refused `| limit` stage typed with
// key: the key with an example value its kind accepts (keyExamples). A key
// show rib does not declare is fixed with the protocol key instead, so the
// fix never names a key the command refuses.
func limitFix(key string) string {
	example, declared := keyExample(key)
	if !declared {
		key = KeyProtocol
		example, declared = keyExample(key)
	}
	// With no lookup registered (a binary without the system RIB, which
	// declares the keys) no key has a value to show, and bare show rib is the
	// line that still runs.
	if !declared {
		return "ze show rib"
	}
	return limitLine(key, example)
}

// keyExample answers the example of key through the registered lookup, and
// false when none is registered.
func keyExample(key string) (string, bool) {
	if keyExamples == nil {
		return "", false
	}
	return keyExamples(key)
}

// limitLine answers the line `ze show rib | limit <key> <value>`.
func limitLine(key, value string) string {
	var line textbuf.Buffer
	line.Str("ze show rib | limit ").Str(key).Byte(' ').Str(value)
	return line.String()
}

// rowPasses reports whether every test keeps the row.
func rowPasses(tests []rowTest, row *Core) bool {
	for _, test := range tests {
		if !test(row) {
			return false
		}
	}
	return true
}
