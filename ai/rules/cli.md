# CLI and Output

**When:** adding or changing any CLI command, flag, exit code, output format, error message, JSON envelope, or agent-facing contract
**Severity:** blocking
**Related:** evidence, performance, protocol, repo-maintenance, git-safety

## Directives

**Commands return structured data; the pipe layer picks the rendering.** Every command response implements `ResponseData` (`internal/component/plugin/types.go`), never pre-rendered text, with state carried in its own field instead of glued to an identifier. Route output through `ApplyPipes` so `| json`, `| yaml`, and `| table` are three views of one payload, deriving operator availability and qualifiers (`always`, `with-rows`, `when-streaming`, `local-only`) from `internal/component/command/pipe_catalog.go` and refusing unsupported operators by name.

Build JSON with `encoding/json` using standard envelopes (`{"status":"ok","data":{...}}`, `{"status":"error","error":"msg"}`, `{"error":"description","parsed":false}`) and uppercase hex without `0x`. Use plain-English lowercase kebab-case (`^[a-z0-9]+(-[a-z0-9]+)*$`) for JSON keys (`json:"kebab-name"`) and table headings, matching YANG/config keys without abbreviations outside universal protocol acronyms (`bgp`, `as`, `asn`, `ip`, `ttl`, `mtu`, `tcp`, `udp`, `bfd`, `rib`, `vrf`, `mpls`, `rpki`, `roa`, `vrp`, `aspa`, `eor`, `med`, `id`, `utc`); details in `docs/architecture/api/json-format.md`.

## CLI Grammar: Keywords Before Values

**Choose the verb by its effect on live state, and keep selectors unambiguous.**
- **Read-only:** `show` (snapshot) or `monitor` (stream). Display commands stop at the subject, narrow via `| limit <key> <val>` (`PipeFilter.Keys`) or `| extensive`, and enumerate without `list`/`detail` subcommands (where a separate enumeration sibling is needed, spell it `list`, never `ls`/`dir`/`all`, and never share a slot with a positional selector per `R11`).
- **Operational actions:** `request`, `clear`, `create`, `set`, `delete`, `update`, `cache` — keeping their mandatory positional or typed selector before the pipe (keywords before values; no `selector` operator keyword). Config-tree objects stay under `set`/`delete`, never mirrored as RPCs.
- **Outbound message / perturbation:** `send <protocol> <selector> <form>` sends an operator-supplied message; `debug` (double-gated by authz and fail-closed runtime enablement) perturbs live behavior.
- **Explicit everything selector:** destructive or set-wide commands (`clear`, `delete`, `flush`, `reset`, `withdraw`, `update`, `refresh`, `restart`, `disconnect`) refuse a bare prefix and require explicit `all` or typed wildcard (e.g., `peer *`), naming valid forms in the refusal. Owner exception (2026-11-14): bare `delete agent skill` acts on every harness found (same as `agent all`).

The R1–R11 grammar rules live once in `internal/component/command/grammar` and are checked by `./le cli grammar` (`docs/architecture/cli/root-namespace-grammar.md`, `docs/architecture/cli/command-verbs.md`). Replace unreleased grammar outright instead of aliasing it, and find every programmatic sender before renaming a path.

Owner decision, Thomas, 2026-10-17, verbatim: "to clear all cache we should have an explicit 'all', command prefix MUST not be able to be accidentally completed and have the all effect, when there selector is omitted a 'everything' selector must be explicit. This is an UI design rule to remember."

**Keep flags offline and parse them with GNU option syntax.** `--flag` belongs only to offline `cmd/ze/` tooling via the flag registry (with `command.MustRegisterLocalData` for answers) — never daemon/YANG commands or rendering flags. Global process options include `--version`/`-V`, `--help`/`-h`, and the GNU `--<kebab>` options (plus `--no-<kebab>` for booleans and declared `CLIAliases`) derived automatically from registered `env.EnvEntry` keys under `CLI > env > config > default`, parsed before any verb runs; daemon/YANG commands and rendering flags remain flag-free.

Across every shipped program (`ze`, `le`, `le test`, `ze-installer`, `ze-serial-shell`, and forwarded tools), `--help` is one long option and `-help` is four short options (`-h -e -l -p`), never an alias for `--help`. Never consume a dash-leading token as a keyword value or silently treat an undeclared trailing dash token as permission to start work; refuse it by name (`--chaos-seed time` instead of `-1`). Exception: commands carrying typed config operands (`ze config set ... priority -100`) or forwarding operands to a child stop reading options after their first operand. Details: `docs/architecture/cli/command-namespacing.md`.

## CLI Patterns

- **A command MUST write errors to stderr and MUST return an exit code; `os.Exit()` MUST NOT be called in a handler.** `-` means stdin or stdout, and a user-supplied path MUST be read or written through `internal/core/cliio` rather than a raw `os` call, which `./le cli stdio check` enforces. A check that cannot run MUST return an error rather than a zero result. Every validation error surfaced to an agent MUST carry a stable diagnostic code, registered with its explanation. Every user-facing command MUST have tab-completion; `Hidden: true` on a `CommandDecl` is the exception, for an internal or diagnostic command that still works when typed in full.

## Agent Tooling Contract

Use the matching skill (`/ze-rfc`, `/ze-review`, `/ze-implement`, and the rest) instead of spawning a raw agent or improvising the workflow: skill text is embedded in the binary and carries the gates and ordering a raw agent misses.
