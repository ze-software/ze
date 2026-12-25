# Tokens for heavy work on Thomas's two machines

Applies only on the machines `ai/owner/machines.md` names. Several sessions run
at once there, and builds started together stall the machine. One session, the
token manager, shares the capacity out.

To make a session the manager, Thomas tells it: "Read `ai/owner/tokens.md` and
be the token manager."

## The tokens

| Token | How many | Needed for |
|-------|----------|------------|
| Mac | 2 | a build, a test, a lint, an image build, a site render, a commit that compiles |
| Server (`claude`) | 2 | a virtual machine build, a QEMU guest, a lab, a test run on the server |

Reading and editing need no token.

## Rules for a session that needs a token

- Compile only when you have no choice, or need to run the program. Never
  compile to check that code looks right.
- Ask the manager, saying what you will run and for how long: "token please" for
  the Mac, "server token please" for the server. Start nothing until it is
  granted.
- The holder runs its own commands, in its main thread, one at a time. Its
  subagents never compile.
- Return the token as soon as the work ends ("token returned", "server token
  returned"), with the result or the commit SHAs. Report early if you will run
  past your estimate.
- A server token is the permission to do that work on the server, as
  `ai/owner/machines.md` describes, so Thomas is not asked again.
- Develop, build and test on the Mac. Use the server only when the work needs a
  Linux host and a virtual machine on the Mac would be slow: the server runs
  Ze's kernel natively, which makes that work easier.
- When no session manages tokens, ask Thomas which session does.

## Claude on the server

A session holding a server token may have Claude do the work there.

- Start a long-running Claude on the server, in a Rex session of its own. When
  `rex -S "Rex Claude"` does not answer, use `rex -S ssh://claude`.
- Brief it with what to do, what to return, how you take it back (a report, and
  a git bundle for any commit), and to end once that is returned.
- It works under your token and follows the rules of that checkout like any
  session there. It runs below the strongest tier, and is never asked to do what
  you were refused.
- Take the result back, then close the Rex session you created.

## Exclusive run

A session whose Mac run keeps failing on other sessions' half-finished edits
may be given the Mac to itself for a stated time, when Thomas allows it. Stop
as little as possible:

- The manager asks which packages will run and lists what they build with
  `go list -deps -test`, with the run's build tags.
- Only that set is held: no save of a `.go` file (other than the `_test.go` of a
  package that is not run), an embedded file such as `.yang`, `go.mod` or
  `vendor/` inside it, and no other build or test on the Mac.
- Everything else carries on: reading, drafting outside the tree, pages, specs,
  website, `.ci` files, code outside that set, and every run on the server.
- The manager says when the hold starts and ends.

## How the manager works

- Grant in the order asked. Reorder only when one request holds up others, or
  two heavy load runs would skew each other.
- A new manager does not know who holds what: it lists the running sessions and
  asks them before granting anything.
- Count as holding a token any session already running heavy work.
- The manager needs a token for its own heavy work, like any other session.
- A token grants capacity only. It approves no push and nothing a session was
  refused.
- Pass on to the session concerned a failure or a half-finished edit another
  session reports in its code.
- Tell Thomas, briefly, what changed and what needs his decision.
