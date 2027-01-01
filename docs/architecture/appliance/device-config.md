# Device-side configuration: canonical source and boot inbox

Stored startup reads the canonical active version through `ReadConfigSource`.
`ReadActiveConfig` follows the active pointer and uses the legacy active entry
only when no pointer exists. An unresolved pointer is an error. Live SSH uploads
use the source-aware commit transaction described in `remote-operations.md`.
<!-- source: internal/component/config/storage/source.go -- ReadConfigSource -->
<!-- source: internal/component/config/storage/pointer.go -- ReadActiveConfig -->
<!-- source: cmd/ze/hub/config_upload.go -- configMutationOwner.Upload -->

## Boot inbox

An operator or a provisioning system puts a configuration in
`/perm/ze/config-pushed.conf` and starts Ze. Ze gives that file one try. It
starts with the text and does not change the stored configuration until it
serves. Then the text becomes the active version, the version before it becomes
the rollback, and the file is removed. A commit made afterwards stays.

When that start ends earlier, for any reason, the next start keeps the file
aside and runs the stored configuration. A valid file whose first start is cut,
for example by a power failure, is set aside too. Only the operator gives a file
a second try.

| Name | Meaning |
|------|---------|
| `config-pushed.conf` | The inbox: a new file, not tried yet |
| `config-pushed.conf.taken` | Ze took this file for one try |
| `config-pushed.conf.refused` | Ze did not keep this file. It holds the last one only, and Ze never reads it |

A managed start, a start with an explicit file and a start that runs an earlier
configuration do not read the inbox.
<!-- source: cmd/ze/ze_core_start.go -- cmdStart -->
<!-- source: cmd/ze/pushed_inbox.go -- pushedInbox.take -->
<!-- test: cmd/ze/pushed_inbox_test.go TestPushedConfigNotReadByOtherStarts -->

### The steps of a start

`cmdStart` hands the step that takes the file to the hub (`TakePushedConfig`).
`run` calls it after it finished what the last daemon left (a filter restore, a
file commit, a confirmed commit), read the stored configuration and cleared a
stale candidate.

1. A `.taken` file is from an earlier try. When it holds the stored
   configuration, the try succeeded and only the removal is missing: Ze removes
   it. Otherwise Ze renames it to `.refused` and says so.
2. Ze renames the inbox file to `.taken` and syncs the folder.
3. Ze reads and judges the text. A refused text, or a file that sets nothing,
   becomes `.refused`. A text equal to the stored configuration needs no try, so
   the file is removed.
4. The hub runs the text from memory. `applyEvolutions` and `recoverBootConfig`
   write nothing for it: an evolution changes the text in memory, and the text
   of a newer Ze is refused.
5. Once Ze serves, `PushedTry.Record` makes the pushed bytes the active version,
   removes the `.taken` file, publishes the evolved text when there is one, and
   moves the recovery pointer. Every commit waits for it.

One case stores the text earlier. An operator can type `commit confirmed` during the
try, and that saves the running text as the one to go back to. If Ze is killed
before it serves, the next start makes that text the active version, and
`ze config rollback` goes back.

One rule holds for every failure: Ze runs only a file that this start renamed
itself. When a rename, a removal or a sync of steps 1 to 3 fails, Ze reports it,
takes no file and runs the stored configuration.
<!-- source: cmd/ze/pushed_inbox.go -- pushedInbox.settleEarlierTry, pushedInbox.readTaken, pushedInbox.setAside -->
<!-- source: cmd/ze/hub/pushed_try.go -- PushedTry.Record, TakePushedConfig -->
<!-- source: cmd/ze/hub/main_evolve.go -- evolvePushedTry -->
<!-- source: cmd/ze/hub/main.go -- run, runYANGConfig -->
<!-- source: cmd/ze/hub/config_source.go -- publishBootText -->
<!-- test: cmd/ze/pushed_inbox_test.go TestPushedConfigInterrupted, TestPushedConfigNotTaken -->

