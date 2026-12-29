// Design: docs/contributing/running-commands.md -- preserving an authorization retry's originating session.
package lepath

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// KnownSessionID reads the canonical context or existing identity cache without
// creating a directory, minting an identity, or refreshing cache timestamps.
// An empty answer means no valid identity has yet been selected. Authorization
// refusals MUST use this lookup rather than ResolveSessionID, which may mint.
func KnownSessionID(root string) (string, error) {
	return knownSessionID(root, nativeProcess{})
}

func knownSessionID(root string, process sessionProcess) (string, error) {
	id, err := sessionIDFromContext(process)
	if err != nil {
		return "", err
	}
	if id != "" {
		return id, nil
	}
	cache := sessionIdentityCache(root, process)
	id, err = readCachedSessionID(cache)
	if errors.Is(err, os.ErrNotExist) {
		// No cache means no identity was selected before the refused action.
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read session identity cache %s: %w", cache, err)
	}
	return id, nil
}

const (
	claudeSessionEnvVar        = "CLAUDE_CODE_SESSION_ID"
	antigravityConversationEnv = "ANTIGRAVITY_CONVERSATION_ID"
	antigravitySourceMetadata  = "ANTIGRAVITY_SOURCE_METADATA"
	antigravityRootEnv         = "ANTIGRAVITY_ROOT_CONVERSATION_ID"
	codexThreadEnvVar          = "CODEX_THREAD_ID"
)

// antigravityIdentity resolves the harness session id and optional subagent id
// exported by Antigravity. A subagent receives its own conversation id in
// ANTIGRAVITY_CONVERSATION_ID and its parent's root conversation id in
// ANTIGRAVITY_SOURCE_METADATA (rootConversationId) or
// ANTIGRAVITY_ROOT_CONVERSATION_ID, so the subagent shares its parent's harness
// session (review artifacts, session directory, parent claim fallback) while
// keeping its own agent identity (commit namespace, per-agent claim marker).
func antigravityIdentity() (session, agent string, ok bool, err error) {
	convID := os.Getenv(antigravityConversationEnv)
	if convID == "" {
		return "", "", false, nil
	}
	if !safeSessionID(convID) {
		return "", "", false, fmt.Errorf("session scratch: unsafe session id %q", convID)
	}
	var rootID string
	if rawMeta := os.Getenv(antigravitySourceMetadata); rawMeta != "" {
		var meta struct {
			RootConversationID string `json:"rootConversationId"`
		}
		if err := json.Unmarshal([]byte(rawMeta), &meta); err != nil {
			return "", "", false, fmt.Errorf("session scratch: malformed %s: %w", antigravitySourceMetadata, err)
		}
		rootID = meta.RootConversationID
	}
	if rootID == "" {
		rootID = os.Getenv(antigravityRootEnv)
	}
	if rootID == "" {
		return convID, "", true, nil
	}
	if rootID == convID {
		return convID, "", true, nil
	}
	if !safeSessionID(rootID) {
		return "", "", false, fmt.Errorf("session scratch: unsafe session id %q", rootID)
	}
	return rootID, convID, true, nil
}

// sessionIDFromContext is the shared precedence before any identity is minted.
func sessionIDFromContext(process sessionProcess) (string, error) {
	if raw := os.Getenv(claudeSessionEnvVar); raw != "" {
		if !safeSessionID(raw) {
			return "", fmt.Errorf("session scratch: unsafe session id %q", raw)
		}
		return raw, nil
	}
	if session, _, ok, err := antigravityIdentity(); err != nil {
		return "", err
	} else if ok {
		return session, nil
	}
	if raw := os.Getenv(codexThreadEnvVar); raw != "" {
		if !safeSessionID(raw) {
			return "", fmt.Errorf("session scratch: unsafe session id %q", raw)
		}
		return raw, nil
	}
	if id := sessionIDFromProcess(process); id != "" {
		return id, nil
	}
	return sessionIDFromJWT(os.Getenv("CLAUDE_CODE_SESSION_ACCESS_TOKEN")), nil
}

func sessionIdentityCache(root string, process sessionProcess) string {
	pid := sessionCLIAncestor(process)
	key := sessionCacheKey(process, pid)
	return filepath.Join(root, "tmp", sessionRoot, ".sid-by-pid-"+key)
}
