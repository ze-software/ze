# Thomas's two development machines

Applies only on the two machines below. Anywhere else, ignore this file.

## Which machine you are on

Find out before your first command, from `uname -sm` and `hostname`:

| Machine | `uname -sm` | `hostname` | Checkout |
|---------|-------------|------------|----------|
| Thomas's Mac | `Darwin arm64` | `thomasmangin-…` | `/Users/thomas/Code/github.com/ze-software/ze/main` |
| The server | `Linux x86_64` | `claude` (a KVM guest) | `/home/thomas/Code/github.com/ze-software/ze/main` |

If neither row matches, you are not on Thomas's machines and the rest of this
file does not apply.

## Which machine a test runs on

The server `claude` (`Rex Claude`: 32 CPUs, 31 GiB RAM, 4 native job slots) is
the preferred build and test offload server for Mac sessions. Develop on the
Mac, and offload heavy or medium runs to `Rex Claude` (multi-package unit tests,
`-race`, lint sweeps, RFC/mutant discrimination batches, break scripts, and
functional/Docker/VPP/netns suites), as well as any test when the Mac
`./le job` queue has waiting jobs or Mac disk space is tight. Keep quick
single-package checks when the Mac is idle (under ~30s) and all performance
or QEMU timing measurements on the Mac.

A session Thomas starts on the server develops and tests there, in its shared
checkout like any other session. The main thread reads `./le job report` on
the machine running the test before starting it (confirming `>= 4 GiB`
available RAM and `>= 5 GiB` free disk). A test runs once, on one machine:
once one machine runs it, the other never repeats it.

The one exception is a performance figure (time or throughput that is
reported, compared or recorded). The server is a KVM guest on a host nobody
here knows, so its figures mean nothing, and the Mac's do. A perf run, and the
QEMU guest a Linux-only harness is measured in, runs on the Mac. Memory
allocation figures do not depend on the host and are measured on the server.

Each machine reaches the other through Rex, directly over Tailscale: the Mac
reaches the server as Rex host `Rex Claude`, the server reaches the Mac as Rex host
`mac`. Both Rex servers serve their API on the tailnet, so neither direction
needs the VPN or an SSH tunnel. A run started through Rex sits in a pane Thomas
can watch.

## Work that is tested on the other machine

Develop in the main checkout of the machine you are on, like any other work,
and never in a worktree for editing. The other machine runs disposable tests in
temporary detached worktrees (`.claude/worktrees/<agent>-<job>`) and never
edits shared files there:

1. Carry committed `main` via `git bundle create ~/tmp/<name>.bundle origin/main..main`
   (or an uncommitted test patch via `git diff > ~/tmp/<name>.patch`) through
   `rex cp <local> "Rex Claude":tmp/`. Commit-based verification still names
   any remaining remote check in the commit body when needed.
2. Open a unique detached worktree under `.claude/worktrees/<agent>-<job>` on
   `Rex Claude` (`FETCH_HEAD` or `origin/main`, optionally applying `<name>.patch`
   inside that worktree only).
3. Remove the temporary worktree and bundle/patch when the run ends, green or
   red.
4. Fix a red in the main checkout here, and test again.

Each temporary worktree exists only for one run under one agent's slot. Nobody
edits or commits in it, so it never holds work that has to be brought back. The
other machine's shared checkout is never used for agent offload runs, because
its own sessions keep uncommitted work in it.

## What you may do on the other machine

Two things, without asking, and nothing else:

1. Bring your `main` (committed via `git bundle`) and/or an uncommitted test
   patch (`git diff` via `rex cp`) to `claude` (`Rex Claude`), and open a
   unique temporary checkout detached under `.claude/worktrees/<agent>-<job>`.
2. Run builds, lints, unit/RFC/mutant suites, Docker, VPP, and functional
   tests in that temporary checkout, then remove it when the run ends.

Up to **4 agents concurrently** share `claude` (`Rex Claude`) in separate
isolated `.claude/worktrees/<agent>-<job>` worktrees via `./le coord host`.
Wrap a remote run cleanly with `./le coord host run host claude agent <name> purpose "<what>" command <cmd...>`,
or acquire/wait explicitly with `./le coord host acquire host claude agent <name> purpose "<what>" [wait]`
and release immediately with `./le coord host release host claude agent <name>`. Reserve
`exclusive` strictly for tests that mutate host-global state (fixed host
ports, global host netns, or VPP/Docker suites that cannot share the host).
Queue priority is modular and configured dynamically via `./le coord host priority`
(`list`, `set`, `clean`), defaulting to auto-matching active rules
(currently seeded with `vpp` matching VPP/DPDK specs, paths, and purposes ahead
of normal waiters; override per request with `priority auto|normal|<rule>`).
Everything else on the other machine waits for Thomas's authorisation: reading
or listing unrelated files, or changing its config. The connection check, the
temporary Rex session a test runs in, reading that test's output and the
`./le job report` read before a test starts (`>= 4 GiB` available RAM and
`>= 5 GiB` free disk) are part of running the test.

The other machine's shared checkout changes only through its own sessions and
git. Never edit, copy or patch a file there, and never stash, discard or
overwrite anything in it. Pull into it only when Thomas named that checkout as
the place the work is to land, with `git pull --rebase --no-autostash` and only
when its tree is clean; a dirty tree is reported to him instead.

