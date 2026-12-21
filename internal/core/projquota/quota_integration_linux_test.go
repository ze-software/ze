// Design: docs/architecture/testing/qemu-integration.md -- the ext4 fixtures a guest test attaches
// Related: quota_linux.go -- the quota calls under test
//
// The tests need `integration && linux`: each attaches a loop device and
// mounts ext4, which only root of the initial user namespace may do, so they
// run in the QEMU guest on Ze's runtime kernel (`./le test qemu all`), over
// fixtures the host made with the persistent partition's format.

//go:build integration && linux

package projquota_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/core/ext4fs"
	"github.com/ze-software/ze/internal/core/projquota"
	"github.com/ze-software/ze/internal/test/ext4fixture"
)

const (
	limitBytes = 1 << 20
	writeBytes = 2 << 20
	blockBytes = 4096
	chunkBytes = 64 << 10
)

// TestProjectQuotaStoredOptionEnforcesAtMount settles spec assumption A-3 on
// the format fixture: the project-quota mount option stored in the superblock
// is applied at a mount that passes no option, so enforcement is on with no
// caller step.
//
// Method: mount the whole format with no option string, as gokrazy does, and
// probe it. StateNotEnforced here breaks A-3 and moves the design to E2.
func TestProjectQuotaStoredOptionEnforcesAtMount(t *testing.T) {
	m := ext4fixture.Mount(t, ext4fixture.PermFormat)
	if got := projquota.Probe(m.Dir); got.State != projquota.StateEnforced {
		t.Fatalf("A-3 broken: the stored mount option left project quota %s (%s); the design moves to E2", got.State, got.Reason)
	}
}

// TestProjectQuotaRefusesWritePastLimit proves spec AC-9 on the runtime
// kernel: a folder with a project id and a 1 MiB limit refuses a write past
// the limit with the quota error, and its usage reads within one block of the
// limit; a folder with no project takes the same write, so the refusal is the
// limit's and not the filesystem's.
func TestProjectQuotaRefusesWritePastLimit(t *testing.T) {
	m := ext4fixture.Mount(t, ext4fixture.PermFormat)
	if got := projquota.Probe(m.Dir); got.State != projquota.StateEnforced {
		t.Fatalf("project quota is %s (%s), want enforced: see TestProjectQuotaStoredOptionEnforcesAtMount", got.State, got.Reason)
	}
	const project = 11
	capped := mkdir(t, m.Dir, "capped")
	if err := projquota.AssignProject(capped, project); err != nil {
		t.Fatal(err)
	}
	if err := projquota.SetLimit(m.Dir, project, limitBytes); err != nil {
		t.Fatal(err)
	}
	written, err := writeUnprivileged(filepath.Join(capped, "payload"), writeBytes)
	if !errors.Is(err, unix.EDQUOT) {
		t.Fatalf("the write into the capped folder stopped at %d bytes with %v, want EDQUOT", written, err)
	}
	usage, err := projquota.ReadUsage(m.Dir, project)
	if err != nil {
		t.Fatal(err)
	}
	if usage.LimitBytes != limitBytes {
		t.Fatalf("the limit reads %d, want %d", usage.LimitBytes, limitBytes)
	}
	if usage.UsedBytes > limitBytes || limitBytes-usage.UsedBytes > blockBytes {
		t.Fatalf("project usage %d is not within one block of the limit %d", usage.UsedBytes, limitBytes)
	}

	control := mkdir(t, m.Dir, "control")
	if written, err := writeUnprivileged(filepath.Join(control, "payload"), writeBytes); err != nil {
		t.Fatalf("the folder with no project took %d bytes and failed with %v: the refusal above is not the limit's", written, err)
	}
}

