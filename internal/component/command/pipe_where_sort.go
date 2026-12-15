// Design: docs/architecture/api/commands.md — CLI pipe operators
// Detail: docs/architecture/cli/output-and-pipes.md — where, exclude, and sort operators
// Related: pipe.go — the pipe operator framework that parses and runs them
// Related: pipe_columns.go — column selection and exclusion sharing nested field lookup
//
// pipe_where_sort.go implements field-aware row filtering (`| where`), negated
// row search (`| exclude`), stable row sorting (`| sort`), and the shared
// nested dot-path lookup and exact numeric/duration comparator they rely on.

package command

import (
	"cmp"
	"encoding/json"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	whereRegexLenMax     = 256
	maxDotPathSegments   = 32
	whereFieldAttributes = "attributes"
	sortDirAsc           = "asc"
	sortDirDesc          = "desc"
	bigFloatExactPrec    = 128
)

// whereOp identifies one comparison operator accepted by `| where`.
type whereOp uint8

const (
	whereOpUnspecified whereOp = iota
	whereOpEq
	whereOpNe
	whereOpRegex
	whereOpGt
	whereOpLt
	whereOpGe
	whereOpLe
)

// whereExpr is one validated `| where <field> <op> <value>` predicate.
type whereExpr struct {
	field string
	op    whereOp
	value string
	re    *regexp.Regexp
}

// sortSpec is one validated `| sort <field> [asc|desc]` specification.
type sortSpec struct {
	field string
	desc  bool
}

// numKind classifies an exact parsed numeric value without losing 64-bit
// integer precision.
type numKind uint8

const (
	numInvalid numKind = iota
	numInt64
	numUint64
	numFloat64
)

// pipeNumber holds a parsed number with full 64-bit integer fidelity.
type pipeNumber struct {
	kind numKind
	i    int64
	u    uint64
	f    float64
}

// validateDotPath checks that path is a non-empty dot-separated field path
// with at most maxDotPathSegments segments and no empty leading, trailing, or
// consecutive segments.
func validateDotPath(path string) ([]string, string) {
	if path == "" {
		return nil, "field path cannot be empty"
	}
	segments := strings.Split(path, ".")
	if len(segments) > maxDotPathSegments {
		var tb textbuf.Buffer
		return nil, tb.Str("field path exceeds the ").Int(int64(maxDotPathSegments)).Str("-segment limit").String()
	}
	if slices.Contains(segments, "") {
		return nil, "field path must not contain empty segments (leading, trailing, or consecutive dots)"
	}
	return segments, ""
}

// lookupFieldValue resolves a field name or dot-separated path against a JSON
// object. Top-level keys match exactly first, then case-insensitively. When a
// single-segment name is absent at the top level and the object holds a nested
// "attributes" map (the uniform BGP route payload shape), lookupFieldValue
// checks inside "attributes" as a fallback.
func lookupFieldValue(obj map[string]any, field string) (any, bool) {
	if obj == nil {
		return nil, false
	}
	if val, ok := obj[field]; ok {
		return val, true
	}
	if !strings.Contains(field, ".") {
		if val, ok := lookupMapKeyFold(obj, field); ok {
			return val, true
		}
		attrs, isMap := obj[whereFieldAttributes].(map[string]any)
		if !isMap {
			return nil, false
		}
		if val, ok := attrs[field]; ok {
			return val, true
		}
		return lookupMapKeyFold(attrs, field)
	}
	segments, errMsg := validateDotPath(field)
	if errMsg != "" {
		return nil, false
	}
	var current any = obj
	for _, seg := range segments {
		switch node := current.(type) {
		case map[string]any:
			val, ok := node[seg]
			if !ok {
				val, ok = lookupMapKeyFold(node, seg)
			}
			if !ok {
				return nil, false
			}
			current = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				return nil, false
			}
			if idx < 0 {
				return nil, false
			}
			if idx >= len(node) {
				return nil, false
			}
			current = node[idx]
		default:
			return nil, false
		}
	}
	return current, true
}

