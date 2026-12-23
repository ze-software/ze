# On-device installer and the un-brick path

`ze install disk` is the Go installer that writes a Ze image to a local disk. It
replaced an 884-line busybox shell script. The initrd calls it rather than
reimplementing the logic in shell.

<!-- source: internal/install/disk/run.go -- ze install disk entry point -->
<!-- source: internal/install/disk/register.go -- command registration -->
<!-- source: internal/install/disk/validate.go -- input validation, parity with the old shell validators -->
<!-- source: internal/install/disk/detect.go -- target disk detection -->
<!-- source: internal/core/fetch/fetch.go -- HTTP download with SHA-256 and retry, shared with ze init --from -->
<!-- source: internal/install/disk/iso.go -- ISO media detection, Ventoy included -->
<!-- source: internal/install/disk/cmdline.go -- kernel cmdline parsing -->
<!-- source: internal/install/disk/network.go -- network fallback -->

**Both modes judge the target disk before any write.** On a finished Ze install
whose persistent partition proves itself whole (`metadata_csum` with a matching
CRC32C checksum), they update the disk in place: they stream the image once
through `gptdisk.UpdatePlan` and `gptdisk.Perform`, write only the boot
partition (with the run's boot ID), both root slots, and the re-targeted first
440 bytes of MBR boot code (after SHA-256 verification), and never mount, grow,
or write partition 4. A usable run read from the backup GPT beside a torn
primary header is repaired first through `gptdisk.RewritePrimaryFromBackup` and
re-judged before updating. The disk is opened once: the judgment, the repair and
the image all go through that one descriptor (`diskDecision.disk`), which stays
open across the prompt and every retry of the download. A disk that takes the
device name after the judgment is therefore never written with the image. The
growth steps and the seed mount after a whole-image write open the disk again
by its name, so each of the two is preceded by a check that the name still
leads to the written disk (`diskDecision.confirmWritten`). The check compares
the kernel's disk sequence number (`BLKGETDISKSEQ`), read from the open disk
at the judgment and from the name after the image. The size and the sector size
of the disk come from the open disk too, never from the name. Every attached disk gets a new
number, so a second disk that holds the same image is told apart too, which its
partition table could not do. On a mismatch, or when the number cannot be read,
the install stops and says so. The name is resolved once more between the check
and the step it guards, and a disk replaced in that moment is not seen. The fix
printed with that stop (`writtenDiskLostFix`) says that the image is on the disk
that had the name when the install started, that the disk with that name now must
not be cleared, and that the written disk is found by its model, serial number or
size. The rest depends on the route. The written disk
then holds a finished install, which the next run updates in place under every
answer. The ISO image carries its login, so that is enough there. A network
install writes the seed after the image and an update never writes it, so the
operator clears both ends of the written disk first and accepts the erase. A
failed seed injection, where the name still leads to the written disk, prints
those network steps for that name (`unfinishedInstallFix`). On a
disk whose persistent partition cannot be used,
they say why and reformat only according to `ze.reformat` (`accept`, `refuse`,
or `ask`, declared once in `internal/core/installarg`; ISO defaults to `ask`
and prompts `[y/N]` only on an interactive TTY while non-interactive `ask`
refuses immediately without hanging; PXE and omitted kernel lines default to
`refuse`). The same answer decides for a disk that holds anything other than a
Ze install: another system's GPT or MBR partitions, a partition table with no
partition in it, Ze partitions beside another system's that cannot be updated in
place, or data outside any partition table. The installer names what it found,
says that everything on the disk is lost, and prints how to accept. Only a blank
disk, a lone boot partition an uninstall left with nothing beside it, and an
interrupted first install are written without an answer. The last two need a
table that is certainly the disk's own: when it was read from the backup copy,
or when the raw entries of either copy name a partition it does not hold, the
disk follows `ze.reformat` as one that holds other data
(`describeUncertainTable`). One disk is an exception, because a first install
over a lone boot partition leaves it when it is stopped and nobody may be there
to answer: it has the mark in the primary and the old boot partition alone in
the backup. A lone boot partition read from the backup waits for the image, whose
mark can explain the damaged primary (below).

**A usable Ze install read from the backup is repaired and updated without an
answer only when the repair loses nothing** (`readDamagedPrimary`,
`damagedPrimary.repairLosesNothing`). The check reads the array the damaged
header names and sectors 2 to 33, which the repair writes over. It compares
type, ID, first sector and last sector. An entry that starts before the first
usable sector, or that names no place on the disk, is file data. The disk follows
`ze.reformat`, and the message says that accepting also erases the usable Ze
install, in two cases: the primary names a partition the backup does not hold, or
the two copies disagree on where a partition ends. An entry sector that cannot be
read can name a partition of ONIE's. The disk is then refused under every answer
(`unreadableEntriesRefusal`) in both of those cases, and also when the primary
header does not carry the disk ID of the backup. The refusal names the sector and
says to clear both ends of the disk from another system, except on a switch that
came with ONIE. One difference in the last sector is Ze's own: the
persistent partition of the run may end later in the backup, since a growth
writes the backup first. An in-place update writes no table, so no stopped write
of Ze asks (`TestStoppedTableWriteOfZeNeedsNoAnswer`).

When either copy lists a partition of ONIE's, the repair also needs the same 128
bytes in the other one (`checkRepairKeepsONIE`). A stale backup could
otherwise remove such a partition, bring back its old entry or take its `-DIAG`
name, which ONIE-NOS-INTERFACE-x-2 forbids. The refusal holds under every answer.

**The mark alone does not allow a write** (`diskDecision.resolveMark`). A first
install that stopped before the image's sector 0 was written has written nothing
but its mark and some of sectors 1 to 33, in any order. When the primary table
cannot be read and the mark of the image is there, the install therefore resumes
without an answer only when the first and last 16 MiB hold nothing else
(`leftByFirstInstall`). Zeros, the mark and the image's own sectors 0 to 33 are
allowed. When a backup table that passed its checks names one boot partition of
Ze and nothing else, that table, its primary copy (`gptdisk.PrimaryCopy`), the
range of that partition, and a sector 0 with no record of another system are
allowed too. Any other disk follows `ze.reformat`, and the MSDOS check for ONIE
runs first. This rule finds another system that was installed over the stopped
install, also when its partition tables were cleared since. It also asks when the
stopped install was over a lone boot partition and either window still holds
files of the partitions an uninstall removed. The outcome is kept in the
decision, so a retry of the download does not ask again.

A disk that announces no GPT waits for the image only when its first data is the
mark, or is the entry sector of a Ze image whose header did not reach the disk
(`startsLikeStoppedInstall`). Every other disk is judged before the image is
downloaded.

**A disk whose sectors are not 512 bytes is refused under every answer**, a blank
one too (`sectorSizeRefusal`). The image's GPT and MBR count in 512-byte sectors,
so on a disk with 4096-byte sectors the kernel looks for the table in another
place and finds no partition. Growth, repair and the in-place update refuse such
a disk as well.

A disk is blank when
it has no partition table and every byte of its first and last 16 MiB is zero
(`firstDataByte`). A read that fails there is a
refusal. The bytes between those two windows are not read, so data that leaves
no trace in either is not seen. On a blank disk, a lone boot partition, or an
accepted erase, the whole-image writer holds the persistent superblock
sector back behind an in-progress mark (`gptdisk.BuildMark`) until EOF, SHA-256
verification, and a sync. Before every whole-image action, under every answer,
the ONIE guard checks GPT entry arrays (`gptdisk.ScanGPTEntries`) and MSDOS
partition volume labels (`ext4fs.Superblock.VolumeName`) and refuses to write
over `ONIE-BOOT`, `-DIAG`, unreadable non-ext MSDOS partitions, unreadable
GPTs, or failed sector reads. The fix says that Ze has no installer for a disk
that holds ONIE yet. The MSDOS records are
checked also when the 55 AA signature is missing, because a switch can have lost
it. They are passed over only when the first bytes of the disk prove that sector
0 is no MBR: `LUKS\xba\xbe`, `XFSB` or `hsqs` (`wholeDiskSignatures`). Such a
disk holds data and follows `ze.reformat`.
<!-- source: internal/install/disk/run.go -- runHTTP, runISO -->
<!-- source: internal/install/disk/judge.go -- defaultJudgeTargetDisk, repairJudgedDisk, diskDecision.writeAndRelease, judgeDisk, checkONIEBeforeWholeImage, checkMSDOSRecordsForONIE, writeWholeImageFromStream, updateFromStream -->
<!-- source: internal/install/disk/content.go -- firstDataByte, judgeDiskWithoutGPT, startsLikeStoppedInstall, describeUncertainTable, readDamagedPrimary, damagedPrimary.repairLosesNothing, resolveOtherData, acceptFixLine -->
<!-- source: internal/install/disk/judge.go -- judgeOpenDisk, checkRepairKeepsONIE, unreadableEntriesRefusal, sectorSizeRefusal, wholeDiskSignatures -->
<!-- source: internal/install/disk/stopped.go -- diskDecision.resolveMark, leftByFirstInstall, isZeBoot -->
<!-- source: internal/core/gptdisk/grow.go -- PrimaryCopy -->
<!-- source: internal/install/disk/written.go -- diskDecision.writeWholeImageAndRelease, diskDecision.confirmWritten, unfinishedInstallFix, writtenDiskLostFix -->
<!-- test: internal/install/disk/stopped_test.go -- TestFirstInstallMarkResumesOnlyOnADiskOfZe, TestStoppedFirstInstallNeedsNoAnswer, TestWholeHeaderWithoutTheBootEntryNeedsAnAnswer, TestDownloadRetryDoesNotAskAgain, TestRecordsWithoutMBRSignature -->
<!-- test: internal/install/disk/backup_install_test.go -- TestCopiesThatDisagreeOnAnEnd, TestUnreadableEntriesOfAnotherTable, TestFileDataBelowTheFirstUsableSectorIsNoPartition, TestRepairKeepsONIEAsThePrimaryListsIt, TestRepairKeepsTheDiagnosticsNameOfThePrimary -->
<!-- test: internal/install/disk/written_test.go -- TestFailedSeedNamesTheFixThatWritesIt, TestUnfinishedInstallFixNamesItsRoute, TestUnfinishedNetworkInstallIsWrittenWholeAfterTheFix, TestJudgmentDescribesTheOpenDisk -->
<!-- source: internal/core/gptdisk/gptdisk.go -- ScanGPTEntries, ScanPrimaryArray -->
<!-- test: internal/install/disk/backup_install_test.go -- TestOtherSystemInDamagedPrimaryIsErasedOnlyWhenAccepted, TestONIEInDamagedPrimaryIsRefusedUnderAccept, TestDamagedPrimaryWithoutOtherSystemIsRepaired, TestUnreadableSectorDoesNotHideOtherSystem, TestStoppedTableWriteOfZeNeedsNoAnswer -->
<!-- test: internal/install/disk/written_test.go -- TestInstallStopsWhenAnotherDiskTakesTheName, TestWholeImageNeedsAnIdentifiedDisk -->
<!-- test: internal/install/disk/content_test.go -- TestInstallErasesOtherDataOnlyWhenAccepted, TestDiskOf4096ByteSectorsIsRefused, TestRunISOErasesOtherDataOnlyWhenAccepted, TestInstallWritesOnlyTheDiskItJudged, TestONIERecordWithoutMBRSignatureIsRefused, TestStoppedEraseOfOtherDataAsksAgain, TestBlankProbeReadErrorIsRefused, TestFirstDataByteCoversBothEnds -->
<!-- source: internal/install/disk/prompt_linux.go -- sysPromptReformat, parsePromptAnswer -->
<!-- source: internal/core/installarg/installarg.go -- Param, Mode, Parse, ParseFlag, ToReformatAnswer, FormatCmdline -->
<!-- source: internal/core/fetch/fetch.go -- Stream, ToDisk, ErrNoRetry -->
<!-- source: internal/install/disk/iso.go -- streamLocalImage, localImageToDisk -->

**The image URL never reaches the console as the operator typed it.** A private
mirror is reached with `https://user:password@host/`, and the installer prints
its URL on every retry, in the failure it returns, and in the line that names
the server it is probing. Each of those writes `redact.URL`, and each wrapped
transport failure goes through `redact.URLError`, so the userinfo is replaced
with `<redacted>`. An installer console is read over a serial line and
photographed, which is the worst place for a credential to appear.
<!-- source: internal/core/redact/redact.go -- URL, URLError -->

**The download helper is shared with `ze init --from`.** It lives in the core
leaf package `internal/core/fetch`, which the installer and `ze init` both
import. It follows a redirect only within the scheme and host of the first
request: the SHA-256 is optional, so a redirect to another host is the one way
a fetch would take bytes from a server the operator never named. The policy is
exported as `SameOrigin`, and the self-update client uses it too; a refusal is
a `RedirectRefused`, which names the target with its userinfo redacted. A file fetch
is written 0600 and bounded at 1 GiB. A stalled stream fails after 60 seconds
with no data: a timer closes the response body, which ends the blocked read
with an error that wraps `ErrStalled`. The stall reader is exported as
`StallReader`, because the container registry client bounds each registry
answer with it too.
<!-- source: internal/core/fetch/fetch.go -- ToFile, fileFetch, ToDisk, SameOrigin, RedirectRefused, StallReader, NewStallReader, ErrStalled -->
<!-- source: internal/core/fetch/scheme.go -- the scheme table ze init --from resolves -->

**`ze init --from` also reads `tftp://host[:port]/file`.** The tftp scheme is
Ze's own read-only TFTP client. It shares the http path's retry, 1 GiB bound,
0600 mode and SHA-256 check (`fileFetch`), and TFTP authenticates nothing, so the
digest is the only check that the bytes are the operator's. The client binds a
fresh UDP port (its TID, RFC 1350 Section 4) and sends one read request in octet
mode asking for blksize 1468, tsize 0 and windowsize 4 (RFC 2347, 2348, 2349,
7440), a small fixed window as RFC 7440 Section 5 advises. It takes the
server's port from the first answer and refuses DATA from any other port with
ERROR 5. An OACK is checked before anything is acknowledged: an option the
client did not request, an option named twice, a value that is not a decimal
number, a blksize outside 8 to the requested size or a windowsize outside 1 to
the requested size draws ERROR 8 and ends the attempt, and a tsize above the
1 GiB bound draws ERROR 3. A valid OACK is confirmed with ACK 0. A DATA answer
means no option was acknowledged, so the transfer is RFC 1350 lockstep with
512-octet blocks. The client acknowledges the last block of each window, answers
a gap once with the ACK of the last block received in order, sends that ACK
again after each 5-second timeout up to three times, ends on a block shorter
than the negotiated size, and dallies one timeout to acknowledge a resent final
block. Block numbers wrap from 65535 to 0, as Ze's server sends them. The wire
facts the client and Ze's TFTP server share (opcodes, error codes, option names
and ranges, the request, ACK and ERROR encoders and the OACK check) live once in
`internal/core/tftp`.
<!-- source: internal/core/fetch/tftp.go -- tftpToFile, parseTFTPURL, tftpTransfer.run, tftpTransfer.settle, tftpTransfer.data, tftpTransfer.accept, tftpTransfer.dally -->
<!-- source: internal/core/tftp/oack.go -- ParseOACK -->
<!-- source: internal/core/tftp/request.go -- BuildRRQ, WriteACK -->

