# Tunnel traffic is dropped rather than sent in the clear

Thomas Mangin, 2027-01-01 (voice-transcribed).

## What Thomas said

An agent asked what happens to the traffic of an IPsec tunnel during `ze request restart`
on a router where VPP runs on: (A) it is dropped until Ze is back, because the IPsec rules
stay in VPP, or (B) it can leave unencrypted, because Ze takes the rules out on its way
out. It recommended A.

- "Yes, we should drop if required because we do not want to leak information. It's better
  to drop packet than to leak information, which could be used otherwise. If you must go
  through the tunnel, you must go through the tunnel. We don't want the IP address of the
  device on the other side to be identified whilst we are configure."

"Whilst we are configure" is "whilst we are configuring".

Told that his rule was recorded for IPsec: "It is more than a spec instruction, it is a design
instruction for the software and should be stored in design document too." It stands in
`docs/architecture/core-design.md`.

Later the same day he was asked two more questions, and answered "1 A" and "2 config option
for each behaviour on the tunnel":

1. The operator deleted `vpn ipsec` while no Ze ran, and VPP still has the old rules. (A) Ze
   leaves them alone, and `ze doctor` reports them and gives the command that removes them,
   which restarts VPP. (B) Ze works out that nobody wants them and removes them itself. The
   agent recommended A, because Ze can guess wrong and then lets the traffic of a wanted
   tunnel out.
2. A tunnel with its own interface (`vti bind`) goes down. (A) Routing decides, so a backup
   line takes over, possibly unencrypted. (B) The traffic is dropped, so a backup line never
   takes over. The agent recommended A. Thomas chose neither for every tunnel: each tunnel
   gets an option that selects one of the two. He did not name the default.

## What it settles

- On `ze request restart` with systemd, the IPsec rules stay in VPP until the next Ze takes
  them over. This answers choice C-1 of
  `plan/release/fixes/spec-ipsec-rules-outlive-ze-in-vpp.md`.
- For VPP it replaces the decision of 2026-10-20 (Q6 B), by which Ze takes its IPsec rules
  out at every exit. A stop of Ze ends VPP (`plan/records/ruling-vpp-stops-with-ze.md`), so
  the rules need not be taken out there either.
- The address of a host behind the tunnel is part of what must not leak, and not only the
  content of the packet.

## An agent's reading, not Thomas's words

- He gave a reason that is wider than the question: "If you must go through the tunnel, you
  must go through the tunnel." It is read as the rule for IPsec in Ze: wherever Ze chooses
  between dropping the traffic of a configured tunnel and sending it in the clear, it drops.
- Places to check against that rule, each with its own answer in a spec: the Linux kernel
  backend when Ze stops or restarts, because the kernel forwards on without Ze; a tunnel
  that is down or not up yet under `vpn ipsec unmatched bypass`; and the links of VPP that
  are up before the rules are bound
  (`plan/release/fixes/spec-ipsec-links-wait-for-the-spd.md`).
- It does not say that the router drops all its other traffic after a stop. An entry that
  drops the traffic of a tunnel alone is enough for the rule.
