# Simplest Correct Solution

**When:** choosing how to fix a defect or build a feature, and whenever a change adds an abstraction, an option, or a layer the problem in hand does not need
**Severity:** blocking
**Related:** architecture, completion, quality, rule-precedence

## Directives

**Choose the simplest fully correct root-cause fix — least machinery, never less correctness.** Measure simplicity by cold readability (can the next developer read it in 30 seconds with no second file open?), not line count. Simplicity never trims acceptance criteria, RFC obligations, tests, guards, or error handling; if you ship a non-obvious design, write one line naming the simpler design and what requirement it failed.

| Shape in the diff | The simpler answer |
|-------------------|--------------------|
| An interface with one implementation, a parameter with one caller, or a generic mechanism built for one call site | The concrete type, no parameter, and a fix at that call site. The second use case is when you add it |
| A config option or flag nobody asked for | Pick the correct behavior and make it the behavior. An option is a permanent branch, a schema entry, a doc line and a test matrix |
| A wrapper that transforms nothing, a branch for a state the caller cannot produce, or scaffolding for uncommissioned work | Pass the data, delete the branch, write nothing. Where the state is reachable it is an error path and gets an error |
| A retry, cache, pool or worker with no measured problem, or a rewrite where a small change restores correctness | Do the direct thing and measure. A design you believe is wrong is a spec, never an unasked rewrite |

Complexity another rule requires (buffer-first encoding, fail-closed guards) is not over-engineering — name the rule that requires it. When no rule requires the machinery and no second use case exists, justify or delete it.
