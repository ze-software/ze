# Restoring an Interface's Original tc Qdisc

The kernel traffic backend replaces an interface's root qdisc when it applies a
`traffic-control { }` config. On withdrawal it must put back what was there
before, and "before" survives a daemon restart. That needs a persisted snapshot.

## The snapshot lives in the shared state store

<!-- source: internal/plugins/traffic/netlink/snapshot_linux.go -- tcSnapshotStore, loadTCSnapshots, saveTCSnapshots -->

The snapshot is versioned JSON in the daemon's selected `database/` tree,
through `internal/core/statestore`, under `KeyTrafficTCSnapshot`. The same
owning handle serves configuration and runtime state for the daemon's lifetime.
Explicit-file startup selects the tree beside that file without a
`ze.config.dir` pin.

- A missing key yields an empty set with no error: there is nothing to restore.
- A blob that fails to parse, or that carries an unsupported version, fails the
  backend LOUDLY. Silently discarding restore state loses the operator's original
  qdisc.
- When no snapshots remain the key is REMOVED, so a stale blob cannot outlive the
  config that produced it.

## A snapshot is validated against the live link before it is used

<!-- source: internal/plugins/traffic/netlink/snapshot_linux.go -- compareLink, currentBootID -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- identifyLink, ensureSnapshot, restoreOriginalLocked -->
<!-- test: internal/plugins/traffic/netlink/restore_linux_test.go TestSnapshotOfAnotherDeviceIsNeverUsed, TestAddressChangeOfAShapedDeviceKeepsItsSnapshot, TestRestoreOriginalOfAGoneDeviceForgetsIt -->

A snapshot names a device identity, not a device name: the boot ID
(`/proc/sys/kernel/random/boot_id`), the interface name, the ifindex and the
hardware address. `compareLink` compares them with the live link.

