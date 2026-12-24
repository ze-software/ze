---
kind: directive
level: MUST NOT
stage:
---
**The shared Go build cache MUST NOT be emptied** (`go clean -cache`, `./le scratch clean all` while sessions run): it breaks peers' builds and forces tree-wide recompilation. Relieve disk with `./le scratch trim` then `./le scratch clean` (90-minute retention), and pass `-count=1` to bypass cached test results. **`gopls check` MUST NOT run routinely after edits**—each call loads the whole module at heavy CPU/RAM cost; rely on `gofmt`, `./le go style check path <file>`, and the scoped test run.