## What this work exists to prevent

An Intel N150 appliance bricked silently. The build wrote a broken image, and
the device restart-looped on it. Two separate defects lined up.

**The build side trusted a tool that lies.** `debugfs -R` exits 0 even when its
subcommand fails, and the runner only checked the exit code. A failed database
injection therefore shipped as a good image. The fix reads the perm image back
and fails hard when the source bytes are absent. Any future `debugfs`
invocation must verify its result independently, because the exit code does not.

<!-- source: internal/appliance/diskverify.go -- verifyInject, verifyInjectedDB, verifyE2fsck, tryLoopbackVerify -->

**The runtime side had no floor.** With `/perm/ze/` absent, the device
restart-looped. The appliance now imports `/perm/ze/database.zefs` explicitly
into `/perm/ze/database/` on first boot and logs the import. `storage.ImportBlob`
verifies every seed key before retiring the seed as `database.zefs.replaced-*`;
it also resumes an interrupted import without replacing an unrelated tree.
With neither store nor seed present, the appliance auto-initializes to a
reachable but unprovisioned state, gated on `ze.gokrazy.enabled`.

<!-- source: cmd/ze/ze_core_autoinit.go -- gokrazyAutoInit -->

## Decisions

- Build-side verification compares bytes with `bytes.Contains`, not a `debugfs`
  dump read-back. It is pure Go, it shells out to nothing, and it catches the
  exact failure mode.
- `dd` is gone from the build path. `extractPartition` and `writePartition` use
  `ReadAt` and `WriteAt`.
- Injection sets the configuration folder to root-owned 0700 and its seed to
  root-owned 0600. The build host's UID must never become the appliance store
  owner, and debugfs's default directory mode is too loose for the live store.
- Build-side injection and its external verification commands receive the
  caller's context and executor explicitly. A canceled mount is an interruption,
  not an optional mount refusal. Every attempted mount has bounded cleanup on an
  uncanceled context before releasing its private temporary mount directory;
  cleanup never reuses or removes an existing foreign mount directory.
<!-- source: internal/appliance/diskverify.go -- verifyInject, tryLoopbackVerify -->
- The auto-init gate is an environment variable, not a config leaf, because it
  is needed before config loads.
- Fallback auth posture is connectivity-only. No SSH or web credential keys are
  written, matching the serial fail-open recovery posture.
- The installer registers as `ze install disk` under the existing subdispatch,
  not as a new binary.
- ISO source discovery includes optical drives such as `sr0`. Disk-target
  discovery continues to reject optical drives, so finding the installation
  medium never makes that medium a writable target.
  <!-- source: internal/install/disk/iso.go -- findISOMedia, isISOMediaDisk -->
  <!-- source: internal/install/disk/validate.go -- isSkippedDisk -->
- PXE injection checks `/perm/ze/database/` before the sibling
  `database.zefs`. It preserves an existing tree and never downloads a bootstrap
  blob beside it. A non-empty baked seed is also preserved. An invalid live
  store path stops installation rather than being overwritten.

<!-- source: internal/install/disk/system.go -- mountInjectDB, bakedSeedPresent -->
- After a whole-image write (first install, resumed first install, or accepted
  reformat), both modes run two growth steps. An in-place update over a
  finished Ze install never calls either growth step and never mounts the kept
  persistent partition (leaving a smaller kept partition for `ze doctor` and
  `request system storage grow`). The partition
  table is extended before the kernel rereads it. The filesystem of the
  persistent partition is then resized while it is mounted: inside the seed
  mount in PXE mode, and in a mount of its own in ISO mode, which has no seed
  to write. `sysGrowPermTable` reads the disk size (`BLKGETSIZE64`) and logical
  sector size (`BLKSSZGET`) through the `blkSizeBytes` and `blkSectorBytes`
  seams and calls `gptdisk.Grow` for `gptdisk.PersistentPartition`.
  `sysGrowPermFS` reads the partition size through `blkSizeBytes`, reads the
  block size and count from the partition's ext4 superblock through
  `ext4fs.ReadSuperblock`, and calls `ext4fs.Resize` when the partition holds
  more whole blocks than the superblock records. On an exact-size disk or
  already-filled filesystem neither step writes. A step that fails is logged as
  an error under the code `doctor-storage-not-grown` with the fix
  `request system storage grow`, and the install completes, because the written
  system is whole on its image-sized partition.
  <!-- source: internal/install/disk/run.go -- growInstalledTable, growInstalledFS, growISOPerm, reportStorageNotGrown -->
  <!-- source: internal/install/disk/system.go -- blkSizeBytes, blkSectorBytes -->
  <!-- source: internal/install/disk/blockdev_linux.go -- sysBlkSizeBytes, sysBlkSectorBytes -->
  <!-- source: internal/install/disk/grow_linux.go -- sysGrowPermTable, sysGrowPermFS -->
  <!-- source: internal/core/gptdisk/grow.go -- Grow -->
  <!-- source: internal/core/ext4fs/superblock.go -- ReadSuperblock -->
  <!-- source: internal/core/ext4fs/resize_linux.go -- Resize -->
- Three pieces of the growth and of the size cap exist apart from the install.
  `internal/appliance/permformat` declares the persistent partition's format
  once: every filesystem property as `mkfs.ext4` arguments (the feature list
  starts with `none`, so the build host's defaults never leak in, and includes
  `metadata_csum` while never naming `uninit_bg`), then a `tune2fs` quota step
  that adds the quota feature with a project quota inode and stores `prjquota`
  as the mount option, because gokrazy mounts the partition with no option
  string. It also declares `CheckTool` (`e2fsck`) and `VerifySuperblock`,
  which checks every required property and refuses `RO_COMPAT_GDT_CSUM` beside
  `RO_COMPAT_METADATA_CSUM`. Every formatter of a persistent partition derives
  from it: `internal/appliance` `injectZeFS`, `internal/le/setup/docker/host`
  `formatPerm`, and `internal/test/ext4fixture`. `internal/core/ext4fs` reads
  the superblock properties (block size, block count, inode geometry, feature
  sets including `metadata_csum` and `gdt_csum`, reserved GDT blocks, journal
  inode, descriptor size, stored mount options, and project quota inode) and
  grows a mounted filesystem with `EXT4_IOC_RESIZE_FS`. `internal/core/projquota` reads whether project quota
  is enforced (`Q_XGETQSTATV`), turns enforcement on (`Q_QUOTAON`), gives an
  empty folder a project id that new entries inherit (`FS_IOC_FSSETXATTR`), and
  sets and reads a project's hard limit and usage (`Q_SETQUOTA`, `Q_GETQUOTA`),
  each through `quotactl_fd` on a path, so no block device is looked up. A
  writer holding `CAP_SYS_RESOURCE` is let past a hard limit, so a capped
  workload runs without it. The kernel behaviour each relies on is proven in
  the QEMU guest on Ze's runtime kernel, over fixtures of this format
  (`docs/architecture/testing/qemu-integration.md`, "The ext4 fixtures").
  <!-- source: internal/appliance/permformat/permformat.go -- FormatArgs, QuotaStepArgs, CheckTool, VerifySuperblock -->
