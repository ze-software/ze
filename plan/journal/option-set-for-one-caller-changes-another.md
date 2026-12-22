# An option set for one caller changes what an unrelated call answers

A socket, a file, a process or a kernel object carries one option table, and
every caller shares it. A feature installs an option for its own read path
and, on the same object, the kernel now answers a DIFFERENT call with the
consequence of that option: an error is reported to a later, unrelated write
as that write's own failure, or a read that used to block now returns. The
feature's tests are green, because they exercise the path the option was set
for. The caller that changed is the one nobody re-tested.

The tell is an error that names a datagram, a request or a file the failing
call never touched. The fix is at the object: every caller that shares it
learns what the option hands them, and the page that describes the object
says which option is on and what it does to each call.

| Date | Spec | Surface | Symptom | Fix |
|------|------|---------|---------|-----|
| 2026-10-10 | spec-appliance-ships-ze-kernel | `runGokInProcess` (`internal/appliance/cmd_build.go`) | A relative `ZE_APPLIANCE_DIR` builds the image, then `injectZeFS` fails `find /perm partition: ... no such file`: in-process gok `os.Chdir`s to the instance and never returns, and `imgPath` stays relative | fixed: 214f70c4a9 resolves the appliance directory to an absolute path before dispatch and refuses one it cannot resolve (`relative_dir_proof_test.go`, `relative_dir_error_proof_test.go`) |
| 2026-09-16 | spec-ike-padded-path-probe | `UDPTransport.write` (`internal/component/ike/transport/udp.go`) on the two IKE sockets, once `probe.EnableErrorQueue` installs `IP_RECVERR` at creation for the probe's error-queue drain | With `IP_RECVERR` set, the kernel hands an ICMP error about an EARLIER datagram to the NEXT send on the socket as that send's failure (`sock_alloc_send_pskb` returns the pending `sk_err` before it allocates) and never sends that datagram; before the option an unconnected UDP socket dropped the error, so `Send` had never failed this way. Any SA's message could vanish once a router had refused another SA's DF probe. Found by phase 2's integration test on a clamped router | fixed: `write` drains the error queue on a failed write, delivers what it found on `Refusals()`, and retries the write once; a drain that finds nothing keeps the error as this write's own, and a `LOCAL` entry is the cache refusing this write, not retried. `TestSendSurvivesAnErrorQueuedForAnEarlierDatagram`; the page is `docs/architecture/ike/ipsec-9-ikev2-eap-nat.md`, "The two IKE sockets" |
| 2026-09-28 | - | fixture driver `plugin/wait-file` (`dynamicGroupWait02`) | e7979d29b4 made it refuse arguments and wait on a fixed `dynamic-group.ready`; `path-asn-filter-export-reject.ci` and `redistribute-export-modify.ci` still pass their `$PORT` marker, so both fail at setup (`ZE-OBSERVER-FAIL: unexpected arguments`) | fixed: ce54d4c8ba gave `plugin/wait-file` its own `waitFileDriver02`, which waits on the one marker its caller names; both carriers pass a relative per-run marker. Red recorded (tooling-one-off-evidence.md, "Functional carriers walked through an overlaid le") |
| 2026-10-19 | - | `test/plugin/storage-bfd-restart.ci` | "first run never persisted a sequence": dd3eaf7773 runs every DUT on a memory store (`ze.test.storage=memory`); the fixture's ze inherits it, so BFD writes `meta/bfd/auth/` to memory while the fixture reads the disk store | fixed: `a5f8c179de` adds `option=storage:value=disk`; `9c49575bfd` routes every store-reading fixture through `openDaemonStore`; `storage-bfd-restart.ci` |
| 2026-12-22 | - (VyOS T6393 comparison) | tc ingress hook: `mirrorFilter` (`iface/netlink/mirror_linux.go`), `buildSampleFilter` (`flowexport/sampling`), `policer_linux.go` | Read, not run: mirror (priority 1) and sampler (100) end in `TC_ACT_PIPE`, which ends classification (kernel rule, not proved here), so the sampler or upload policer (200) behind them never runs. The policer's comment says the opposite, and its coexistence test checks presence only | open: let each filter pass the packet on, proved with traffic |
| 2026-12-22 | - (VyOS T9474 comparison) | packet mark, `buildActions` (`internal/plugins/policyroute/translate.go`) | Read, not run: `then table` and `then next-hop` set the mark with mask 0xFFFFFFFF, so `lowerSetMark` writes all 32 bits and a mark an earlier firewall rule set is lost. A later rule matching that mark then misses (inferred) | open: write only the bits policy routing owns, and match the `ip rule` on the same mask |
