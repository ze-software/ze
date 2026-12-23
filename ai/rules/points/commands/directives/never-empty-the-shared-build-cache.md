---
kind: directive
level: MUST NOT
stage:
---
**The Go build cache MUST NOT be emptied: `go clean -cache` is refused by the Bash hook, and `./le scratch clean all` MUST NOT be run while any session works.** Every session's builds share one cache, so emptying it fails the builds that are running and makes every session compile the tree again. When the disk is short, run `./le scratch trim`, then `./le scratch clean`: both keep every entry written or refreshed in the last 90 minutes. The scheduled `./le scratch relieve` empties the caches only when both were not enough and no build runs, so an agent has no reason to do it by hand. To rerun a test that Go answered from its cache, pass `-count=1`.
**`gopls check` MUST NOT be run as a routine step after an edit.** Each call starts a server that loads the module: one file cost 72 to 231 CPU seconds and 1.4 to 4 GB on 2026-12-21. The post-edit hook runs `gofmt`, which refuses a file that does not parse, `./le go style check path <file>` checks the style, and the main thread's scoped test compiles the package, so every edited package MUST be named in a test or vet that runs before the commit.