### When the try fails

| What ends the try | What happens |
|-------------------|--------------|
| The check before the boot refuses the text | The same start runs the stored configuration |
| The boot refuses the text. Only the boot can judge a file that declares an external plugin | Ze stops its services, closes the store and executes itself once, with no mark. The new process is an ordinary start, which keeps the file as `.refused` |
| Another failure before Ze serves, such as a plugin that does not start | Ze exits 1. The next start keeps the file as `.refused` |
| A crash, a kill or a power failure | The next start does the same |

Both checks load the text with `infra.ReadConfigToStore`. Ze runs with a fault only
when it has nothing better to run. A start with the stored configuration or an explicit
file leaves out an invalid service block, and leaves down a BGP peer with no remote AS,
one of two services on one port, or a listener that takes a password off loopback
without TLS: the router must stay reachable. A pushed file with such a fault is refused
whole: the stored configuration is there to run, and each later commit would be refused
for the fault. A refusal that depends on the host, or that comes later in the start, is
a refusal like the others: a container on a Ze that is not root, a feature that this
kernel lacks, a certificate or an access list of the plugin hub that cannot be used.

The start finds two more faults of the text, which the load does not see. The web server
and the managed listener of the plugin hub need a certificate with its private key in the
text, whichever setting or variable names it. And a plugin that the configuration needs
can refuse it when it reads it. That ends each start, and on a pushed file Ze goes on
with the stored configuration in the same start. A plugin that dies or does not answer
gives no verdict on the text: Ze exits 1, and the next start runs the stored one.

A plugin that refuses late does so after the interfaces took the pushed text. The start
with the stored configuration corrects the interfaces that it names. What the pushed file
changed on another interface, such as an address, can stay until the machine restarts.

A listener that cannot open its address, or a listen variable that Ze cannot read, is no
fault of the text: the service stays down and is reported, and the pushed file stays.
<!-- test: test/reload/pushed-config-plugin-refuses.ci -->

A Ze that runs as root with its stored configuration also refuses each pushed file that
names an `environment daemon user`: the store is open by then, so Ze cannot change its
user. Such a Ze takes its user from `ZE_USER` when it starts, on a store that this user
owns. It refuses a commit of the setting for the same reason. A start that finds the
setting in the stored configuration ignores it, stays root and reports it.
<!-- source: cmd/ze/hub/daemon_user.go -- settleDaemonUser, verifyDaemonUser -->

A REST, gRPC or MCP listener whose text names no credential is left to the start, which
keeps it down and reports it, because the users and secrets of the daemon are not known
at the time of the check.
<!-- source: internal/component/config/infra/store_text.go -- ReadConfigToStore -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: cmd/ze/hub/rescue.go -- newRescueRequest -->
<!-- test: test/reload/pushed-config-invalid-service.ci, test/reload/pushed-config-port-conflict.ci -->

gokrazy and the systemd unit of Ze start Ze again after exit 1. After a start by
hand, the message ends with `ze start`. Once Ze served with the text
(`PushedTry.Served`) and stored it, a later end of Ze is no failed try and the text stays.
A stop waits until the text is stored. A forced stop or a crash before that costs the
file its try, and the line that offers the forced stop says so.
<!-- source: cmd/ze/hub/config_source.go -- awaitBootRecordAtStop -->
<!-- source: cmd/ze/ze_core_start_recovery.go -- execAfterRefusedTry, runOwnedDaemonStore -->
<!-- source: cmd/ze/hub/rescue.go -- RescueRequest.Pushed -->
<!-- source: cmd/ze/hub/declared_plugins.go -- ConfigRefused, which a pushed file does not use -->
<!-- source: internal/component/config/infra/authz.go -- a profile that the check before the boot refuses -->

### What Ze says

