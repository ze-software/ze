# placeholder-shipped-as-the-real-artifact

A file in the tree stands where a real binary or data blob belongs, and every
consumer treats it as the real thing. The wiring is correct, the path resolves,
and the copy succeeds, so nothing on the code path can tell. Only running the
product against real hardware or a real client reveals it, which is the one test
the placeholder makes it easy never to write.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-08-28 | - | `tools/ipxe-binaries/ipxe.efi` and `ipxe.pxe`, served by `internal/plugins/provision/staging.go` | The Make retirement audit found that both files already held 28 bytes of placeholder text. The README called them stock builds and the installer copied them to TFTP, so firmware could not boot. | fixed: `stageArtifacts` checks both files before copying either. `validateStaging` checks the staged files. The operator supplies the binaries and gets build instructions on refusal. |
