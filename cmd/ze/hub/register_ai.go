// Design: docs/architecture/ai-assistant.md -- ze_ai hub registration gating
//
// Links the opt-in SSH-forwarded AI agent runner into the hub. The runner
// package registers itself with internal/component/ai from init() and declares
// no YANG schema, RPC, plugin, or command registrar, so no generator discovers
// it; this blank import is the whole hub-side gate. ze_ai stays outside
// feature-gates.txt so shipped ze and appliance builds never link
// charm.land/fantasy. The constraint names ze_ssh as well because AI forwarding
// exists only on interactive SSH sessions.

//go:build ze_ssh && ze_ai

package hub

import (
	_ "github.com/ze-software/ze/internal/component/ai/runner"
)
