// Design: docs/architecture/api/commands.md — CLI pipe operators
// Detail: docs/architecture/cli/output-and-pipes.md — get, status, and summary operators
// Related: pipe.go — the pipe operator framework that parses and runs them
// Related: pipe_where_sort.go — dot-path validation and scalar formatting helpers
//
// pipe_tree_ops.go implements structured-tree pipe operators: `| get` for
// sub-tree zooming and re-rooting at depth 0, and the generic fallbacks for
// `| status` and `| summary`.

package command

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// validateGetOp validates a `| get <field[.sub]>` operation at parse time.
func validateGetOp(op pipeOp) string {
	args, scanMsg := opArgWords(op)
	if scanMsg != "" {
		return scanMsg
	}
	if len(args) == 0 {
		return opererr.New(
			"get requires a field path",
			"No field path was provided after | get",
			"| get <field>",
		).Error()
	}
	if len(args) > 1 {
		return opererr.New(
			"get accepts one field path and got extra words",
			"Use dot notation to descend into nested fields",
			"| get "+args[0]+"."+args[1],
		).Error()
	}
	if _, errMsg := validateDotPath(args[0]); errMsg != "" {
		return opererr.New(
			"invalid get path: "+errMsg,
			"get expects a non-empty dot-separated path of at most 32 segments",
			"| get <field>",
		).Error()
	}
	return ""
}

// applyGet traverses dot-separated segments on a JSON document and re-roots
// the matched value (object, list, or scalar) at depth 0.
func applyGet(input string, op pipeOp) (string, string) {
	if msg := validateGetOp(op); msg != "" {
		return "", msg
	}
	args, _ := opArgWords(op)
	path := args[0]
	segments, errMsg := validateDotPath(path)
	if errMsg != "" {
		return "", errMsg
	}

	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return "", opererr.New(
			"get requires structured JSON data",
			"The input is not valid JSON",
			"| get "+path+" | text",
		).Error()
	}

	current := data
	var prefix textbuf.Buffer
	for i, seg := range segments {
		switch node := current.(type) {
		case map[string]any:
			val, found := node[seg]
			if !found {
				val, found = lookupMapKeyFold(node, seg)
			}
			if !found {
				return "", getMissingKeyRefusal(seg, prefix.String(), node)
			}
			current = val
		case []any:
			idx, err := strconv.Atoi(seg)
			if err != nil {
				return "", getArrayIndexRefusal(seg, prefix.String(), len(node))
			}
			if idx < 0 {
				return "", getArrayIndexRefusal(seg, prefix.String(), len(node))
			}
			if idx >= len(node) {
				return "", getArrayIndexRefusal(seg, prefix.String(), len(node))
			}
			current = node[idx]
		default:
			return "", getScalarChildRefusal(seg, prefix.String())
		}
		if i > 0 {
			prefix.Byte('.')
		}
		prefix.Str(seg)
	}

	out, err := json.Marshal(current)
	if err != nil {
		return input, ""
	}
	return string(out), ""
}

func getMissingKeyRefusal(seg, prefix string, obj map[string]any) string {
	available := make([]string, 0, len(obj))
	for k := range obj {
		if k == pipeMetaKey {
			continue
		}
		available = append(available, k)
	}
	slices.Sort(available)

	var problem, why, fix textbuf.Buffer
	problem.Str("get could not find field ").Quoted(seg)
	if prefix != "" {
		problem.Str(" under ").Quoted(prefix)
	}
	if len(available) == 0 {
		why.Str("The object at this level has no fields")
		fix.Str("| json")
	} else {
		why.Str("Available keys at this level: ").Join(available, ", ")
		fix.Str("| get ")
		if prefix != "" {
			fix.Str(prefix).Byte('.')
		}
		fix.Str(available[0])
	}
	return opererr.New(problem.String(), why.String(), fix.String()).Error()
}

