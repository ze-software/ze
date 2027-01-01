# A Network Card That Is Not There

On 1 January 2027 Thomas settled what Ze does when the configuration names a network card
that the machine does not have. The wording below is the main session's. Nothing is
implemented.

## The principle

The result is known at once: a card is there or it is not. Ze puts nothing on hold for a
card that could come later, because nobody would then know what is going to happen.

## Settled

| Situation | What Ze does |
|---|---|
| A card disappears while Ze runs | Ze detects it, removes everything that it had set up on that card, and reports a failure |
| A commit while the card is missing | Ze refuses it and asks the operator to deactivate the configuration of that card. The rest can then be committed |
| The operator puts a card back, or another one in its place | Nothing until the operator configures it again. That commit checks the card, and a card with another MAC address is refused until the configuration names the new one |

## It changes

- `plan/release/fixes/spec-iface-apply-on-device-appear.md`, which sets up a card, a
  tunnel, a mirror and a bridge or bond member by itself when the device appears (its
  goal, AC-1 to AC-3, AC-5 to AC-7, and C-2(b)).
- The commit accepts a missing card today and leaves it out of each step
  (`docs/architecture/iface/logical-name-resolution.md`).

## Not settled

- The same card, with the same MAC address, that goes and comes back by itself within a
  moment, as after a driver reset.
- A start with a card missing. `plan/records/ruling-ze-always-starts.md` says that Ze
  starts. The proposal is that it leaves out what needs the card and reports the failure.
- A cable that is unplugged is not a missing card. The proposal is that its configuration
  stays and a commit is accepted.
