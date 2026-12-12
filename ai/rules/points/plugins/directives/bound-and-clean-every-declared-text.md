---
kind: directive
level: MUST
stage:
---
- **A text a plugin declares that reaches an operator MUST be bounded, and MUST be refused when it carries a control character its shape does not allow.** The check runs at Stage 1, before the declaration is stored, because a stored declaration is live for every operator. A one-line text (a command node's `ze:help`, a pipe alias's `description`, or a command failure's `message`, `why`, and `fix`) refuses every control character: it is written into the tab-separated shell-completion format, one-line terminal candidates, help pages, and generated documentation tables, so a newline or a tab breaks the format and an ESC writes an ANSI sequence to the terminal. A paragraph (a command node's `description`) keeps its newlines and refuses the rest. `refuseNodeHelp` (`internal/component/plugin/server/stage1_help.go`), `validateFailureDecls` (`command-failures` in `stage1Checks`), and `validateDeclaredText` (`internal/component/plugin/server/startup.go`) are where the next declared text joins them.
