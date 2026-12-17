---
kind: directive
level: MUST
stage:
---
- **Every JSON key and every displayed table column heading MUST be plain English, lowercase kebab-case (`^[a-z0-9]+(-[a-z0-9]+)*$`), matching its YANG leaf or config tree key where one exists, spelled out in full with no abbreviations outside universal protocol acronyms (`bgp`, `as`, `asn`, `ip`, `ttl`, `mtu`, `tcp`, `udp`, `bfd`, `rib`, `vrf`, `mpls`, `rpki`, `roa`, `vrp`, `aspa`, `eor`, `med`, `id`, `utc`), and MUST NOT be camelCase, snake_case, uppercase, or renamed behind a display-only column heading override; every exported struct field that reaches JSON output MUST carry a `json:"kebab-name"` tag.** JSON MUST be built with `encoding/json` rather than string concatenation. The envelopes are `{"status":"ok","data":{...}}`, `{"status":"error","error":"msg"}` and `{"error":"description","parsed":false}`; raw hex is uppercase with no `0x`. The key set, the address families and the one exemption are `docs/architecture/api/json-format.md`.
