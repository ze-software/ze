# Kernel Capabilities (`internal/component/kernelcap`)

Owns Ze's kernel capability enrollment and probing registry: subsystems register the Linux kernel features and modules they cannot function without (`MustRegister`), and `Evaluate`/`Refuse` drive `ze doctor`, `ze config validate`, daemon start, and reload checks using throwaway network namespace behavioral probes, sysctl/AppArmor checks, and kernel module loading (`loader`). Does not own appliance kernel compilation or kernel-profile manifests (`internal/appliance/`), nor individual subsystem enrollments (which register from their own packages).

## Primary design document (read first)

- `docs/architecture/doctor-and-health-checks.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and component-boundary contracts |
| `ai/doors/hub-engine.md` | Covering coarse door for daemon startup, reload refusal, and diagnostic support components |
| `docs/architecture/appliance/kernel-profiles.md` | Kernel module requirements and runtime kernel build guarantees |
| `docs/architecture/linux-limitations.md` | Documented Linux kernel constraints and privilege requirements for behavioral probes |
| `ai/patterns/registration.md` | How subsystems enroll kernel capabilities and doctor codes from their own packages |
| `ai/rules/platform-linux.md` | Linux-only netlink/namespace probes and `!linux` stub rules |
| `ai/rules/user-facing-errors.md` | Operator error contract when a required kernel capability is absent |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Kernel capability registry (`Capability`, `MustRegister`, `Evaluate`, `Refuse`), throwaway network namespace probes (netlink, PPPoX, MPLS, SRv6, modules), AppArmor profile helpers, policy refusal rendering, and doctor checks |
| `loader` | Kernel module loader (`Load`) and local `ze kernel module load` command reading the configured kernel module requirements |
