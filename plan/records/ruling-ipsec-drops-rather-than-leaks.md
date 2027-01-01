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
