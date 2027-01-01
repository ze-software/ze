# VPP stops when Ze stops

Thomas Mangin, 2027-01-01.

## What Thomas said

An agent asked whether IPsec's rules may stay in VPP when Ze stops, because VPP ran on
under systemd and could then forward protected traffic unencrypted. It recommended yes.

- "no, if ze stops VPP should stop - why do you think we should leave it ?"

## What it settles

- A stop of Ze ends VPP on every host. Under systemd Ze stops the unit of VPP. That VPP
  ran on there was the design of an agent, and no ruling of Thomas.
- The question about the rules of IPsec after a stop is gone: nothing forwards then.

## An agent's reading, not Thomas's words

- A Ze that was killed or crashed did not stop VPP, and cannot. VPP runs on, and the next
  Ze uses it. This follows his decision of 2026-11-23, by which Ze goes on with a VPP that
  is alive and still forwards (`docs/research/vpp-deployment-reference.md`, "Design
  decisions").
- `systemctl restart ze` is a stop and a start, because systemd sends Ze the same signal
  for both.
- `ze request restart` keeps the VPP in its systemd unit, as before. The graceful restart
  designs that he approved on 2026-12-31 need it. Asked whether the rules of IPsec stay in
  VPP meanwhile, he answered later the same day that they do
  (`plan/records/ruling-ipsec-drops-rather-than-leaks.md`).
