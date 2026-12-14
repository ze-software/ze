// Design: docs/architecture/cli/output-and-pipes.md -- Gate 4 runtime payload-vs-declaration contract
// Related: commandtest.go -- shared test helpers for command tests

package commandtest

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	pipeFormatJSON      = "json"
	pipeFormatText      = "text"
	pipeFormatTranspose = "transpose"
	pipeOpDisplay       = "display"
	pipeOpSelect        = "select"
)

// shippedRenderers is the set of shipped presentation renderers verified by
// Gate 4.
var shippedRenderers = []string{pipeFormatText, "table", pipeFormatJSON, "yaml", pipeFormatTranspose}

// payloadContractOptions configures optional behavior for CheckCommandPayloadContract.
type payloadContractOptions struct {
	// SkipPipeRender skips running command.ApplyPipes when a test inspects
	// payload structure alone.
	SkipPipeRender bool
}

// inspectedPayload holds the structural facts collected from one decoded top-level JSON object.
type inspectedPayload struct {
	root        map[string]any
	rows        []map[string]any
	emittedKeys map[string]struct{}
	rowArrays   int
}

// jsonVisit pairs a decoded JSON value with its diagnostic path during iterative traversal.
type jsonVisit struct {
	path  string
	value any
}

// AssertCommandPayloadContract fails t for each diagnostic returned by
// CheckCommandPayloadContract on commandPath and rawJSON.
func AssertCommandPayloadContract(t testing.TB, commandPath string, rawJSON []byte, opts ...payloadContractOptions) {
	t.Helper()
	for _, diagnostic := range CheckCommandPayloadContract(commandPath, rawJSON, opts...) {
		t.Errorf("command %q payload contract violation: %s", commandPath, diagnostic)
	}
}

// CheckCommandPayloadContract verifies that rawJSON emitted by commandPath
// conforms to its declared answer-shape, named list envelope (or the bare row
// list of a tab command whose subject is the list, bareRowListRefusal), lowercase
// kebab-case keys, declared column-orders, address-fields, pipe alias
// projections, and shipped pipe renderers (| text, | table, | json, | yaml,
// | transpose).
// It returns one diagnostic string per violated contract, or nil when valid.
func CheckCommandPayloadContract(commandPath string, rawJSON []byte, opts ...payloadContractOptions) []string {
	return checkPayload(commandPath, rawJSON, mergePayloadContractOptions(opts), addressRequirements{})
}

type addressRequirements struct {
	populated bool
	optional  []string
}

// CheckCommandPayloadVariants checks variants whose nested addresses only
// appear with particular data or a detail operation. The caller MUST supply
// a populated answer of the same command that emits every declared address.
// Only the named optional addresses may be absent from the other answers.
func CheckCommandPayloadVariants(commandPath string, optional []string, populated []byte, variants ...[]byte) []string {
	diagnostics := checkPayload(commandPath, populated, payloadContractOptions{}, addressRequirements{populated: true})
	fields := command.DeclaredForCommand(commandPath).AddressFields
	for _, key := range optional {
		if !slices.Contains(fields, key) {
			var tb textbuf.Buffer
			diagnostics = append(diagnostics, tb.Str("optional address field ").Quoted(key).Str(" is not declared").String())
		}
	}
	for _, raw := range variants {
		diagnostics = append(diagnostics, checkPayload(commandPath, raw, payloadContractOptions{}, addressRequirements{optional: optional})...)
	}
	return diagnostics
}

