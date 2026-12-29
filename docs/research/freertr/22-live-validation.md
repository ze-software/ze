# Ze's Live Inline Validation

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

## Overview

Ze edits a candidate configuration and checks it continuously. A `set` with a bad value is refused when the operator presses Enter. The candidate as a whole is then checked again, and problems appear as coloured lines with a short note beside them. Nothing reaches the running router until `commit`.

By default freeRtr has no commit: each configuration line is checked and **applied** when it is entered. The real difference is therefore between a line-by-line live configuration and a checked candidate, not between late and early feedback.

## When Validation Runs

There are two triggers, both in `internal/component/cli/`.

**After a command that changes the candidate.** `set`, `delete`, `discard`, `rollback` and others return a result with `revalidate: true`, and the model runs validation at once.

**After typing, with a 100 ms debounce.** Each keystroke at the prompt schedules a check and invalidates the previous one:

```go
// model_commands_commit.go, shortened
func (m *Model) scheduleValidation() tea.Cmd {
    m.validationID++
    id := m.validationID
    return m.tick(validationDebounce, validationTickMsg{id: id})
}
```

When the timer fires, a tick whose `id` is not the current one is dropped. If a command such as a commit is still running, the check is deferred until its result is applied, because both would touch the same tree.

The check reads the candidate (`m.editor.ContentAtPath(nil)`), not the unfinished text at the prompt. So an operator does not see a half-typed value turn red. Feedback while typing comes from completion, and a bad value is refused at Enter.

## Refusal at Entry

`set` validates the path, then the value, against the YANG schema before it changes anything. The refusal names the accepted values and the corrected command, in the form the operator typed. From `test/editor/validation/enum-refusal-set.et`:

```
input=type:text=set session capability route-refresh requre
input=enter
expect=viewport:contains=fix: set session capability route-refresh require
```

The same test checks that nothing was stored.

## What the Candidate Check Covers

`ConfigValidator.Validate()` in `validator.go` runs these steps:

| Step | Finds |
|------|-------|
| Parse | Syntax errors, with line numbers. The format (hierarchical or set) is detected first |
| Parser warnings | Issues that do not stop parsing |
| YANG and peer checks | Types, ranges, enums, mandatory fields, group inheritance, duplicate peer addresses, peers inside a dynamic range |
| Secrets | A masked placeholder that would be stored as a real secret is an error; bcrypt problems are warnings |
| Plugin verifiers | Whatever each plugin's own configuration check refuses (`config.VerifyPluginConfig`) |
| Section checks | The custom validators and mandatory rules the daemon applies on load |
| Credentials | Credential problems in the active configuration |

Deactivated blocks are removed first for the YANG, peer, plugin and section checks, because the daemon never loads them. The secret checks read the whole candidate, because a commit writes deactivated blocks too.

At commit, `ValidateTransition()` replaces the plugin step with one that also sees the previous configuration, so that a plugin can judge a removal.

### Errors and Warnings

- A missing mandatory field **inside a peer** is a warning, because the operator may not have finished.
- A missing mandatory field at the **BGP global level** is an error, unless every session gets the value elsewhere.
- An invalid value is always an error.

`commit now force` skips warnings, never errors.

## Display

`highlightValidationIssues()` in `model_render.go` styles the affected lines:

- Errors: foreground 196 on background 52 (red).
- Warnings: foreground 226 on background 58 (yellow).
- If a line has both, only the error shows.

With hints enabled, a dimmed `←` and a shortened message follow the line. `shortDiagnostic()` removes the prefix up to the first colon and turns `missing required field "X"` into `missing: X`.

When nothing else needs the message area, it shows a count, such as `3 error(s)`, and this hint:

```
red=error, yellow=missing field ... 'show | errors' for details, 'show' for config
```

The full list is `show | errors`.

If the screen shows a subtree or a diff, `lineMapping` translates displayed lines to candidate lines, so the right line is highlighted. An issue with no known line appears in the list only.

## How freeRtr Does It

| Mode | Behaviour |
|------|-----------|
| `configure terminal` (default) | Each line is parsed and applied at once. A bad line gives `unknown ... command entered` or a specific error |
| `configure committed` | Lines are collected in a buffer. `commit` prints them, executes them in order and reports `errors=N` |
| `configure rollback` | Lines apply at once, and the changes are reverted if the session closes without a clean exit |
| `configure replace`, `configure file` | Applies a file and reports `errors=N`. `replace` applies the difference from the running configuration |

Source: `src/org/freertr/user/userExec.java`, `userConfig.java` and `userLine.java`.

`configure committed` is not a validated candidate. Most lines inside a sub-mode are stored without being checked, and `commit` runs them one after the other, so a failing line does not stop or undo the others.

## Comparison

| Aspect | Ze | freeRtr |
|--------|-----|---------|
| Syntax and value feedback | At Enter | At Enter (default mode), at `commit` (committed mode) |
| Effect of a good line | Changes the candidate | Changes the running router |
| Whole-configuration checks | After each change, and at commit | None found |
| Errors shown in the configuration text | Yes, coloured with a note | No |
| Warning level | Yes | No |
| Suggested fix | Yes, for schema refusals | No |
| Missing fields | Reported | The feature stays incomplete until configured |
| Commit with an error | Refused | Good lines apply, the error count is printed |
| Safety net | `commit confirmed <seconds>` | `configure rollback` |
| Schema | YANG | Java parsing code and help tables |

## Trade-offs

freeRtr's model is simple and quick. The operator sees the effect of each line, which suits a lab, and the feedback on a mistyped line is just as fast as Ze's. The cost is that every intermediate state is live. Changing a peer in five lines passes through four states nobody designed, and nothing warns that the whole is inconsistent.

Ze's model finds problems between lines: a duplicate address, a missing field, a plugin's refusal. It costs more machinery, because the editor and the daemon have to apply the same checks.

What Ze's check cannot do is prove that the network will work after the commit. `commit confirmed` covers that risk, and freeRtr's `configure rollback` addresses the same one.