func lookupMapKeyFold(m map[string]any, key string) (any, bool) {
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

// opArgWords returns the decoded argument words of op without re-splitting
// quoted values when op was produced by scanChain. For programmatically built
// ops without words, it splits op.arg with quote-aware tokenization.
func opArgWords(op pipeOp) ([]string, string) {
	if len(op.words) > 0 {
		if len(op.words) == 1 {
			return nil, ""
		}
		return op.words[1:], ""
	}
	trimmed := strings.TrimSpace(op.arg)
	if trimmed == "" {
		return nil, ""
	}
	return splitPipeArgWords(trimmed)
}

func splitPipeArgWords(arg string) ([]string, string) {
	var words []string
	var cur textbuf.Buffer
	inWord := false
	var quote byte
	quoteAt := -1
	for i := 0; i < len(arg); i++ {
		ch := arg[i]
		if quote != 0 {
			if quote == '"' && ch == '\\' && i+1 < len(arg) {
				i++
				cur.Byte(arg[i])
				continue
			}
			if ch == quote {
				quote = 0
				quoteAt = -1
				continue
			}
			cur.Byte(ch)
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
			quoteAt = i
			inWord = true
		case ' ', '\t', '\r', '\n':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.Byte(ch)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, unfinishedQuote(arg, quoteAt).Error()
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, ""
}

// containsClosureSyntax reports whether token carries forbidden Nushell
// closure or `$it` expression syntax.
func containsClosureSyntax(token string) bool {
	if strings.HasPrefix(token, "$") {
		return true
	}
	if strings.ContainsAny(token, "{}") {
		return true
	}
	return false
}

// parseWhere validates and parses a `| where <field> <op> <value>` operation.
func parseWhere(op pipeOp) (whereExpr, string) {
	args, scanMsg := opArgWords(op)
	if scanMsg != "" {
		return whereExpr{}, scanMsg
	}
	if slices.ContainsFunc(args, containsClosureSyntax) {
		return whereExpr{}, opererr.New(
			"where does not support $it or closure syntax",
			"Ze pipes use flat field comparisons without closure expressions",
			"| where <field> <op> <value>",
		).Error()
	}

	var field, opToken, value string
	switch len(args) {
	case 0:
		return whereExpr{}, opererr.New(
			"where requires a field, operator, and value",
			"No comparison predicate was provided after | where",
			"| where <field> <op> <value>",
		).Error()
	case 1:
		var splitOK bool
		field, opToken, value, splitOK = splitCompactWhere(args[0])
		if !splitOK {
			return whereExpr{}, opererr.New(
				"where requires <field> <op> <value>",
				"Supported operators are =, ==, !=, ~, >, <, >=, and <=",
				"| where <field> == <value>",
			).Error()
		}
	case 3:
		field, opToken, value = args[0], args[1], args[2]
	case 2:
		return whereExpr{}, opererr.New(
			"where requires <field> <op> <value>",
			"Got 2 words; supported operators are =, ==, !=, ~, >, <, >=, and <=",
			"| where <field> == <value>",
		).Error()
	default:
		return whereExpr{}, opererr.New(
			"where accepts <field> <op> <value> and got extra words",
			"Quote any value that contains spaces",
			`| where <field> == "value with spaces"`,
		).Error()
	}

	if _, pathErr := validateDotPath(field); pathErr != "" {
		return whereExpr{}, opererr.New(
			"invalid where field: "+pathErr,
			"where requires a valid field name or dot-separated path",
			"| where <field> == <value>",
		).Error()
	}
	if strings.ContainsAny(field, "=!~<>") {
		return whereExpr{}, opererr.New(
			"invalid where field name",
			"A field name cannot contain comparison operator characters",
			"| where <field> == <value>",
		).Error()
	}

	parsedOp, ok := parseWhereOpToken(opToken)
	if !ok {
		var problem textbuf.Buffer
		problem.Str("where does not recognize operator ").Quoted(opToken)
		return whereExpr{}, opererr.New(
			problem.String(),
			"Supported operators are =, ==, !=, ~, >, <, >=, and <=",
			"| where <field> == <value>",
		).Error()
	}

	expr := whereExpr{field: field, op: parsedOp, value: value}
	if parsedOp == whereOpRegex {
		if len(value) > whereRegexLenMax {
			var problem textbuf.Buffer
			problem.Str("where ~ pattern is too long (").Int(int64(len(value))).
				Str(" bytes, max ").Int(whereRegexLenMax).Str(" bytes)")
			return whereExpr{}, opererr.New(
				problem.String(),
				"Regular expressions in | where ~ are capped at 256 bytes",
				"| where <field> ~ <shorter-pattern>",
			).Error()
		}
		if _, err := regexp.Compile(value); err != nil {
			var problem textbuf.Buffer
			problem.Str("invalid regular expression in where ~: ").Err(err)
			return whereExpr{}, opererr.New(
				problem.String(),
				"where ~ uses Go RE2 regular expression syntax",
				"| where <field> ~ <valid-pattern>",
			).Error()
		}
		var wrapped textbuf.Buffer
		wrapped.Str("(?i:").Str(value).Byte(')')
		re, err := regexp.Compile(wrapped.String())
		if err != nil {
			var problem textbuf.Buffer
			problem.Str("invalid regular expression in where ~: ").Err(err)
			return whereExpr{}, opererr.New(
				problem.String(),
				"where ~ uses Go RE2 regular expression syntax",
				"| where <field> ~ <valid-pattern>",
			).Error()
		}
		expr.re = re
	}
	return expr, ""
}

// splitCompactWhere splits a single-token comparison such as `state==up` or
// `remote-as>=65000` into field, operator, and value.
func splitCompactWhere(token string) (field, opToken, value string, ok bool) {
	for i := range len(token) {
		ch := token[i]
		if ch != '=' && ch != '!' && ch != '~' && ch != '>' && ch != '<' {
			continue
		}
		if i == 0 {
			return "", "", "", false
		}
		field = token[:i]
		rest := token[i:]
		switch {
		case strings.HasPrefix(rest, "=="),
			strings.HasPrefix(rest, "!="),
			strings.HasPrefix(rest, ">="),
			strings.HasPrefix(rest, "<="):
			opToken = rest[:2]
			value = rest[2:]
		case ch == '!':
			return "", "", "", false
		default:
			opToken = rest[:1]
			value = rest[1:]
		}
		if value == "" {
			return "", "", "", false
		}
		return field, opToken, value, true
	}
	return "", "", "", false
}

func parseWhereOpToken(tok string) (whereOp, bool) {
	switch tok {
	case "=", "==":
		return whereOpEq, true
	case "!=":
		return whereOpNe, true
	case "~":
		return whereOpRegex, true
	case ">":
		return whereOpGt, true
	case "<":
		return whereOpLt, true
	case ">=":
		return whereOpGe, true
	case "<=":
		return whereOpLe, true
	default:
		return whereOpUnspecified, false
	}
}

// validateWhereOp validates a `| where` operation at parse/validation time.
func validateWhereOp(op pipeOp) string {
	_, msg := parseWhere(op)
	return msg
}

// evalWhereRow evaluates expr against a single decoded row object. Rows where
// the target field is absent or JSON null never match.
func evalWhereRow(row any, expr whereExpr) bool {
	obj, isMap := row.(map[string]any)
	if !isMap {
		return false
	}
	val, found := lookupFieldValue(obj, expr.field)
	if !found {
		return false
	}
	if val == nil {
		return false
	}
	switch expr.op {
	case whereOpEq:
		return comparePipeValues(val, expr.value) == 0
	case whereOpNe:
		return comparePipeValues(val, expr.value) != 0
	case whereOpRegex:
		return expr.re.MatchString(pipeValueString(val))
	case whereOpGt:
		return comparePipeValues(val, expr.value) > 0
	case whereOpLt:
		return comparePipeValues(val, expr.value) < 0
	case whereOpGe:
		return comparePipeValues(val, expr.value) >= 0
	case whereOpLe:
		return comparePipeValues(val, expr.value) <= 0
	case whereOpUnspecified:
		panic("BUG: unspecified where operator")
	default:
		panic("BUG: unknown where operator")
	}
}

// applyWhere filters rows in input keeping only those matching op.
func applyWhere(input string, op pipeOp) (string, string) {
	expr, msg := parseWhere(op)
	if msg != "" {
		return "", msg
	}
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return "", opererr.New(
			"where requires structured JSON rows",
			"The input is not valid JSON",
			"| where <field> == <value> | text",
		).Error()
	}
	rows, keys, key, ok := rowsInKeyed(data)
	if !ok {
		return "", rowOperatorRefusal(pipeNameWhere, op.arg, data)
	}
	keep := make([]int, 0, len(rows))
	for i, row := range rows {
		if evalWhereRow(row, expr) {
			keep = append(keep, i)
		}
	}
	out, marshalErr := marshalPipeJSON(selectRows(data, key, keys, rows, keep))
	if marshalErr != nil {
		return input, ""
	}
	return string(out), ""
}

// applyEventWhere applies `| where` to a single stream event.
func applyEventWhere(event string, op pipeOp) (kept string, remains bool, errMsg string) {
	expr, msg := parseWhere(op)
	if msg != "" {
		return "", false, msg
	}
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(event)), &data); err != nil {
		return "", false, ""
	}
	if evalWhereRow(data, expr) {
		return event, true, ""
	}
	return "", false, ""
}