func checkPayload(commandPath string, rawJSON []byte, resolvedOpts payloadContractOptions, addresses addressRequirements) []string {
	trimmedPath := strings.TrimSpace(commandPath)
	if trimmedPath == "" {
		return []string{"command path must not be empty"}
	}

	decoded, err := decodePayloadJSON(rawJSON)
	if err != nil {
		var tb textbuf.Buffer
		tb.Str("payload is not valid JSON: ").Err(err)
		return []string{tb.String()}
	}

	declared := command.DeclaredForCommand(trimmedPath)
	var diagnostics []string
	if !declared.ShapeDeclared {
		var tb textbuf.Buffer
		tb.Str("answer-shape is not declared for command ").Quoted(trimmedPath).
			Str(" (declare with command.RegisterShape or CommandDecl.Shape)")
		diagnostics = append(diagnostics, tb.String())
	}

	var info inspectedPayload
	var keyDiagnostics []string
	switch val := decoded.(type) {
	case map[string]any:
		info, keyDiagnostics = inspectPayload(val)
	case []any:
		refusal := bareRowListRefusal(declared, val)
		if refusal != "" {
			return append(diagnostics, refusal)
		}
		info, keyDiagnostics = inspectRowList(val)
	default:
		diagnostics = append(diagnostics, "top-level JSON value must be an object")
		return diagnostics
	}
	diagnostics = append(diagnostics, keyDiagnostics...)

	if declared.ShapeDeclared {
		diagnostics = append(diagnostics, checkShapeAndEnvelope(declared.Shape, info)...)
	}

	inspectKeys := shouldInspectKeys(declared.ShapeDeclared, declared.Shape, info)
	if inspectKeys {
		diagnostics = append(diagnostics, checkColumnOrders(declared.Columns, info)...)
	}
	if inspectKeys || addresses.populated {
		diagnostics = append(diagnostics, checkAddressFields(declared.AddressFields, info, addresses.optional)...)
	}
	if inspectKeys {
		diagnostics = append(diagnostics, checkPipeAliases(declared.Aliases, info)...)
	}

	if !resolvedOpts.SkipPipeRender {
		allowEmptyText := declared.ShapeDeclared && declared.Shape == command.ShapeBlob
		diagnostics = append(diagnostics, checkPipeRenderers(trimmedPath, rawJSON, allowEmptyText)...)
	}

	return diagnostics
}

func mergePayloadContractOptions(opts []payloadContractOptions) payloadContractOptions {
	var merged payloadContractOptions
	for _, opt := range opts {
		if opt.SkipPipeRender {
			merged.SkipPipeRender = true
		}
	}
	return merged
}

// decodePayloadJSON decodes exactly one JSON value with exact number tokens,
// refusing empty input, malformed JSON, and trailing data.
func decodePayloadJSON(rawJSON []byte) (any, error) {
	trimmed := bytes.TrimSpace(rawJSON)
	if len(trimmed) == 0 {
		return nil, errors.New("empty payload")
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.UseNumber()

	var decoded any
	if err := decoder.Decode(&decoded); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing data after top-level JSON value")
	}
	return decoded, nil
}

// bareRowListRefusal answers why a bare top-level JSON array is refused, or ""
// when it is accepted. A command whose subject is the row list itself
// (`show bgp peer` answers its peer rows, docs/architecture/cli/output-and-pipes.md,
// "Named envelope") answers the rows as a bare array: it declares answer-shape
// tab, and every element is a row object. Any other bare array is refused.
func bareRowListRefusal(declared command.Declared, list []any) string {
	const refusal = `a bare top-level JSON array is accepted only as the row list of a command declaring answer-shape tab, ` +
		`each element a row object: wrap other rows in a named list envelope object such as {"items": [...]}`
	if !declared.ShapeDeclared {
		return refusal
	}
	if declared.Shape != command.ShapeTab {
		return refusal
	}
	if _, allObjects := objectSlice(list); !allObjects {
		return refusal
	}
	return ""
}

// inspectRowList inspects a bare row list as inspectPayload inspects a named
// list envelope: the list is the answer's one row array, and no record holds it.
func inspectRowList(list []any) (inspectedPayload, []string) {
	emittedKeys, diagnostics := collectEmittedKeys(list)
	rows, _ := objectSlice(list)
	return inspectedPayload{
		root:        map[string]any{},
		rows:        rows,
		emittedKeys: emittedKeys,
		rowArrays:   1,
	}, diagnostics
}

