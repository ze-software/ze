---
spec: ipsec-spd-final-discard-vpp-ospf-spd-i-gaps
topic: IPsec
feature: ikev2-engine
found-by: rfc-check
pages: docs/guide/ipsec.md
compare: none: no comparison page describes what Ze does when the kernel refuses an IPsec policy
---

## Before

With a `vpn ipsec` block, Ze installs a final IPsec policy that drops, by
default, all traffic no other policy names. If the Linux kernel refused that
policy while Ze started, Ze ran on without it: the tunnels came up, and
unmatched traffic passed in the clear. `ze doctor` said so, but the policy went
in only after a restart of Ze or a commit that changed `vpn ipsec`.

A `vpn ipsec policy` entry that the kernel refused at the start waited for the
same restart or commit. A kernel that answered "protocol not supported" to such
an entry left no line about that entry in the log or in `ze doctor`.

## After

On the Linux kernel backend Ze tries the refused final policy again every 10
seconds, until the kernel accepts it. The log then says `the SPD catch-all is now
installed`, and the `ze doctor` finding goes. The final policy of each XFRM
interface that a peer binds with `vti bind` is tried again in the same way. So is
each refused `vpn ipsec policy` entry, while the final policy is in. Ze logs a
cause once, not at each try.

Until the kernel accepts the final policy, unmatched traffic still passes in the
clear. The change ends that time without your help. It does not remove it. A
cause inside Ze's own process or the kernel's build, such as a missing
`CAP_NET_ADMIN`, still needs the fix that `ze doctor` names.

Ze holds the final discard back in one case: a refused commit took out a `vpn
ipsec policy` entry of the running configuration, and the discard could then cut
your own SSH session. `ze doctor` names the entry. A restart of Ze, or the next
accepted commit that changes `vpn ipsec`, installs both.

"Protocol not supported" is now a refusal like any other. A start logs and
reports each entry, and a commit is refused with the error of the first entry
that Ze could not install.

The VPP backend has no such timer. There, an address change on an interface, a
commit that changes `vpn ipsec` or a restart of Ze installs the final policy.

## Corrects

none

## Exposure

Routers with a `vpn ipsec` block, `unmatched` unset or set to `discard`, and a
kernel that refused the final policy when Ze started. Unmatched traffic passed in
the clear until a restart or a commit. `ze doctor` reported it as
`doctor-ipsec-spd-catch-all-missing`. A router whose kernel accepted the policy at
the start was not exposed.

## Upstream

none

## Asked by

none