// applyExcludeShown drops the rows holding pattern, case-insensitively, reading
// each row as it is rendered through
// cells, the exact negation of applyMatchShown.
func applyExcludeShown(input, pattern string, cells []TableCell) (string, string) {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return applyExcludeLines(input, pattern), ""
	}
	rows, keys, key, ok := rowsInKeyed(data)
	if !ok {
		return "", rowOperatorRefusal(pipeNameExclude, pattern, data)
	}
	lower := strings.ToLower(pattern)
	keyed := keys != nil
	keep := make([]int, 0, len(rows))
	for i, row := range rows {
		identity := ""
		if keyed {
			identity = keys[i]
		}
		if !rowShowsText(identity, keyed, row, lower, cells) {
			keep = append(keep, i)
		}
	}
	out, marshalErr := marshalPipeJSON(selectRows(data, key, keys, rows, keep))
	if marshalErr != nil {
		return input, ""
	}
	return string(out), ""
}

// applyEventExclude is exclude over one event of a stream: the exact negation
// of applyEventMatch.
func applyEventExclude(event, pattern string) (kept string, remains bool) {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(event)), &data); err != nil {
		lines := applyExcludeLines(event, pattern)
		return lines, lines != ""
	}
	if !rowHoldsText("", false, data, strings.ToLower(pattern)) {
		return event, true
	}
	return "", false
}