| The live link | Apply | Release |
|---------------|-------|---------|
| is the same device, and its root is Ze's `1:0` or the kernel's own | keeps the snapshot | writes the original qdisc back |
| is the same device, and somebody installed another root | takes a new snapshot of that root, or [refuses it](#roots-that-ze-refuses) | leaves that root, and forgets the snapshot |
| was renamed: a snapshot of this boot has its ifindex under another name | moves that snapshot to the new name and keeps it | writes the original qdisc back, under the new name |
| has another ifindex, or the boot ID changed | takes a new snapshot of the live root | forgets the snapshot and writes nothing |
| differs in the hardware address alone, and has Ze's root `1:0` | keeps the snapshot with the new address | writes the original qdisc back |
| differs in the hardware address alone, and has another root | takes a new snapshot of the live root | removes Ze's ingress policer, leaves the root, and forgets the snapshot |
| does not exist under any name | fails | forgets the snapshot |

A new snapshot is safe where the kernel dropped Ze's qdisc: a reboot drops all of
them, and a deleted device takes its own with it. A device that another one
replaced under its name is not always deleted, though: it, or the one that took
its name, can be a shaped device that was renamed. So the ifindex is looked for
first, among the snapshots and among the live links. `Apply` then refuses to take a
new snapshot of a root with Ze's handle `1:0`, and names the interface. The same
device in the same boot keeps its snapshot, because after an unclean stop its live
root is Ze's. A hardware address can change on a device that Ze shapes, so there
the root handle decides.

A root with neither handle was installed after Ze shaped the device. `Apply` replaces it,
so it is the one to give back, and its snapshot takes the place of every earlier one of
that device in this boot. After an `Apply` that recorded a root and did not reach it,
the next one records the same root again.
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- keepSnapshot, replaceSnapshots -->
<!-- test: internal/plugins/traffic/netlink/ownership_linux_test.go TestRootInstalledAfterZeIsGivenBack, TestUnrestorableRootInstalledAfterZeIsRefused, TestRecordedRootThatWasNotReplacedIsShapedLater -->

When the root is not Ze's any more, the ingress policer can still be there, because
it is not below the root. The release finds the device by its ifindex, also when it was
renamed, and only within the same boot.
<!-- source: internal/plugins/traffic/netlink/policer_linux.go -- removeSnapshotPolicer -->
<!-- test: internal/plugins/traffic/netlink/policer_release_linux_test.go TestReleaseAfterAnAddressChangeRemovesThePolicer, TestReleaseThatCannotRemoveThePolicerKeepsTheSnapshot, TestReleaseAfterARebootRemovesNoFilter -->

All renamed devices move in one step (`followRenames`), because two devices can
exchange their names. Their class names and the config names that hold them move
too.
<!-- source: internal/plugins/traffic/netlink/rename_linux.go -- renameSeen, followRenames, releaseDevices -->
<!-- test: internal/plugins/traffic/netlink/rename_linux_test.go TestRenamedDeviceKeepsItsOriginalQdisc, TestRenamedDeviceIsReleasedUnderItsNewName, TestDevicesThatExchangeTheirNamesKeepTheirOriginals, TestRootWithZeHandleAndNoSnapshotIsRefused -->

Only the kernel's "link not found" counts as a device that does not exist. Any
other failed lookup fails the release.

A config name goes through `iface.ResolveDevice` first. A name with no selector is its
own kernel device. When a selector finds no device, or several, the entry has a missing
interface. The name itself is not looked up then, because another card can have it
([logical-name resolution](../iface/logical-name-resolution.md)). The release of such an
entry has nothing to do when this Ze programmed no device for it.

When the host could not be read, the `Apply` fails with that error, and so does the
release of an entry that this Ze did not program. The entry is not reported as missing
then, because its device can still be there with its limits.
<!-- source: internal/component/iface/dispatch.go -- ResolveDevice -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- findLinks, RestoreOriginal -->
<!-- source: internal/component/iface/listen_device.go -- SelectorNamesNoSingleDevice -->
<!-- test: internal/plugins/traffic/netlink/resolve_linux_test.go TestResolveDeviceTellsMissingFromUnread, TestReleaseOfAnUnresolvedName -->
<!-- test: internal/plugins/traffic/netlink/root_linux_test.go TestApplyNamesAMissingDevice -->

## A device is released by the config name that shaped it

<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- RestoreOriginal, releaseMoved, shapedDevice -->
<!-- test: internal/plugins/traffic/netlink/restore_linux_test.go TestRemovedEntryReleasesTheDeviceItSelected, TestEntryThatSelectsAnotherDeviceReleasesTheFirst -->

An interface entry can select its device by `os-name` or by hardware address. A
commit publishes the new interface names before traffic control runs, so the name
of a removed entry no longer resolves. `Apply` therefore remembers which config
name each device was programmed for, and `RestoreOriginal` and `ListQdiscs` use
that. When an entry selects another device, the next `Apply` of it releases the
first one. A failed commit is undone by such an `Apply`, once the earlier names are
back ([undoing a failed commit](fw-7-traffic-vpp.md#undoing-a-failed-commit)). This memory is not persisted, because a restart applies every configured
name before it releases one.

A release of several devices looks for renamed ones first. When that look fails and
every device is released all the same, the release succeeds.
<!-- source: internal/plugins/traffic/netlink/rename_linux.go -- releaseDevices -->
<!-- test: internal/plugins/traffic/netlink/rename_linux_test.go TestCloseThatReleasesEveryDeviceSucceeds, TestCloseThatLeavesADeviceFails -->

A crashed Ze releases nothing, so its snapshots can hold a device that the config
names no more. After the first apply that succeeds on a loaded backend,
`RestoreLeftovers` releases each device that has a snapshot and that no entry holds.
That is the apply of a start, or of the first commit when the start had no
`traffic control` block and loaded no backend. When that first commit is refused, its
rollback applies the earlier config, and the release follows that. It runs once for each
backend loaded. A
device that it cannot release is reported as `doctor-traffic-left-behind`, and fails
neither the start nor the commit.
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- RestoreLeftovers -->
<!-- source: internal/component/traffic/leave.go -- restoreLeftovers -->
<!-- source: internal/component/traffic/register.go -- runEngine -->
<!-- test: internal/plugins/traffic/netlink/root_linux_test.go TestRestoreLeftoversReleasesWhatNoEntryNames -->
<!-- test: internal/component/traffic/start_test.go TestTrafficStartReleasesTheLeftoversOfACrash -->
<!-- test: internal/component/traffic/refused_test.go TestTrafficFirstCommitReleasesTheLeftoversOfACrash -->

## A device that cannot be restored keeps its snapshot

<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- Close -->
<!-- test: internal/plugins/traffic/netlink/restore_linux_test.go TestFailedRestoreKeepsTheSnapshotAndNamesTheDevice -->

`Close` leaves such a snapshot in the store. The device still has Ze's root, and
the next start would otherwise record that root as the original one.

A release tries the ingress policer and the root both, so that one failure does not
leave both limits. The error is a `traffic.ShapedInterfaceError` with the kernel name of
the device and the fix for what is left:

| What is left | The fix |
|--------------|---------|
| Ze's root | `tc qdisc del dev <device> root` |
| Ze's ingress policer | `tc filter del dev <device> ingress protocol all prio 200` |
| both | both commands, with `; ` between them |
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- writeOriginal -->
<!-- source: internal/plugins/traffic/netlink/rename_linux.go -- stillShaped, stillPolicedSnapshot -->
<!-- test: internal/plugins/traffic/netlink/ownership_linux_test.go TestFailedReleaseNamesWhatIsLeft -->

A backend that `Close` closed refuses each later `Apply`, `RestoreOriginal`,
`RestoreLeftovers` and `Close`. A caller can still hold it, and the next backend owns
the devices and the stored snapshots.
<!-- test: internal/plugins/traffic/netlink/ownership_linux_test.go TestClosedBackendChangesNothing -->

## A root the kernel made itself is restored by DELETING Ze's root

<!-- source: internal/plugins/traffic/netlink/snapshot_linux.go -- restoredByDelete, newQdiscSnapshot, hiddenRoot -->
<!-- test: internal/plugins/traffic/netlink/root_linux_test.go TestReleaseGivesTheKernelItsOwnRootBack, TestStoredDefaultRootWithParametersIsReleased, TestDeviceWithNoRootIsShapedAndReleased -->
<!-- test: internal/plugins/traffic/netlink/integration_linux_test.go TestNetlinkIntegration_KernelMakesTheMultiQueueRootAgain -->

The handle of the original root says who made it. Linux gives handle 0 to a root it
makes itself, and a handle of its own to each root that a request installed.

| The original root | What Ze records | How Ze gives it back |
|-------------------|-----------------|----------------------|
| handle 0, of any kind: `noqueue` on a virtual interface, `mq` on a card with several queues, `net.core.default_qdisc` on another | the kind and the handle | deletes Ze's root, and the kernel makes its default again |
| none, because the interface is down and its root was deleted or never made | kind `noop`, handle 0 | deletes Ze's root, and the kernel makes its default when the interface comes up |
| another handle, `noqueue` included | its parameters and its handle | replaces Ze's root with it |

- `mq` has a class for each queue. With handle 0 those are the kernel's own, so they
  do not make Ze refuse the root.
- A filter on a root with handle 0 was added by somebody, and the kernel does not make
  it again. So Ze refuses a root with filters whatever its handle.
- When `net.core.default_qdisc` changed since the snapshot, the interface gets the
  new default.
- A default root whose parameters somebody changed in place keeps handle 0. Ze gives
  the default back without those changes.
- An earlier Ze stored the parameters of a default root too. Such a snapshot loads,
  and its parameters are not used.

A release removes Ze's ingress policer, reads the live root, and then does this:

| The live root | The original was the kernel's own | The original was installed |
|---------------|-----------------------------------|----------------------------|
| `1:0`, Ze's | deletes it | replaces it with the original |
| handle 0, or none | nothing | installs the original |
| another handle: somebody installed it since | nothing | nothing |

It forgets the snapshot in each case. The live root is the kernel's own after a root
replace that failed once Ze's root was deleted, and after an operator ran
`tc qdisc del dev <device> root`. Linux answers `ENOENT` to a second delete.
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- writeOriginal, liveRoot -->
<!-- source: internal/plugins/traffic/netlink/handle_linux.go -- foreignRoot -->
<!-- test: internal/plugins/traffic/netlink/root_linux_test.go TestReleaseOfADefaultRootWithoutZesRoot, TestReleaseGivesAnInstalledNoqueueBack, TestReleaseLeavesARootThatIsNotZes, TestReleaseGivesAnInstalledRootBackOverTheKernelsOwn -->

`restoredByDelete()` marks that case, and the code that builds a replacement
qdisc refuses a delete-restored snapshot explicitly rather than producing
something that looks right.

## A qdisc that cannot be reproduced exactly is refused

<!-- source: internal/plugins/traffic/netlink/snapshot_linux.go -- snapshot and restore error paths -->

Both the snapshot side and the restore side fail with
`qdisc %q cannot be snapshotted exactly by backend kernel` and
`qdisc %q cannot be restored exactly by backend kernel`. This is exact-or-reject
(`ai/rules/protocol.md`) applied to the restore path: an approximate restore is
an operator config silently rewritten.

## The `tcOps` seam

<!-- source: internal/plugins/traffic/netlink/ops_linux.go -- tcOps, netlinkOps -->

`tcOps` is the narrow unexported interface over the ten netlink calls the
backend makes (link lookup, qdisc list, add, replace and delete, class list and
add, filter list, add and delete). `netlinkOps` is the production adapter. The
snapshot and restore branches are therefore testable without a live interface.

`qdiscAdd` and `filterDel` belong to the ingress policer. The policer attaches
at the shared `clsact` hook, whose qdisc object the mirror and sampling paths
also hang filters on, so it is ADDED rather than replaced and only the
policer's own filter priority is deleted.

An operator can have a filter at that priority too. So the snapshot records that Ze
installed its policer, and Ze deletes a filter there only when it does. An `Apply`
without an upload limit removes the policer of an earlier one.

The record is stored with the snapshot, in one write, before the first change in the
kernel. So the next Ze also removes the policer of one that crashed. After a crash, or a
failed `Apply`, between that write and the add, the record names a policer that is not
there. A release then finds nothing to delete, and goes on. One case is left: somebody
adds a `matchall` of all protocols at priority 200 of that interface after that point and
before the next `Apply` or release. Ze then takes that filter for its own. A filter of
another kind or protocol stays, because Linux refuses the delete.
<!-- source: internal/plugins/traffic/netlink/policer_linux.go -- refuseIngressFilter, recordPolicers, applyIngressPolicer, removeIngressPolicer -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- ensureSnapshot -->
<!-- test: internal/plugins/traffic/netlink/ownership_linux_test.go TestIngressFilterOfSomebodyElseStays, TestPolicerOfACrashedZeIsRemoved, TestEntryThatLosesItsUploadLimitLosesThePolicer -->

## A root that Linux would change in place

<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- replaceRootQdisc -->
<!-- test: internal/plugins/traffic/netlink/root_linux_test.go TestReleaseGivesAnInstalledRootOfTheSameKindBack -->
<!-- test: internal/plugins/traffic/netlink/integration_linux_test.go TestNetlinkIntegration_RestoreInstalledRootOfTheSameKind -->

A replace request does not always install a new qdisc. When the live root has the
handle that the request names, `tc_modify_qdisc` (`net/sched/sch_api.c`) changes
that root. HTB has no change callback and answers `EINVAL`, `fq_codel` answers
`EINVAL` for a number of flows, and another kind is refused. So the backend reads
the live root and deletes it first in that case, which also removes its classes and
filters. The snapshot stays in the store throughout.

That is Ze's own root `1:0`, at each commit and after a crash, and a snapshot with
handle `1:0` that an earlier Ze stored. Linux has a second case, a request with no
handle over a root of the same kind. Ze does not make one: its own root and each
root it puts back have a handle.

## Roots that Ze refuses

<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- recordOriginals, ensureSnapshot, refuseClasses, refuseFilters, unrecordedRootError, replaceRootFix -->
<!-- source: internal/plugins/traffic/netlink/handle_linux.go -- freeRootHandle -->
<!-- test: internal/plugins/traffic/netlink/root_linux_test.go TestRefusedRootNamesAFixThatWorks, TestApplyNamesEveryRefusedDevice -->
<!-- test: internal/plugins/traffic/netlink/integration_linux_test.go TestNetlinkIntegration_FQRootMakesAMultiQueueDeviceUsable -->

`Apply` refuses a root with handle `1:0` that no snapshot describes, whoever made
it: an operator's own classless root with that handle looks like Ze's. It also
refuses a root that Ze cannot make again. The refusal is a
`traffic.RefusedInterfaceError`. `Apply` records the root of every interface before it
changes the first one, so a refusal changes nothing in the kernel and names every
refused interface. It fails a commit, and
[a start goes on without that interface](fw-7-traffic-vpp.md#an-interface-that-cannot-be-served).
Each refusal names a command that works on that device:

| The root | The command |
|----------|-------------|
| handle `1:0` | `tc qdisc del dev <device> root` |
| installed, of a kind Ze cannot restore, such as `mq` or `cake` | `tc qdisc replace dev <device> root handle 2: fq` |
| installed and classful, with classes | `tc qdisc replace dev <device> root handle 2: fq` |
| installed and classless, with a qdisc below it | `tc qdisc replace dev <device> root handle 2: fq` |
| of any origin, with filters | `tc qdisc replace dev <device> root handle 2: fq` |

A `prio` root is classful and always has classes, one for each band, also when nobody
used them: `tc class show` prints `class prio 5:1 parent 5:`. So Ze refuses every `prio`
root that somebody installed.

Linux also lists classes of a classless root: `tc class show` prints
`class tbf 5:1 parent 5:` for a `tbf` root on Linux 6.8. They hold nothing to give back,
so Ze does not count them. But that class can hold a qdisc that somebody put there, and
Ze refuses the root then.
<!-- source: internal/plugins/traffic/netlink/translate_linux.go -- isClasslessQdisc -->
<!-- source: internal/plugins/traffic/netlink/backend_linux.go -- refuseClasses -->
<!-- source: internal/plugins/traffic/netlink/handle_linux.go -- qdiscBelow -->
<!-- test: internal/plugins/traffic/netlink/ownership_linux_test.go TestInstalledTBFIsShapedAndGivenBack, TestInstalledTBFWithAQdiscBelowItIsRefused -->

One refusal is not about the root: an upload limit on a device where somebody else has an
ingress filter at priority 200. Linux keeps one kind and one protocol at each priority, so
Ze refuses a filter of any kind and protocol there. It lists the ingress filters with the
roots, before the first change, except on a device where it recorded its own policer. A
filter of another chain does not count, because Ze uses chain 0. The command is
`tc filter del dev <device> ingress prio 200`. It names no protocol, because Linux refuses
a delete that names another protocol than the one of the filter.
<!-- source: internal/plugins/traffic/netlink/policer_linux.go -- refuseIngressFilter -->
<!-- test: internal/plugins/traffic/netlink/ownership_linux_test.go TestIngressFilterOfSomebodyElseRefusesTheUploadLimit, TestIngressFilterOfAnotherChainRefusesNothing -->
<!-- test: internal/plugins/traffic/netlink/integration_linux_test.go TestNetlinkIntegration_ForeignIngressFilterIsRefused -->

After the delete the kernel runs its own root, which Ze accepts whatever its kind.
The replace names the first handle from `2:` that no qdisc of the
device has. Linux refuses a new root when a root of another kind, or a qdisc below the
root, has its handle. A release gives that `fq` root back.

The commands need the iproute2 package, which Ze's appliance does not have. Ze installs no other root
there than those of traffic control. A container that shares the host network and has the
`net-admin` capability can. A reboot removes every installed root.
<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- host-namespace, capability net-admin -->

## Restart evidence

`storage/consumer-restart-tc` creates a private dummy interface with an
`fq_codel` root carrying a custom limit and quantum. It starts Ze from an
explicit config, waits for HTB in the kernel, and kills that daemon after the
snapshot was published. A second daemon starts from the same config and its
shutdown must restore the original handle and both custom parameters. The
snapshot key must then be absent.

The carrier is `test/traffic/storage-tc-restart.ci`, gated
`option=needs-linux:caps=net-admin`. It requires Linux, `CAP_NET_ADMIN`, and
an `ip` command to create the dummy link, so a host without those capabilities
skips it and the disposable QEMU guest (`./le test qemu all`) runs it. It
installs and reads the root qdisc through netlink, as the traffic plugin's own
adapter does, and needs no `tc` binary: the guest's busybox `tc` cannot replace
a root qdisc and has no JSON output. It changes only its own dummy interface.
<!-- source: internal/test/fixture/storage_consumer_tc.go -- storageTCRestart -->
