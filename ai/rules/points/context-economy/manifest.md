---
title: Context Economy
when: spawning an agent, looking up a Go symbol, or deciding how much of a file to read
severity: blocking
---
directives ## Directives
  use-the-hierarchical-discovery-order
  go-symbols-resolve-through-gopls
  agent-startup-floor-is-set-by-the-tools-field
  an-agent-carries-no-repository-rules-unless-its-prompt-does
  an-editing-agent-hands-off-at-one-hundred-tool-calls
  a-subagent-reads-once-and-reads-only-the-lines-it-needs
  spend-turns-not-tokens