func getArrayIndexRefusal(seg, prefix string, length int) string {
	var problem, why, fix textbuf.Buffer
	problem.Str("get could not index list with ").Quoted(seg)
	if prefix != "" {
		problem.Str(" under ").Quoted(prefix)
	}
	if length == 0 {
		why.Str("The list at this level is empty")
		fix.Str("| json")
	} else {
		why.Str("The list has ").Int(int64(length)).Str(" entries; valid indices are 0 to ").Int(int64(length - 1))
		fix.Str("| get ")
		if prefix != "" {
			fix.Str(prefix).Byte('.')
		}
		fix.Str("0")
	}
	return opererr.New(problem.String(), why.String(), fix.String()).Error()
}

func getScalarChildRefusal(seg, prefix string) string {
	var problem, why, fix textbuf.Buffer
	problem.Str("get cannot descend into ").Quoted(seg)
	if prefix != "" {
		problem.Str(" under ").Quoted(prefix)
	}
	why.Str("The value at this level is a scalar and has no child fields")
	if prefix == "" {
		fix.Str("| json")
	} else {
		fix.Str("| get ").Str(prefix)
	}
	return opererr.New(problem.String(), why.String(), fix.String()).Error()
}

// statusScalarKeys names keys and kebab-case tokens considered status or health
// indicators when generic `| status` inspects a structured document.
var statusScalarKeys = map[string]bool{
	summaryKeyState: true,
	pipeNameStatus:  true,
	"health":        true,
	"healthy":       true,
	"ready":         true,
	"running":       true,
	"up":            true,
	"down":          true,
	"active":        true,
	"enabled":       true,
	"synced":        true,
	"connected":     true,
	"ok":            true,
	"error":         true,
	"errors":        true,
	"uptime":        true,
	"established":   true,
	"configured":    true,
	"degraded":      true,
	"failed":        true,
	"warnings":      true,
	"alerts":        true,
	"sessions":      true,
	"version":       true,
}

func isStatusKey(key string) bool {
	lower := strings.ToLower(key)
	if statusScalarKeys[lower] {
		return true
	}
	for part := range strings.SplitSeq(lower, "-") {
		if statusScalarKeys[part] {
			return true
		}
	}
	return false
}

// rowStateKeys lists field names checked in priority order when generic
// `| status` rolls up state counts across a row list.
var rowStateKeys = []string{summaryKeyState, pipeNameStatus, "peer-state", "oper-state", "admin-state", "health"}

// rowBoolHealthKeys lists boolean fields counted as true-counts when generic
// `| status` rolls up a row list.
var rowBoolHealthKeys = []string{"enabled", "synced", "up", "active", "healthy", "ready", "connected", "valid"}

// applyStatus produces a flat JSON status document from any structured JSON
// answer (ShapeDoc, ShapeMap, or ShapeTab).
func applyStatus(input string) (string, string) {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return "", opererr.New(
			"status requires structured JSON data",
			"The input is not valid JSON",
			"| text",
		).Error()
	}

	result := buildGenericStatus(data)
	out, err := json.Marshal(result)
	if err != nil {
		return input, ""
	}
	return string(out), ""
}

func buildGenericStatus(data any) map[string]any {
	switch typed := data.(type) {
	case []any:
		return buildRowListStatus(typed)
	case map[string]any:
		if homogeneousMapOfMapsKeys(typed) != nil {
			rows, _, _, _ := rowsInKeyed(typed)
			return buildRowListStatus(rows)
		}
		scalars := topLevelScalars(typed)
		if len(scalars) > 0 {
			matched := make(map[string]any, len(scalars))
			for k, v := range scalars {
				if isStatusKey(k) {
					matched[k] = v
				}
			}
			if len(matched) > 0 {
				return matched
			}
			return scalars
		}
		if rows, _, ok := rowsIn(typed); ok {
			return buildRowListStatus(rows)
		}
		return collectionCounts(typed)
	default:
		return map[string]any{SuggestionValue: data}
	}
}

