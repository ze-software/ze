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
