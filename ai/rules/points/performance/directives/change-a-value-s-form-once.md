---
kind: note
level:
stage:
---
**Convert a value's representation once on a hot path** — never bounce `typed -> bytes -> typed` (`netip.AddrFrom16(a.As16())`) or `wire -> struct -> wire`. Add the direct operation on the owning type (verify claims that the compiler removes the cost with `-gcflags=-m` or `-gcflags=-S`; `/ze-find-alloc` locates hits).
