---
kind: note
level:
stage:
rationale: ai/rationale/cli.md
---
**Keep flags offline and parse them with GNU option syntax.** `--flag` belongs only to offline `cmd/ze/` tooling via the flag registry (with `command.MustRegisterLocalData` for answers) — never daemon/YANG commands or rendering flags. `--version`/`-V` and `--help`/`-h` are the only global options.

Across every shipped program (`ze`, `le`, `le test`, `ze-installer`, `ze-serial-shell`, and forwarded tools), `--help` is one long option and `-help` is four short options (`-h -e -l -p`), never an alias for `--help`. Never consume a dash-leading token as a keyword value or silently treat an undeclared trailing dash token as permission to start work; refuse it by name (`--chaos-seed time` instead of `-1`). Exception: commands carrying typed config operands (`ze config set ... priority -100`) or forwarding operands to a child stop reading options after their first operand. Details: `docs/architecture/cli/command-namespacing.md`.
