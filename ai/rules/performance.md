# Memory and Encoding

**When:** before writing buffer, pool, allocation, string-building, or wire-encoding code, or converting a value between representations on a hot path
**Severity:** blocking
**Related:** architecture, go-standards, repo-maintenance

## Directives

**Take a pool Ze already has before you write one.** A session that met only a BGP pool or none at all wrote its own, although `BufMux` already worked that way. "Choosing a pool" in `docs/architecture/buffer-architecture.md` has one row for each shape, chosen by what you store: `textbuf` for text, `bufpool` for shared bytes, `blockpool` for typed records with a limit, `BufMux` for BGP buffers. A byte pool can not hold a value with a pointer in it, a string or a `time.Time` included, because the garbage collector does not see it there. When no row fits, the new pool adds its row in the same change.

**All wire encoding MUST write into a pooled, bounded buffer the caller owns: the callee writes into `buf[off:]`, returns the bytes written, and allocates nothing.** Encoding code MUST NOT call `append(buf, ...)`, `make([]byte, N)` in a helper, `buildFoo() ([]byte, error)`, `.Bytes()`, `.Pack()`, `x.Len()` before `x.WriteTo()` on a hot path, or a hand-built `BufHandle{Buf: make(...)}`, and MUST use an offset write, a pool-issued handle, `writeFoo(buf, off) int`, `.WriteTo(buf, off)` and skip-and-backfill for a length field instead. `make([]byte, N)` stays correct in a pool `New` func, session buffer creation, cached encoding, a result copy handed to a caller, JSON marshaling, tests, IPC framing and config parsing. Every buffer in one pool is the same maximum size; the model behind all of it is `docs/architecture/buffer-architecture.md`, and `/ze-find-alloc` and `/ze-fix-alloc` audit and repair a path.

**Convert a value's representation once on a hot path** — never bounce `typed -> bytes -> typed` (`netip.AddrFrom16(a.As16())`) or `wire -> struct -> wire`. Add the direct operation on the owning type (verify claims that the compiler removes the cost with `-gcflags=-m` or `-gcflags=-S`; `/ze-find-alloc` locates hits).

## Common Mistakes

**A per-UPDATE, per-route or per-NLRI function MUST NOT allocate: no `make([]byte, n)`, no `func Encode() []byte`, no `fmt.Sprintf`, no `.String()` in a loop, no `[]string` plus `strings.Join`.** It MUST take a pool buffer or the caller's buffer and return the bytes written, and a `WireUpdate` MUST NOT be held past the return of the pool buffer its payload references. The mistake-and-fix table, with the cost of each, is `docs/architecture/buffer-architecture.md`.

## Three Rules

**On a hot path `fmt` MUST NOT be called, `.String()` MUST NOT be concatenated, `+` MUST NOT join two strings, and a value that will be compared MUST be stored typed (`netip.Addr` with `.Compare()`), never as a string.** Build text with `textbuf.Buffer` or an `AppendTo(buf []byte) []byte` method instead, and release a pooled buffer whose `Slice()` you took. `fmt` MAY still be used where it runs once and has no textbuf equivalent: CLI output, startup and shutdown messages, config load errors, a cold web render, tests, `fmt.Errorf("...: %w", err)`, `%T`, `%v` over an `any`, and a one-shot `http.Error`; a compile-time `const x = "foo" + "bar"` MAY use `+` because the compiler folds it, and a cold-path `+` is converted on touch rather than swept. The replacement tables are `docs/architecture/textbuf-string-building.md`.

## Hot Path Rule

**Hot paths governed by the buffer/string rules** (use `AppendTo(buf []byte) []byte` from `attribute/text_append.go`): wire encoding/decoding (`message/`, `wireu/`, `attribute/`), per-UPDATE processing (`reactor/`, `adj_rib_in/`, `persist/`, `rr/`, `rs/`), per-route evaluation (`rib/bestpath.go`, `rib/event.go`, `rib/route.go`), NLRI parsing/formatting (`nlri/*/`, `rib_nlri.go`), and filters (`reactor/filter_*.go`).
