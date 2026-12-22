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

Development happens on the machine the agent runs on: Thomas starts sessions
on either one. Running tests on the `claude` server is preferred, not
mandatory: unit and functional tests, the builds a test needs, QEMU guests,
labs, the interop Docker host and every other VM prefer `claude` when it is
reachable and has capacity. The Mac is the machine Thomas works on, so
offloading test runs to `claude` keeps its CPU and disk free. A session on the
Mac develops there and sends runs to `claude` (via Rex or SSH) when practical;
when `claude` is unreachable, busy, short on disk or impractical for the run
(for example, a single-test `./le rfc record` required before committing), the
session may run tests locally on the Mac instead. A session on the server
develops and tests there, in its shared checkout like any other session. The
main thread reads `./le job report` on the machine running the test before
starting it. A test runs once, on one machine: once one machine runs it, the
other never repeats it.

The one exception is a performance figure (time or throughput that is
reported, compared or recorded). The server is a KVM guest on a host nobody
here knows, so its figures mean nothing, and the Mac's do. A perf run, and the
QEMU guest a Linux-only harness is measured in, runs on the Mac. Memory
allocation figures do not depend on the host and are measured on the server.

Each machine reaches the other through Rex, directly over Tailscale: the Mac
reaches the server as Rex host `claude`, the server reaches the Mac as Rex host
`mac`. Both Rex servers serve their API on the tailnet, so neither direction
needs the VPN or an SSH tunnel. A run started through Rex sits in a pane Thomas
can watch.

## Work that is tested on the other machine

Develop it in the main checkout of the machine you are on, like any other work,
and never in a worktree. The other machine tests commits only, so the order is:

1. Commit the work to `main` through `./le commit create`. A commit owes no
   green run first (`ai/rules/pre-release.md`), so name in its body the test
   that is still to run on the other machine.
2. Carry `main` to the other machine through git, and test that commit there in
   a temporary checkout, detached at the commit.
3. Remove the temporary checkout when the run ends, green or red.
4. Fix a red in the main checkout here, with a further commit, and test again.

The temporary checkout exists for the length of one run. Nobody edits or
commits in it, so it never holds work that has to be brought back. The other
machine's shared checkout is not used, because its own sessions keep
uncommitted work in it.

Work you cannot commit yet is tested on the machine you are on.

## What you may do on the other machine

Two things, without asking, and nothing else:

1. Bring your `main` to it through git, and open a temporary checkout of the
   commit under test, detached, under `.claude/worktrees/<name>`.
2. Run the tests of the feature you are working on in that checkout, then
   remove it.

On the server, a session holding a server token (`ai/META-DECISIONS.md`, "How
agents work") may also build and run virtual machines and labs for the commit
under test, with the builds they need.

Everything else on the other machine waits for Thomas's authorisation: a build
for its own sake, a cleanup, reading or listing files, changing its
config. The connection check, the Rex session a test runs in, reading that
test's output and the `./le job report` read before a test starts are part of
running the test.

The other machine's shared checkout changes only through its own sessions and
git. Never edit, copy or patch a file there, never pull into it for your work,
and never stash, discard or overwrite anything in it.

Where the commits come from: the Mac reaches the server, so the Mac fetches
the server's `main` directly over SSH. The server cannot reach the
Mac's git, so the Mac's commits travel to the server as a git bundle, which
moves commits between development machines and publishes nothing. Pushing to
origin still needs Thomas's order.

The repository's rules for heavy work hold on both machines. A session runs one
CPU-intensive job at a time, whichever machine runs it, and the main thread
reads `./le job report` on the machine that will run a test before it starts
it.

## From the Mac to the server

Use Rex host `claude`, which reaches the server's Rex over Tailscale. `rex` is
not on the Mac's PATH. It lives inside the Rex app:

```sh
REX=$(find /Applications/Rex*.app -name rex -type f | head -1)
X() { "$REX" -S claude "$@"; }
X whoami --json   # fails when the server or Tailscale is down; `"$REX" hosts check` says which
```

If Rex host `claude` does not answer, try SSH host `claude`, which uses the VPN
when it answers and Tailscale otherwise; if the server is unreachable or lacks
capacity/space, run the tests locally on the Mac instead and note that in your
report.

Read the server's load before choosing it:

```sh
ssh claude 'export PATH=/usr/local/go/bin:$HOME/go/bin:$PATH GOPATH=$HOME/go &&
  cd ~/Code/github.com/ze-software/ze/main && ./le job report'
```

Ship the commits of `main` that origin does not have as a bundle, in a command
of its own. The copy goes over SSH:

```sh
git bundle create ~/tmp/<name>.bundle origin/main..main
scp ~/tmp/<name>.bundle claude:tmp/<name>.bundle && rm ~/tmp/<name>.bundle
```

Then run the test in a pane of a Rex session on the server. Name the session
after the work, wait for the run, read the pane, then close the session. A
pane's shell does not read the profile, and neither does a non-interactive
`ssh claude '<cmd>'`, so put Go on PATH first. The pane fetches the bundle
into the temporary checkout and removes both after the run. It fetches origin
first, because the bundle holds only what comes after origin's `main`. When
`main` holds nothing origin lacks, git refuses to write an empty bundle: skip it
and use `origin/main` in place of `FETCH_HEAD`.

```sh
X new ze-unit-bgp --json
X run -s ze-unit-bgp --label tests --keep-open --focus=false --json --wait -- sh -c \
  'export PATH=/usr/local/go/bin:$HOME/go/bin:$PATH GOPATH=$HOME/go &&
   cd ~/Code/github.com/ze-software/ze/main &&
   git fetch origin && git fetch ~/tmp/<name>.bundle main &&
   git worktree add --detach .claude/worktrees/<name> FETCH_HEAD &&
   (cd .claude/worktrees/<name> && ./le test unit <package>);
   status=$?; git worktree remove .claude/worktrees/<name>; rm ~/tmp/<name>.bundle; exit $status'
X capture -s ze-unit-bgp -b <block_ids[0] from run> --trim
X kill ze-unit-bgp
```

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

A test runs in a pane of a Rex session on the Mac. Name the session after the
work, wait for the run, read the pane, then close the session. A pane's shell
does not read the profile either, so take Go from Homebrew's directory. The Mac
fetches the server's `main` over SSH into a temporary checkout, and removes it
after the run:

```sh
X='rex -S mac'
$X new ze-unit-bgp --json
$X run -s ze-unit-bgp --label tests --keep-open --focus=false --json --wait -- sh -c \
  'export PATH=/opt/homebrew/bin:$HOME/go/bin:$PATH &&
   cd /Users/thomas/Code/github.com/ze-software/ze/main &&
   git fetch claude:Code/github.com/ze-software/ze/main main &&
   git worktree add --detach .claude/worktrees/<name> FETCH_HEAD &&
   (cd .claude/worktrees/<name> && ./le test unit <package>);
   status=$?; git worktree remove .claude/worktrees/<name>; exit $status'
$X capture -s ze-unit-bgp -b <block_ids[0] from run> --trim
$X kill ze-unit-bgp
```

`run --wait` exits with the command's status. A pane keeps about 64 MiB of
output, so a long run writes its log to a file and you read that file.
`rex __internal skill` prints the full Rex guide.
