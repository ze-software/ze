# AS-Path Topology Graph (`internal/graph`)

Shared AS-path topology graph model, parameterized layered layout algorithm, and Unicode box-drawing text renderer used by the Looking Glass and CLI topology views. HTTP handlers, `.templ` templates, and SSE live streaming live in `internal/component/web/` and `internal/component/lg/`.

## Primary design document (read first)

`docs/architecture/web-interface.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries and package placement rules |
| `docs/architecture/web-interface.md` | Web and Looking Glass topology views consuming `internal/graph` |
| `docs/architecture/web-components.md` | Presentation boundaries between Go data models and `.templ` rendering |
| `ai/digests/web.md` | Web UI request flow and Looking Glass integration points |
| `ai/rules/go-standards.md` | Ze Go conventions and allocation-conscious rendering |

## Packages here

- `.` (`package graph`) — Shared AS-path topology graph data model, layered layout engine, and Unicode box-drawing text renderer.
