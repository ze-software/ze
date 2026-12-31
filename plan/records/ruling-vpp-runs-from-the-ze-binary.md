# VPP runs from the ze binary without being unpacked

Thomas Mangin, 2026-12-31 (voice-transcribed).

## What Thomas said

- "could we run the vpp binary from the fs without saving it to the drive something
  like ze embedfs run vpp ?"
- "the idea would be to not have to unpack it for some usages"
- asked which usages: "like setup from systemd"
- "the argv would have to be changed to fake the vpp call (the the binary is not
  confused)"
- offered a plan for after the release that begins with an experiment: "can you make
  a small test on the side and if it work then port what is learned to ze"
- asked when it lands, before the first release or after it: "right now"
- shown a design that mounts the image from the ze file as root on DEB and RPM
  installs: "This is not the design I want. I want you to try to pass it through
  directly. And if you can't, you must explain you why you can't."
- after the direct start worked: "Document how it works, so it's well documented in
  our knowledge base and you can refer to it when you're looking at the code."
- on how many programs there are: "I want ONE ze not two"; "you can have two services
  but one binary, you can not have ze-vpp and ze on the disk you have only ze"
- shown the design, with the refusal on a host that forbids programs in memory and
  without the package's 30 second wait: "that's good and what I wanted"
- on how VPP finds its plugins: "I would have probably tried to write an
  LD_PRELOAD wrapper intercepting the calls to the file myself"; offered a patch to
  VPP or that wrapper: "if it can work with an unmodified VPP why did you do it that
  way?", then "that way we can use it with other daemons" and "yes it would allow us
  to start other daemons with virtual FS unmodified"
- on what starts it: "the wrapper can be another ze ... command correct?" and "I want the
  interceptor to be ze"
- told that the interceptor is a library: "you used that trick to have a path to a file,
  what would stop you to have this library in the binary open it and use the fd trick for
  the ld file again?"; shown that version beside a ze process that answers from outside,
  with the library in ze recommended: "lgtm"
- on the compiler: "as we require a C compiler for vpp, requiring it for the feature
  which allows this trick is fine but if we do not compile with VPP no C compiler should
  be required - right?"; "can we use/require zig-cc to have cross compilation and not
  require a container ?"; "zig cc would be used to compile everything - so no need to
  install another C compiler - we only use one"; "zig-cc provide libc and target"
- on how much proof the first version needs: "if it works on the Claude server, we will
  accept that it work and users will have to report the issue for other OS if required"

So a preloaded wrapper answers the file calls, VPP is not patched for this, and the
mechanism is not tied to VPP: another daemon that Ze carries can start the same way.
Ze checks after the start that the crypto engines and the plugins really loaded,
because a call the wrapper misses gives no error.

## What it settles

VPP starts directly from the bytes in the ze binary, with no mount and no root. How
it works and what was measured: `docs/architecture/vpp-direct-start.md`. The mount
below was tried first, works, and is refused.

Ze runs VPP from the image inside its own binary, with
no VPP files written to the drive. For that use it replaces the unpacking to disk of
the decision of 2026-12-24 ("embedded file system into the Z binary so it can be
extracted", `plan/records/ruling-vpp-control-and-recovery.md`). One file is still
deployed, and Ze still starts only its own VPP.

## The side test, 2026-12-31

A Go program that embeds the VPP v26.06 bundle, on the Linux server `claude` (Ubuntu
24.04, kernel 7.4.0-ze, amd64). VPP ran with the acl, tap and urpf plugins, no DPDK
and 4 KB pages.

| What | Mounted from its own binary | Unpacked to a private tmpfs |
|------|------------------------------|------------------------------|
| Time to make the files available | 2.3 ms | 251 ms |
| VPP answers its CLI after | 705 ms (in a container) | 451 ms (on the host) |
| Privilege needed | root for the mount, VPP then ran as uid 1000 with no capability | none (user namespace) |
| Memory of VPP (Rss) | 99 MB, of which 28 MB is clean file cache | 100 MB, plus the 84 MB tmpfs |

The two start times are not comparable: one ran in a container, on a loaded server.

What it showed about the mount:

- The image is a plain `go:embed` of a squashfs. Its place in the file is found from
  `/proc/self/maps`. It sat at file offset 1932064, which is not a multiple of 512,
  and the loop device took it.
- One `LOOP_CONFIGURE` with read-only and autoclear, then a mount in a mount namespace
  of the process that becomes VPP. The rest of the system does not see the mount, and
  it left no loop device behind when VPP stopped. Nothing has to unmount it.
- VPP went on running when the binary on disk was replaced.
- The loader's `--argv0 vpp` and an explicit plugin path were enough for VPP.
- Size of the image: gzip 27.3 MB, zstd 23.1 MB, xz 21.1 MB, against 17.7 MB for
  today's `tar.zst`. Ze's kernel reads gzip and xz squashfs and not zstd.

What it did not show: a run under a systemd unit, DPDK, hugepages, arm64, a stock
distribution kernel, or a host that forbids loop devices.
