// Design: docs/architecture/api/commands.md — the `| select`, `| hide`, and `| fill` pipe operators
// Overview: pipe.go — the pipe operator framework that parses and runs them
// Related: pipe_table.go — the renderer that applies the sequence half
// Related: column_order.go — the built-in order these operators replace
//
// pipe_columns.go implements the operators an operator uses to choose or drop
// the columns of an answer.
//
//	| select <field> [<field> ...]    field names or dot paths only
//	| hide <field> [<field> ...]      field names or dot paths to drop
//	| fill [alpha] [reverse]          keywords only, never a field name
//
// Each one takes ONE type of argument, so no token is a field name in one
// position and a keyword in another.
//
// `| select` and `| fill` are additive and neither changes what the other means.
// `| select` names the fields the answer leads with, and `| fill` says whether
// the fields it did not name appear at all and in what sequence. `| hide` drops
// named fields while keeping all remaining fields in declared column order.
//
// WHICH fields the answer carries is a data question, so it is applied here, to
// the payload, and every format that follows sees the result. In WHAT SEQUENCE
// they render is a presentation question, so it is carried on tableStyle and
// applied by the table and text renderers alone.

package command

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The words `| fill` accepts. Each one is a keyword, never a field name.
const (
	fillWayAlpha    = "alpha"
	fillWordReverse = "reverse"
)

// fillWay says how the fields `| select` did not name are ordered.
//
// The zero value means the chain carries no `| fill`, so those fields are not
// filled in at all. reverse is carried beside the way rather than doubling the
// constants, because it flips whichever way is in force.
//
// No way orders by rendered column width. There was one, `overall`, and it was
// removed on 2026-08-19: measuring a column means rendering every cell of the
// whole answer, so the first row could not be written until the last row had
// been read. Every way here reads a declaration or a field name, so each one
// decides the sequence from the key set alone.
type fillWay uint8

const (
	fillNone    fillWay = iota // no `| fill`: the answer carries the selected fields alone
	fillDefault                // `| fill`: the command's own declared order, and by name when it declared none
	fillAlpha                  // `alpha`: by field name, whatever the command declared
)

// columnRequest is what the pipe chain asked for about columns.
//
// selected is empty when no `| select` was typed, and every field is then a
// remaining field. fill is fillNone when no `| fill` was typed, and the
// remaining fields are then absent.
type columnRequest struct {
	selected ColumnOrder
	fill     fillWay
	reverse  bool
}

// selects reports whether the request hides the fields it did not name. Naming
// fields and asking for none of the rest is the only combination that does.
func (r columnRequest) selects() bool {
	return len(r.selected) > 0 && r.fill == fillNone
}

// parseSelect reads a `| select` argument as the field names it lists.
//
// A name is lowercased because a JSON key is lowercase kebab-case
// (ai/rules/cli.md), and an operator types what they read.
func parseSelect(arg string) ColumnOrder {
	fields := strings.Fields(arg)
	if len(fields) == 0 {
		return nil
	}
	selected := make(ColumnOrder, 0, len(fields))
	for _, field := range fields {
		selected = append(selected, strings.ToLower(field))
	}
	return selected
}

// parseHide reads a `| hide` argument as the field names to exclude.
func parseHide(arg string) ColumnOrder {
	return parseSelect(arg)
}

// parseFill reads a `| fill` argument as the way it names and whether it flips
// that way. ok is false for an argument this function cannot read, and
// fillError turns that into a message.
//
// A `| fill` that names no way is not an error and is not a synonym for
// `alpha`: it asks for the command's own declared order.
func parseFill(arg string) (way fillWay, reverse, ok bool) {
	fields := strings.Fields(arg)
	if last := len(fields) - 1; last >= 0 && fields[last] == fillWordReverse {
		reverse = true
		fields = fields[:last]
	}
	if len(fields) == 0 {
		return fillDefault, reverse, true
	}
	if len(fields) == 1 && fields[0] == fillWayAlpha {
		return fillAlpha, reverse, true
	}
	return fillNone, reverse, false
}

