---
kind: directive
level: MUST
stage:
---
**Every VM and test guest MUST run Ze's own system (its kernel and base as the appliance builds them) and MUST NOT be built on Alpine (`ai/META-DECISIONS.md`).** For any guest still booting Alpine, an Alpine-only problem is out of scope: fix it by moving that guest to Ze's system — never ask Thomas about it and never work around it in Ze, tests, or harnesses.
