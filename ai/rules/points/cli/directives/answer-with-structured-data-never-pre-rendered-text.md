---
kind: note
level:
stage:
---
**Commands return structured data; the pipe layer picks the rendering.** Every command response implements `ResponseData` (`internal/component/plugin/types.go`), never pre-rendered text, with state carried in its own field instead of glued to an identifier. Route output through `ApplyPipes` so `| json`, `| yaml`, and `| table` are three views of one payload, deriving operator availability and qualifiers (`always`, `with-rows`, `when-streaming`, `local-only`) from `internal/component/command/pipe_catalog.go` and refusing unsupported operators by name.

Build JSON with `encoding/json` using standard envelopes (`{"status":"ok","data":{...}}`, `{"status":"error","error":"msg"}`, `{"error":"description","parsed":false}`) and uppercase hex without `0x`. Use plain-English lowercase kebab-case (`^[a-z0-9]+(-[a-z0-9]+)*$`) for JSON keys (`json:"kebab-name"`) and table headings, matching YANG/config keys without abbreviations outside universal protocol acronyms (`bgp`, `as`, `asn`, `ip`, `ttl`, `mtu`, `tcp`, `udp`, `bfd`, `rib`, `vrf`, `mpls`, `rpki`, `roa`, `vrp`, `aspa`, `eor`, `med`, `id`, `utc`); details in `docs/architecture/api/json-format.md`.