// applyExcludeLines keeps rendered lines that do not hold pattern
// (case-insensitively).
func applyExcludeLines(input, pattern string) string {
	lower := strings.ToLower(pattern)
	trimmed := strings.TrimSuffix(input, "\n")
	if trimmed == "" {
		return ""
	}
	var b textbuf.Buffer
	for line := range strings.SplitSeq(trimmed, "\n") {
		if !strings.Contains(strings.ToLower(line), lower) {
			b.Str(line).Byte('\n')
		}
	}
	return b.String()
}

// parseSort validates and parses a `| sort <field> [asc|desc]` operation.
func parseSort(op pipeOp) (sortSpec, string) {
	args, scanMsg := opArgWords(op)
	if scanMsg != "" {
		return sortSpec{}, scanMsg
	}
	if len(args) == 0 {
		return sortSpec{}, opererr.New(
			"sort requires a field name",
			"No field name was provided after | sort",
			"| sort <field> [asc|desc]",
		).Error()
	}
	if len(args) > 2 {
		return sortSpec{}, opererr.New(
			"sort accepts <field> [asc|desc] and got extra words",
			"Provide one field name and an optional direction (asc or desc)",
			"| sort <field> desc",
		).Error()
	}
	field := args[0]
	if _, pathErr := validateDotPath(field); pathErr != "" {
		return sortSpec{}, opererr.New(
			"invalid sort field: "+pathErr,
			"sort requires a valid field name or dot-separated path",
			"| sort <field> [asc|desc]",
		).Error()
	}
	spec := sortSpec{field: field}
	if len(args) == 2 {
		dir := strings.ToLower(args[1])
		switch dir {
		case sortDirAsc:
			spec.desc = false
		case sortDirDesc:
			spec.desc = true
		default:
			var problem textbuf.Buffer
			problem.Str("sort direction must be asc or desc, got ").Quoted(args[1])
			return sortSpec{}, opererr.New(
				problem.String(),
				"Only asc and desc are valid sort directions",
				"| sort "+field+" desc",
			).Error()
		}
	}
	return spec, ""
}

