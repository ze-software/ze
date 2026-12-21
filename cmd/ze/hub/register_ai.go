// Design: docs/architecture/ai-assistant.md -- ze_ai hub registration gating
//
// Links the SSH-forwarded AI agent runner into the hub. The runner package
// registers itself with internal/component/ai from init() and declares no YANG
// schema, RPC, plugin, or command registrar, so no generator discovers it; this
// blank import is the whole hub-side gate. ze_ai is listed in feature-gates.txt
// so default shipped ze and appliance builds include it, and stripped builds
// omit charm.land/fantasy by dropping ze_ai from -tags. The constraint names
// ze_ssh as well because AI forwarding exists only on interactive SSH sessions.

//go:build ze_ssh && ze_ai

package hub

import (
	_ "github.com/ze-software/ze/internal/component/ai/runner"
)