- `internal/core/gptdisk` is the one reader of a GPT: the build's search for
  the persistent partition, the push's check of an image, the lab image's
  formatter and the QEMU harness all parse through it, and it refuses a table
  the kernel would not read (no protective `0xEE` record, a failed checksum, an
  entry outside the usable sectors, two entries that overlap). `Grow` takes the
  1-based partition entry number from its caller (`PersistentPartition`, 4,
  after a whole image, or the partition mounted on the persistent mount point
  on a relocated device), extends that entry to the disk's last usable sector,
  lowered to whole 4096-byte blocks, and changes four things: the primary
  header's backup pointer and last usable sector, that entry's last sector,
  and the checksums. It writes nothing on a disk the table already describes.
  `IsPartitionGrown` shares `planGrowth` with `Grow` so callers check whether a
  partition already fills the disk with the same bounds and rewrite-in-progress
  check. The MBR stays byte for byte:
  the packer's protective record covers only the sectors before partition 1,
  so it holds no disk size. `ResizeInKernel` hands the
  kernel the new size with `BLKPG_RESIZE_PARTITION` when a partition of the
  disk is mounted, where a full reread is refused.
- `Grow` writes the table in five steps and syncs each before the next (the
  row of 2026-12-18 in "Design decisions"):

  | Step | Written | What the primary header names after it |
  |------|---------|----------------------------------------|
  | 1 | The backup entries and header, in the disk's last 33 sectors | Its own entries at sector 2: the old table |
  | 2 | The primary header, one sector, with the grown fields | The backup's entries: the grown table |
  | 3 | The primary's own entries, sectors 2 to 33 | The backup's entries |
  | 4 | The primary header again | Its own entries at sector 2 |
  | 5 | Zeros over the backup copy the image carried | Its own entries |

  The kernel reads the backup only through a primary that passed its
  checksums, and reads a primary's entries wherever the header names them
  (three rows of "Facts"). The primary's own entries are therefore never
  written while the header names them, so a power cut between two sector
  writes leaves a primary the kernel reads, at the old bounds of partition 4
  or at the grown ones. A disk that tears a single sector write is not
  covered by `Grow`: a torn primary header leaves the kernel no partition until
  the primary is written again from the backup. `RewritePrimaryFromBackup`
  repairs that case from a validated backup table at the disk's last sector,
  writing steps 2 to 4 alone (each synced) and never touching a backup sector
  or a partition sector; `Grow` itself still refuses a torn primary.
- `Parse` accepts the one unusual primary that order leaves, between steps 2
  and 4, whose entries start at the sector after the last usable one. It marks
  the table `RewriteInProgress`, and it refuses an entry array anywhere else
  after the first usable sector. `Grow` finishes such a disk with steps 2 to
  4, then extends the table further if the disk was enlarged since. It writes
  step 2 again because a read does not show whether the stopped run's header
  reached the disk or only the kernel's cache. For the same reason, when there
  is something to grow, it writes the primary header it read again and syncs it
  before step 1: on a disk enlarged by a few sectors, the new backup lies over
  entries the header on the disk may still name. A sync alone would not do,
  because after one that failed the next may succeed without the data. A torn
  sector stays uncovered, in every one of these header writes. `Grow` refuses a
  table whose primary entries are at another sector than 2, because step 3
  would write over whatever that table left there.
  `TestGrowLeavesValidTableAtEveryWrite` stops the writer after every sector
  and reads the disk with `Parse`, and
  `TestKernelReadsATableAtEveryStopOfTheRewrite` reads it with the kernel in
  the QEMU guest.
  <!-- source: internal/core/gptdisk/gptdisk.go -- Parse, Table, Entry, checkPrimaryBounds -->
  <!-- source: internal/core/gptdisk/grow.go -- Grow, IsPartitionGrown, RewritePrimaryFromBackup, finishRewrite, planGrowth, tableCopies, clearStaleBackup, clearStaleBackupRange -->
  <!-- test: internal/core/gptdisk/grow_test.go -- TestGrowLeavesValidTableAtEveryWrite, TestGrowSyncsEachOfItsFiveSteps, TestGrowSyncsAnEarlierRunBeforeItsFirstStep, TestGrowFinishesAStoppedRewrite, TestGrowFinishesARewriteFromTheEntriesThePrimaryNames, TestRewritePrimaryFromBackupWritesStepsTwoToFour -->
  <!-- test: internal/core/gptdisk/grow_integration_linux_test.go -- TestKernelReadsATableAtEveryStopOfTheRewrite -->
  <!-- source: internal/core/gptdisk/kernel_linux.go -- ResizeInKernel -->
  <!-- source: internal/core/ext4fs/superblock.go -- ReadSuperblock, ErrInvalidChecksum, verifySuperblockChecksum -->
  <!-- test: internal/core/ext4fs/superblock_test.go -- TestReadSuperblockVerifiesTheChecksum -->
  <!-- source: internal/core/projquota/quota_linux.go -- Probe, Enable, AssignProject, SetLimit, ReadUsage -->

- **Relative placement and superblock checksum verification.** `internal/core/gptdisk/place.go`
  places Ze's four-partition run (boot, root A, root B, persistent) after any
  existing foreign entries on a 512-byte-sector GPT disk without modifying
  foreign entries or sectors (or drops a lone Ze boot partition that ONIE's
  uninstall left, laying the run from its entry and first sector). It exposes
  the shared judgment (`Judge`, reading only the disk), persistent-partition
  judgment (`JudgePersistent`), mark builder (`BuildMark`), placement planner
  (`Place`), and single-pass streaming writer (`Perform`). Before writing a
  first-install table through `tableCopies` (all five synced steps), `Place`
  writes and syncs a one-sector in-progress mark into the persistent
  partition's third sector (offset 1024). `Perform` reads the image once in
  order, validates the header and boot filesystem root argument via
  `bootcode.FindRootArgs` before its first write, syncs after writing all
  ranges including the superblock's fourth sector (`s_checksum`), writes the
  third sector (`s_magic`) last, syncs again, never writes sector 0, and
  returns the image's first 440 bytes of MBR boot code.
  `ext4fs.ReadSuperblock` verifies `s_checksum_type` (`0x175`, must be `1`) and
  little-endian `s_checksum` (`0x3FC`, crc32c over bytes `0..0x3FB` seeded with
  all ones) whenever `RO_COMPAT_METADATA_CSUM` (`0x400`) is set, returning
  `ErrInvalidChecksum` otherwise; superblocks without `metadata_csum` are read
  unchanged. A superblock is treated as a completed install only when it
  carries `metadata_csum` and passes its checksum.

  On a disk that already holds a Ze run, `Place` updates that run in place
  without writing the partition table or the persistent partition: it plans
  boot and both root slots only, keeping the run's partition IDs, and replaces
  the 36-byte boot ID in `/cmdline.txt` and `/loader/entries/gokrazy.conf`
  inside the streamed boot partition to match `run.BootGUID`.
  `JudgePersistent` is the single classifier for any persistent entry's
  superblock sector (`ErrInvalidEntry` for entry `0`, past `EntryCount`, or
  unused; `ErrUnsupportedDisk` for sectors other than 512 bytes): a valid
  superblock with `metadata_csum` is `PersistentUsable`; this disk's
  first-install mark is `PersistentFirstInstallMark` (resumed under either
  answer); and the six unusable kinds (`PersistentZeros`,
  `PersistentForeignMark`, `PersistentInterruptedReformat`,
  `PersistentOtherContent`, `PersistentNoChecksum`, `PersistentUnreadable` with
  `Cause`) are refused with `*PersistentUnusableError` (carrying `Disk`,
  `Entry`, `Found`, and `Cause`, matching `ErrPersistentUnusable` via
  `errors.Is`, with no operator message or command string) when
  `ReformatRefuse` is passed. With `ReformatAccept`, `Place` writes nothing
  itself and returns a plan recording `PersistentActionReformatted` and
  `PersistentFound` so the caller can tell the operator before `Perform` writes
  and syncs `MarkReformat` first, followed by all four partitions with the
  superblock sector last and synced. `UpdatePlan` builds an in-place update
  plan only for a `LayoutRun` with `PersistentUsable` read from
  `TableCopyPrimary` or `TableCopyIntermediatePrimary`, refusing every other
  judgment (including a usable run read from a backup beside a torn primary)
  with `ErrCannotUpdate`.

  | Mark field | Offset | Size | Content |
  |------------|--------|------|---------|
  | Text | 0 | 32 | ASCII padded with zero bytes: `ze-first-install-in-progress-v1` (first install) or `ze-reformat-in-progress-v1` (reformat) |
  | Disk ID | 32 | 16 | Primary GPT header's `DiskGUID`, in on-disk order |
  | First sector | 48 | 8 | Persistent partition's first sector, little-endian 64-bit |
  | Rest | 56 | 456 | Zero bytes (covers ext4 `s_magic` at 56..57, so a mark is never read as a superblock) |

  <!-- source: internal/core/gptdisk/place.go -- Judge, JudgePersistent, UpdatePlan, BuildMark, Place, Perform, placeFirstInstall, placeOnExistingRun, ReformatAnswer, BootPartitionType, PersistentKind, NoRoomError, PersistentUnusableError, ErrCannotUpdate, ErrInvalidEntry -->
  <!-- source: internal/core/bootcode/rootarg.go -- FindRootArgs, FormatGPTPartUUID, ErrInvalidBootRootArg -->
  <!-- test: internal/core/gptdisk/place_test.go -- TestPlaceAfterForeignPartitions, TestPlaceRefusesWithoutRoom, TestPlaceRefusesAnImageWithoutARootArgument, TestPlaceTakesABootPartitionAnUninstallLeft, TestPlaceTakesALoneBootPartitionOfAnySizeWhereTheRunFits, TestPlaceWritesTheBootTypeItIsGiven, TestPlaceSyncsBeforeTheLastCopy, TestPlaceMarkIsNeverASuperblock, TestPlaceRefusesAnImageWithoutAPersistentFilesystem, TestPlaceRefusesASectorSizeOtherThan512, TestJudgeReadsOnlyTheDisk, TestPlaceActsOnTheJudgment, TestMarkBuilderIsTheMarkPlacementWrites, TestPlaceRecognisesOnlyAWholeZeRun, TestPlaceRefusesAGokrazyIDOutsideTheLastRun, TestPlaceUpdatesARunInPlace, TestPlaceUpdateNamesTheRunsBootID, TestPlaceRefusesAnUpdateOfAnotherSize, TestPlaceRefusesAPersistentPartitionWithNeitherASuperblockNorTheMark, TestPlaceRefusalCarriesWhatItFound, TestPlaceRefusesAnUnreadablePersistentPartition, TestJudgePersistentAtAGivenEntry, TestUpdatePlanOnlyForAUsableRun, TestCopyReadsTheImageOnceInOrder, TestCopyRefusesBeforeItsFirstWrite, TestPlaceReformatsOnlyWithTheOperatorsAnswer -->
  <!-- test: internal/core/bootcode/rootarg_test.go -- TestRootArgumentIsFoundInBothFiles -->
  <!-- test: internal/core/ext4fs/superblock_integration_linux_test.go -- TestReadSuperblockAfterTheKernelMountedIt -->

