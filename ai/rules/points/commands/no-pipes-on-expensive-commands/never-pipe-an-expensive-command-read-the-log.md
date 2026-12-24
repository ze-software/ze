---
kind: directive
level: MUST NOT
stage:
---
**Expensive commands (`./le`, `go test`, `go build`, `golangci-lint`, `bin/ze*`) MUST NOT be piped through lossy filters (`head`, `tail`, `grep`, `awk`, `sed`, `cat`).** Losing one failure line forces a full rerun; `| tee <file>` is allowed because it keeps the whole log.
