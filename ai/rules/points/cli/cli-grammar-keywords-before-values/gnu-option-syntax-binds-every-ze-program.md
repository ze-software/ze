---
kind: note
level:
stage:
rationale: ai/rationale/cli.md
---
**Keep flags offline and parse them with GNU option syntax.** `--flag` belongs only to offline `cmd/ze/` tooling via the flag registry (with `command.MustRegisterLocalData` for answers) — never daemon/YANG commands or rendering flags. Global process options include `--version`/`-V`, `--help`/`-h`, and the GNU `--<kebab>` options (plus `--no-<kebab>` for booleans and declared `CLIAliases`) derived automatically from registered `env.EnvEntry` keys under `CLI > env > config > default`, parsed before any verb runs; daemon/YANG commands and rendering flags remain flag-free.

Across every shipped program (`ze`, `le`, `le test`, `ze-installer`, `ze-serial-shell`, and forwarded tools), `--help` is one long option and `-help` is four short options (`-h -e -l -p`), never an alias for `--help`. Never consume a dash-leading token as a keyword value or silently treat an undeclared trailing dash token as permission to start work; refuse it by name (`--chaos-seed time` instead of `-1`). Exception: commands carrying typed config operands (`ze config set ... priority -100`) or forwarding operands to a child stop reading options after their first operand. Details: `docs/architecture/cli/command-namespacing.md`.
