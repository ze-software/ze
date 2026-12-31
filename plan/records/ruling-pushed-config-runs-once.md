# A pushed configuration file runs once, with no automatic undo

Thomas Mangin, 2026-12-31.

## What was put to Thomas

The case was explained as this one alone: a person or a provisioning system
copies a file to `/perm/ze/config-pushed.conf` on the appliance and restarts it.
`commit`, the web page and `ze appliance config-push` are not affected.

Two answers were offered for a valid file whose BGP sessions do not come back:
Ze goes back to the previous configuration after about 30 seconds, or the new
configuration stays until someone changes it, as after a normal `commit`. The
recommendation was the second, for these reasons:

- a machine set up by cloud-init has no previous configuration to go back to
- `commit confirmed` already goes back by itself for a risky remote change
- the undo that exists does not work, and is removed

The question was: "Are you happy for Ze to run the file once, with no automatic
undo?"

## Decision

Thomas answered (voice-transcribed): "ok do what is right".

## What the answer settles

Ze runs a valid pushed file once and removes it, so a later commit on the device
stays. There is no health monitor and no automatic undo of a boot push. This is
option C of `spec-pushed-config-boots-and-reverts`.

The reading of "do what is right" as an acceptance of the recommendation is the
main session's.

## A pushed file with one faulty service, 2026-12-31

### What was put to Thomas

The example was a pushed file with ten good BGP peers and one with no remote AS. Two
answers were offered:

- A, recommended: refuse the whole file, run the previous stored configuration, and
  keep the file with the reason
- B: run the file without the faulty part, make it the active configuration, and
  refuse later commits until the fault is fixed

He was told that B is the reading closest to his ruling of 2026-11-26
(`ruling-ze-always-starts.md`), which leaves out the faulty service alone, and that
A is closest to the same ruling's answer on a reload, which is refused whole.

### Decision

Thomas answered (typed): "the rule should be that we want the best possible software.
So what do you believe our rule should be?" The main session answered A, with this
rule: Ze runs with a fault only when it has nothing better to run. Thomas then wrote
(typed): "we should fix it".

### What the answer settles

A pushed file is refused whole for a fault that a commit refuses, and the stored
configuration runs. A start with the stored configuration, or with an explicit file,
keeps the ruling of 2026-11-26: it leaves out the faulty service and runs the others,
because there is nothing better to run.

The wording of the rule, and the reading of "we should fix it" as a go-ahead for A, are
the main session's.
