# Allowed System Commands

The register of external binaries Ze code is permitted to run, and the only
authority for running one.

Ze is a network operating system. It runs on an appliance image that carries no
shell utilities, inside a network namespace that may carry nothing at all, and
on a router nobody restarts. A fork of a system tool is therefore three defects
waiting for the right environment: a dependency on a binary that is absent, a
second implementation's opinion about the kernel where Ze should hold its own,
and a diagnostic that reports nothing exactly when the environment is minimal
and the operator most needs an answer.

**The default is NO.** Use Go. Read the kernel interface directly: netlink sockets for
links, routes, addresses and generic families, `/proc` and `/sys` through
`os.ReadFile`, `os.Stat` for a device node, and the `x/sys/unix` syscall
wrappers for the rest. Nearly every `ip`, `cat`, `ls` and `sysctl` invocation
has a native answer that is shorter, typed, and available everywhere Ze runs.

## The register

| Command | Where it runs | Authorised | Why no Go path exists |
|---------|---------------|------------|-----------------------|
| The operator's own plugin program, named by `bus { endpoint <name> { external { run ...; } } }` | `(*Process).startExternal` (`internal/component/plugin/process/process.go`) for a live start, the declaration query reader (`internal/component/plugin/declarations.go`) for `show plugin declarations`, and offline query-mode schema/bus validation (`queryExternalDeclarations`, `internal/component/config/declared_schemas.go`) | Thomas, 2026-09-08 | An external plugin IS a program Ze does not carry. Running it is the feature, so there is nothing for a native path to replace: no kernel interface answers "what does this operator's binary declare" |
| A container's entrypoint: the program the container's image names, run as its init | The patched runtime library's init (`libcontainer.Init`, reached from `runLibraryInit`, `internal/plugins/container/initrole_linux.go`), which executes the entrypoint `describeEntrypoint` described (`internal/plugins/container/describe_linux.go`) inside the container's namespaces, once the supervisor released it (`libraryContainer.release`, `internal/plugins/container/library_linux.go`). Scope: builds with `ze_container`, on Linux, under a daemon that runs as root | Thomas, 2026-11-16 (O-4 of `plan/post-release/features/spec-container-0-umbrella.md`) | A container's entrypoint IS a program Ze does not carry: running the image's program is the feature, so there is nothing for a native path to replace |
| An operator-named program (or `/bin/sh` when none is named), run inside a running container by `request container shell name` | The patched runtime library's second-process init (`libcontainer.Init`, reached from `runLibraryInit`, `internal/plugins/container/initrole_linux.go`) after `startSecondProcess` (`internal/plugins/container/shell_join_linux.go`) joins the container's namespaces on a disposable thread and the early role joins the mount namespace. Scope: builds with `ze_container`, on Linux, under a daemon that runs as root | Thomas, 2026-11-16 (`OA-1` of `plan/post-release/features/spec-container-5-shell.md`: "Approve and authorise.") | Running an operator-chosen program inside a running container IS the feature, so there is nothing for a native path to replace |
| `systemctl` | The `ze install systemd` and `ze uninstall systemd` service handlers through `realServiceOps.run` (`internal/plugins/systemd/main.go`: `daemon-reload`, `enable`, `start`, `stop`, `disable` of `ze.service`); the native lifecycle owner through `realServiceOps.output` (`nativeService.Stop`, `internal/plugins/systemd/native.go`: `show --property=ActiveState --value ze.service`; `nativeService.effectiveUnit`, `native_unit.go`: `show --property=LoadState --property=FragmentPath --property=DropInPaths ze.service`); and the `systemd-service` doctor check's `systemctlShowUnit` (`internal/plugins/systemd/doctor.go`: one bounded `systemctl show -p LoadState -p FragmentPath -p DropInPaths -p ExecStart -p User -p Group -p TimeoutStopUSec -p KillMode -p Restart -p SuccessExitStatus -p RestartForceExitStatus -p RestartPreventExitStatus ze.service` call with a 2 s timeout and 64 KiB output cap). Scope: non-appliance hosts that run systemd only. The native owner checks Linux and the running manager, and the explicit handlers refuse through `requireSystemd` when `systemctl` is absent. The doctor check returns nothing on gokrazy and in a container | Thomas, 2026-10-15: "ok"; expanded doctor 12-property bounded query approved by Thomas, 2026-12-06 (`C-4 (a)` of `spec-release-package-lifecycle`) | Asking systemd to manage a unit is the feature. Its active state determines whether failed replacement resumes the prior service. Its effective load state, fragment path, ordered drop-ins, resolved user/group/command, and effective stop and restart settings identify runtime or administrator policy and are answers only the running systemd manager computes. The D-Bus API would add a client dependency to speak to the same manager |
| `getent` | `ensureServiceAccount` (`internal/plugins/systemd/cmd_install.go`: `getent group ze`, `getent passwd ze`) before `ze install systemd` creates the service account, and `purgeServiceAccount` (`internal/plugins/systemd/cmd_uninstall.go`: the same two lookups) before `ze uninstall systemd --purge` removes it, through `realServiceOps.output`. Scope: non-appliance hosts that run systemd only; both handlers refuse through `requireSystemd` and `requireRoot` first, so the appliance image never runs it | Thomas, 2026-10-15: "yes list them" | The question is whether the account exists for the tools that create and remove it, and those tools resolve accounts through NSS. `os/user` in a `CGO_ENABLED=0` build reads `/etc/passwd` and `/etc/group` only, so it would answer "absent" for an account NSS serves from LDAP or sssd and the create would then fail |
| `groupadd`, or `addgroup` where `groupadd` is absent | `createGroup` (`internal/plugins/systemd/cmd_install.go`): `groupadd --system ze` (shadow-utils: Debian, Ubuntu, RHEL, Fedora, SUSE, Arch), else `addgroup -S ze` (BusyBox: Alpine), chosen by `exec.LookPath` in that order, when `getent group ze` finds no group during `ze install systemd`. Scope: non-appliance systemd hosts, behind `requireSystemd` and `requireRoot` | Thomas, 2026-10-15: "yes list them" | Creating a system group is the distribution's job: it picks the GID from its own system range (`/etc/login.defs`), writes `/etc/group` and `/etc/gshadow` under the shadow lock, and refreshes the nscd cache. Writing those files from Go would be a second implementation of that policy |
| `useradd`, or `adduser` where `useradd` is absent | `createUser` (`internal/plugins/systemd/cmd_install.go`): `useradd --system --no-create-home --gid ze --home-dir /nonexistent --shell <nologin> ze` (shadow-utils), else `adduser -S -D -H -G ze -s <nologin> ze` (BusyBox: Alpine), chosen by `exec.LookPath` in that order, when `getent passwd ze` finds no user during `ze install systemd`. `<nologin>` is `/usr/sbin/nologin` or `/sbin/nologin`, whichever exists. Scope: non-appliance systemd hosts, behind `requireSystemd` and `requireRoot` | Thomas, 2026-10-15: "yes list them" | As for the group: the UID range, the `/etc/passwd` and `/etc/shadow` writes under lock and the cache refresh are the distribution's policy, which only its own tool applies |
| `userdel`, or `deluser` where `userdel` is absent | `deleteUser` (`internal/plugins/systemd/cmd_install.go`): `userdel ze` (shadow-utils), else `deluser ze` (BusyBox: Alpine), chosen by `exec.LookPath` in that order, called by `purgeServiceAccount` only when `ze uninstall systemd --purge` finds the user through `getent passwd ze`. Scope: non-appliance systemd hosts, behind `requireSystemd` and `requireRoot` | Thomas, 2026-10-15: "yes list them" | Removing the account it created is the inverse of `useradd` and edits the same locked files, so the same tool owns it |
| `groupdel`, or `delgroup` where `groupdel` is absent | `deleteGroup` (`internal/plugins/systemd/cmd_install.go`): `groupdel ze` (shadow-utils), else `delgroup ze` (BusyBox: Alpine), chosen by `exec.LookPath` in that order, called by `purgeServiceAccount` only when `ze uninstall systemd --purge` finds the group through `getent group ze`, and never while the user removal failed. Scope: non-appliance systemd hosts, behind `requireSystemd` and `requireRoot` | Thomas, 2026-10-15: "yes list them" | The inverse of `groupadd`, editing the same locked files, so the same tool owns it |
| `modprobe` (path read from `/proc/sys/kernel/modprobe`) | `execModprobe` (`internal/component/kernelcap/loader/loader_linux.go`): `<modprobe> -- <module>`, bounded to 10 s with no shell, reached from `LoadForStart` (`cmd/ze/hub/main.go`) and `ze kernel module load` (`internal/component/kernelcap/loader/cmd_kernel_module.go`). Scope: Linux vendor kernels only (kernel release not ending in `-ze`), gated behind `environment daemon load-kernel-modules`, `CAP_SYS_MODULE`, `modules_disabled == 0`, executable modprobe path, and `/lib/modules/<release>` presence; never runs on Ze's own `-ze` kernel or in `ze doctor` | Thomas, 2026-12-06 (approved `spec-ze-loads-kernel-modules-on-vendor-kernels`, closed in 628ec8fa7a) | Loading a distribution kernel module resolves `modules.dep` dependencies, aliases, compressed `.ko.{zst,xz,gz}` images, `/etc/modprobe.d` options and blacklists, and module signatures through kmod. Calling `finit_module(2)` from Go would duplicate the distribution's module policy |

