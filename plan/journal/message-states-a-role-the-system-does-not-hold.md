# A message states a role the system does not hold

A builder writes a flag as a constant because the feature that sends the message
normally holds the role the flag states. The setting that gives or removes that
role lives elsewhere, and the builder does not read it, so the message goes on
claiming the role after the system lost it.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-12-30 | spec-rfc4861-ze-owned-must-gaps | VRRP IPv6, `BuildNA` and `naFlags` (`internal/plugins/vrrp/transport/na.go`) | Read, not run. Every unsolicited Neighbor Advertisement sets the Router flag, also when the system does not forward IPv6. RFC4861-6.2.5-1 requires the flag to be zero then, and RFC 9568 Sections 6.4.1 to 6.4.3 require it set for a VRRP Router | open: reconcile the two RFCs, for example by not letting an IPv6 group become Active without forwarding, then close the `{gap}` in `rfc4861.md` |
