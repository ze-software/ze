---
kind: note
level:
stage:
---
**Keep the installer initrd pure Go and never cross-compile host binaries.** `cmd/ze-installer` runs as a single static PID 1 binary with zero external tools (no busybox, no `exec.Command`): read `/proc` and `/sys`, use in-process Go replacements (`docs/architecture/appliance/installer-initrd.md`), isolate unavoidable syscalls in `_linux.go` helpers testable behind fakes, and verify with `./le test qemu installer`. Apply `GOARCH=<target>` only when building target binaries (or `ze appliance initrd`), never host tools like `bin/ze-host`.
