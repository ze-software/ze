# Reviewed claims: session 26ebafc8

Each row records a docs claim a reader compared with a change that preserves
behavior. The rules and the check that reads this table are in
`docs/contributing/documentation-testing.md`.

| Doc | Source | Symbol | Commit | Reason |
|-----|--------|--------|--------|--------|
| `docs/contributing/running-commands.md` | `internal/le/rfc/scope.go` | `admitScope` | `99cb3d5d85` | the change refuses a value still in angle brackets; the page's claim is that a refused owner request keeps its operands and session identity, which the change does not touch |
| `docs/features/interfaces.md` | `internal/component/vpp/startupconf.go` | `GenerateStartupConf` | `e80ad957df` | the change enables `tap_plugin.so` when LCP is on; the page's claims are about which MTU a linux-cp tap takes and what `lcp sync` does, and both still hold |
| `docs/guide/monitoring.md` | `cmd/ze/hub/ssh_monitor_session.go` | `sshLiveViewAdmission` | `459780edc5` | the change adds an admission for the AI views; the dashboard, `monitor ping` and `monitor traceroute` are still authorized as typed and accounted from open to close, as the page says |
| `features/installation.md` | `internal/install/disk/run.go` | `runHTTP` | `dd32ddcc44` | the change names the partition with a constant whose value is the same 4; what the page says of growth at install and of its warning still holds |
| `docs/contributing/documentation-testing.md` | `internal/le/doc/wiring/allowlist.go` | `wiringAllowlist` | `517e17d892` | the change adds one reviewed entry; the page says an entry of the reviewed allowlist is exempt and lists none of them |
| `docs/guide/appliance.md` | `internal/install/disk/run.go` | `runHTTP` | `dd32ddcc44` | the change names the partition with a constant whose value is the same 4; a failed growth step still logs `doctor-storage-not-grown` and finishes the install |
| `docs/guide/appliance.md` | `internal/install/disk/run.go` | `growISOPerm` | `dd32ddcc44` | the change names the partition with a constant whose value is the same 4; the installer still extends partition 4 and mounts `/perm` only to resize it |
