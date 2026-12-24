---
title: Go Standards
when: writing Go in Ze: constructors, invariants, state types, naming, env access, logging, imports, typed vs string, external commands, or a compatibility shim
severity: blocking
related: config, cli, performance, repo-maintenance, architecture
---
directives ## Directives
  why-ze-writes-go-this-way
  read-the-ze-style-guide-before-the-first-go-edit
  preserve-validity-from-construction-through-use
  guard-with-early-returns-one-fact-per-guard
  never-write-these-forbidden-go-patterns
  log-a-dropped-error-at-warn-or-above
  a-probe-that-cannot-look-answers-unknown
  reuse-only-on-a-completion-mark-or-content-identity
  log-through-slog-never-printf
  access-env-vars-only-through-internal-core-env
  use-typed-numeric-identity-on-hot-paths
  ze-code-must-not-fork-a-system-tool
  ze-is-unreleased-so-write-no-compat-code
  carry-a-leading-design-header-and-sibling-cross-references
