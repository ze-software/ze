---
kind: directive
level: MUST
stage:
---
**Every non-test, non-exempt Go file under `cmd/`, `internal/`, or `pkg/` MUST carry a leading `// Design: <path.md> -- <topic>` header before the `package` clause, naming an existing Markdown page (or `// Design: (none - <reason>)` when no design page applies, per `docs/architecture/design-refs-map.md`).** Exempt filenames are `register.go`, `embed.go`, `doc.go`, `all.go`, and `*_gen.go`. `DesignHeader` in `internal/le/doc/consistency/decisions.go` reads only the leading run of comment and blank lines before `package`, and `./le doc consistency` reports missing headers and broken targets. Sibling `// Detail:`, `// Overview:`, and `// Related:` file comments MUST be bidirectional (`Detail` pairs with `Overview`, and `Related` pairs with `Related`).