// inspectPayload walks root iteratively to collect all emitted keys, flag any
// non-kebab-case keys, and gather top-level named arrays of row objects.
func inspectPayload(root map[string]any) (inspectedPayload, []string) {
	emittedKeys, diagnostics := collectEmittedKeys(root)
	rows, rowArrays := collectTopLevelRows(root)
	return inspectedPayload{
		root:        root,
		rows:        rows,
		emittedKeys: emittedKeys,
		rowArrays:   rowArrays,
	}, diagnostics
}

// collectEmittedKeys walks start iteratively, collecting every object key at
// any depth and flagging each key that is not lowercase kebab-case.
func collectEmittedKeys(start any) (map[string]struct{}, []string) {
	emittedKeys := make(map[string]struct{})
	var diagnostics []string

	stack := []jsonVisit{{path: "", value: start}}
	for len(stack) > 0 {
		cur := stack[len(stack)-1]
		stack = stack[:len(stack)-1]

		switch typed := cur.value.(type) {
		case map[string]any:
			keys := sortedMapKeys(typed)
			for _, key := range keys {
				emittedKeys[key] = struct{}{}
				if !isLowerKebabKey(key) {
					var tb textbuf.Buffer
					tb.Str("JSON key ").Quoted(childKeyPath(cur.path, key)).
						Str(" is not lowercase kebab-case (use lowercase letters, digits, and interior hyphens only)")
					diagnostics = append(diagnostics, tb.String())
				}
			}
			for _, key := range slices.Backward(keys) {
				child := typed[key]
				switch child.(type) {
				case map[string]any, []any:
					stack = append(stack, jsonVisit{path: childKeyPath(cur.path, key), value: child})
				}
			}
		case []any:
			for i, elem := range slices.Backward(typed) {
				switch elem.(type) {
				case map[string]any, []any:
					stack = append(stack, jsonVisit{path: indexKeyPath(cur.path, i), value: elem})
				}
			}
		}
	}
	return emittedKeys, diagnostics
}

func collectTopLevelRows(root map[string]any) (rows []map[string]any, rowArrays int) {
	for _, key := range sortedMapKeys(root) {
		arr, isArr := root[key].([]any)
		if !isArr {
			continue
		}
		if len(arr) == 0 {
			rowArrays++
			continue
		}
		arrRows, allObjects := objectSlice(arr)
		if !allObjects {
			continue
		}
		rowArrays++
		rows = append(rows, arrRows...)
	}
	return rows, rowArrays
}

func objectSlice(arr []any) ([]map[string]any, bool) {
	rows := make([]map[string]any, 0, len(arr))
	for _, elem := range arr {
		row, isObj := elem.(map[string]any)
		if !isObj {
			return nil, false
		}
		rows = append(rows, row)
	}
	return rows, true
}

// checkShapeAndEnvelope verifies that row-bearing shapes (tab, map) use a named
// list envelope of row objects rather than an identity-keyed map or scalar-only
// object. ShapeDoc and ShapeBlob allow arbitrary nested objects without a row list.
func checkShapeAndEnvelope(shape command.AnswerShape, info inspectedPayload) []string {
	switch shape {
	case command.ShapeTab, command.ShapeMap:
		if info.rowArrays > 0 {
			return nil
		}
		var diagnostics []string
		for _, key := range sortedMapKeys(info.root) {
			child, isMap := info.root[key].(map[string]any)
			if !isMap {
				continue
			}
			if len(child) == 0 {
				var tb textbuf.Buffer
				tb.Str("field ").Quoted(key).
					Str(" is an empty JSON object instead of a named list array: use a JSON array such as []")
				diagnostics = append(diagnostics, tb.String())
				continue
			}
			if isIdentityRowMap(child) {
				var tb textbuf.Buffer
				tb.Str("field ").Quoted(key).
					Str(" is an identity-keyed map instead of a named list array: store rows in a JSON array where each row object carries its own identity field")
				diagnostics = append(diagnostics, tb.String())
			}
		}
		if len(diagnostics) > 0 {
			return diagnostics
		}
		if isIdentityRowMap(info.root) {
			return []string{
				`top-level object is an identity-keyed map with no named list array: wrap rows in a named list envelope object such as {"items": [...]}`,
			}
		}
		var tb textbuf.Buffer
		tb.Str("declared answer-shape ").Quoted(shape.String()).
			Str(" requires a named list envelope (a top-level object containing a JSON array of row objects)")
		return []string{tb.String()}
	case command.ShapeDoc, command.ShapeBlob:
		return nil
	default:
		panic("BUG: commandtest: unknown command.AnswerShape")
	}
}