// columnsInChain returns what the chain asked for about columns, reading both
// operators. A second `| select` narrows the first (narrowSelect), as a
// second `| match` narrows the rows. A second `| fill` wins, which is what a
// reader of left-to-right pipes expects of a modifier that replaces rather
// than accumulates.
func columnsInChain(ops []pipeOp) columnRequest {
	var request columnRequest
	for _, op := range ops {
		// Only select and fill contribute to the column request.
		//exhaustive:ignore
		switch op.kind {
		case pipeSelect:
			request.selected = narrowSelect(request.selected, parseSelect(op.arg))
		case pipeFill:
			request.fill, request.reverse, _ = parseFill(op.arg)
		}
	}
	return request
}

// narrowSelect composes two `| select` requests: the second NARROWS the
// first, keeping the fields both name, in the order the second asked for.
//
// An empty intersection is refused by the validator rather than answered here,
// so the operator hears why instead of receiving an answer with no fields.
func narrowSelect(current, next ColumnOrder) ColumnOrder {
	if len(current) == 0 {
		return next
	}
	if len(next) == 0 {
		return current
	}
	have := make(map[string]bool, len(current))
	for _, field := range current {
		have[field] = true
	}
	narrowed := make(ColumnOrder, 0, len(next))
	for _, field := range next {
		if have[field] {
			narrowed = append(narrowed, field)
		}
	}
	return narrowed
}

// selectError returns the message a `| select` argument earns, and an empty
// string when the argument is good.
func selectError(arg string) string {
	fields := parseSelect(arg)
	if len(fields) == 0 {
		return "select requires at least one field name"
	}
	for _, f := range fields {
		if strings.Contains(f, ".") {
			if _, pathErr := validateDotPath(f); pathErr != "" {
				return "select field " + f + ": " + pathErr
			}
		}
	}
	return ""
}

// hideError returns the message a `| hide` argument earns, and an empty string
// when the argument is good.
func hideError(arg string) string {
	fields := parseHide(arg)
	if len(fields) == 0 {
		return "hide requires at least one field name"
	}
	for _, f := range fields {
		if strings.Contains(f, ".") {
			if _, pathErr := validateDotPath(f); pathErr != "" {
				return "hide field " + f + ": " + pathErr
			}
		}
	}
	return ""
}

// fillError returns the message a `| fill` argument earns, and an empty string
// when the argument is good. A `| fill` with no argument is good.
func fillError(arg string) string {
	if _, _, ok := parseFill(arg); ok {
		return ""
	}
	var tb textbuf.Buffer
	return tb.Str("fill does not recognize ").Str(strings.TrimSpace(arg)).
		Str(" (use ").Str(fillWayAlpha).Str(", and ").Str(fillWordReverse).
		Str(" to flip the order)").String()
}

// applySelect drops every row or record field `| select` did not name.
// A `| fill` anywhere in the chain asks for those fields back, so the payload
// then passes through and the operators carry sequence alone. Non-JSON input
// passes through as it does for every other data transform in the chain.
//
// A sequence of records is selected ONE RECORD AT A TIME. selectSequence
// decodes an element, selects its fields, writes it out and forgets it, so an
// answer of a million rows never becomes a million decoded rows in memory.
//
// A named table explicitly selects its containing record. Otherwise the record
// holding the most requested fields is selected; a tie is refused rather than
// silently dropping one matching record because it appears at another depth.
func applySelect(input string, request columnRequest) (string, string) {
	if !request.selects() {
		return input, ""
	}

	keep := keepFields(request.selected)
	payload := strings.TrimSpace(input)
	selectedSequence, matched, empty, sequence, refusal := selectSequence(payload, keep)
	if refusal != "" {
		return "", refusal
	}
	if sequence {
		if selectSelectionMiss(matched, empty) {
			return "", selectNoFieldError(request.selected)
		}
		return selectedSequence, ""
	}

	var data any
	if err := decodePipeJSON(strings.NewReader(payload), &data); err != nil {
		return input, ""
	}
	selected, matches, refusal := selectFields(data, keep)
	if refusal != "" {
		return "", refusal
	}
	rows, _, hasRows := rowsIn(data)
	if selectDecodedSelectionMiss(matches > 0, hasRows, len(rows)) {
		return "", selectNoFieldError(request.selected)
	}
	out, err := marshalPipeJSON(selected)
	if err != nil {
		return input, ""
	}
	return string(out), ""
}

func selectSelectionMiss(matched, empty bool) bool {
	if matched {
		return false
	}
	return !empty
}

func selectDecodedSelectionMiss(matched, hasRows bool, rows int) bool {
	if matched {
		return false
	}
	if !hasRows {
		return true
	}
	return rows > 0
}

