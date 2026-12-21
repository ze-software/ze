# Share YANG definitions across their consumers

Thomas Mangin, 2026-12-21, in the review of repeated YANG definitions

> we only want to write thing once and import it, never rewrite the same thing twice if you can avoid it

For the fixed TCP maximum segment size action, Thomas wrote

> Use TCP-MSS.

For the authentication key reference, he wrote

> use key-chain

The firewall and policy routing use `tcp-mss`. IS-IS and OSPF use
`key-chain` to select the keys for a level, area or interface.
