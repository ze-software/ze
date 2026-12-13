# Appliance Driver Coldplug (internal/plugins/coldplug)

Owns Ze's one-shot Linux boot cold-plug pass that walks sysfs device `modalias` entries, resolves matching kernel modules through `modules.alias`, `modules.dep`, and `modules.softdep`, and loads them via `finit_module` on gokrazy appliances without udev or modprobe. Does not own kernel profile definitions, module builds, or image assembly (`internal/appliance`).

## Primary design document (read first)

- `docs/architecture/appliance/kernel-profiles.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and platform-boundary contracts |
| `ai/doors/appliance.md` | Appliance boot sequence, kernel requirements, and hardware traps |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement and lifecycle conventions |
| `docs/architecture/appliance/README.md` | Index of appliance boot, installer, and kernel-profile design docs |
| `docs/guide/appliance.md` | Operator-facing appliance boot and hardware driver behavior |
| `ai/rules/platform-linux.md` | Linux-only build tags and syscall boundary rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | One-shot sysfs device walk, modalias glob matching, module dependency index parsing, `finit_module` loader, and Linux appliance boot registration |