func selectNoFieldError(selected ColumnOrder) string {
	var tb textbuf.Buffer
	return tb.Str("select selects no field: none of ").
		Str(textbuf.Join(selected, ", ")).
		Str(" matches a row or record field; check the field name").String()
}

// keepFields is the set of field names the operator selected, in the spelling
// selectRecord compares against.
func keepFields(selected ColumnOrder) map[string]struct{} {
	keep := make(map[string]struct{}, len(selected))
	for _, name := range selected {
		keep[name] = struct{}{}
	}
	return keep
}

// selectSequence writes the selection of a sequence of records, decoding one
// record at a time. ok is false for a payload that is not a sequence, and the
// caller then decodes that payload whole; whatever was written before the shape
// was ruled out is discarded with it.
//
// A second key, a value that is not an array, and a token after the value each
// read as "not a sequence", so a shape this function does not recognize reaches
// selectFields unchanged rather than being answered wrongly.
func selectSequence(payload string, keep map[string]struct{}) (selected string, matched, empty, ok bool, refusal string) {
	decoder := json.NewDecoder(strings.NewReader(payload))
	decoder.UseNumber()

	open, err := decoder.Token()
	if err != nil {
		return "", false, false, false, ""
	}
	delim, isDelim := open.(json.Delim)
	if !isDelim {
		return "", false, false, false, ""
	}

	var b textbuf.Buffer
	var rows int
	switch delim {
	case '[':
		var arrayOK bool
		arrayOK, matched, rows, refusal = selectArray(decoder, keep, &b)
		if refusal != "" {
			return "", false, false, true, refusal
		}
		if !arrayOK {
			return "", false, false, false, ""
		}
	case '{':
		var envelopeOK bool
		envelopeOK, matched, rows = selectEnvelope(decoder, keep, &b)
		if !envelopeOK {
			return "", false, false, false, ""
		}
	default:
		return "", false, false, false, ""
	}

	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return "", false, false, false, ""
	}
	return b.String(), matched, rows == 0, true, ""
}

// selectEnvelope writes `{"<key>":[...]}`, the shape an answer takes under the
// envelope key its head named. The opening brace is already read.
func selectEnvelope(decoder *json.Decoder, keep map[string]struct{}, b *textbuf.Buffer) (bool, bool, int) {
	if !decoder.More() {
		return false, false, 0
	}
	name, err := decoder.Token()
	if err != nil {
		return false, false, 0
	}
	key, isString := name.(string)
	if !isString {
		return false, false, 0
	}
	open, err := decoder.Token()
	if err != nil {
		return false, false, 0
	}
	delim, isDelim := open.(json.Delim)
	if !isDelim || delim != '[' {
		return false, false, 0
	}

	encoded, err := marshalPipeJSON(key)
	if err != nil {
		return false, false, 0
	}
	b.Byte('{')
	b.Write(encoded) //nolint:errcheck // textbuf.Write never fails
	b.Byte(':')
	arrayOK, matched, rows, refusal := selectArray(decoder, keep, b)
	if refusal != "" {
		// The unread remainder may hold a second key, so this has not been
		// established as a one-key envelope. Judge the complete decoded
		// record before deciding whether its nested ambiguity is relevant.
		return false, false, 0
	}
	if !arrayOK {
		return false, false, 0
	}
	if decoder.More() {
		// A second key. selectMap decides what such a map is by reading every
		// entry, so the caller reads it whole.
		return false, false, 0
	}
	if _, err := decoder.Token(); err != nil { // the closing brace
		return false, false, 0
	}
	b.Byte('}')
	return true, matched, rows
}

// selectArray writes the selection of each element of an array whose opening
// bracket is already read. One element is decoded, selected, written and
// forgotten, so the memory cost is one record rather than the whole answer.
func selectArray(decoder *json.Decoder, keep map[string]struct{}, b *textbuf.Buffer) (bool, bool, int, string) {
	b.Byte('[')
	written := 0
	matched := false
	for decoder.More() {
		var element any
		if err := decoder.Decode(&element); err != nil {
			return false, false, 0, ""
		}
		selected, matches, refusal := selectElement(element, keep)
		if refusal != "" {
			return false, false, 0, refusal
		}
		matched = matched || matches > 0
		encoded, err := marshalPipeJSON(selected)
		if err != nil {
			return false, false, 0, ""
		}
		if written > 0 {
			b.Byte(',')
		}
		b.Write(encoded) //nolint:errcheck // textbuf.Write never fails
		written++
	}
	if _, err := decoder.Token(); err != nil { // the closing bracket
		return false, false, 0, ""
	}
	b.Byte(']')
	return true, matched, written, ""
}

