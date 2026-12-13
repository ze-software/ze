# Zero-Allocation Byte Iterators (`internal/iter`)

Generic zero-allocation iterators (`Elements`, `SizeFunc`) for walking variable-length wire records inside borrowed byte slices without copying. Protocol wire parsers and BGP UPDATE section iterators live in `internal/core/bgp/` and `internal/component/bgp/wireu/`.

## Primary design document (read first)

`docs/architecture/buffer-architecture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries, zero-copy buffer conventions, and package placement |
| `docs/architecture/buffer-architecture.md` | Caller-owned pooled buffers and zero-allocation slicing discipline |
| `docs/architecture/memory/lifetime-contracts.md` | Borrowed-slice lifetime rules that callers of `Elements` rely on |
| `ai/digests/wire-and-pools.md` | Hot-path wire iteration and allocation invariants |
| `ai/rules/performance.md` | Zero-allocation encoding and iteration rules |
| `ai/rules/go-standards.md` | Ze Go conventions and error-handling rules |

## Packages here

- `.` (`package iter`) — Generic zero-allocation `Elements` iterator over variable-length records in byte slices.
