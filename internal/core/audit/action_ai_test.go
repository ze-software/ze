package audit

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// VALIDATES: AI audit action constants, via=ai formatting prefix, newline sanitization,
// nil-recorder safety, and backward-compatible audit.Entry JSON marshaling.
// PREVENTS: multi-line audit detail corruption, nil-recorder panics, or schema drift on
// existing Entry JSON fields.
func TestActionAIConstantsAndFormatting(t *testing.T) {
	assert.Equal(t, "ai-turn", ActionAITurn)
	assert.Equal(t, "ai-tool-call", ActionAIToolCall)

	turnDetail := FormatAITurnDetail("chat", "anthropic", "claude-sonnet-4-6", "  show bgp\nline two\r\nline three  ")
	assert.Equal(t, "via=ai mode=chat provider=anthropic model=claude-sonnet-4-6 show bgp line two line three", turnDetail)
	assert.True(t, strings.HasPrefix(turnDetail, "via=ai "))
	assert.NotContains(t, turnDetail, "\n")
	assert.NotContains(t, turnDetail, "\r")

	turnEmptyDetail := FormatAITurnDetail("one-shot", "openai", "gpt-4o", "   \n  ")
	assert.Equal(t, "via=ai mode=one-shot provider=openai model=gpt-4o", turnEmptyDetail)

	toolDetail := FormatAIToolDetail("ze_execute", "show rib bgp\n| count\r")
	assert.Equal(t, "via=ai tool=ze_execute show rib bgp | count", toolDetail)
	assert.True(t, strings.HasPrefix(toolDetail, "via=ai "))
	assert.NotContains(t, toolDetail, "\n")
	assert.NotContains(t, toolDetail, "\r")

	toolEmptyDetail := FormatAIToolDetail("candidate_diff", "")
	assert.Equal(t, "via=ai tool=candidate_diff", toolEmptyDetail)
}

// VALIDATES: RecordAITurn and RecordAIToolCall are nil-safe and persist structured entries
// with sanitized single-line Detail strings.
// PREVENTS: callers panicking when audit logging is disabled or emitting multi-line JSONL/text.
func TestRecordAINilSafeAndQuery(t *testing.T) {
	require.NoError(t, RecordAITurn(nil, "alice", "192.0.2.1:22", SSH, OutcomeSuccess, "via=ai mode=chat"))
	require.NoError(t, RecordAIToolCall(nil, "alice", "192.0.2.1:22", SSH, OutcomeDenied, "via=ai tool=ze_execute"))

	log, err := NewMemory(100)
	require.NoError(t, err)

	require.NoError(t, RecordAITurn(log, "alice", "192.0.2.1:2200", SSH, OutcomeSuccess,
		FormatAITurnDetail("chat", "anthropic", "claude-sonnet-4-6", "turn\n1")))
	require.NoError(t, RecordAIToolCall(log, "alice", "192.0.2.1:2200", SSH, OutcomeDenied,
		FormatAIToolDetail("ze_execute", "clear bgp *\nconfirm")))

	turns := log.Query(Filter{Action: ActionAITurn})
	require.Len(t, turns, 1)
	assert.Equal(t, "alice", turns[0].Actor)
	assert.Equal(t, "192.0.2.1:2200", turns[0].RemoteAddr)
	assert.Equal(t, SSH, turns[0].Surface)
	assert.Equal(t, OutcomeSuccess, turns[0].Outcome)
	assert.Equal(t, "via=ai mode=chat provider=anthropic model=claude-sonnet-4-6 turn 1", turns[0].Detail)

	calls := log.Query(Filter{Action: ActionAIToolCall})
	require.Len(t, calls, 1)
	assert.Equal(t, "alice", calls[0].Actor)
	assert.Equal(t, "192.0.2.1:2200", calls[0].RemoteAddr)
	assert.Equal(t, SSH, calls[0].Surface)
	assert.Equal(t, OutcomeDenied, calls[0].Outcome)
	assert.Equal(t, "via=ai tool=ze_execute clear bgp * confirm", calls[0].Detail)
}

// VALIDATES: Entry JSON schema remains strictly backward-compatible for AI audit records.
// PREVENTS: adding unexpected JSON keys or renaming existing fields on audit.Entry.
func TestActionAIEntryJSONBackwardCompatible(t *testing.T) {
	ts := time.Unix(500, 0).UTC()
	entry := Entry{
		Timestamp:  ts,
		Actor:      "alice",
		RemoteAddr: "192.0.2.1:2200",
		Surface:    SSH,
		Action:     ActionAITurn,
		Detail:     FormatAITurnDetail("one-shot", "openai-compatible", "qwen2.5:32b", "ok"),
		Outcome:    OutcomeSuccess,
	}

	raw, err := json.Marshal(entry)
	require.NoError(t, err)

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))

	expectedKeys := map[string]bool{
		"timestamp":   true,
		"actor":       true,
		"remote-addr": true,
		"surface":     true,
		"action":      true,
		"detail":      true,
		"outcome":     true,
	}
	assert.Len(t, decoded, len(expectedKeys))
	for key := range expectedKeys {
		assert.Contains(t, decoded, key)
	}

	var roundTrip Entry
	require.NoError(t, json.Unmarshal(raw, &roundTrip))
	assert.Equal(t, entry, roundTrip)
}