// selectElement keeps the named fields of ONE record of a sequence.
//
// An array element is a row, never a wrapper: renderList reads it the same way,
// and so does the record path, where one rpc.Record carries one element.
func selectElement(v any, keep map[string]struct{}) (any, int, string) {
	record, isRecord := v.(map[string]any)
	if !isRecord {
		return nil, 0, ""
	}
	return selectRecord(record, keep)
}

// selectFields keeps the named fields of every record in v.
//
// It walks the shapes tableStyle.renderValue walks, so the fields a table keeps
// and the fields JSON keeps are the same fields. The match count identifies a
// record shape by the requested fields it holds, rather than by its depth.
// Recursion visits only descendants in the finite decoded input tree.
func selectFields(v any, keep map[string]struct{}) (any, int, string) {
	switch val := v.(type) {
	case []any:
		out := make([]any, len(val))
		matches := 0
		for i, item := range val {
			selected, itemMatches, refusal := selectElement(item, keep)
			if refusal != "" {
				return nil, itemMatches, refusal
			}
			out[i] = selected
			matches = max(matches, itemMatches)
		}
		return out, matches, ""
	case map[string]any:
		return selectMap(val, keep)
	}
	return nil, 0, ""
}

// selectMap keeps the named fields of a map, whatever the map turns out to be:
//
//   - a pipe-metadata wrapper
//   - a single-key namespace wrapper
//   - peers indexed by address
//   - a record
//
// Only the last one holds fields.
func selectMap(m map[string]any, keep map[string]struct{}) (any, int, string) {
	if len(m) == 0 {
		return m, 0, ""
	}

	if _, hasMeta := m[pipeMetaKey]; hasMeta && len(m) == 2 {
		out := make(map[string]any, len(m))
		matches := 0
		for key, inner := range m {
			if key == pipeMetaKey {
				out[key] = inner
				continue
			}
			selected, innerMatches, refusal := selectFields(inner, keep)
			if refusal != "" {
				return nil, innerMatches, refusal
			}
			out[key] = selected
			matches = innerMatches
		}
		return out, matches, ""
	}

	if len(m) == 1 {
		for key, inner := range m {
			switch inner.(type) {
			case map[string]any, []any:
				selected, matches, refusal := selectFields(inner, keep)
				if refusal != "" {
					return nil, matches, refusal
				}
				return map[string]any{key: selected}, matches, ""
			}
		}
	}

	// Peers indexed by address: the parent key identifies the row and is not a
	// field, so it survives selection and keeps the row readable.
	if homogeneousMapOfMapsKeys(m) != nil {
		out := make(map[string]any, len(m))
		matches := 0
		for key, inner := range m {
			child, ok := inner.(map[string]any)
			if !ok {
				continue
			}
			selected, childMatches, refusal := selectRecord(child, keep)
			if refusal != "" {
				return nil, childMatches, refusal
			}
			out[key] = selected
			matches = max(matches, childMatches)
		}
		return out, matches, ""
	}

	return selectRecord(m, keep)
}

