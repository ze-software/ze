---
kind: note
level:
stage:
---
**Judge conformance on what the whole stack actually produces.** A requirement met through Linux XFRM, netlink, or another layer counts only when a test verifies the boundary Ze actually installs (preferring integration tests of installed kernel state over builder unit tests); uncalled encoders or dead code emit nothing and never count.

Keep defects, gaps, exclusions, and extensions distinct:
- **Defect:** violates an applicable requirement on the default path — fix it and update broken tests; never mark defective default behavior correct.
- **Gap:** missing applicable capability (including optional features outside agreed scope), still counted where applicable.
- **Exclusion:** `{not-applicable}` for obligations binding topology/IANA/future specs; `binds-another-role` only with proof neither Ze nor its lower layers fill that role; `excluded-kind: feature-out-of-scope` only for obligations conditional on an optional absent feature (citing the RFC condition and scope decision); `{superseded}` pointing to a proven successor (`restated` or `dropped`).
- **Explicit extension:** keep its RFC section, config, and reason in the scope record; never count it as conformant or let it degrade the proven default path.