// validateSortOp validates a `| sort` operation at parse/validation time.
func validateSortOp(op pipeOp) string {
	_, msg := parseSort(op)
	return msg
}

// applySort performs a deterministic stable sort over rows by spec.field.
// Rows where the field is missing or null are placed consistently at the end
// in both ascending and descending order.
func applySort(input string, op pipeOp) (string, string) {
	spec, msg := parseSort(op)
	if msg != "" {
		return "", msg
	}
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return "", opererr.New(
			"sort requires structured JSON rows",
			"The input is not valid JSON",
			"| sort <field> | text",
		).Error()
	}
	rows, keys, key, ok := rowsInKeyed(data)
	if !ok {
		return "", rowOperatorRefusal(pipeNameSort, op.arg, data)
	}
	order := make([]int, len(rows))
	for i := range rows {
		order[i] = i
	}
	slices.SortStableFunc(order, func(aIdx, bIdx int) int {
		va, okA := sortRowValue(rows[aIdx], spec.field)
		vb, okB := sortRowValue(rows[bIdx], spec.field)
		if !okA && !okB {
			return 0
		}
		if !okA {
			return 1
		}
		if !okB {
			return -1
		}
		c := comparePipeValues(va, vb)
		if spec.desc {
			return -c
		}
		return c
	})
	out, marshalErr := marshalPipeJSON(selectRows(data, key, keys, rows, order))
	if marshalErr != nil {
		return input, ""
	}
	return string(out), ""
}

func sortRowValue(row any, field string) (any, bool) {
	obj, isMap := row.(map[string]any)
	if !isMap {
		return nil, false
	}
	val, found := lookupFieldValue(obj, field)
	if !found {
		return nil, false
	}
	if val == nil {
		return nil, false
	}
	return val, true
}

// comparePipeValues compares two JSON or CLI values using numeric ordering when
// both parse as numbers, duration ordering when both parse as durations, and
// lexicographical string ordering otherwise.
func comparePipeValues(a, b any) int {
	if na, okA := parsePipeNumber(a); okA {
		if nb, okB := parsePipeNumber(b); okB {
			return comparePipeNumbers(na, nb)
		}
	}
	if da, okA := parsePipeDurationValue(a); okA {
		if db, okB := parsePipeDurationValue(b); okB {
			return cmp.Compare(da, db)
		}
	}
	return strings.Compare(pipeValueString(a), pipeValueString(b))
}

func parsePipeDurationValue(v any) (time.Duration, bool) {
	s, ok := v.(string)
	if !ok {
		return 0, false
	}
	return parsePipeDuration(s)
}