A file that Ze used gives one information line on stderr and in the log. Every other
outcome is an operator error on stderr and one log line with its code, because the
console of an appliance shows the log. The log codes are
`doctor-config-push-not-applied`, `doctor-config-push-not-cleared` when a taken
file could not be removed or renamed, and `doctor-store-integrity` when the store
did not record the text. A refusal that can name its setting gives the setting and
the line, and not the refused value, which can be a secret. `ze config validate`
prints the whole refusal, so the fix of each refused file starts with that command.

The first two codes are events too, so `ze show doctor` reports them until Ze
restarts, or until newer error events push them out. The local `ze doctor` reads
no events.
<!-- source: cmd/ze/hub/register_pushed_config.go -- init -->
<!-- source: cmd/ze/hub/doctor_codes.go -- CodeDoctorConfigPushNotApplied, CodeDoctorConfigPushNotCleared -->
<!-- source: cmd/ze/pushed_inbox_report.go -- reportPushed, pushedReason -->

## Decisions

| Decision | Reason |
|----------|--------|
| The inbox lives at `/perm/ze/config-pushed.conf` | An external operator or provisioning system supplies the file |
| Validation goes through the normal config load | the same parse and the same YANG validation as any other config. There is no weaker path for a pushed file |
| The pushed-config check runs on every boot, not only on an appliance | the `ENOENT` fast path costs less than a guard that asks whether this is an appliance |
| Ze keeps a refused file as `/perm/ze/config-pushed.conf.refused` | The operator can have no other copy, and a later Ze could accept a file left in the inbox and undo months of commits |
| The name of the file says that it had its try | A rename does both in one step. A key in the store could disagree with the file after a power failure |

<!-- source: cmd/ze/pushed_inbox.go -- pushedInbox -->
<!-- source: cmd/ze/pushed_config.go -- judgeConfigBeforeBoot -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| A valid pushed file runs once and is removed, so a later commit on the device stays. | A health monitor or an automatic undo of a boot push. A pushed file that runs at every start. | plan/records/ruling-pushed-config-runs-once.md | 2026-12-31 |
| Ze runs with a fault only when it has nothing better to run. A pushed file with one faulty service is refused whole, and the stored configuration runs. A start with the stored configuration keeps the rule of 2026-11-26 in `../core-design.md`: it leaves out the faulty service and runs the others. | Making a pushed file the active configuration when a commit of the same text is refused, with two exceptions. The first is a REST, gRPC or MCP listener whose text names no credential. The text alone does not say that this is a fault, because the credential can come from the way Ze is started. Without one, the listener stays down and is reported. The second is a plugin that only an optional dependency loads, and that fails or refuses its configuration. The file does not name that plugin, so Ze leaves it out and reports it, as at each start (the row of 2026-11-28 in `docs/architecture/api/process-protocol.md`, `## Design decisions`). Leaving a service out of a pushed file and running the rest. Refusing a stored configuration whole for one faulty service. The wording of this row is the main session's, not Thomas's: `plan/records/ruling-pushed-config-runs-once.md` holds his words. | plan/records/ruling-pushed-config-runs-once.md | 2026-12-31 |

No start watches BGP sessions to judge a pushed file, and no store key records such
a verdict. The bootstrap of the BGP engine carries no observer for one.
<!-- source: internal/component/plugin/registry/interfaces.go -- BGPBootstrap -->
<!-- source: internal/component/bgp/config/register.go -- createReactorFromCoordinator -->
<!-- source: pkg/zefs/keys.go -- the meta/config keys -->

A functional test names another inbox, in a build that is never shipped.
<!-- source: cmd/ze/register_pushed_path_zetest.go -- testPushedPathKey -->

## Related

- `remote-operations.md` for the bastion side of a config push
- `../core-design.md` section 21 for configuration source selection
- `../hub-architecture.md`, "Starting from an earlier accepted configuration", for the start after a refused text
- `../storage-backends.md`, "The boot record", for the publication
