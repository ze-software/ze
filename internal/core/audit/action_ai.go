// Design: docs/architecture/ai-assistant.md -- audit attribution for AI turns and tool calls.
// Related: audit.go -- Entry, Recorder, and Action constants.

package audit

import "strings"

const (
	// ActionAITurn records an operator-initiated AI assistant turn (one-shot or chat).
	ActionAITurn = "ai-turn"
	// ActionAIToolCall records a tool call issued by the AI assistant on behalf of an operator.
	ActionAIToolCall = "ai-tool-call"
)

var aiDetailNewlines = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

func cleanAIField(s string) string {
	return strings.TrimSpace(aiDetailNewlines.Replace(s))
}

// FormatAITurnDetail returns a single-line audit detail string for an AI turn.
// Callers MUST pass already-redacted text in detail.
func FormatAITurnDetail(mode, provider, model, detail string) string {
	base := "via=ai mode=" + cleanAIField(mode) +
		" provider=" + cleanAIField(provider) +
		" model=" + cleanAIField(model)
	if d := cleanAIField(detail); d != "" {
		return base + " " + d
	}
	return base
}

// FormatAIToolDetail returns a single-line audit detail string for an AI tool call.
// Callers MUST pass already-redacted command or path text in detail.
func FormatAIToolDetail(tool, detail string) string {
	base := "via=ai tool=" + cleanAIField(tool)
	if d := cleanAIField(detail); d != "" {
		return base + " " + d
	}
	return base
}

// RecordAITurn records an AI turn audit entry when rec is non-nil.
// Callers MUST pass already-redacted text in detail.
func RecordAITurn(rec Recorder, actor, remoteAddr, surface, outcome, detail string) error {
	if rec == nil {
		return nil
	}
	return rec.Record(Entry{
		Actor:      actor,
		RemoteAddr: remoteAddr,
		Surface:    surface,
		Action:     ActionAITurn,
		Detail:     cleanAIField(detail),
		Outcome:    outcome,
	})
}

// RecordAIToolCall records an AI tool-call audit entry when rec is non-nil.
// Callers MUST pass already-redacted text in detail.
func RecordAIToolCall(rec Recorder, actor, remoteAddr, surface, outcome, detail string) error {
	if rec == nil {
		return nil
	}
	return rec.Record(Entry{
		Actor:      actor,
		RemoteAddr: remoteAddr,
		Surface:    surface,
		Action:     ActionAIToolCall,
		Detail:     cleanAIField(detail),
		Outcome:    outcome,
	})
}