// TestProjectQuotaEnableOnMountedFilesystem settles spec assumption A-4: with
// the quota feature and the project inode present, the kernel accounts
// project usage from mount, and the quota-on call turns enforcement on for the
// mounted filesystem.
//
// Method: mount the fixture without the stored option, require the state to
// read not enforced, give a folder a project, write into it and read the
// usage, call Enable, require enforced, then require a write past a limit to
// be refused.
func TestProjectQuotaEnableOnMountedFilesystem(t *testing.T) {
	m := ext4fixture.Mount(t, ext4fixture.PermFormatNoMountOption)
	if got := projquota.Probe(m.Dir); got.State != projquota.StateNotEnforced {
		t.Fatalf("project quota is %s (%s) before the quota-on call, want not-enforced", got.State, got.Reason)
	}
	const project = 21
	capped := mkdir(t, m.Dir, "capped")
	if err := projquota.AssignProject(capped, project); err != nil {
		t.Fatal(err)
	}
	if _, err := writeUnprivileged(filepath.Join(capped, "before"), chunkBytes); err != nil {
		t.Fatal(err)
	}
	usage, err := projquota.ReadUsage(m.Dir, project)
	if err != nil {
		t.Fatal(err)
	}
	if usage.UsedBytes < chunkBytes {
		t.Fatalf("A-4 broken: project usage reads %d after a %d-byte write with enforcement off: no accounting from mount", usage.UsedBytes, chunkBytes)
	}
	if err := projquota.Enable(m.Dir); err != nil {
		t.Fatalf("A-4 broken: %v", err)
	}
	if err := projquota.SetLimit(m.Dir, project, limitBytes); err != nil {
		t.Fatal(err)
	}
	written, err := writeUnprivileged(filepath.Join(capped, "after"), writeBytes)
	if !errors.Is(err, unix.EDQUOT) {
		t.Fatalf("after the quota-on call the write stopped at %d bytes with %v, want EDQUOT", written, err)
	}
}

// TestProjectQuotaStateWithoutFeature proves that a filesystem without the
// quota feature reads no-feature, never not-enforced, and that Enable refuses
// it.
//
// Method: mount the fixture that took the format step alone (the project
// feature, no quota feature), require its superblock to say so, and probe it.
// On Ze's 7.3 runtime kernel the quota state query answers ENOSYS on such a
// filesystem (guest run of 2026-11-16), so Probe answers from the superblock;
// the superblock check here is what makes that answer the right one, and the
// format fixture's superblock is read too, so a feature bit read from the
// wrong place fails here rather than reading every filesystem as no-feature.
// LINUX-EXT4-DISK-LAYOUT-Super-15: "0x100 - `Quota <Quota>`__ (RO_COMPAT_QUOTA)."
// LINUX-EXT4-DISK-LAYOUT-Super-18: "0x2000 - Filesystem tracks project quotas. (RO_COMPAT_PROJECT)"
func TestProjectQuotaStateWithoutFeature(t *testing.T) {
	withFeature := ext4fixture.Mount(t, ext4fixture.PermFormat)
	if sb := readSuperblock(t, withFeature.Device); !sb.QuotaFeature || !sb.ProjectFeature {
		t.Fatalf("the format fixture's superblock reads quota %v project %v, want both", sb.QuotaFeature, sb.ProjectFeature)
	}
	m := ext4fixture.Mount(t, ext4fixture.FormatStepOnly)
	if sb := readSuperblock(t, m.Device); sb.QuotaFeature || !sb.ProjectFeature {
		t.Fatalf("the format-step fixture's superblock reads quota %v project %v, want no quota and project", sb.QuotaFeature, sb.ProjectFeature)
	}
	if got := projquota.Probe(m.Dir); got.State != projquota.StateNoFeature {
		t.Fatalf("a filesystem without the quota feature reads %s (%s), want no-feature", got.State, got.Reason)
	}
	if err := projquota.Enable(m.Dir); !errors.Is(err, projquota.ErrNoFeature) {
		t.Fatalf("Enable on a filesystem without the quota feature = %v, want ErrNoFeature", err)
	}
}

