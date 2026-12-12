---
kind: directive
level: MUST
stage:
---
**On a harness that runs Anthropic's models, every spawn MUST name the model by the kind of work the agent is given, whatever model the main session runs on, and an agent MUST NOT be put on the strongest tier until Thomas has authorized it for that spawn: design and the creative parts of implementation ask for the strongest tier, legwork runs on the development tier, and data gathering, research, search, and a search and replace whose scope is already fixed MAY run on the research tier.** The main session asks him each time, before the spawn; when he refuses, or is away and cannot be asked, that work runs on the development tier. A spawn that names no model inherits the session's, so the main thread MUST cut the work so that each agent holds one kind; what counts as each kind, what the ask carries, and what a spec's tier row means, is `ai/META-DECISIONS.md`, "Delegate to subagents". A harness that runs another vendor's models ignores the split. Review still requires a context independent of the author, as specified below.
