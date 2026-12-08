// Design: docs/architecture/cli/root-namespace-grammar.md — shared command positions.
package cligrammar

import (
	"slices"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/command/grammar"
)

type legacyPosition struct {
	prefix, value string
}

// showCaptureKeywords are the keywords each `show capture` mixed slot holds.
var showCaptureKeywords = []string{"interface", "raw"}

// legacyPositionKeywords names existing mixed slots, each by its exact path,
// argument and keyword. Removing a conflicting branch removes its debt.
var legacyPositionKeywords = map[legacyPosition][]string{
	{"request config artifact", "artifact"}: {"bytes", "repair", "system", "text", "upload"},
	{cmdShowCapture, itemCount}:             showCaptureKeywords,
	{cmdShowCapture, itemPeer}:              showCaptureKeywords,
	{cmdShowCapture, "tunnel-id"}:           showCaptureKeywords,
	{"show config artifact", "artifact"}:    {"check", "list", "transfer"},
	{cmdShowRoute, itemLimit}:               {"lookup"},
	{cmdShowRoute, itemPrefix}:              {"lookup"},
}

func checkPositionConflicts(root *command.Node, result *Result) {
	type positionKey struct {
		legacyPosition
		keyword string
	}
	seen := make(map[positionKey]bool)
	for _, conflict := range grammar.PositionConflicts(root) {
		slot := legacyPosition{conflict.Prefix, conflict.Value}
		if slices.Contains(legacyPositionKeywords[slot], conflict.Keyword) {
			key := positionKey{slot, conflict.Keyword}
			if !seen[key] {
				seen[key] = true
				result.PositionDebt = append(result.PositionDebt, conflict)
			}
			continue
		}
		result.Findings = append(result.Findings, conflict.Finding())
	}
}
