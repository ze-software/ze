---
kind: note
level:
stage:
---
**When making something deny by default** (firewall, XFRM catch-all, policy reject, new refusal), find every Ze subsystem that sends its own control traffic or input (UDP route lookups, ICMP probes, keepalives, plugin sessions) from the source — never memory — and exempt or adapt each with a test under the new default.