// selectRecord selects the record holding the most requested fields. A tied
// match refuses rather than choosing a depth and silently dropping other rows.
//
// Naming a container explicitly chooses this record. Its nested value is
// narrowed when it carries another requested field, and otherwise kept whole.
// This preserves explicit aggregate and row selections such as the aliases.
func selectRecord(m map[string]any, keep map[string]struct{}) (map[string]any, int, string) {
	out := make(map[string]any, len(keep)+1)
	matchedKeys := make(map[string]struct{}, len(keep))
	matches := 0
	explicit := false
	for key, value := range m {
		if key == pipeMetaKey {
			out[key] = value
			continue
		}
		lowerKey := strings.ToLower(key)
		if _, wanted := keep[lowerKey]; !wanted {
			continue
		}
		matchedKeys[lowerKey] = struct{}{}
		matches++
		switch value.(type) {
		case map[string]any, []any:
			explicit = true
		}
		selected, nestedMatches, refusal := selectFields(value, keep)
		if refusal != "" {
			return nil, matches, refusal
		}
		if nestedMatches > 0 {
			out[key] = selected
		} else {
			out[key] = value
		}
	}
	// Resolve requested dot-paths (e.g. attributes.local-pref) and unqualified
	// BGP route attributes nested under "attributes".
	attrs, hasAttrs := m[whereFieldAttributes].(map[string]any)
	for field := range keep {
		if _, done := matchedKeys[field]; done {
			continue
		}
		if strings.Contains(field, ".") {
			if val, found := lookupFieldValue(m, field); found {
				out[field] = val
				matchedKeys[field] = struct{}{}
				matches++
			}
			continue
		}
		if hasAttrs {
			if val, found := lookupFieldValue(attrs, field); found {
				out[field] = val
				matchedKeys[field] = struct{}{}
				matches++
			}
		}
	}
	if explicit {
		return out, matches, ""
	}

	candidates := 0
	if matches > 0 {
		candidates = 1
	}
	// tied holds the fields of m whose record ties for the most requested
	// fields. m itself is a candidate too when it holds one, and has no name to
	// list: the fix names a container the operator can type.
	var tied []tiedContainer
	for key, value := range m {
		if key == pipeMetaKey {
			continue
		}
		if _, wanted := keep[strings.ToLower(key)]; wanted {
			continue
		}
		selected, nestedMatches, nestedRefusal := selectFields(value, keep)
		if nestedMatches > matches {
			out = map[string]any{key: selected}
			if metadata, present := m[pipeMetaKey]; present {
				out[pipeMetaKey] = metadata
			}
			matches = nestedMatches
			candidates = 1
			tied = append(tied[:0], tiedContainer{key: key, refusal: nestedRefusal})
			continue
		}
		if nestedMatches == 0 {
			continue
		}
		if nestedMatches == matches {
			candidates++
			tied = append(tied, tiedContainer{key: key, refusal: nestedRefusal})
		}
	}
	if candidates > 1 {
		return nil, matches, selectAmbiguousError(keep, tied)
	}
	// One container won, and its own record was ambiguous: its fix names a path
	// from that container down, so name the container too.
	if len(tied) == 1 && tied[0].refusal != "" {
		return nil, matches, qualifiedAmbiguity(tied[0])
	}
	return out, matches, ""
}

// tiedContainer is a field of a record whose value holds a record that ties
// for the most requested fields, and the refusal that value's own selection
// met, empty when it selected cleanly.
type tiedContainer struct {
	key     string
	refusal string
}

// selectAmbiguousError names only requested keys and the containers that hold
// them, never values from either record.
//
// The fix is ONE select naming a container and the fields, `select peers
// uptime`, because naming a container explicitly chooses the record that holds
// it (selectRecord) and the answer then carries each value under the record it
// belongs to. It is never a chain of two selects: the second narrows the first
// (narrowSelect), so `select peers | select uptime` names nothing in common
// and validateSelectNarrowing refuses it.
//
// A tied container whose own record selected cleanly is named first, because
// naming it alone is enough. When every tied container was itself ambiguous,
// the fix names the path down to the record its own refusal named, `select
// router peers uptime`, so that every record on the way is chosen explicitly.
//
// tied holds at least one container whenever two records tie, because only m
// itself is a candidate without a name. Map order is random, so containers are
// taken in sorted order, and the same answer always earns the same fix.
func selectAmbiguousError(keep map[string]struct{}, tied []tiedContainer) string {
	slices.SortFunc(tied, func(a, b tiedContainer) int { return strings.Compare(a.key, b.key) })
	for _, container := range tied {
		if container.refusal != "" {
			continue
		}
		fields := make([]string, 0, len(keep))
		for field := range keep {
			fields = append(fields, field)
		}
		slices.Sort(fields)
		var problem, fix textbuf.Buffer
		problem.Str("select cannot choose one record for fields ").Str(textbuf.Join(fields, ", "))
		fix.Str("select ").Str(container.key).Byte(' ').Str(textbuf.Join(fields, " "))
		return opererr.New(problem.String(),
			"These fields occur in more than one record, and choosing one would silently drop the other. Naming the container in the same select shows its values under its name.",
			fix.String()).Error()
	}
	return qualifiedAmbiguity(tied[0])
}

