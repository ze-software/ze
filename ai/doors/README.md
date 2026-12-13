# Platform door

<!-- Living docs, maintained by hand (NOT generated). -->

`ai/doors/system.md` is the single platform door every agent opens before it
works on Ze. It does not explain how the code flows: that is the digest's job
(`ai/digests/`). It does not restate a rule: that is the rule file's job. It
answers what every change across Ze must respect:

- third-party plugins and the process boundary
- the public `pkg/` API and build-tag rules
- registration over enumeration
- one schema and one command registry behind every interface
- process-local diagnostics vs SDK `report-issue`, and `internal/le` isolation

Subsystem-specific scope, boundaries, traps, and reading lists live in each
code tree's local `<subsystem>/README.md` and its dedicated primary design
document under `docs/architecture/` (`docs/contributing/navigating-the-code.md`).

**Read `system.md` first, always.** Then open the nearest enclosing
`<subsystem>/README.md` and its primary design document under
`docs/architecture/`.

**The write hook enforces the read.** Before a session's or a subagent's first
Write, Edit or MultiEdit of a Go file (tests included), a YANG module or a templ
file, it must have read `system.md`, the nearest enclosing
`<subsystem>/README.md`, that README's primary design document, and any
`## Design decisions` sections named by `// Design:` headers, each in full: a
Read with no offset and no limit short of the last line, or a `cat` with no
pipe (`writeDesignDoorsRead` and `writeDocsRead`,
`internal/le/hookruntime/writeedit.go` and `docsread.go`;
`ai/rules/points/architecture/directives/read-the-design-doors-before-the-first-code-edit.md`).
Prose and other files are never refused.

**A spec edit is gated the same way.** Before a Write, Edit or MultiEdit of a
spec (`plan/**/spec-*.md`), the context must have read `system.md`, the
`README.md` and primary design document of each subsystem the spec declares,
and the `## Design decisions` sections of each page `./le spec design documents`
derives for the spec as the edit leaves it. A brand-new spec that declares
nothing owes `system.md` alone. A page, a source file or a directory the spec
only cites, in Current Behavior or in prose, owes no section, and a subsystem
the edit removes owes nothing. An edit that lands nothing, because the file
lacks its `old_string`, is judged on the spec on disk
(`writeSpecDoorsRead`, `internal/le/hookruntime/specdoors.go`;
`ai/rules/points/architecture/directives/read-the-design-doors-before-writing-a-spec.md`).

**The door joins the gate by its header.** The hook parses the `door-base`
header of every page here at call time (`<!-- door-base: pkg cmd internal -->`
on `system.md`). Every page here except this README owes one well-formed
header: a page with none, a misspelt opener, or a header that does not close or
names no path refuses every code edit until it is repaired, rather than
covering nothing in silence.

**A read counts for the checkout whose copy it read.** An edit owes the door
and the Go style guide of the checkout the edited file lies in: the nearest
directory above it that is the session's root or a git checkout of Ze (`go.mod`,
`feature-gates.txt` and a `.git` entry). The path as written is walked first,
so a file under the session's root stays its file through a symlink that
leaves it (`tmp/`); only a path that reaches no checkout as written is walked
again with symlinks resolved, and a checkout whose resolved directory is the
session's resolved root is that root. A read is the Read tool's whole read, or
a plain Bash line such as `cat <path>`, optionally after `cd <dir> &&`: only
`cat`, `cat -n` and `nl` of plain paths, joined by `&&` or `;`, with a `cd`
allowed only first, and no quote, variable, glob, comment, pipe, redirection or
heredoc. Any other line records nothing, absolute paths included. Each path is
resolved as the kernel opens it, links before `..`, a relative one from the
physical directory of the `cd` or of the session's cwd. Every operand must be
a regular file the hook can read, or the whole line records nothing: a `cat`
that fails makes `&&` skip the prints after it. A session cwd, a `cd` target,
an operand or a link on the way under `/proc` or `/dev` records nothing
either, because those resolve against the hook's process, not the shell's. A
line whose prints total more than 25000 bytes, counting the seven bytes of
line number `cat -n` and `nl` put before each line, records nothing, because
the harness cuts a long Bash output: print fewer files per line. A file in a
worktree under `.claude/worktrees/<name>/`, or in one elsewhere on the disk
(`ai/owner/machines.md`), owes that worktree's own `ai/doors/system.md` and
`docs/contributing/ze-go-style.md`, and reading them is what clears it. A read
of the main checkout's copy does not count for a worktree edit, nor the
reverse: a branch can change the door or the guide, and the edit's own checkout
is the one whose constraints apply. A refusal names the copy to read by its
path from the session's root (`.claude/worktrees/<name>/ai/doors/system.md`),
or by its absolute path when the checkout lies outside it. A code file in no
checkout (scratch) is not gated by any door; a symlink alias of the checkout is
gated like the checkout (`gatedCheckout`, `internal/le/hookruntime/readgate.go`).

**The main thread names the platform door and subsystem README in every
subagent brief** that touches a subsystem: "Read `ai/doors/system.md`,
`<subsystem>/README.md`, and its primary design document before you act."

| Door | Scope | Covers |
|------|-------|--------|
| `system.md` | Every change | The platform-wide design all subsystems share (`pkg`, `cmd`, `internal`) |

## Keeping `system.md` truthful

`system.md` carries a `<!-- door-base: pkg cmd internal -->` header and points
to the owning pages under `docs/architecture/` and `docs/contributing/` rather
than duplicating subsystem details. When a change makes a platform-wide
contract in `system.md` wrong, edit `system.md` in the same change
(`ai/rules/documentation.md`). Subsystem-specific contracts and traps belong in
the owning `docs/architecture/` page and are indexed from the local
`<subsystem>/README.md`.
