---
kind: directive
level: MUST
stage:
---
**The work a change owes MUST be measured by what the change can now reach, and MUST NOT be measured by the files you edited.** The other call site, the sibling path with the same shape, the test that asserts the behavior you changed, the consumer of the name you renamed: each is inside the change whether or not it appears in the diff. A set derived from `git diff` is the edited set wearing another name. A path that builds an object fresh and a sibling that replaces or restores it (a rekey, a reload, a renegotiation, a replacement session) are such siblings: both MUST carry forward the facts of the first activation, such as a birth time or an established identity, and recompute only what the new object owns.
