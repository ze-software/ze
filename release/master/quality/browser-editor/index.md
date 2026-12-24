# Browser `.wb` and Editor `.et` Tests

Ze has two formats for testing its interfaces. A `.wb` file drives the web interface through a browser session, while an `.et` file drives the interactive configuration editor through the CLI testing harness. Both exercise the actions a person takes and the responses they see.

There is no `.wt` parser in the current tree. Web tests use `.wb`; editor tests use `.et`.

## Browser tests

A `.wb` file is a short browser script. The runner starts Ze, opens an isolated `agent-browser` session, runs actions, waits for browser activity to settle, and evaluates expectations against the rendered page. The point is to test the behavior after templates, HTMX, handlers, and client-visible state have all interacted.

Use `.wb` when navigation, form behavior, HTMX replacement, visible copy, page title, URL, or accessibility-visible elements are the contract. Use a Go unit test for pure handler logic and use `.ci` for simple HTTP status checks.

```
./le test web --list
./le test web -p config -v
./le test functional web
```

### Browser syntax

| Line | Meaning | Example |
| --- | --- | --- |
| `action=open` | Navigate to a path | `action=open:path=/config` |
| `action=click` | Click by visible text or id | `action=click:text=Save` |
| `action=fill` | Fill an input selected by label, text, or id | `action=fill:text=Hostname:value=router1` |
| `action=press` | Press a key after optional focus | `action=press:text=Search:key=Enter` |
| `action=wait` | Wait for a small explicit condition when auto-waiting is not enough | `action=wait:ms=100` |
| `expect=element` | Assert visible text in the accessibility snapshot | `expect=element:text=Routes` |
| `expect=url` | Assert current browser URL | `expect=url:contains=/config` |
| `expect=html` | Assert markup when markup itself is the contract | `expect=html:contains=hx-get` |

Prefer `id=` for stable controls and `text=` when the visible label is the contract. A `.wb` test should assert after state-changing actions so the failure points at the first broken transition. Avoid fixed sleeps except for behavior that genuinely has no observable readiness signal.

## Editor tests

An `.et` file is a replay script for the interactive configuration editor. The runner creates a temporary config root, starts the editor model, sends key and text input, and checks the prompt, context, completions, dirty state, validation messages, and persisted files. It is headless, which makes it fast, but it still exercises the editor input model rather than a single parser function.

```
./le test editor --list
./le test editor -p completion -v
./le test functional editor
```

### Editor syntax

| Line | Meaning | Example |
| --- | --- | --- |
| `session=` | Open a named editor session for a user, or switch back to it with `session=alice` | `session=alice:user=alice,origin=ssh` |
| `input=type` | Type text into the editor | `input=type:text=set interfaces` |
| `input=key` | Send a named key | `input=tab` |
| `input=enter` | Submit the current line | `input=enter` |
| `expect=prompt` | Assert the prompt or context | `expect=prompt:contains=interfaces` |
| `expect=completion` | Assert completion candidates | `expect=completion:contains=neighbor` |
| `expect=dirty` | Assert whether pending changes exist | `expect=dirty:true` |
| `expect=content` | Assert the configuration text in the editor | `expect=content:contains=router-id 1.2.3.4` |
| `restart=` | Restart the editor and reopen persisted state | `restart=editor` |

Use editor tests for completion, validation, path context, commit and discard behavior, session persistence, and lifecycle bugs. Use `.ci` when the behavior is already visible through a non-interactive command.

## Failure reading

Both runners emit per-step trace records. The human output shows action and expectation lines with source locations. The machine output emits `VERIFY STEP` JSON so `./le verify current` can group failures without scraping prose.

```
./le test web -p config-enum-refusal -v
./le test editor -p backend-filter -v
```

For web failures, read the snapshot before changing selectors. For editor failures, read the prompt, context, and buffered text before changing parser code. Most flaky UI tests come from checking too early; prefer an observable wait such as URL, element text, validation state, or command completion.