// TestReadProjectMatchesAssignedID validates spec assumption A-2: ReadProject
// reads 0 from a fresh folder, matches the project id assigned by
// AssignProject, and keeps returning that id after entries are written inside
// the folder.
//
// VALIDATES: spec-container-8-capped-storage A-2.
// PREVENTS: ReadProject failing on non-empty folders or returning a stale id.
func TestReadProjectMatchesAssignedID(t *testing.T) {
	m := ext4fixture.Mount(t, ext4fixture.PermFormat)
	dir := mkdir(t, m.Dir, "project-read")
	got, err := projquota.ReadProject(dir)
	if err != nil {
		t.Fatalf("ReadProject before AssignProject: %v", err)
	}
	if got != 0 {
		t.Fatalf("ReadProject before AssignProject = %d, want 0", got)
	}

	const project = 31
	if err := projquota.AssignProject(dir, project); err != nil {
		t.Fatalf("AssignProject(%d): %v", project, err)
	}
	got, err = projquota.ReadProject(dir)
	if err != nil {
		t.Fatalf("ReadProject after AssignProject: %v", err)
	}
	if got != project {
		t.Fatalf("ReadProject after AssignProject = %d, want %d", got, project)
	}

	if _, err := writeFile(filepath.Join(dir, "entry"), chunkBytes); err != nil {
		t.Fatalf("writeFile inside assigned dir: %v", err)
	}
	got, err = projquota.ReadProject(dir)
	if err != nil {
		t.Fatalf("ReadProject on non-empty dir: %v", err)
	}
	if got != project {
		t.Fatalf("ReadProject on non-empty dir = %d, want %d", got, project)
	}
}

// TestProjectQuotaRefusesBoundaries holds the refusals made before any kernel
// call: project 0, a limit under one block, a limit that is no whole number of
// quota blocks, a folder that is not empty.
func TestProjectQuotaRefusesBoundaries(t *testing.T) {
	dir := t.TempDir()
	if err := projquota.AssignProject(dir, 0); !errors.Is(err, projquota.ErrDefaultProject) {
		t.Errorf("AssignProject(0) = %v, want ErrDefaultProject", err)
	}
	if err := projquota.SetLimit(dir, 1, 0); !errors.Is(err, projquota.ErrLimitTooSmall) {
		t.Errorf("SetLimit(0 bytes) = %v, want ErrLimitTooSmall", err)
	}
	if err := projquota.SetLimit(dir, 1, projquota.LimitBytesMin-1); !errors.Is(err, projquota.ErrLimitTooSmall) {
		t.Errorf("SetLimit(4095 bytes) = %v, want ErrLimitTooSmall", err)
	}
	if err := projquota.SetLimit(dir, 1, projquota.LimitBytesMin+1); !errors.Is(err, projquota.ErrLimitNotWhole) {
		t.Errorf("SetLimit(4097 bytes) = %v, want ErrLimitNotWhole", err)
	}
	mkdir(t, dir, "entry")
	if err := projquota.AssignProject(dir, 1); !errors.Is(err, projquota.ErrFolderNotEmpty) {
		t.Errorf("AssignProject on a folder with an entry = %v, want ErrFolderNotEmpty", err)
	}
}

// TestGuestPersistentPartitionEnforcesProjectQuota proves spec AC-4 on the
// own-system guest's own /perm partition: its superblock carries every
// property of the appliance format, project quota reads enforced with no
// caller step, a write past a 1 MiB limit is refused with EDQUOT, and a
// control folder with no project accepts the same 2 MiB.
func TestGuestPersistentPartitionEnforcesProjectQuota(t *testing.T) {
	ext4fixture.RequireGuestRoot(t)

	const permDir = "/perm"
	device := permMountDevice(t, permDir)
	sb := readSuperblock(t, device)
	if err := ext4fixture.VerifyPermSuperblock(sb); err != nil {
		t.Fatalf("AC-4 broken: /perm superblock failed VerifyPermSuperblock: %v", err)
	}

	if got := projquota.Probe(permDir); got.State != projquota.StateEnforced {
		t.Fatalf("AC-4 broken: /perm project quota reads %s (%s), want enforced with no caller step", got.State, got.Reason)
	}

	root, err := os.MkdirTemp(permDir, "ze-ac4-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })

	const project = 31
	capped := mkdir(t, root, "capped")
	if err := projquota.AssignProject(capped, project); err != nil {
		t.Fatal(err)
	}
	if err := projquota.SetLimit(permDir, project, limitBytes); err != nil {
		t.Fatal(err)
	}
	written, err := writeUnprivileged(filepath.Join(capped, "payload"), writeBytes)
	if !errors.Is(err, unix.EDQUOT) {
		t.Fatalf("AC-4 broken: write into capped folder on /perm stopped at %d bytes with %v, want EDQUOT", written, err)
	}

	control := mkdir(t, root, "control")
	if written, err := writeUnprivileged(filepath.Join(control, "payload"), writeBytes); err != nil {
		t.Fatalf("AC-4 broken: unlimited control folder on /perm took %d bytes and failed with %v", written, err)
	}
}

func permMountDevice(t *testing.T, mountPoint string) string {
	t.Helper()
	data, err := os.ReadFile("/proc/mounts")
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == mountPoint {
			return fields[0]
		}
	}
	t.Fatalf("mount point %s not found in /proc/mounts", mountPoint)
	return ""
}

