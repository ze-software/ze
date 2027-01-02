# A Commit Succeeds Only When Its Work Is Done

Thomas decided it on 2 January 2027.

## What he was asked and shown

He was asked what a commit of a new VRRP group `gateway` does when the group cannot start
yet: because Ze has not connected to VPP since its start, because VPP stops in the middle of
the commit, or because VPP refuses this one group. He saw three options:

1. Accept the commit, run the other groups, retry `gateway`, and say in the answer of the
   commit that it does not run yet. The main session recommended this one. Ze accepts the
   commit today, and the answer says nothing.
2. Refuse the commit.
3. Only check before the commit that VPP is connected.

## His answer

"We can never ever accept a commit and not do the work. That would be absolutely stupid
because people expect the outcome to be there because the commit succeeded."

"If we have to do anything correct, we should refuse everything all back and then explain
what failed so the customer can remove what failed, commit what work and try again with the
section we failed. That's the only acceptable way we can do something."

## The main session's reading

- The rule holds for every commit and every plugin, and not for VRRP alone.
- A commit that cannot do a part of its work is refused as a whole, and everything is put
  back.
- The refusal names every part that failed, and not only the first one.
- A warning or a finding of `ze doctor` never takes the place of a refusal.

## Open

A network card that is missing at the commit was settled the other way on 1 January 2027
(`plan/records/ruling-missing-network-card.md`): Ze accepts the commit and warns. He is asked
whether that stays.

## Where Ze does not follow it yet

Found in the pages on 2 January 2027, and not searched further:

- A VRRP group that VPP or Linux does not take (`docs/guide/vrrp.md`).
- A change of the firewall or of `traffic control` while VPP is not connected
  (`docs/guide/vpp.md`).
- A static route in a named table that VPP does not answer for (`docs/guide/vpp.md`).
- A change of an interface before the first connection to VPP (`ErrBackendNotReady` in
  `internal/component/iface/config_apply.go`).
