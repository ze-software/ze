# Memory Lock Plugin (internal/plugins/memlock)

Locks the running Ze executable's own file-backed pages in memory on Linux via `mlock2(2)` (`MLOCK_ONFAULT`) during `init()`, preventing kernel page-cache reclaim thrashing under memory pressure, and registers a `ze doctor` check (`memlock-rlimit`) reporting `RLIMIT_MEMLOCK` readiness. Removing this plugin leaves the daemon running with evictable executable pages.

## Primary design document (read first)

`docs/architecture/plugin/plugin-system.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and compile-out contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries, declarations, and smoke checks |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration (`memlock-rlimit`) |
| `docs/architecture/module-tiers.md` | Plugin tier placement and dependency direction |
| `ai/rules/platform-linux.md` | Linux-only build tags and non-Linux stub obligations |
| `ai/rules/plugins.md` | Pure plugin declarations and self-contained removal rules |

## Packages here

- `.` -- Linux `mlock2` executable-page locking, `init()` lock trigger, plugin registration, and `memlock-rlimit` doctor checks and diagnostic codes.
