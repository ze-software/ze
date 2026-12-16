// Design: docs/architecture/rib/unified-locrib.md -- the `| limit` keys and views every show rib producer applies
// Related: row.go -- the row the keys and views read
// Related: answer.go -- the views applied to the rows and the answers they build

package ribrows

import (
	"bytes"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/family"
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
	limits       []rowTest
	views        []rowTest
	// replace is totals or histogram, the answer-replacing view the line
	// ends with; "" when it ends with none.
	replace string
	// keys are the `| limit` keys the line named so far.
	keys []string
}

// Add reads one pipe operation of the line: only the command's own, each
// value already judged by its key's kind. A value that kind should have
// refused is still refused here rather than read as no narrowing.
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
			return opererr.New("show rib answers one of | totals and | histogram",
				"Each replaces the rows with its own answer, so the second has no rows to count",
				"ze show rib | "+name)
		}
		q.replace = name
	default:
		return opererr.New("show rib has no operation "+name,
			"show rib applies | limit, | best, | hidden, | ecmp, | totals and | histogram itself",
			"ze show rib | best")
	}
	return nil
}

// Exact answers the prefix of `| limit exact`, the one prefix a producer with
// an indexed read needs to read; invalid when the line names none.
func (q *Query) Exact() netip.Prefix {
	return q.exact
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
		return opererr.New("show rib | limit takes one key and one value",
			"Each | limit stage narrows the routes by one key",
			"ze show rib | limit protocol static")
	}
	key, value := strings.ToLower(args[0]), args[1]
	if slices.Contains(q.keys, key) {
		var fix textbuf.Buffer
		fix.Str("ze show rib | limit ").Str(key).Byte(' ').Str(value)
		return opererr.New("show rib | limit "+key+" is given twice",
			"One line narrows by one value of each key, and a route holds one value of each", fix.String())
	}
	q.keys = append(q.keys, key)
	switch key {
	case KeyProtocol:
		q.limits = append(q.limits, func(row *Core) bool { return row.Protocol == value })
	case KeyFamily:
		fam, ok := family.LookupFamily(value)
		if !ok {
			return limitValueRefusal(key, value, "ipv4/unicast")
		}
		q.limits = append(q.limits, func(row *Core) bool { return row.Family == fam })
	case KeyLongestMatch:
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return limitValueRefusal(key, value, "192.0.2.1")
		}
		q.longestMatch = addr
	case KeyCovering:
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return limitValueRefusal(key, value, "192.0.2.1")
		}
		q.limits = append(q.limits, func(row *Core) bool { return row.Prefix.Contains(addr) })
	case KeyNextHop:
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return limitValueRefusal(key, value, "192.0.2.1")
		}
		q.limits = append(q.limits, func(row *Core) bool { return netip.Addr(row.NextHop) == addr })
	case KeyExact:
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return limitValueRefusal(key, value, "10.0.0.0/24")
		}
		if prefix != prefix.Masked() {
			return limitValueRefusal(key, value, prefix.Masked().String())
		}
		q.exact = prefix
		q.limits = append(q.limits, func(row *Core) bool { return row.Prefix == prefix })
	case KeyLonger:
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return limitValueRefusal(key, value, "10.0.0.0/8")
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
	default:
		return opererr.New("show rib has no | limit key "+key,
			"show rib narrows by protocol, family, longest-match, covering, next-hop, exact, longer, prefix and table",
			"ze show rib | limit protocol static")
	}
	return nil
}

// limitValueRefusal refuses a value the key's kind accepted and this key
// cannot read: a dispatcher defect, answered as a refusal rather than as no
// narrowing.
func limitValueRefusal(key, value, example string) error {
	var fix textbuf.Buffer
	fix.Str("ze show rib | limit ").Str(key).Byte(' ').Str(example)
	return opererr.New("show rib | limit "+key+" cannot read "+value,
		"The value reached the producer in a form its key does not take", fix.String())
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
