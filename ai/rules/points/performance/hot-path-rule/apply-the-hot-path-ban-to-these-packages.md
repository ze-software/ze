---
kind: note
level:
stage:
---
**Hot paths governed by the buffer/string rules** (use `AppendTo(buf []byte) []byte` from `attribute/text_append.go`): wire encoding/decoding (`message/`, `wireu/`, `attribute/`), per-UPDATE processing (`reactor/`, `adj_rib_in/`, `persist/`, `rr/`, `rs/`), per-route evaluation (`rib/bestpath.go`, `rib/event.go`, `rib/route.go`), NLRI parsing/formatting (`nlri/*/`, `rib_nlri.go`), and filters (`reactor/filter_*.go`).