// parsePipeDuration parses Go durations (`30s`, `5m`, `2h10m`, `100ms`, `5us`,
// `5µs`, `10ns`), extended day/week durations (`2d3h`, `1w2d`), and Ze uptime
// strings (`4d 02:15:00`, `02:15:00`). Plain numbers without a unit are rejected.
func parsePipeDuration(raw string) (time.Duration, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	neg := false
	switch s[0] {
	case '-':
		neg = true
		s = s[1:]
	case '+':
		s = s[1:]
	}
	if s == "" {
		return 0, false
	}

	// Fast path for colon-separated uptime forms: `[Nd ]HH:MM:SS`.
	if strings.Contains(s, ":") {
		d, ok := parseClockDuration(s)
		if !ok {
			return 0, false
		}
		if neg {
			return -d, true
		}
		return d, true
	}

	var total float64
	consumed := 0
	i := 0
	for i < len(s) {
		for i < len(s) && s[i] == ' ' {
			i++
		}
		if i >= len(s) {
			break
		}
		numStart := i
		hasDigit := false
		hasDot := false
		for i < len(s) {
			ch := s[i]
			if ch >= '0' && ch <= '9' {
				hasDigit = true
				i++
				continue
			}
			if ch == '.' && !hasDot {
				hasDot = true
				i++
				continue
			}
			break
		}
		if !hasDigit {
			return 0, false
		}
		mag, err := strconv.ParseFloat(s[numStart:i], 64)
		if err != nil {
			return 0, false
		}

		unitStart := i
		for i < len(s) {
			ch := s[i]
			if ch >= '0' && ch <= '9' {
				break
			}
			if ch == '.' {
				break
			}
			if ch == ' ' {
				break
			}
			i++
		}
		unit := s[unitStart:i]
		scale, ok := durationUnitScale(unit)
		if !ok {
			return 0, false
		}
		total += mag * float64(scale)
		if math.IsInf(total, 0) {
			return 0, false
		}
		if math.IsNaN(total) {
			return 0, false
		}
		if total > float64(math.MaxInt64) {
			return 0, false
		}
		consumed++
	}
	if consumed == 0 {
		return 0, false
	}
	result := time.Duration(total)
	if neg {
		return -result, true
	}
	return result, true
}

func parseClockDuration(s string) (time.Duration, bool) {
	var total time.Duration
	rest := s
	if idx := strings.IndexByte(rest, ' '); idx >= 0 {
		dayPart := strings.TrimSpace(rest[:idx])
		rest = strings.TrimSpace(rest[idx+1:])
		if !strings.HasSuffix(dayPart, "d") {
			return 0, false
		}
		days, err := strconv.ParseInt(strings.TrimSuffix(dayPart, "d"), 10, 64)
		if err != nil {
			return 0, false
		}
		if days < 0 {
			return 0, false
		}
		if days > 100000 {
			return 0, false
		}
		total += time.Duration(days) * 24 * time.Hour
	}
	parts := strings.Split(rest, ":")
	if len(parts) != 3 {
		return 0, false
	}
	hours, errH := strconv.ParseInt(parts[0], 10, 64)
	if errH != nil {
		return 0, false
	}
	mins, errM := strconv.ParseInt(parts[1], 10, 64)
	if errM != nil {
		return 0, false
	}
	secs, errS := strconv.ParseInt(parts[2], 10, 64)
	if errS != nil {
		return 0, false
	}
	if hours < 0 {
		return 0, false
	}
	if mins < 0 {
		return 0, false
	}
	if mins >= 60 {
		return 0, false
	}
	if secs < 0 {
		return 0, false
	}
	if secs >= 60 {
		return 0, false
	}
	total += time.Duration(hours)*time.Hour + time.Duration(mins)*time.Minute + time.Duration(secs)*time.Second
	return total, true
}

func durationUnitScale(unit string) (time.Duration, bool) {
	switch unit {
	case "ns":
		return time.Nanosecond, true
	case "us", "µs", "μs":
		return time.Microsecond, true
	case "ms":
		return time.Millisecond, true
	case "s":
		return time.Second, true
	case "m":
		return time.Minute, true
	case "h":
		return time.Hour, true
	case "d":
		return 24 * time.Hour, true
	case "w":
		return 7 * 24 * time.Hour, true
	default:
		return 0, false
	}
}

