# Ruling: the Go temp dir of every le command lives on the cache drive

- **Date:** 2026-12-07
- **Owner:** Thomas Mangin
- **Context:** A development Mac reached 98% of its disk. The Go build cache was within its 20G budget; 51.7G sat in 1,037 `go-build*` work directories under the system `TMPDIR`, which nothing reaps. The go command removes its work directory only when it ends normally, and le set `GOTMPDIR` only on a test run (to `~/.zt`, on the home device, since 2026-10-16), so every `go vet`, build and lint le started wrote its work directory under `TMPDIR`, and a killed one left it there. Routing those commands to `~/.zt` as well was proposed. On the Linux server `claude`, `/` holds the home and is 98G, while `~/.cache` is a 295G drive of its own.

## Decision

Thomas's words, as voice-transcribed and relayed by the main session, first on the proposal to route every command to `~/.zt`:

> "the .cache folder is a different drive on the claude machine. We cannot store things on slash, it is too small."

and then, on where the tests' own temp dirs go:

> "have the le test in .cache/<something> not .zt"

The main session read it as: one temp directory for every Go command le starts, tests included, at `<cache home>/zt`, where the cache home is `$XDG_CACHE_HOME` when it is set and `<home>/.cache` otherwise; `~/.zt` is retired with no fallback to it.

## What this requires

1. `GOTMPDIR` is `<cache home>/zt` on every Go command le starts: a test run, a build, a vet, a list, a lint, and a direct `go` child of `./le job run`.
2. The base keeps its socket budget: a base longer than 23 bytes is refused with its reason and fix, and the command then keeps Go's default. `<home>/.cache/zt` fits a home of 13 bytes or fewer, which both development machines have. The directory therefore sits beside `~/.cache/ze`, not inside it.
3. The store trim's `test-temp` row reaps that directory: a `go-build*` work directory idle for 2 hours, any other entry idle for 6, and never a work directory a running process names.
4. The move of 2026-10-16 to the home device is reversed. Its reason stands as a known cost: on the Linux server the cache drive's `fsync` under concurrent writers was measured ten times slower than the home device's (`plan/journal/full-disk-false-red.md`, 2026-10-16).
