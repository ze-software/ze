---
kind: note
level:
stage:
---
**Persist runtime state through `statestore.Put`/`Get` (`internal/core/statestore`) under a key registered in `pkg/zefs/keys.go`,** sharing the single `*zefs.BlobStore` opened at startup so config flushes cannot drop state keys. Raw `os.WriteFile`/`Create`/`OpenFile`/`Rename` are only for kernel/device files (`/proc`, `/sys`, `/dev`, cgroup, ethtool), ephemeral scratch (`/tmp`, `/run`, sockets), external outputs (`resolv.conf`, systemd units, PEM/MRT dumps, self-update), and the storage layer itself (new ones need an allowlist entry with reason; `./le arch fs-persistence check` enforces this).