func readSuperblock(t *testing.T, device string) ext4fs.Superblock {
	t.Helper()
	file, err := os.Open(device)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close() //nolint:errcheck // read-only
	sb, err := ext4fs.ReadSuperblock(file)
	if err != nil {
		t.Fatal(err)
	}
	return sb
}

func mkdir(t *testing.T, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeUnprivileged writes size bytes into path from a thread without
// CAP_SYS_RESOURCE, and answers what writeFile answers.
//
// The test runs as root, and the quota code lets a writer that holds
// CAP_SYS_RESOURCE past every hard limit (recalled from the kernel's
// fs/quota/dquot.c, ignore_hardlimit; not read on the machine this was
// written on). A capability is a property of one thread, so the write runs on
// a goroutine locked to its thread that drops the capability from its
// effective set and never unlocks: the thread ends with the goroutine, and the
// test's other threads keep their capabilities. The goroutine is one worker
// for one call, which returns only after it has sent its one result.
func writeUnprivileged(path string, size int) (int, error) {
	type result struct {
		written int
		err     error
	}
	done := make(chan result, 1)
	go func() {
		runtime.LockOSThread() // never unlocked: the thread ends with this goroutine
		if err := dropResourceCapability(); err != nil {
			done <- result{err: err}
			return
		}
		written, err := writeFile(path, size)
		done <- result{written: written, err: err}
	}()
	r := <-done
	return r.written, r.err
}

// dropResourceCapability clears CAP_SYS_RESOURCE from the calling thread's
// effective set and checks that it is gone.
func dropResourceCapability() error {
	header := unix.CapUserHeader{Version: unix.LINUX_CAPABILITY_VERSION_3}
	var data [2]unix.CapUserData
	if err := unix.Capget(&header, &data[0]); err != nil {
		return err
	}
	data[0].Effective &^= 1 << unix.CAP_SYS_RESOURCE
	if err := unix.Capset(&header, &data[0]); err != nil {
		return err
	}
	if err := unix.Capget(&header, &data[0]); err != nil {
		return err
	}
	if data[0].Effective&(1<<unix.CAP_SYS_RESOURCE) != 0 {
		return errors.New("CAP_SYS_RESOURCE is still effective after capset")
	}
	return nil
}

// writeFile writes size bytes in chunks, stops at the first error, syncs, and
// answers how many bytes were written with the error.
func writeFile(path string, size int) (int, error) {
	file, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	chunk := make([]byte, chunkBytes)
	for i := range chunk {
		chunk[i] = byte(i)
	}
	written := 0
	for written < size {
		n, err := file.Write(chunk[:min(chunkBytes, size-written)])
		written += n
		if err != nil {
			file.Close() //nolint:errcheck,gosec // the write error is the one reported
			return written, err
		}
	}
	if err := file.Sync(); err != nil {
		file.Close() //nolint:errcheck,gosec // the sync error is the one reported
		return written, err
	}
	return written, file.Close()
}