An entry is added by Thomas, and only by Thomas. An agent that believes a fork
is unavoidable states the case and STOPS; it does not add its own row.

## What this governs, and what it does not

It governs shipped **Ze code**: anything under `cmd/`, `pkg/` and `internal/`
except the native developer harness in `internal/le/`, in any build and on any
platform. A binary Ze ships or a diagnostic Ze ships is Ze.

It does NOT govern the native build and test harness in `internal/le/`, `test/`
runners or `.ci` fixtures. They drive a developer machine and a CI runner, where
the toolchain is present by construction and calling it is the point.

## The three questions before asking for a row

1. **What does the kernel interface say?** `vishvananda/netlink` covers links,
   routes, addresses, qdiscs and generic netlink families. A family it does not
   wrap is still reachable: build the request by hand, as
   `internal/le/test/deployment/l2tpdiag_linux.go` does for L2TP, which the library
   does not support at all.
2. **Is the answer a file?** `/proc` and `/sys` answer most questions a
   command-line tool answers, and `os.ReadFile` needs no binary present.
3. **Is the fork only formatting?** Running a tool to print something Ze already
   knows buys a second view that can disagree with Ze's own. State Ze's view.

## Related

- `ai/rules/go-standards.md`, "External Commands" -- the rule this register serves.
- `ai/rules/platform-linux.md` -- Linux-only code and its QEMU evidence.
- `docs/contributing/ze-go-style.md` -- dependencies carry a supply-chain, safety,
  performance and install cost, multiplied down the stack for infrastructure.