Where the commits come from: the Mac reaches the server, so the Mac fetches
the server's `main` directly over SSH when SSH is available, or via `rex -S`.
The server cannot reach the Mac's git, so the Mac's commits travel to the server
as a git bundle (via `rex cp` over Tailscale, or `scp` if SSH answers), which
moves commits between development machines and publishes nothing. Pushing to
origin still needs Thomas's order.

The repository's rules for heavy work hold on both machines. A session runs one
CPU-intensive job at a time, whichever machine runs it, and the main thread
reads `./le job report` on the machine that will run a test before it starts
it.

## From the Mac to the server

Use Rex host `Rex Claude`, which reaches the server's Rex over Tailscale. The
label has a space, so quote it. `rex` is not always on the Mac's PATH. It lives
inside the Rex app:

```sh
REX=$(find /Applications/Rex*.app -name rex -type f | head -1)
X() { "$REX" -S "Rex Claude" "$@"; }
X whoami --json   # fails when the server or Tailscale is down; `"$REX" hosts check` says which
```

Prefer `rex cp` over Tailscale for moving a git bundle or patch file to
`"Rex Claude":tmp/`. Plain `ssh claude` / `scp claude` may fail with
`Too many authentication failures`; if `Rex Claude` is unreachable or lacks
capacity/space, run the tests locally on the Mac instead and note that in your
report.

Ship the commits of `main` that origin does not have as a bundle:

```sh
git bundle create ~/tmp/<name>.bundle origin/main..main
"$REX" cp ~/tmp/<name>.bundle "Rex Claude":tmp/<name>.bundle && rm -f ~/tmp/<name>.bundle
```

Then run the test in a **single-window** Rex session on the server (`X new ... -- ...`),
never `X new` followed by a second `X run` (which leaves an extra idle `shell`
tab behind). Install an `EXIT` trap immediately after creating the session so
it and its window always close on green, red, error, or timeout:

```sh
created=$(X new ze-unit-<agent>-<job> --window tests --keep-open --json -- sh -c \
  'export PATH=/usr/local/go/bin:$HOME/go/bin:$PATH GOPATH=$HOME/go &&
   cd ~/Code/github.com/ze-software/ze/main &&
   ./le job report &&
   git fetch origin && git fetch ~/tmp/<agent>-<job>.bundle main &&
   git worktree add --detach .claude/worktrees/<agent>-<job> FETCH_HEAD &&
   (cd .claude/worktrees/<agent>-<job> && ./le test unit <package>);
   status=$?; git worktree remove --force .claude/worktrees/<agent>-<job> >/dev/null 2>&1 || true; rm -f ~/tmp/<agent>-<job>.bundle ~/tmp/<agent>-<job>.patch; exit $status')
sid=$(printf '%s' "$created" | jq -er '.session_id')
bid=$(printf '%s' "$created" | jq -er '.initial_windows[0].block_ids[0]')
trap 'X kill "$sid" >/dev/null 2>&1 || true' EXIT
X wait -s "$sid" "$bid"; rc=$?
X capture -s "$sid" -b "$bid" --trim
exit "$rc"
```

When `main` holds nothing origin lacks, git refuses to write an empty bundle:
skip the bundle copy and use `origin/main` in place of `FETCH_HEAD`. Keep the
`EXIT` trap intact so no empty `shell` or finished `tests` tab ever remains open.

## From the server to the Mac

A session on the server sends only performance runs to the Mac. Use Rex host
`mac`, which reaches the Mac's Rex over Tailscale while the Rex app runs on
the Mac and its Rex server is signed in to the tailnet. Check that it answers
first:

```sh
rex -S mac whoami --json   # fails when the Mac is asleep, offline or off the tailnet
```

Report a Mac that does not answer to Thomas and don't work around it: only he
can bring it back. Never run the test on the server instead.

Run the test in a single-window Rex session on the Mac with an `EXIT` trap so
nothing stays open after the run:

```sh
X() { rex -S mac "$@"; }
created=$(X new ze-unit-bgp --window tests --keep-open --json -- sh -c \
  'export PATH=/opt/homebrew/bin:$HOME/go/bin:$PATH &&
   cd /Users/thomas/Code/github.com/ze-software/ze/main &&
   git fetch claude:Code/github.com/ze-software/ze/main main &&
   git worktree add --detach .claude/worktrees/<name> FETCH_HEAD &&
   (cd .claude/worktrees/<name> && ./le test unit <package>);
   status=$?; git worktree remove --force .claude/worktrees/<name> >/dev/null 2>&1 || true; exit $status')
sid=$(printf '%s' "$created" | jq -er '.session_id')
bid=$(printf '%s' "$created" | jq -er '.initial_windows[0].block_ids[0]')
trap 'X kill "$sid" >/dev/null 2>&1 || true' EXIT
X wait -s "$sid" "$bid"; rc=$?
X capture -s "$sid" -b "$bid" --trim
exit "$rc"
```

`wait` exits with the command's status. A pane keeps about 64 MiB of
output, so a long run writes its log to a file and you read that file.
`rex __internal skill` prints the full Rex guide.