// qualifiedAmbiguity answers the refusal a container's own record met, with
// the container named in front of the path its fix names. Typed against the
// outer record, the nested fix alone could match a second record there.
//
// Every refusal the selection walk returns is selectAmbiguousError's own
// operator error, so the read-back always succeeds. A refusal it cannot read is
// still answered as the refusal it is, never as data.
func qualifiedAmbiguity(container tiedContainer) string {
	nested, err := opererr.FromRendered(container.refusal)
	if err != nil {
		return container.refusal
	}
	path, isSelect := strings.CutPrefix(nested.Fix(), "select ")
	if !isSelect {
		return container.refusal
	}
	var fix textbuf.Buffer
	fix.Str("select ").Str(container.key).Byte(' ').Str(path)
	return opererr.New(nested.Problem(), nested.Why(), fix.String()).Error()
}

// applyHide drops the named fields from every row or single record in input,
// keeping all remaining fields in their declared column order. Hiding a field
// that is absent from a row is a no-op on that row.
func applyHide(input string, fields ColumnOrder) string {
	if len(fields) == 0 {
		return input
	}
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return input
	}
	hidden := keepFields(fields)
	hideValue(data, hidden)
	out, err := marshalPipeJSON(data)
	if err != nil {
		return input
	}
	return string(out)
}

func hideValue(v any, hidden map[string]struct{}) {
	switch val := v.(type) {
	case []any:
		for _, item := range val {
			if obj, ok := item.(map[string]any); ok {
				hideRecordFields(obj, hidden)
			}
		}
	case map[string]any:
		hideMap(val, hidden)
	}
}

func hideMap(m map[string]any, hidden map[string]struct{}) {
	if len(m) == 0 {
		return
	}
	if _, hasMeta := m[pipeMetaKey]; hasMeta && len(m) == 2 {
		for key, inner := range m {
			if key == pipeMetaKey {
				continue
			}
			hideValue(inner, hidden)
		}
		return
	}
	if len(m) == 1 {
		for key, inner := range m {
			if _, dropTop := hidden[strings.ToLower(key)]; dropTop {
				delete(m, key)
				return
			}
			switch inner.(type) {
			case map[string]any, []any:
				hideValue(inner, hidden)
				return
			}
		}
	}
	if homogeneousMapOfMapsKeys(m) != nil {
		for _, inner := range m {
			if child, ok := inner.(map[string]any); ok {
				hideRecordFields(child, hidden)
			}
		}
		return
	}
	// Envelope or single record: hide matching top-level fields first, then
	// also drop hidden fields inside any nested row list the record carries.
	hideRecordFields(m, hidden)
	if rows, keys, _, hasRows := rowsInKeyed(m); hasRows {
		if keys != nil {
			for _, row := range rows {
				if obj, ok := row.(map[string]any); ok {
					hideRecordFields(obj, hidden)
				}
			}
			return
		}
		for _, row := range rows {
			if obj, ok := row.(map[string]any); ok {
				hideRecordFields(obj, hidden)
			}
		}
	}
}

func hideRecordFields(obj map[string]any, hidden map[string]struct{}) {
	for field := range hidden {
		if field == pipeMetaKey {
			continue
		}
		if strings.Contains(field, ".") {
			deleteDotPath(obj, field)
			continue
		}
		removed := deleteKeyFold(obj, field)
		if !removed {
			if attrs, ok := obj[whereFieldAttributes].(map[string]any); ok {
				deleteKeyFold(attrs, field)
			}
		}
	}
}

func deleteKeyFold(m map[string]any, target string) bool {
	if _, exists := m[target]; exists {
		delete(m, target)
		return true
	}
	for k := range m {
		if k == pipeMetaKey {
			continue
		}
		if strings.EqualFold(k, target) {
			delete(m, k)
			return true
		}
	}
	return false
}

func deleteDotPath(obj map[string]any, path string) {
	segments, errMsg := validateDotPath(path)
	if errMsg != "" {
		return
	}
	if len(segments) < 2 {
		return
	}
	var current any = obj
	for _, seg := range segments[:len(segments)-1] {
		m, isMap := current.(map[string]any)
		if !isMap {
			return
		}
		val, found := m[seg]
		if !found {
			val, found = lookupMapKeyFold(m, seg)
		}
		if !found {
			return
		}
		current = val
	}
	if leaf, isMap := current.(map[string]any); isMap {
		deleteKeyFold(leaf, segments[len(segments)-1])
	}
}
