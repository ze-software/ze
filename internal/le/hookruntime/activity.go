// Design: docs/architecture/core-design.md -- lock-free hook activity pulse for le coord

package hookruntime

import (
	"os"
	"strings"

	"github.com/ze-software/ze/internal/le/coord"
)

func shouldRecordCoordActivity() bool {
	if os.Getenv("ZE_COORD_STATE_DIR") != "" {
		return true
	}
	if strings.HasSuffix(os.Args[0], ".test") {
		return false
	}
	return os.Getenv("REX_BLOCK") != "" ||
		os.Getenv("ANTIGRAVITY_CONVERSATION_ID") != "" ||
		os.Getenv("CLAUDE_CODE_SESSION_ID") != "" ||
		os.Getenv("CODEX_SESSION_ID") != ""
}

func hookEventLabel(kind, explicit string) string {
	if explicit != "" {
		return explicit
	}
	switch kind {
	case hookKindSessionStart:
		return "SessionStart"
	case probeBashAction, hookPretoolWriteEdit, hookPretoolAgent:
		return "PreToolUse"
	case hookBlockPrematureStop, hookRuleCoverageReport:
		return "Stop"
	case hookSessionEndSummary:
		return "SessionEnd"
	default:
		return "PostToolUse"
	}
}

func recordCoordActivity(harness, kind, explicitEvent string, payload Payload) {
	if !shouldRecordCoordActivity() {
		return
	}
	dir, err := coord.DefaultStateDir(os.Environ())
	if err != nil || dir == "" {
		return
	}
	sessionID, _ := payloadSessionID(payload)
	if sessionID == "" {
		if s, ok := payload.SessionID.(string); ok {
			sessionID = s
		}
	}
	agent := payload.AgentID
	if agent == "" {
		agent = os.Getenv("ZE_AGENT_ID")
	}
	block := os.Getenv("REX_BLOCK")
	if sessionID == "" && agent == "" && block == "" {
		return
	}
	_ = coord.TouchActivity(dir, coord.ActivityPulse{
		SessionID:      sessionID,
		Block:          block,
		Agent:          agent,
		Harness:        harness,
		Event:          hookEventLabel(kind, explicitEvent),
		Tool:           payload.ToolName,
		TranscriptPath: payload.TranscriptPath,
		Cwd:            payload.Cwd,
		PID:            os.Getpid(),
	})
}