// isIdentityRowMap reports whether every value in m is a JSON object or every
// value in m is a JSON array, matching command.rowSet identity-map semantics.
func isIdentityRowMap(m map[string]any) bool {
	if len(m) == 0 {
		return false
	}
	objects := 0
	lists := 0
	for _, value := range m {
		switch value.(type) {
		case map[string]any:
			objects++
		case []any:
			lists++
		default:
			return false
		}
	}
	if objects == len(m) {
		return true
	}
	return lists == len(m)
}

func shouldInspectKeys(shapeDeclared bool, shape command.AnswerShape, info inspectedPayload) bool {
	if !shapeDeclared {
		if info.rowArrays > 0 {
			return len(info.rows) > 0
		}
		return len(info.root) > 0
	}
	switch shape {
	case command.ShapeTab, command.ShapeMap:
		return info.rowArrays > 0 && len(info.rows) > 0
	case command.ShapeDoc:
		return len(info.root) > 0
	case command.ShapeBlob:
		return false
	default:
		panic("BUG: commandtest: unknown command.AnswerShape")
	}
}

func checkColumnOrders(orders []command.ColumnOrder, info inspectedPayload) []string {
	var diagnostics []string
	checked := make(map[string]struct{})
	for _, order := range orders {
		for _, col := range order {
			key := strings.ToLower(strings.TrimSpace(col))
			if key == "" {
				continue
			}
			if _, seen := checked[key]; seen {
				continue
			}
			checked[key] = struct{}{}
			if !info.hasField(key) {
				var tb textbuf.Buffer
				tb.Str("declared column-orders key ").Quoted(key).Str(" is not emitted in payload")
				diagnostics = append(diagnostics, tb.String())
			}
		}
	}
	return diagnostics
}

func checkAddressFields(fields []string, info inspectedPayload, optional []string) []string {
	var diagnostics []string
	checked := make(map[string]struct{}, len(fields))
	for _, field := range fields {
		key := strings.ToLower(strings.TrimSpace(field))
		if key == "" {
			continue
		}
		if slices.Contains(optional, key) {
			continue
		}
		if _, seen := checked[key]; seen {
			continue
		}
		checked[key] = struct{}{}
		if !info.hasField(key) {
			var tb textbuf.Buffer
			tb.Str("declared address-fields key ").Quoted(key).Str(" is not emitted in payload")
			diagnostics = append(diagnostics, tb.String())
		}
	}
	return diagnostics
}

func checkPipeAliases(aliases []command.Alias, info inspectedPayload) []string {
	var diagnostics []string
	for _, alias := range aliases {
		for _, field := range projectedFieldsFromExpansion(alias.Expansion) {
			if !info.hasField(field) {
				var tb textbuf.Buffer
				tb.Str("declared pipe alias ").Quoted(alias.Name).
					Str(" projects field ").Quoted(field).
					Str(" which is not emitted in payload")
				diagnostics = append(diagnostics, tb.String())
			}
		}
	}
	return diagnostics
}

// projectedFieldsFromExpansion returns normalized field names projected by
// `display <fields...>` or `select <fields...>` stages in a pipe alias expansion.
func projectedFieldsFromExpansion(expansion string) []string {
	var projected []string
	for _, segment := range splitPipeSegments(expansion) {
		words := strings.Fields(segment)
		if len(words) < 2 {
			continue
		}
		op := strings.ToLower(words[0])
		switch op {
		case pipeOpDisplay, pipeOpSelect:
			for _, rawField := range words[1:] {
				field := strings.ToLower(strings.TrimSpace(rawField))
				if field != "" {
					projected = append(projected, field)
				}
			}
		}
	}
	return projected
}