func buildRowListStatus(rows []any) map[string]any {
	out := map[string]any{pipeNameCount: len(rows)}
	if len(rows) == 0 {
		return out
	}
	stateKey := ""
	for _, candidate := range rowStateKeys {
		for _, item := range rows {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if val, exists := obj[candidate]; exists && val != nil {
				stateKey = candidate
				break
			}
		}
		if stateKey != "" {
			break
		}
	}
	if stateKey != "" {
		counts := make(map[string]int)
		for _, item := range rows {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			val, exists := obj[stateKey]
			if !exists {
				continue
			}
			if val == nil {
				continue
			}
			label := sanitizeStatusLabel(pipeValueString(val))
			if label == "" {
				continue
			}
			counts[label]++
		}
		for label, n := range counts {
			key := label
			if key == pipeNameCount {
				key = "state-" + label
			}
			out[key] = n
		}
	}
	for _, boolKey := range rowBoolHealthKeys {
		present := false
		trueCount := 0
		for _, item := range rows {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			b, isBool := obj[boolKey].(bool)
			if !isBool {
				continue
			}
			present = true
			if b {
				trueCount++
			}
		}
		if present {
			if _, taken := out[boolKey]; !taken {
				out[boolKey] = trueCount
			}
		}
	}
	return out
}

func sanitizeStatusLabel(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	if lower == "" {
		return ""
	}
	var tb textbuf.Buffer
	prevDash := false
	for i := range len(lower) {
		ch := lower[i]
		if ch >= 'a' && ch <= 'z' {
			tb.Byte(ch)
			prevDash = false
			continue
		}
		if ch >= '0' && ch <= '9' {
			tb.Byte(ch)
			prevDash = false
			continue
		}
		if !prevDash && tb.Len() > 0 {
			tb.Byte('-')
			prevDash = true
		}
	}
	return strings.TrimSuffix(tb.String(), "-")
}

// applySummary produces a compact flat JSON summary document from any
// structured JSON answer: top-level scalar fields for documents (omitting
// nested collections) or {"count": N} for bare row lists.
func applySummary(input string) (string, string) {
	var data any
	if err := decodePipeJSON(strings.NewReader(strings.TrimSpace(input)), &data); err != nil {
		return "", opererr.New(
			"summary requires structured JSON data",
			"The input is not valid JSON",
			"| text",
		).Error()
	}

	result := buildGenericSummary(data)
	out, err := json.Marshal(result)
	if err != nil {
		return input, ""
	}
	return string(out), ""
}

func buildGenericSummary(data any) map[string]any {
	switch typed := data.(type) {
	case []any:
		return map[string]any{pipeNameCount: len(typed)}
	case map[string]any:
		if homogeneousMapOfMapsKeys(typed) != nil {
			return map[string]any{pipeNameCount: len(typed)}
		}
		scalars := topLevelScalars(typed)
		if len(scalars) > 0 {
			return scalars
		}
		if rows, _, ok := rowsIn(typed); ok {
			return map[string]any{pipeNameCount: len(rows)}
		}
		return collectionCounts(typed)
	default:
		return map[string]any{SuggestionValue: data}
	}
}

func topLevelScalars(m map[string]any) map[string]any {
	out := make(map[string]any)
	for k, v := range m {
		if k == pipeMetaKey {
			continue
		}
		switch v.(type) {
		case map[string]any, []any:
			continue
		default:
			out[k] = v
		}
	}
	return out
}

func collectionCounts(m map[string]any) map[string]any {
	out := make(map[string]any)
	for k, v := range m {
		if k == pipeMetaKey {
			continue
		}
		switch child := v.(type) {
		case []any:
			out[k+"-count"] = len(child)
		case map[string]any:
			out[k+"-count"] = len(child)
		}
	}
	return out
}