## Constraints the code does not state

- **gokrazy does not reformat `/perm`.** It mounts or skips, and leaves `/perm`
  read-only on failure. The first assumption here was that gokrazy wipes
  `/perm`, and it was false. The correct frame is "ensure runtime
  mountability", not "prevent a reformat".
- **Build-time inject and on-device inject are different mechanisms.** One
  writes at a file offset, the other writes to a block device. They share the
  verifiers, the validators, and the codebase, and they do not share one inject
  function. A change to one is not a change to the other.
- The `e2fsck` structural check is required for the persistent partition: a
  build host without `e2fsck` fails the build and names the tool. The loopback
  mount verify stays root-only.

## Trap

`hcsshim/ext4/tar2ext4` holds a usable pure-Go ext4 writer (`compactext4`), and
it is tempting. It is an `internal/` package, so importing it pulls the full
Windows container runtime. Forking it costs about 1500 lines. It was rejected.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it: it rewrites the boot partition and the two root slots from the new image and never writes the persistent partition, so the configuration, keys and identity survive, as they do across `appliance push`. Only an explicit uninstall removes them. With the row on reformatting below, a persistent partition that can be used is kept. Thomas made this decision on 2026-11-28 for an installer that places Ze beside other partitions (the ONIE installer), and widened it on 2026-11-29 to every Ze installer. In his words (voice-transcribed), asked what a second ONIE install does to the Ze already on the switch: "can we not have an A/B partition with a share config storage partition like with Gokrazy?", and of an install that wipes the configuration, that keeping it "is the basis of all router configuration". On 2026-11-29: "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup". | An install, by any Ze installer, that removes, reformats or rewrites the persistent partition of a finished Ze install while that partition can be used, a wipe of a usable persistent partition offered as the default or as an option of the install, and a design that asks whether an install keeps the configuration. | plan/post-release/features/spec-onie-0-umbrella.md | 2026-11-29 |
| The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`), so a superblock the installer finds whole is proved whole by its checksum, and a torn one is refused, by the installer and by the kernel at mount. Thomas was asked how to close one case: a power cut inside the last sector write of a first install leaves a superblock sector that keeps its magic number, so the next install reads it as a finished install. Asked whether to turn on ext4 metadata checksums in the persistent format, which was the recommended option, or to keep the format and add a witness sector, he answered "yes" (voice-transcribed), read as the recommended option. | A persistent partition formatted without `metadata_csum`, by any formatter; an installer that reads a superblock as a finished install from its magic number alone, with no matching checksum; and a witness sector added beside the superblock to prove it whole. | plan/post-release/features/spec-onie-0-umbrella.md | 2026-11-28 |
| Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout: a boot partition, two root slots and one shared persistent partition, as gokrazy lays them. An operator who does not want that layout runs Ze from a DEB or RPM package on another Linux distribution, which is a different case and not an installer. In Thomas's words (voice-transcribed): "Both go crazy [gokrazy] and onie Have a partition and AB partition system. The rest are using Linux-like OS so those two are the one you must treat differently", then "The installer showed [should] always install A-B partition and we are going to package Debian and RPM for other distro and other Linux when people do not want that setup". | A Ze installer that writes another layout (one root, no persistent partition, a layout chosen by an option), an installer that puts Ze on the root filesystem of another distribution, and a design that holds the DEB or RPM packages to the installer's layout. | plan/post-release/features/spec-onie-0-umbrella.md | 2026-11-29 |
| An installer never reformats the persistent partition without telling the operator first. When the partition it finds can be used, it keeps it and says so. When it cannot be used, it says why and reformats only if the operator accepts. The answer is one option the install command always takes, with the same spelling and meaning whether or not a reformat turns out to be needed, so a script that gives either answer runs unchanged on any machine. In Thomas's words (voice-transcribed): "At installation you should always inform a user before doing any reformatting but if you cannot use it you should ask them to accept the reformatting also make sure the command line do not have different options whether or not the formatting is required so that it can be scripted with both answers without being affected by the state of the machine". | A reformat the operator was not told of; a reformat without the operator's acceptance; an install command whose options differ with the state of the disk; an interactive-only question a script cannot answer. | plan/post-release/features/spec-onie-0-umbrella.md | 2026-11-29 |
| The partition table of an appliance disk is grown in an order that leaves the kernel a table to read after every write, also when the power is cut between two, and without the `gpt` kernel boot option. Five steps, each synced before the next: the backup at the disk's end; the primary header pointing at the backup's entry array; the primary's own entry array; the primary header pointing at its own array; the image's old backup cleared. Thomas was shown three ways, (A) the `gpt` kernel boot option, (B) this write order, (C) the old order with the stop accepted, with B recommended, and answered "B". | Growing the table in an order with a stop after which the kernel reads no partition, the `gpt` boot option as the way to survive such a stop, and a stop accepted because a later run can repair it. | plan/post-release/features/spec-appliance-perm-grows-at-install.md | 2026-12-18 |
| The appliance persistent partition (/perm) is formatted at image build on the build host (mkfs.ext4, tune2fs, and required e2fsck from internal/appliance/permformat), never formatted on first boot by the device. Subsequent install and update detection, growth, and ze doctor operate on that build-formatted partition. Thomas approved option (a) on 2026-12-20: "(Recommended) Format /perm at image build (implement spec-appliance-perm-format.md as designed, then close spec-appliance-perm-grows-at-install.md)". | Shipping an appliance image without a formatted /perm filesystem, or adding an on-device first-boot formatter. | plan/post-release/features/spec-appliance-perm-format.md | 2026-12-20 |

## Facts

What gokrazy's packer puts on the disk this installer writes and
`internal/core/gptdisk` reads: the partition table, the unique IDs of its
partitions, the root argument of its command line and the boot code of the
first sector. The rows after them are the two
on-disk formats that disk is written in, the GPT header and the ext4
superblock of the persistent partition, each from its published
specification, then what formats the persistent partition today and what the
kernel does with the superblock's checksum, then which e2fsprogs the build
hosts carry to make that format and what the manual pages of its tools offer,
then that no packer formats the persistent
partition. The last rows are what the kernel and e2fsprogs do with that
format when it is grown and its project quota used: first what the QEMU guest
observed on Ze's runtime kernel, then what was recalled and not yet read, each
with what settles it. The Source of a recalled row names the file and function
at that tag where the recall points; that source was not read, except the part
its Status names. What the gokrazy runtime and the kernel then do with partition
numbers is on `gokrazy-build-pins.md`, "Facts".

| Fact | Source | Status | Date |
|------|--------|--------|------|
| The GPT header the packer writes declares 128 partition entries of 128 bytes each, and the packer fills four of them. | vendor/github.com/gokrazy/tools/packer/packer.go writeGPT | verified: the function read | 2026-11-28 |
| The packer lays its four partitions one after another from the first partition's sector: boot (100 MiB), root A and root B (500 MiB each), then the persistent partition, which takes the rest of the disk. | vendor/github.com/gokrazy/tools/packer/packer.go writeGPT | verified: the function and `permSize` read | 2026-11-28 |
| The packer takes its first partition's sector from `deviceconfig.DefaultBootPartitionStartLBA`, which is 8192, unless the instance names a device type. | vendor/github.com/gokrazy/tools/internal/packer/packerprepare.go logicPrepare, vendor/github.com/gokrazy/internal/deviceconfig/config.go | verified: the function and the constant read | 2026-11-28 |
| `mbr.Configure` returns 446 bytes: 432 bytes of boot loader, the absolute sector numbers of the kernel and of the command line as two little-endian 32-bit values at bytes 432 to 439, the four-byte disk signature, and two zero bytes. | vendor/github.com/gokrazy/internal/mbr/mbr.go Configure | verified: the function read | 2026-11-28 |
| `ze appliance push` sends the first 440 bytes of the image as boot code, and `gok update` sends the first 446. | internal/appliance/push_image.go, vendor/github.com/gokrazy/tools/internal/packer/packerupdate.go | verified: `pushMBRCodeBytes` and the 446-byte reader of the `mbr` stream read | 2026-11-28 |
| The packer gives every partition of an image a unique ID made of the fixed prefix `60c24cc1-f3f9-427a-8199`, then the FNV-32a hash of the image's hostname as eight hexadecimal digits, two zeros, and the partition number as two hexadecimal digits. | vendor/github.com/gokrazy/tools/packer/packer.go GPTPARTUUID, vendor/github.com/gokrazy/tools/packer/packer.go NewPackForHost | verified: both functions read | 2026-11-28 |
| Neither `deploy/appliance/ze/config.json` nor `deploy/appliance/docker-host/config.json` names a device type. | deploy/appliance/ze/config.json, deploy/appliance/docker-host/config.json | verified: both files searched for `DeviceType`, the field `logicPrepare` reads, and neither holds it | 2026-11-28 |
| The packer writes the image's root as the argument `root=PARTUUID=<the boot partition's unique ID>/PARTNROFF=1`, in `/cmdline.txt` and in the `options` line of `/loader/entries/gokrazy.conf`, both in the boot filesystem, and writes that ID in no other file of the image. | vendor/github.com/gokrazy/tools/internal/packer/write.go writeCmdline, vendor/github.com/gokrazy/tools/packer/packer.go Root, internal/appliance/instance/kernelpkg.go | verified: `writeCmdline` and `Root` read. `Root` has one caller, `writeCmdline`; the other callers of `GPTPARTUUID` are `writeGPT`, for the table, and `PermUUID`, whose one caller prints a line on the build host. The kernel package Ze assembles carries `root=/dev/sda2` (`kernelCmdline`), which `writeCmdline` replaces with that argument | 2026-11-28 |
| A primary GPT header is the second sector of a disk and holds the signature `EFI PART` at byte 0, the disk's own ID at byte 56, the first sector of the partition entry array at byte 72, the number of partition entries at byte 80 and the size of one entry at byte 84. | https://uefi.org/specs/UEFI/2.10/05_GUID_Partition_Table_Format.html 2.10 GPT Header, https://github.com/torvalds/linux v7.3 block/partitions/efi.h gpt_header | unverified: uefi.org refused the fetch, so the specification's section was not read and its number is not known here; the offsets are those of the kernel's `gpt_header` structure, read at that tag; reading the GPT Header table of the UEFI specification settles it | 2026-11-28 |
| A GPT partition entry is 128 bytes: the partition type GUID at byte 0, the entry's unique ID at byte 16, its first and last sectors as little-endian 64-bit values at bytes 32 and 40, its attributes as one 64-bit field at byte 48, and its name, 36 little-endian UTF-16 code units, at byte 56. | https://github.com/torvalds/linux v7.4 block/partitions/efi.h gpt_entry | verified: on 2026-11-29 the file fetched at tag v7.3 and read through an extract of the fetched text that quotes both structures whole, packed: `efi_guid_t partition_type_guid`, `efi_guid_t unique_partition_guid`, `__le64 starting_lba`, `__le64 ending_lba`, `gpt_entry_attributes attributes` (bit fields of 1, 47 and 16 bits) and `__le16 partition_name[72/sizeof(__le16)]`; on 2026-12-22 the structure read again in the Linux 7.4 source, which declares the same fields with the attributes as `__le64 attributes`, and no `gpt_entry_attributes`; the UEFI specification's entry table was not read | 2026-12-22 |
| The tree holds two FAT readers, and neither reads a volume label: `internal/thirdparty/fat` `Reader` and gokrazy's `github.com/gokrazy/internal/fat` `Reader`, vendored under `vendor/github.com/gokrazy/internal/fat`, each aim only at the FAT16B filesystems their own `Writer` makes. In each, `NewReader` reads the sector size, the sectors per cluster, the reserved sectors, the root directory entries and the FAT sectors, and `Extents` answers the offset and length of a file found by its short name. | internal/thirdparty/fat/reader.go NewReader, internal/thirdparty/fat/reader.go Extents, vendor/github.com/gokrazy/internal/fat/reader.go NewReader, vendor/github.com/gokrazy/internal/fat/reader.go Extents | verified: both `reader.go` files read whole on 2026-11-29, and neither holds the word `label`; only the two writers set one (`volumeLabel`). The search for `package fat` covered `internal`, `cmd`, `pkg` and `vendor`; the gokrazy module cache holds four more copies of gokrazy's package, `internal@v0.0.0-20200407075822-660ad467b7c9` and three later versions whose `reader.go` equals the vendored one, and none of the four `reader.go` files holds the word `label` | 2026-11-29 |
| The kernel's GPT reader reads the backup table only through the primary header's alternate pointer, unless the `gpt` boot option forces it, so a disk whose primary header fails its checksum has no partition for the kernel. | https://github.com/torvalds/linux v7.3 block/partitions/efi.c find_valid_gpt | verified: the function read at that tag on 2026-11-28 in the file fetched whole: it reads the alternate header at the primary's `alternate_lba` only when the primary passed `is_gpt_valid`, tries the disk's last sector only when `force_gpt` is set, which `__setup("gpt", ...)` sets from the boot option, and fails the disk when neither copy is valid. Until then the row was recalled, and `TestKernelReadsATableAtEveryStopOfTheRewrite` (`internal/core/gptdisk/grow_integration_linux_test.go`) was written to settle it | 2026-11-28 |
| The kernel's GPT reader refuses a primary table whose partition entry array fails the checksum its header holds, as it refuses one whose header fails its own checksum, names another sector as its own, or declares entries that are not 128 bytes; a stop between the write of a primary entry array and the write of the header that describes it therefore leaves a disk with no partition for the kernel, whatever the backup holds, unless the `gpt` boot option is set. | https://github.com/torvalds/linux v7.3 block/partitions/efi.c is_gpt_valid, https://github.com/torvalds/linux v7.3 block/partitions/efi.c find_valid_gpt | verified: both functions read at that tag on 2026-11-28 in the file fetched whole; `is_gpt_valid` compares the header checksum, `my_lba` with the sector it read, `sizeof_partition_entry` with the size of `gpt_entry`, and the entry array's checksum with the header's, among its other checks | 2026-11-28 |
| UEFI firmware that finds a primary GPT whose header or entry array fails its checksum reads the backup table, whose header is at the disk's last sector. | https://uefi.org/specs/UEFI/2.10/05_GUID_Partition_Table_Format.html 2.10 GPT Header | unverified: recalled, not read, because uefi.org refused this session's fetch; reading the specification's rules for validating a GPT settles it for the specification, and a boot of QEMU's UEFI firmware from a disk whose primary table is torn settles it for that firmware | 2026-11-28 |
| The packer writes the primary GPT header at sector 1 and its entry array at sectors 2 to 33, and the backup entry array and header in the last 33 sectors of the size it is given; the first usable sector is 34 and the last usable sector is the last sector minus 33. The MBR it writes holds two records, the boot partition's and a 0xEE record from sector 1 to the sector before partition 1, so no record of the MBR holds the disk's size. | vendor/github.com/gokrazy/tools/packer/packer.go Partition, vendor/github.com/gokrazy/tools/packer/packer.go writeGPT, vendor/github.com/gokrazy/tools/packer/packer.go writePartitionTable | verified: the three functions read on 2026-11-28 | 2026-11-28 |
| The kernel's `gpt` boot option sets `force_gpt`, one flag for every disk the kernel scans: with it set, `find_valid_gpt` skips its check of the protective MBR and, when no valid alternate header was found through a valid primary, reads a header at the disk's last sector, then at a sector the disk's driver names, if it names one. The kernel's parameter list says the option "Forces disk with valid GPT signature but invalid Protective MBR to be treated as GPT. If the primary GPT is corrupted, it enables the backup/alternate GPT to be used instead." | https://github.com/torvalds/linux v7.3 block/partitions/efi.c force_gpt_fn, https://github.com/torvalds/linux v7.3 block/partitions/efi.c find_valid_gpt, https://github.com/torvalds/linux v7.3 Documentation/admin-guide/kernel-parameters.txt | verified: `force_gpt_fn`, its `__setup("gpt", ...)` line and the whole of `find_valid_gpt` read in the file fetched whole at that tag on 2026-11-28, and the `gpt` entry of the parameter list read in that file fetched whole; the driver hook `alternative_gpt_sector` was not followed | 2026-11-28 |
| The kernel's GPT reader reads a header's partition entry array at the sector the header's `partition_entry_lba` names and places no bound on that sector: `alloc_read_gpt_entries` reads the array there and, of what concerns the sector, fails only when the read comes back short, and `is_gpt_valid` checks the header's signature, size and checksum, its own sector, its first and last usable sectors against the disk and against each other, the entry size and the array's size, then the array's checksum, and nothing that relates the array's sector to the usable sectors or to the header. | https://github.com/torvalds/linux v7.3 block/partitions/efi.c is_gpt_valid, https://github.com/torvalds/linux v7.3 block/partitions/efi.c alloc_read_gpt_entries | verified: `is_gpt_valid` read whole, and `alloc_read_gpt_entries` through an extract of its lines that holds its size computation, its read at `partition_entry_lba` and its returns, in the file fetched whole at that tag on 2026-11-28; `read_lba`, which both call, was read for its loop and not for a bound against the disk's size | 2026-11-28 |
| The UEFI specification places the primary GPT's partition entry array after the primary header and before the first usable sector, and the backup's after the last usable sector and before the backup header. | https://uefi.org/specs/UEFI/2.10/05_GUID_Partition_Table_Format.html 2.10 GPT Header | unverified: recalled, not read, because uefi.org refused this session's fetch; reading the specification's rules for the GPT header settles it | 2026-11-28 |
| gokrazy's runtime finds its boot disk with `gpt.PartitionUUIDs`, which reads the first three sectors of each disk and decodes four entries from the third, sector 2, reading neither the header's entry pointer nor any checksum; `findGPTPartUUID` compares only the first entry's unique ID. | https://github.com/gokrazy/internal 6994f9152c44 gpt/gpt.go readPartitionEntries, https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go findGPTPartUUID | verified: `readPartitionEntries`, `PartitionUUIDs` and the walk of `findGPTPartUUID` read on 2026-11-28 | 2026-11-28 |
| gokrazy's runtime mounts the partition numbered 4 of its boot disk as its persistent partition: `rootdev.Perm` is 4, `mountfs` mounts `rootdev.Partition(rootdev.Perm)` on `/perm`, and `Partition` appends the number to the boot disk's node name, so the entry mounted is chosen by its number in the table, not by its unique ID. | https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go Perm, https://github.com/gokrazy/internal 6994f9152c44 rootdev/rootdev.go Partition, third_party/gokrazy/modcache/github.com/gokrazy/gokrazy@v0.0.0-20260703061218-a4a45a20149d/mount.go mountfs | verified: the constant, `Partition` whole and the lines of `mountfs` that name the device and mount it read on 2026-11-29; `findDev`, which names the boot disk, was not read | 2026-11-29 |
| A write of one logical block to an NVMe namespace is atomic across a power failure: the controller's Atomic Write Unit Power Fail field counts logical blocks from zero, so its least value means one block, and a write of one block leaves either the old block or the new one. | https://nvmexpress.org/specifications/ 2.0 NVM Express Base Specification AWUPF | unverified: recalled, not read; reading the AWUPF field of the NVM Express Base Specification settles it for NVMe; no such guarantee is recalled for SATA, SCSI, SD or eMMC devices, and none was read | 2026-11-28 |
| An ext4 filesystem keeps its superblock at byte 1024 of its partition, and the superblock's magic number, 0xEF53, is a 16-bit little-endian value at offset 0x38 of the superblock. | https://github.com/torvalds/linux v7.3 Documentation/filesystems/ext4/blockgroup.rst, https://github.com/torvalds/linux v7.3 Documentation/filesystems/ext4/super.rst | verified: read the paragraph on block group 0 in `blockgroup.rst` and the `s_magic` row of the `struct ext4_super_block` table in `super.rst`, at that tag | 2026-11-28 |
| The ext4 inode keeps the project ID, `i_projid`, as a 32-bit field at offset 0x9C, past the 128 bytes of the original ext2 inode. A field past those 128 bytes exists only when the inode record the format chose (`s_inode_size` in the superblock) is larger than 128 bytes, and each inode's `i_extra_isize` records how many bytes past the 128 it uses. The record size is chosen at format time for every inode of the filesystem, and by default ext4 inode records are 256 bytes. | https://github.com/torvalds/linux v7.3 Documentation/filesystems/ext4/inodes.rst | verified: the inode table and the "Inode Size" section of `inodes.rst` read in the file fetched whole at that tag on 2026-11-29; the document is not in the capture `standards/linux/full/linux-ext4-disk-layout.txt` | 2026-11-29 |
| The kernel's online resize gives every group it adds the inodes per group the filesystem already has: `ext4_setup_new_descs` sets each new group's free inode count to `EXT4_INODES_PER_GROUP(sb)`, which reads `s_inodes_per_group`, and `ext4_update_super` adds that count times the number of new groups to the superblock's inode count. No line of `fs/ext4/resize.c` assigns `s_inodes_per_group`. | https://github.com/torvalds/linux v7.3 fs/ext4/resize.c ext4_setup_new_descs, https://github.com/torvalds/linux v7.3 fs/ext4/resize.c ext4_update_super, https://github.com/torvalds/linux v7.3 fs/ext4/ext4.h EXT4_INODES_PER_GROUP | verified: `resize.c` and `ext4.h` fetched whole at that tag on 2026-11-29; the two functions read where they use the macro, and `resize.c` searched for an assignment to `s_inodes_per_group`, which it holds none of; where `mke2fs` sets the value was not read | 2026-11-29 |
| The format `permformat` declares for the persistent partition carries `metadata_csum` (never `uninit_bg`): the feature list it gives `mkfs.ext4` starts with `none` and names `metadata_csum`, and `VerifySuperblock` refuses `RO_COMPAT_GDT_CSUM` beside `RO_COMPAT_METADATA_CSUM`. | internal/appliance/permformat/permformat.go Features, internal/appliance/permformat/permformat.go VerifySuperblock | verified: `features`, `FormatArgs`, and `VerifySuperblock` read | 2026-12-21 |
| An ext4 superblock is 1024 bytes and keeps its checksum in its last four bytes, at offset 0x3FC; the checksum covers the superblock up to that field and exists only on a filesystem with the read-only compatible feature `metadata_csum`, bit 0x400 of the feature set at offset 0x64. | https://github.com/torvalds/linux v7.3 Documentation/filesystems/ext4/super.rst, https://github.com/torvalds/linux v7.3 Documentation/filesystems/ext4/checksums.rst, standards/linux/full/linux-ext4-disk-layout.txt | verified: both documents read whole at that tag, commit c03c1a14507d, in the unchanged copy `standards/linux/full/linux-ext4-disk-layout.txt` holds: "Total size of the superblock is 1024 bytes.", the `s_checksum` row at 0x3FC, the `s_feature_ro_compat` row at 0x64, the ro_compat bit 0x400 (RO_COMPAT_METADATA_CSUM) and the Superblock row of the checksum table, "The entire superblock up to the checksum field." (`standards/linux/short/linux-ext4-disk-layout.md`, `LINUX-EXT4-DISK-LAYOUT-Super-19`, `-Super-12`, `-Super-8`, `-Super-16` and `-Checksums-2`); the kernel code that computes the checksum is the next rows' | 2026-11-29 |
| ext4 leaves the first 1024 bytes of a filesystem that starts at block group 0 unused. | https://github.com/torvalds/linux v7.3 Documentation/filesystems/ext4/blockgroup.rst, standards/linux/full/linux-ext4-disk-layout.txt | verified: the document read whole at that tag, commit c03c1a14507d, in the unchanged copy `standards/linux/full/linux-ext4-disk-layout.txt` holds: "For the special case of block group 0, the first 1024 bytes are unused, to allow for the installation of x86 boot sectors and other oddities."; whether `mkfs.ext4` or the kernel ever writes those bytes was not read | 2026-11-29 |
| All three places in Ze's Go code that format a persistent partition derive their arguments from `permformat.FormatArgs` and `permformat.QuotaStepArgs`: `injectZeFS`, `formatPerm`, and `ext4fixture.Make`. Neither image formatter passes `^metadata_csum` or skips an existing superblock. | internal/appliance/cmd_build.go injectZeFS, internal/le/setup/docker/host/perm.go formatPerm, internal/test/ext4fixture/fixture.go Make | verified: all three functions read; each calls `permformat.FormatArgs` and `permformat.QuotaStepArgs` | 2026-12-21 |
| The Linux kernel computes the checksum of an ext4 superblock with `crc32c`, seeded with all ones, over the bytes of the superblock that come before `s_checksum`; `metadata_csum` is the read-only compatible feature bit 0x0400. At mount it refuses a superblock whose stored checksum differs from the one it computes, with `EFSBADCRC` and the message "invalid superblock checksum", and one whose checksum type is not crc32c, with `EINVAL`. | https://github.com/torvalds/linux v7.3 fs/ext4/super.c ext4_superblock_csum, https://github.com/torvalds/linux v7.3 fs/ext4/super.c ext4_init_metadata_csum, https://github.com/torvalds/linux v7.3 fs/ext4/ext4.h ext4_chksum | verified: both files fetched at that tag and read through extracts of the fetched text, not the whole files. The extracts quote `csum = ext4_chksum(~0, (char *)es, offset)` with the offset of `s_checksum`, `return crc32c(crc, address, length)`, the feature's definition, the comparison in `ext4_superblock_csum_verify`, the two messages and the two returns of `ext4_init_metadata_csum`, and its call from `__ext4_fill_super`. That the verification answers success on a filesystem without the feature was read in a summary of the function, not in a quoted line. The offset of the checksum type field and the value that names crc32c were not read | 2026-11-28 |
| At a read-write mount the Linux kernel writes the superblock of an ext4 filesystem again: `__ext4_fill_super` calls `ext4_setup_super`, which adds one to `s_mnt_count`, sets `s_mtime` and calls `ext4_commit_super`; that function sets `s_wtime` and `s_kbytes_written` through `ext4_update_super`, then, on a filesystem with `metadata_csum`, sets `s_checksum` to the checksum of the superblock as it now stands (`ext4_superblock_csum_set`), and only then writes the superblock. Every write of the superblock through `ext4_commit_super` recomputes the checksum the same way. | https://github.com/torvalds/linux v7.3 fs/ext4/super.c __ext4_fill_super, https://github.com/torvalds/linux v7.3 fs/ext4/super.c ext4_setup_super, https://github.com/torvalds/linux v7.3 fs/ext4/super.c ext4_commit_super, https://github.com/torvalds/linux v7.3 fs/ext4/super.c ext4_update_super, https://github.com/torvalds/linux v7.3 fs/ext4/super.c ext4_superblock_csum_set | verified: the last four functions read whole, and the call of `ext4_setup_super` in `__ext4_fill_super`, in the file fetched at that tag on 2026-11-28. `ext4_setup_super` returns before any of this on a read-only mount. `ext4_update_super` also sets the free block and inode counts once their counters exist, and `__ext4_fill_super` sets them up after this call. Writers of the superblock in other files of `fs/ext4` were not read, and no filesystem was mounted to watch it | 2026-11-28 |
| The kernel's `config EXT4_FS` selects `CRC16` and `CRC32`. `deploy/kernel/runtime/kernel.config` and `deploy/kernel/installer/kernel.config` each set `CONFIG_EXT4_FS=y`, and the `kernel.require` beside each names `CONFIG_EXT4_FS`. The emitted configuration of the arm64 runtime kernel holds `CONFIG_EXT4_FS=y` and `CONFIG_CRC32=y`. | https://github.com/torvalds/linux v7.3 fs/ext4/Kconfig, deploy/kernel/runtime/kernel.config, deploy/kernel/runtime/kernel.require, deploy/kernel/installer/kernel.config, deploy/kernel/installer/kernel.require | verified: the `config EXT4_FS` entry fetched at that tag and quoted whole; the four files searched for `EXT4`; and the two symbols read in the emitted `config` of each of the ten 7.3 arm64 runtime kernels in the kernel cache of the Mac (`~/.cache/ze/runtime-kernel/`), key 53c57c37 among them. What this row's sources left unread is settled by other rows: the next row reads that `CONFIG_CRC32` builds `crc32c` and that ext4 needs no other option for its checksums, and a row of `kernel-profiles.md`, "Facts", reads the amd64 runtime kernel's emitted configuration. The installer kernel's, whose cache folders on that Mac hold no `config` file, was not read | 2026-11-28 |
| At v7.3 ext4 computes its metadata checksums with the kernel's CRC library, not the crypto API: `ext4_chksum` returns `crc32c(crc, address, length)`. `CONFIG_CRC32` builds that library: its help names the functions of `<linux/crc32.h>` and `<linux/crc32c.h>`, and the library's Makefile builds `crc32.o` under that option. `config EXT4_FS` selects `CRC32` and no crypto option, so a kernel with `CONFIG_EXT4_FS` set needs no other option for ext4's checksums. | https://github.com/torvalds/linux v7.3 fs/ext4/ext4.h ext4_chksum, https://github.com/torvalds/linux v7.3 lib/crc/Kconfig CRC32, https://github.com/torvalds/linux v7.3 lib/crc/Makefile, https://github.com/torvalds/linux v7.3 fs/ext4/Kconfig | verified: the four files fetched at that tag on 2026-11-28 and read at those entries, and every `select` and `depends` line of `fs/ext4/Kconfig` listed; `fs/ext4/super.c` at that tag holds no `crypto_alloc` call and no `s_chksum_driver`; which source file of the library defines `crc32c` was not read | 2026-11-28 |
| The ext4 superblock field `s_checksum_type` is one byte at offset 0x175, and its only valid value is 1, which names crc32c. | https://github.com/torvalds/linux v7.3 Documentation/filesystems/ext4/super.rst, standards/linux/full/linux-ext4-disk-layout.txt | verified: the document read whole at that tag, commit c03c1a14507d, in the unchanged copy `standards/linux/full/linux-ext4-disk-layout.txt` holds; its `s_checksum_type` row is `__u8` at 0x175, "Metadata checksum algorithm type. The only valid value is 1 (crc32c)." (`standards/linux/short/linux-ext4-disk-layout.md`, `LINUX-EXT4-DISK-LAYOUT-Super-10`) | 2026-11-29 |
| The ext4 superblock holds the filesystem's volume label, `s_volume_name`, as 16 characters at offset 0x78. | https://github.com/torvalds/linux v7.3 Documentation/filesystems/ext4/super.rst, standards/linux/full/linux-ext4-disk-layout.txt | verified: the row at 0x78 of the superblock table of `super.rst`, read in the unchanged copy at that tag, commit c03c1a14507d, that `standards/linux/full/linux-ext4-disk-layout.txt` holds, not the document whole: `char` `s_volume_name[16]`, "Volume label." `standards/linux/short/linux-ext4-disk-layout.md` holds no requirement row for the field; whether the label is NUL-terminated when it is 16 characters long was not read | 2026-11-29 |
| `e2fsck -b <superblock>` checks a filesystem from a backup superblock in place of the primary one, and, when the filesystem is not opened read-only, updates the primary superblock when the check completes. | https://github.com/tytso/e2fsprogs v1.47.1 e2fsck/e2fsck.8.in | verified: the manual page source fetched at that tag and read through an extract of the fetched text that quotes the three paragraphs of the `-b` option, not the whole file; no damaged filesystem was repaired to try it, and which system at hand on an installed switch carries `e2fsck` was not read | 2026-11-28 |
| e2fsprogs 1.43, released on 17 May 2016, added support for the ext4 metadata checksum and project quota features. | https://github.com/tytso/e2fsprogs v1.43 RELEASE-NOTES | verified: the release notes fetched at that tag and read through an extract of the fetched text that quotes the release line and the sentence "Add support for the ext4 metadata checksum, checksum seed, inline data, encryption, project quota, and read-only features.", not the whole file | 2026-11-28 |
| The e2fsprogs that Homebrew installs on the owner's Mac is version 1.47.4, and its `sbin` folder holds `mkfs.ext4`, `tune2fs`, `debugfs` and `e2fsck`. | internal/le/setup/probes.go e2fsprogsDirs | verified: `e2fsprogsDirs` read, which searches `<prefix>/opt/e2fsprogs/sbin` and each version folder under `<prefix>/Cellar/e2fsprogs`; on 2026-11-28 the Mac's `/opt/homebrew/Cellar/e2fsprogs` held the one folder `1.47.4`, and `/opt/homebrew/opt/e2fsprogs/sbin` listed the four tools. No tool was run, so the version is the folder's name | 2026-11-28 |
| No file of the repository pins the e2fsprogs version a build host carries: the development setup installs the package `e2fsprogs` through apt or Homebrew, with no version. | internal/le/setup/tools.go | verified: the `e2fsprogs` entry of the tool table read, which names the package for `Apt` and `Brew` and no version; a search of `.github` and of every Dockerfile outside `vendor` and the gokrazy module cache for `e2fsprogs` found nothing | 2026-11-28 |
| The e2fsprogs version of each Linux build host is at least 1.43, so it can make a filesystem with metadata checksums and project quota. | internal/le/setup/tools.go | unverified: no file records the version. On 2026-11-28 `mkfs.ext4 -V` run on the Linux build server answered 1.47.0 (5-Feb-2023), which settles that host; the container images that build an appliance were not read, and `mkfs.ext4 -V` run in each settles them | 2026-11-28 |
| The manual page of `mke2fs` in e2fsprogs 1.47.4 lists `offset=` and `quotatype=` among its extended options and no option that stores a mount option string in the superblock; the default mount options its configuration file can set (`default_mntopts`) are those of `tune2fs -o`, whose list names no quota option. The manual page of `tune2fs` in that version lists the extended option `mount_opts=`, a string of at most 63 bytes stored in the superblock, and the quota option `-Q`, and no option that reaches a filesystem at an offset inside its file. | https://github.com/tytso/e2fsprogs v1.47.4 misc/mke2fs.8.in, https://github.com/tytso/e2fsprogs v1.47.4 misc/tune2fs.8.in, https://github.com/tytso/e2fsprogs v1.47.4 misc/mke2fs.conf.5.in | verified: on 2026-11-28 the manual pages Homebrew's e2fsprogs 1.47.4 installs on the owner's Mac (`mke2fs.8` and `tune2fs.8`, both headed "E2fsprogs version 1.47.4", and `mke2fs.conf.5`), which its build makes from those sources, read at the `-E` option list of `mke2fs`, the `-o`, `-E` and `-Q` options of `tune2fs` and the `default_mntopts` relation, and each searched for `offset`, `quota` and `mount`; the three sources also fetched at that tag and read through extracts of the fetched text, not the whole files, that quote `offset=` and `quotatype=` in `mke2fs.8.in`, `mount_opts=` and its sentence on the superblock in `tune2fs.8.in`, and the `default_mntopts` entry in `mke2fs.conf.5.in`; no tool was run | 2026-11-28 |
| The vendored gokrazy packer runs no `mkfs.ext4`: its only mentions of the tool are two `log.Printf` calls in `internal/packer/packerwrite.go`, which print the command as a hint. In each of the three copies of `github.com/gokrazy/tools` in the gokrazy module cache, `internal/packer/packerwrite.go` holds the same two calls. <!-- doc-links: ignore (paths inside the module github.com/gokrazy/tools; the vendored copy is the first source of this row) --> | vendor/github.com/gokrazy/tools/internal/packer/packerwrite.go, https://github.com/gokrazy/tools 942a8faaca93 internal/packer/packerwrite.go, https://github.com/gokrazy/tools 3fe400c13246 internal/packer/packerwrite.go, https://github.com/gokrazy/tools 5861e2403dc8 internal/packer/packerwrite.go | verified: a search for `mkfs` over the whole vendored `github.com/gokrazy/tools` finds the two calls and nothing else; the same search over the `internal/packer` folder of each module-cache copy finds the two calls in each; the other folders of the module-cache copies were not searched | 2026-11-28 |
| On Ze's 7.3 runtime kernel, the ext4 resize ioctl on the mount point grows a mounted filesystem of the `permformat` format from 256 MiB to 1 GiB, its files intact after a remount, and refuses a shrink. | internal/core/ext4fs/resize_integration_linux_test.go TestOnlineResizeGrowsMountedFilesystem | verified: the test passed in the QEMU guest, run as root on Ze's 7.3 runtime kernel, on 2026-11-16, on a fixture made before `permformat` carried metadata checksums | 2026-11-16 |
| On Ze's 7.3 runtime kernel, an ext4 filesystem of the `permformat` format, mounted with an empty option string, reads project quota as enforced with no caller step: the kernel applies the `prjquota` option stored in its superblock. | internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaStoredOptionEnforcesAtMount | verified: the test passed in the QEMU guest on Ze's 7.3 runtime kernel on 2026-11-16, on a fixture made before `permformat` carried metadata checksums | 2026-11-16 |
| On Ze's 7.3 runtime kernel, an ext4 filesystem with the quota and project features and no stored mount option accounts project usage while enforcement is off, and `Q_QUOTAON` for the project type turns enforcement on while it is mounted. | internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaEnableOnMountedFilesystem | verified: the test passed in the QEMU guest on Ze's 7.3 runtime kernel on 2026-11-16, on a fixture made before `permformat` carried metadata checksums | 2026-11-16 |
| On Ze's 7.3 runtime kernel, a write into a folder whose project has a 1 MiB hard limit is refused with `EDQUOT` once the limit is reached, and a folder with no limit on the same filesystem takes the same 2 MiB. | internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaRefusesWritePastLimit | verified: the test passed in the QEMU guest on Ze's 7.3 runtime kernel on 2026-11-16, on a fixture made before `permformat` carried metadata checksums | 2026-11-16 |
| On Ze's 7.3 runtime kernel, the quota state query `Q_XGETQSTATV` on an ext4 filesystem without the quota feature is refused with `ENOSYS`; it is not answered with every state flag 0. | internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaStateWithoutFeature | verified: the test, written for the answer with every flag 0, failed on `ENOSYS` in the QEMU guest on Ze's 7.3 runtime kernel on 2026-11-16 | 2026-11-16 |
| A kernel built without quota support refuses to mount read-write an ext4 filesystem that has the quota or project feature. | https://github.com/torvalds/linux v7.3 fs/ext4/super.c ext4_feature_set_ok | unverified: recalled from the ext4 mount code, not read; no Ze kernel can show it, because both kernel floors require quota support; reading `ext4_feature_set_ok` at that tag settles it | 2026-11-16 |
| Growing a mounted ext4 filesystem inside its reserved group-descriptor area needs no conversion of its layout; beyond that area the kernel converts the filesystem to the meta-group layout and goes on growing it. | https://github.com/torvalds/linux v7.3 fs/ext4/resize.c ext4_resize_fs | unverified: recalled, not read; the growth from 256 MiB to 1 GiB above stays inside the area, so it does not reach the second half; reading `ext4_resize_fs` at that tag settles it | 2026-11-16 |
| On a disk with a mounted partition the kernel refuses a reread of the whole partition table (`BLKRRPART`) with `EBUSY`, and changes the size of one partition in place through `BLKPG_RESIZE_PARTITION`. | https://github.com/torvalds/linux v7.3 block/ioctl.c blkdev_common_ioctl, https://github.com/torvalds/linux v7.3 block/ioctl.c blkpg_do_ioctl | unverified: recalled. On 2026-11-28 `block/ioctl.c` was fetched at that tag and read through an extract, not the whole file: the `BLKRRPART` arm of `blkdev_common_ioctl` calls `disk_scan_partitions` (`block/genhd.c`), and the `BLKPG_RESIZE_PARTITION` arm of `blkpg_do_ioctl` calls `bdev_resize_partition`; neither callee was read, so where `EBUSY` is returned and what the resize does to a mounted partition are not read; `TestGrowLivePartitionWhileMounted` (`internal/core/gptdisk/grow_integration_linux_test.go`) in the QEMU guest settles it | 2026-11-28 |
| With `CONFIG_BLK_DEV_WRITE_MOUNTED` set, the kernel lets a process write the whole-disk node while a partition of that disk is mounted: the restriction the option lifts binds the mounted partition's own node only. | https://github.com/torvalds/linux v7.3 block/Kconfig BLK_DEV_WRITE_MOUNTED | unverified: recalled, not read; the build host's own 7.2.9-ze kernel config reads `CONFIG_BLK_DEV_WRITE_MOUNTED=y` and the 7.3 runtime config was not read; `TestGrowLivePartitionWhileMounted` in the QEMU guest settles it | 2026-11-16 |
| The kernel gives each block device instance a sequence number that only increases, when it allocates the disk, because device names can be reused. The `BLKGETDISKSEQ` ioctl answers the number of the whole disk, on the disk and on each of its partitions. | https://github.com/torvalds/linux v6.12 block/genhd.c inc_diskseq, https://github.com/torvalds/linux v6.12 block/ioctl.c blkdev_common_ioctl | verified: at v6.12 only, both files fetched at that tag and read through extracts of the fetched text, not the whole files, which quote the comment above the `diskseq` counter, the `inc_diskseq(disk)` call in `__alloc_disk_node` and `return put_u64(argp, bdev->bd_disk->diskseq)`; the installer kernel's own 7.3 source was not read, and `./le test qemu installer` runs the ioctl on it | 2026-12-22 |
| A loop device configured with `LO_FLAGS_PARTSCAN` scans its partition table inside `LOOP_CONFIGURE`, and the kernel's GPT reader accepts the gokrazy packer's hybrid MBR, a 0xEE record from sector 1 beside the boot partition's record, naming partition N by entry N. | https://github.com/torvalds/linux v7.3 drivers/block/loop.c loop_configure, https://github.com/torvalds/linux v7.3 block/partitions/efi.c is_pmbr_valid | unverified: recalled, not read; both guest tests of `internal/core/gptdisk/grow_integration_linux_test.go` fail at their first partition read if any part is wrong | 2026-11-16 |
| A writer holding `CAP_SYS_RESOURCE` is let past every hard quota limit (and expired soft limit) unless the quota format is `QFMT_VFS_OLD` with `DQF_ROOT_SQUASH` set; ext4's hidden quota inodes use `QFMT_VFS_V1`, so `CAP_SYS_RESOURCE` bypasses them. | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v7.3 fs/quota/dquot.c ignore_hardlimit | verified: `fs/quota/dquot.c` fetched whole at tag v7.3 (commit `c03c1a14507d`) on 2026-12-21; `ignore_hardlimit` (lines 1239-1246) returns `capable_noaudit(CAP_SYS_RESOURCE)` when `qf_fmt_id` is not `QFMT_VFS_OLD` or `DQF_ROOT_SQUASH` is unset, and `dquot_add_inodes` (lines 1262, 1272) and `dquot_add_space` (lines 1311, 1322) gate `-EDQUOT` on `!ignore_hardlimit(dquot)` | 2026-12-21 |
| In the read-only compatible feature set of the ext4 superblock, the quota feature is bit 0x0100 and the project feature is bit 0x2000. | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v7.3 Documentation/filesystems/ext4/super.rst, standards/linux/full/linux-ext4-disk-layout.txt | verified: `super.rst` read whole at that tag, commit c03c1a14507d, in the unchanged copy `standards/linux/full/linux-ext4-disk-layout.txt` holds; its read-only compatible features table names 0x100 "(RO_COMPAT_QUOTA)" and 0x2000 "Filesystem tracks project quotas. (RO_COMPAT_PROJECT)" (`standards/linux/short/linux-ext4-disk-layout.md`, `LINUX-EXT4-DISK-LAYOUT-Super-15` and `-Super-18`). Until then the row was recalled | 2026-11-29 |
| After `debugfs` writes files into an ext4 filesystem, `tune2fs` adding the quota feature computes the usage record from the inodes; on a filesystem with metadata checksums, each `debugfs` write and that `tune2fs` step leave valid the checksums of what they change (A-7). | internal/appliance/cmd_build_test.go TestInjectedImagePassesStructuralCheck | verified: `TestInjectedImagePassesStructuralCheck` passed with host e2fsprogs 1.47.0 on 2026-12-21, running strict `e2fsck -f -n` over a built partition | 2026-12-21 |
| Building the docker-host image with sparse temporary formatting and sparse write-back of `/perm` preserves sparseness (A-12). | internal/le/setup/docker/host/perm.go formatPerm | verified: on Linux on 2026-12-21, `./le setup docker host build` took 2m28s total, `218M` allocated of `64G` virtual, image key `d5dec0353792d504` | 2026-12-21 |
| Proof 3 guest run on `metadata_csum` (image key `d5dec0353792d504`) passes superblock property reading, online resize (A-10: `354.624308ms`), project quota enforcement, enablement, absence refusal, boundary refusals, and the own-system guest's `/perm` project quota check (AC-4). | internal/core/ext4fs/superblock_test.go TestReadSuperblockProperties, internal/core/ext4fs/resize_integration_linux_test.go TestOnlineResizeGrowsMountedFilesystem, internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaStoredOptionEnforcesAtMount, internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaRefusesWritePastLimit, internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaEnableOnMountedFilesystem, internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaStateWithoutFeature, internal/core/projquota/quota_integration_linux_test.go TestProjectQuotaRefusesBoundaries, internal/core/projquota/quota_integration_linux_test.go TestGuestPersistentPartitionEnforcesProjectQuota | verified: all eight tests passed in the QEMU guest on 2026-12-21 with image key `d5dec0353792d504` | 2026-12-21 |
| A freshly built appliance image with `metadata_csum` and `prjquota` passes `storage-grow-qemu` with `show host \| storage` reporting `project-quota: "enforced"` (AC-7 of `spec-appliance-perm-grows-at-install`), and the amd64 installer kernel mounts and writes its `metadata_csum` `/perm` partition read-write (A-18). | internal/le/test/qemu/install_storage_grow.go, internal/le/test/qemu/install.go | verified: on 2026-12-21 (`20261221T010034Z-685d933f96`), `./le test appliance --pattern storage-grow-qemu` passed `1/1` in `192.2s` and `ZE_INSTALL_KERNEL=cache/installer-kernel/7.3-installer-amd64-qemu-qemu-6caf0d66-2a0808c1/Image ./le test qemu installer` printed `INSTALL-QEMU: PASS` in `3m56s` | 2026-12-21 |
| ext4 turns on the quota files its quota feature keeps in hidden inodes (`s_usr_quota_inum`, `s_grp_quota_inum`, `s_prj_quota_inum`) with the quota format `QFMT_VFS_V1`, in `ext4_enable_quotas`, and `fs/quota/quota_v2.c` registers the two formats whose `qf_fmt_id` is `QFMT_VFS_V0` and `QFMT_VFS_V1`. | https://github.com/torvalds/linux v7.3 fs/ext4/super.c ext4_enable_quotas, https://github.com/torvalds/linux v7.3 fs/quota/quota_v2.c | verified: `ext4_enable_quotas` read to its call of `ext4_quota_enable`, and the two format structures of `quota_v2.c` and their registration read, in the files fetched whole at that tag on 2026-11-28; the Makefile line that builds `quota_v2.c` under `CONFIG_QFMT_V2` was not read | 2026-11-28 |
| The kernel's online resize of a mounted ext4 filesystem with the `resize_inode` feature takes new group descriptor blocks only from the blocks the filesystem reserved for them, and lowers the new size to what those blocks describe; a filesystem with neither `resize_inode` nor `meta_bg` that needs more descriptor blocks is converted to `meta_bg` before it grows. | https://github.com/torvalds/linux v7.3 fs/ext4/resize.c ext4_resize_fs | unverified: on 2026-11-28 the file was fetched at that tag and only the lines of `ext4_resize_fs` that name `resize_inode`, `meta_bg` and the descriptor block counts were read, not the function in order; what a later resize does once the reserved blocks are used up was not read; reading `ext4_resize_fs` whole settles it | 2026-11-28 |
| The kernel's online resize does not change the size of the ext4 journal. | https://github.com/torvalds/linux v7.3 fs/ext4/resize.c ext4_resize_fs | unverified: recalled, not read; reading `ext4_resize_fs` whole settles it | 2026-11-28 |
| `mke2fs` reserves at most as many group descriptor blocks as one block holds block numbers, 1024 with 4096-byte blocks, so with 64-byte descriptors the reserved area describes about 65536 groups of 128 MiB, about 8 TiB. | https://github.com/tytso/e2fsprogs v1.47.4 lib/ext2fs/initialize.c calc_reserved_gdt_blocks | unverified: recalled, not read; reading `calc_reserved_gdt_blocks` and the `resize=` handling of `mke2fs` at that tag settles it | 2026-11-28 |
| Linux 3.2 mounts an ext4 filesystem that carries `metadata_csum` read-only only: the feature is not in its supported read-only compatible set (`EXT4_FEATURE_RO_COMPAT_SUPP`), and `ext4_feature_set_ok` accepts every read-only mount before it refuses a read-write mount of a filesystem with a read-only compatible feature outside that set ("couldn't mount RDWR because of unsupported optional features"). The feature is defined at v3.4 and joins the supported set at v3.5. | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v3.2 fs/ext4/ext4.h EXT4_FEATURE_RO_COMPAT_SUPP, https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v3.2 fs/ext4/super.c ext4_feature_set_ok, https://github.com/torvalds/linux v3.4 fs/ext4/ext4.h EXT4_FEATURE_RO_COMPAT_SUPP, https://github.com/torvalds/linux v3.5 fs/ext4/ext4.h EXT4_FEATURE_RO_COMPAT_SUPP | verified: the set and the function read at v3.2, and the set at v3.4 and v3.5, on 2026-11-28; the 3.2.69 stable release that ONIE's `dell_s4000_c2338` machine builds was not read, and no filesystem was mounted to try it | 2026-11-28 |
| Linux 3.2 has no `EXT4_IOC_RESIZE_FS`, the online resize Ze's `ext4fs.Resize` asks for: `ext4_ioctl` has no case for it and answers `ENOTTY`, as it does for every command it does not know. Its online resize is two older commands, `EXT4_IOC_GROUP_EXTEND`, which grows the last block group, and `EXT4_IOC_GROUP_ADD`, which adds one block group whose layout the caller gives. Each calls `mnt_want_write` before it changes the filesystem, and `mnt_want_write` answers `EROFS` when the mount is read-only (`MNT_READONLY`) or its superblock is (`MS_RDONLY`). `EXT4_IOC_RESIZE_FS` is in `ext4_ioctl` at v3.3. | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v3.2 fs/ext4/ioctl.c ext4_ioctl, https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v3.2 fs/namespace.c mnt_want_write, https://github.com/torvalds/linux v3.3 fs/ext4/ioctl.c ext4_ioctl | verified: `fs/ext4/ioctl.c` and `fs/namespace.c` fetched whole at the tag v3.2 (commit 805a6af8dba5) on 2026-11-29, and the two cases of `ext4_ioctl`, its default arm, `mnt_want_write` and `__mnt_is_readonly` read; `ext4_resize_begin` read (it checks `CAP_SYS_RESOURCE`, the error state and a resize already running, and not the mount); `fs/ext4/ioctl.c` fetched at the tag v3.3 (commit c16fa4f2ad19) and only its `EXT4_IOC_RESIZE_FS` case found; `ext4_group_extend` and `ext4_group_add` not read; the 3.2.69 stable release that ONIE's `dell_s4000_c2338` machine builds was not read | 2026-11-29 |
| Linux 7.3 refuses the online resize of an ext4 filesystem mounted read-only: the `EXT4_IOC_RESIZE_FS` case of `ext4_ioctl` calls `mnt_want_write_file` before `ext4_resize_fs` changes anything, and `mnt_want_write_file` answers `EROFS` when the mount is read-only (`MNT_READONLY`) or its superblock is (`sb_rdonly`). | https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v7.3 fs/ext4/ioctl.c ext4_ioctl, https://git.kernel.org/pub/scm/linux/kernel/git/torvalds/linux.git v7.3 fs/namespace.c mnt_want_write_file | verified: both files fetched whole at the tag v7.3 (commit c03c1a14507d) on 2026-11-29, and the `EXT4_IOC_RESIZE_FS` case, `mnt_want_write_file`, `mnt_get_write_access_file`, the read-only check of `mnt_get_write_access` and `__mnt_is_readonly` read; `ext4_resize_begin` read in `fs/ext4/resize.c` at that tag (it checks `CAP_SYS_RESOURCE`, the reserved descriptor blocks, the primary superblock and the error state, and not the mount) | 2026-11-29 |
| Neither the gokrazy module cache of the repository nor its vendored gokrazy tree holds the module `github.com/gokrazy/mkfs`: the folders under `third_party/gokrazy/modcache/github.com/gokrazy` are those of `bakery`, `gokapi`, `gokrazy`, `internal`, `rpi-eeprom`, `serial-busybox`, `timestamps`, `tools` and `updater`, and those under `vendor/github.com/gokrazy` are `gokapi`, `internal`, `tools` and `updater`. | third_party/gokrazy/modcache/github.com/gokrazy, vendor/github.com/gokrazy | verified: both folders listed on 2026-11-29; what `github.com/gokrazy/mkfs` does upstream, and whether it formats a persistent partition on a first boot, was not read | 2026-11-29 |

## Related

- `installer-initrd.md` for the PID 1 binary that calls this installer
- `iso-installer.md` for the ISO transport