// splitPipeSegments splits a pipe chain string on '|' characters outside single
// or double quotes.
func splitPipeSegments(chain string) []string {
	var segments []string
	var quote byte
	escaped := false
	start := 0

	for i := range len(chain) {
		ch := chain[i]
		if escaped {
			escaped = false
			continue
		}
		if quote != 0 {
			if quote == '"' && ch == '\\' {
				escaped = true
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '|':
			segments = append(segments, chain[start:i])
			start = i + 1
		}
	}
	segments = append(segments, chain[start:])
	return segments
}

func (info inspectedPayload) hasField(field string) bool {
	if field == "" {
		return false
	}
	if !strings.Contains(field, ".") {
		_, exists := info.emittedKeys[field]
		return exists
	}
	parts := strings.Split(field, ".")
	if objectHasDotPath(info.root, parts) {
		return true
	}
	for _, row := range info.rows {
		if objectHasDotPath(row, parts) {
			return true
		}
	}
	return false
}

func objectHasDotPath(obj map[string]any, parts []string) bool {
	if len(parts) == 0 {
		return false
	}
	var cur any = obj
	for i := range len(parts) - 1 {
		nextMap, isMap := cur.(map[string]any)
		if !isMap {
			return false
		}
		nextVal, exists := nextMap[parts[i]]
		if !exists {
			return false
		}
		cur = nextVal
	}
	leafMap, isMap := cur.(map[string]any)
	if !isMap {
		return false
	}
	_, exists := leafMap[parts[len(parts)-1]]
	return exists
}

func checkPipeRenderers(commandPath string, rawJSON []byte, allowEmptyText bool) []string {
	var diagnostics []string
	input := string(rawJSON)
	for _, renderer := range shippedRenderers {
		var pipeLine textbuf.Buffer
		pipeLine.Str(commandPath).Str(" | ").Str(renderer)
		_, format, prepErr := command.ProcessPipesDefaultFormatResult(pipeLine.String(), "")
		if prepErr != "" {
			var detail textbuf.Buffer
			detail.Str("failed: ").Str(prepErr)
			diagnostics = append(diagnostics, pipeRendererDiag(renderer, detail.String()))
			continue
		}
		rendered, pipeErr := format(input)
		if pipeErr != "" {
			var detail textbuf.Buffer
			detail.Str("failed: ").Str(pipeErr)
			diagnostics = append(diagnostics, pipeRendererDiag(renderer, detail.String()))
			continue
		}
		if strings.TrimSpace(rendered) == "" {
			if allowEmptyText {
				if isTextLikeRenderer(renderer) {
					continue
				}
			}
			diagnostics = append(diagnostics, pipeRendererDiag(renderer, "produced empty output"))
			continue
		}
		if renderer == pipeFormatJSON {
			if !json.Valid([]byte(rendered)) {
				diagnostics = append(diagnostics, pipeRendererDiag(renderer, "produced invalid JSON"))
			}
		}
	}
	return diagnostics
}

func isTextLikeRenderer(renderer string) bool {
	if renderer == pipeFormatText {
		return true
	}
	return renderer == pipeFormatTranspose
}

func pipeRendererDiag(renderer, detail string) string {
	var tb textbuf.Buffer
	tb.Str(`pipe renderer "| `).Str(renderer).Str(`" `).Str(detail)
	return tb.String()
}

func isLowerKebabKey(key string) bool {
	if key == "" {
		return false
	}
	if key[0] == '-' {
		return false
	}
	if key[len(key)-1] == '-' {
		return false
	}
	for i := range len(key) {
		ch := key[i]
		switch {
		case ch >= 'a' && ch <= 'z':
		case ch >= '0' && ch <= '9':
		case ch == '-':
		default:
			return false
		}
	}
	return true
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}

func childKeyPath(parent, key string) string {
	if parent == "" {
		return key
	}
	var tb textbuf.Buffer
	tb.Str(parent).Byte('.').Str(key)
	return tb.String()
}

func indexKeyPath(parent string, index int) string {
	var tb textbuf.Buffer
	tb.Str(parent).Byte('[').Int(int64(index)).Byte(']')
	return tb.String()
}