// parsePipeNumber parses a JSON number, Go integer/float, or numeric string
// into pipeNumber while preserving exact 64-bit integer precision.
func parsePipeNumber(v any) (pipeNumber, bool) {
	switch typed := v.(type) {
	case json.Number:
		return parsePipeNumberString(string(typed))
	case string:
		return parsePipeNumberString(strings.TrimSpace(typed))
	case int:
		return pipeNumber{kind: numInt64, i: int64(typed)}, true
	case int64:
		return pipeNumber{kind: numInt64, i: typed}, true
	case uint64:
		return pipeNumber{kind: numUint64, u: typed}, true
	case float64:
		if math.IsNaN(typed) {
			return pipeNumber{}, false
		}
		if math.IsInf(typed, 0) {
			return pipeNumber{}, false
		}
		return pipeNumber{kind: numFloat64, f: typed}, true
	default:
		return pipeNumber{}, false
	}
}

func parsePipeNumberString(s string) (pipeNumber, bool) {
	if s == "" {
		return pipeNumber{}, false
	}
	if !strings.ContainsAny(s, ".eE") {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return pipeNumber{kind: numInt64, i: i}, true
		}
		if u, err := strconv.ParseUint(s, 10, 64); err == nil {
			return pipeNumber{kind: numUint64, u: u}, true
		}
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return pipeNumber{}, false
	}
	if math.IsNaN(f) {
		return pipeNumber{}, false
	}
	if math.IsInf(f, 0) {
		return pipeNumber{}, false
	}
	return pipeNumber{kind: numFloat64, f: f}, true
}

// comparePipeNumbers compares two exact pipeNumbers without float64 precision
// loss on 64-bit integers.
func comparePipeNumbers(a, b pipeNumber) int {
	switch a.kind {
	case numInt64:
		switch b.kind {
		case numInt64:
			return cmp.Compare(a.i, b.i)
		case numUint64:
			if a.i < 0 {
				return -1
			}
			return cmp.Compare(uint64(a.i), b.u)
		case numFloat64:
			return pipeNumToBigFloat(a).Cmp(pipeNumToBigFloat(b))
		case numInvalid:
			panic("BUG: invalid pipeNumber")
		default:
			panic("BUG: unknown pipeNumber kind")
		}
	case numUint64:
		switch b.kind {
		case numInt64:
			if b.i < 0 {
				return 1
			}
			return cmp.Compare(a.u, uint64(b.i))
		case numUint64:
			return cmp.Compare(a.u, b.u)
		case numFloat64:
			return pipeNumToBigFloat(a).Cmp(pipeNumToBigFloat(b))
		case numInvalid:
			panic("BUG: invalid pipeNumber")
		default:
			panic("BUG: unknown pipeNumber kind")
		}
	case numFloat64:
		switch b.kind {
		case numFloat64:
			return cmp.Compare(a.f, b.f)
		case numInt64, numUint64:
			return pipeNumToBigFloat(a).Cmp(pipeNumToBigFloat(b))
		case numInvalid:
			panic("BUG: invalid pipeNumber")
		default:
			panic("BUG: unknown pipeNumber kind")
		}
	case numInvalid:
		panic("BUG: invalid pipeNumber")
	default:
		panic("BUG: unknown pipeNumber kind")
	}
}

func pipeNumToBigFloat(n pipeNumber) *big.Float {
	bf := new(big.Float).SetPrec(bigFloatExactPrec)
	switch n.kind {
	case numInt64:
		return bf.SetInt64(n.i)
	case numUint64:
		return bf.SetUint64(n.u)
	case numFloat64:
		return bf.SetFloat64(n.f)
	case numInvalid:
		panic("BUG: invalid pipeNumber")
	default:
		panic("BUG: unknown pipeNumber kind")
	}
}

// pipeValueString formats a JSON scalar or composite value to its canonical
// string representation for equality, regex, and lexicographical comparisons.
func pipeValueString(v any) string {
	switch typed := v.(type) {
	case string:
		return typed
	case json.Number:
		return string(typed)
	case bool:
		if typed {
			return booleanTrue
		}
		return booleanFalse
	case nil:
		return ""
	default:
		encoded, err := json.Marshal(typed)
		// refuse-by-default: guards evalWhereRow -- values arrive from decodePipeJSON and always marshal; non-JSON values have no string form
		if err != nil {
			return ""
		}
		return string(encoded)
	}
}
