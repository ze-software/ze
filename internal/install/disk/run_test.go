// VALIDATES: ISSUE-2 (bounded poll for partition node after BLKRRPART)
// PREVENTS: race where mount of part-4 fails because devtmpfs has not yet created the node

package disk

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/bootcode"
	"github.com/ze-software/ze/internal/core/gptdisk"
	"github.com/ze-software/ze/internal/core/installarg"
	"github.com/ze-software/ze/internal/test/gptfixture"
)

func TestWaitForPartitionNodeAppears(t *testing.T) {
	dir := t.TempDir()
	node := filepath.Join(dir, "sda4")

	go func() {
		time.Sleep(100 * time.Millisecond)
		f, err := os.Create(node)
		if err != nil {
			t.Error(err)
			return
		}
		f.Close() //nolint:errcheck // test
	}()

	origInterval := partPollInterval
	partPollInterval = 50 * time.Millisecond
	defer func() { partPollInterval = origInterval }()

	err := waitForPartitionNode(node, 2*time.Second)
	if err != nil {
		t.Fatalf("waitForPartitionNode: %v", err)
	}
}

func TestWaitForPartitionNodeTimeout(t *testing.T) {
	node := "/dev/nonexistent-test-partition-xyz"

	origInterval := partPollInterval
	partPollInterval = 50 * time.Millisecond
	defer func() { partPollInterval = origInterval }()

	err := waitForPartitionNode(node, 200*time.Millisecond)
	if err == nil {
		t.Fatal("waitForPartitionNode should fail when node never appears")
	}
}

// installTrace records the order in which an install reaches its seams. The
// image server answers on its own goroutine, so the record is locked.
type installTrace struct {
	mu    sync.Mutex
	steps []string
}

func (trace *installTrace) add(step string) {
	trace.mu.Lock()
	defer trace.mu.Unlock()
	trace.steps = append(trace.steps, step)
}

func (trace *installTrace) recorded() []string {
	trace.mu.Lock()
	defer trace.mu.Unlock()
	return slices.Clone(trace.steps)
}

// traceInstallSeams replaces every seam an install crosses with a fake that
// records its call, so runHTTP and runISO run whole in a test and touch no
// device. disk is a path in a temporary folder that the fakes answer as the
// target disk, and the persistent partition is mounted beside it.
func traceInstallSeams(t *testing.T, disk string) *installTrace {
	t.Helper()
	trace := &installTrace{}

	oldMount, oldUnmount, oldSync := mountFS, umountFS, syncFS
	oldReboot, oldPoweroff, oldReread := rebootFS, poweroffFS, blkRereadPart
	oldSelect, oldHTTPWrite, oldISOWrite := selectTargetDisk, writeHTTPImage, writeISOImage
	oldJudge, oldHTTPWhole, oldISOWhole := judgeTargetDisk, writeHTTPWholeImage, writeISOWholeImage
	oldLocate, oldTable, oldResize, oldPerm := locateISOMedia, growPermTable, growPermFS, permMount
	oldSequence := deviceSequence
	t.Cleanup(func() {
		deviceSequence = oldSequence
		mountFS, umountFS, syncFS = oldMount, oldUnmount, oldSync
		rebootFS, poweroffFS, blkRereadPart = oldReboot, oldPoweroff, oldReread
		selectTargetDisk, writeHTTPImage, writeISOImage = oldSelect, oldHTTPWrite, oldISOWrite
		judgeTargetDisk, writeHTTPWholeImage, writeISOWholeImage = oldJudge, oldHTTPWhole, oldISOWhole
		locateISOMedia, growPermTable, growPermFS, permMount = oldLocate, oldTable, oldResize, oldPerm
	})

	permMount = filepath.Join(filepath.Dir(disk), "perm")
	mountFS = func(_, target, _ string, _ bool) error {
		trace.add("mount " + filepath.Base(target))
		return nil
	}
	umountFS = func(target string) error {
		trace.add("unmount " + filepath.Base(target))
		return nil
	}
	syncFS = func() { trace.add("sync") }
	rebootFS = func() { trace.add("reboot") }
	poweroffFS = func() { trace.add("poweroff") }
	blkRereadPart = func(target string) error {
		trace.add("reread " + filepath.Base(target))
		return nil
	}
	selectTargetDisk = func(string, []string, string) (string, error) { return disk, nil }
	judgeTargetDisk = func(p string, mode installarg.Mode, source string) diskDecision {
		return diskDecision{
			action:       actionFirstInstall,
			markKind:     gptdisk.MarkFirstInstall,
			consoleMsg:   p + " holds no Ze install: writing the whole image",
			reformatMode: mode,
			source:       source,
			diskPath:     p,
			sequence:     1,
		}
	}
	deviceSequence = func(string) (uint64, error) { return 1, nil }
	writeHTTPImage = func(_, target, _ string) error {
		trace.add("write " + filepath.Base(target))
		return nil
	}
	writeHTTPWholeImage = func(url, target, sha string, _ *diskDecision) error {
		return writeHTTPImage(url, target, sha)
	}
	writeISOImage = func(_, _, target string) error {
		trace.add("write " + filepath.Base(target))
		return nil
	}
	writeISOWholeImage = func(img, csum, target string, _ *diskDecision) error {
		return writeISOImage(img, csum, target)
	}
	locateISOMedia = func(string, string) (*isoMedia, error) {
		return &isoMedia{sourceDev: "/dev/sr0", sourceDisk: "sr0", mountPoint: isoMount}, nil
	}
	growPermTable = func(target string) error {
		trace.add("grow-table " + filepath.Base(target))
		return nil
	}
	growPermFS = func(mountPoint, partition string) error {
		trace.add("resize " + filepath.Base(mountPoint) + " " + filepath.Base(partition))
		return nil
	}
	return trace
}

// installTargetDisk answers the path of a target disk in a temporary folder
// and creates the node of its fourth partition, which the install waits for.
func installTargetDisk(t *testing.T) string {
	t.Helper()
	disk := filepath.Join(t.TempDir(), "disk")
	if err := os.WriteFile(partitionPath(disk, 4), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return disk
}

// TestRunHTTPGrowsPersistentPartition runs the HTTP install whole, from runHTTP
// to the reboot, against an image server and fakes of every seam.
//
// VALIDATES: the partition table is grown after the image is written and
// before the kernel rereads it, and the filesystem is resized inside the mount
// of the persistent partition, after the seed and before the unmount.
// PREVENTS: an install that leaves the persistent partition at the size the
// image gave it, or that resizes a filesystem whose partition the kernel has
// not reread.
func TestRunHTTPGrowsPersistentPartition(t *testing.T) {
	disk := installTargetDisk(t)
	trace := traceInstallSeams(t, disk)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/install/image/ze.img.sha256":
			// A valid digest, so the installer does not retry the download.
			if _, err := w.Write([]byte(strings.Repeat("a", 64) + "  ze.img\n")); err != nil {
				t.Error(err)
			}
		case "/install/database.zefs":
			trace.add("seed")
			if _, err := w.Write([]byte("bootstrap seed")); err != nil {
				t.Error(err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	host, port, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}

	// ze.wait=0 skips the server probe, so no network seam is crossed.
	cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0"}
	if code := runHTTP(cfg); code != 0 {
		t.Fatalf("runHTTP = %d, want 0; steps %v", code, trace.recorded())
	}

	want := []string{
		"write disk", "sync",
		"grow-table disk",
		"reread disk",
		"mount perm", "seed", "sync",
		"resize perm disk4", "sync",
		"unmount perm",
		"reboot",
	}
	if got := trace.recorded(); !slices.Equal(got, want) {
		t.Errorf("HTTP install steps:\n got %v\nwant %v", got, want)
	}
}

// TestRunISOGrowsPersistentPartition runs the ISO install whole, from runISO to
// the poweroff, against fakes of every seam.
//
// VALIDATES: the ISO install grows the table before the reread, then mounts
// the persistent partition itself, resizes its filesystem and unmounts it,
// before it releases the medium and powers off.
// PREVENTS: an ISO install that never mounts the persistent partition and so
// never grows its filesystem.
func TestRunISOGrowsPersistentPartition(t *testing.T) {
	disk := installTargetDisk(t)
	trace := traceInstallSeams(t, disk)

	cfg := installConfig{Source: sourceISO, Image: "ze.img", MediaID: strings.Repeat("0", 32)}
	if code := runISO(cfg); code != 0 {
		t.Fatalf("runISO = %d, want 0; steps %v", code, trace.recorded())
	}

	want := []string{
		"write disk", "sync",
		"grow-table disk",
		"sync", "reread disk",
		"mount perm",
		"resize perm disk4", "sync",
		"unmount perm",
		"unmount iso",
		"poweroff",
	}
	if got := trace.recorded(); !slices.Equal(got, want) {
		t.Errorf("ISO install steps:\n got %v\nwant %v", got, want)
	}
}

type capturedLog struct {
	level slog.Level
	msg   string
	attrs map[string]string
}

type slogCapture struct {
	mu      sync.Mutex
	records []capturedLog
}

func (c *slogCapture) Enabled(context.Context, slog.Level) bool { return true }

func (c *slogCapture) Handle(_ context.Context, rec slog.Record) error { //nolint:gocritic // hugeParam: required by slog.Handler
	attrs := make(map[string]string)
	rec.Attrs(func(attr slog.Attr) bool {
		attrs[attr.Key] = attr.Value.String()
		return true
	})
	c.mu.Lock()
	c.records = append(c.records, capturedLog{
		level: rec.Level,
		msg:   rec.Message,
		attrs: attrs,
	})
	c.mu.Unlock()
	return nil
}

func (c *slogCapture) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *slogCapture) WithGroup(string) slog.Handler      { return c }

func (c *slogCapture) snapshot() []capturedLog {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.records)
}

func captureDefaultSlog(t *testing.T) *slogCapture {
	t.Helper()
	capture := &slogCapture{}
	previous := slog.Default()
	slog.SetDefault(slog.New(capture))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return capture
}

func startFakeHTTPInstallServer(t *testing.T) (string, string) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/install/image/ze.img.sha256":
			if _, err := w.Write([]byte(strings.Repeat("a", 64) + "  ze.img\n")); err != nil {
				t.Error(err)
			}
		case "/install/database.zefs":
			if _, err := w.Write([]byte("bootstrap seed")); err != nil {
				t.Error(err)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	host, port, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

func assertGrowthFailureLogged(t *testing.T, capture *slogCapture, cause string) {
	t.Helper()
	for _, rec := range capture.snapshot() {
		if rec.level != slog.LevelError {
			continue
		}
		if rec.attrs["code"] != codeStorageNotGrown {
			continue
		}
		if rec.attrs["fix"] != fixStorageGrow {
			continue
		}
		if strings.Contains(rec.attrs["error"], cause) {
			return
		}
	}
	t.Fatalf("expected ERROR log with code=%s fix=%q error containing %q; got %+v",
		codeStorageNotGrown, fixStorageGrow, cause, capture.snapshot())
}

// TestGrowthFailureCompletesInstall runs both runHTTP and runISO when table
// growth or filesystem growth fails.
//
// VALIDATES: a failed table or filesystem growth step logs an ERROR carrying
// code=doctor-storage-not-grown, fix=request system storage grow, and the
// underlying cause, while still exiting 0 and reaching reboot (HTTP) or
// poweroff (ISO).
// PREVENTS: a growth error leaving a complete installed system stranded in the
// recovery console, or failing silently without the doctor code and remedy.
func TestGrowthFailureCompletesInstall(t *testing.T) {
	cases := []struct {
		name      string
		source    string
		failTable bool
		failFS    bool
		cause     string
		wantEnd   string
	}{
		{
			name:      "http/table-failure",
			source:    sourceHTTP,
			failTable: true,
			cause:     "injected table growth failure",
			wantEnd:   "reboot",
		},
		{
			name:    "http/fs-failure",
			source:  sourceHTTP,
			failFS:  true,
			cause:   "injected fs growth failure",
			wantEnd: "reboot",
		},
		{
			name:      "iso/table-failure",
			source:    sourceISO,
			failTable: true,
			cause:     "injected table growth failure",
			wantEnd:   "poweroff",
		},
		{
			name:    "iso/fs-failure",
			source:  sourceISO,
			failFS:  true,
			cause:   "injected fs growth failure",
			wantEnd: "poweroff",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			disk := installTargetDisk(t)
			trace := traceInstallSeams(t, disk)
			capture := captureDefaultSlog(t)

			if tc.failTable {
				growPermTable = func(string) error {
					return errors.New(tc.cause)
				}
			}
			if tc.failFS {
				growPermFS = func(_, _ string) error {
					return errors.New(tc.cause)
				}
			}

			var code int
			switch tc.source {
			case sourceHTTP:
				host, port := startFakeHTTPInstallServer(t)
				code = runHTTP(installConfig{
					Source: sourceHTTP,
					Server: host,
					Port:   port,
					Image:  "ze.img",
					Wait:   "0",
				})
			case sourceISO:
				code = runISO(installConfig{
					Source:  sourceISO,
					Image:   "ze.img",
					MediaID: strings.Repeat("0", 32),
				})
			default:
				t.Fatalf("unexpected source %q", tc.source)
			}

			if code != 0 {
				t.Fatalf("install exit code = %d, want 0; steps %v", code, trace.recorded())
			}
			if !slices.Contains(trace.recorded(), tc.wantEnd) {
				t.Fatalf("steps %v did not reach %q", trace.recorded(), tc.wantEnd)
			}
			assertGrowthFailureLogged(t, capture, tc.cause)
		})
	}
}

func startRealImageHTTPServer(t *testing.T, img []byte) (string, string, *int) {
	t.Helper()
	seedHits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/install/image/ze.img.sha256":
			_, _ = w.Write([]byte(sha256Hex(img) + "  ze.img\n"))
		case "/install/image/ze.img":
			_, _ = w.Write(img)
		case "/install/database.zefs":
			seedHits++
			_, _ = w.Write([]byte("bootstrap seed"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	host, port, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	return host, port, &seedHits
}

func assertDiskSliceEqual(t *testing.T, label string, got, want []byte) {
	t.Helper()
	if !bytes.Equal(got, want) {
		t.Fatalf("%s bytes changed (len got=%d want=%d)", label, len(got), len(want))
	}
}

func TestRunHTTPUpdatesAFinishedInstallInPlace(t *testing.T) {
	oldImg, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344, rootAFill: 0x11, rootBFill: 0x22, mbrSeed: 0x30})
	newImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x55667788, rootAFill: 0xA1, rootBFill: 0xB2, mbrSeed: 0x60})
	before := bytes.Clone(oldImg)
	disk := newMemDisk(oldImg)
	diskPath := newStubDiskPath(t)
	stubDiskSeams(t, disk, diskPath)
	capture := captureDefaultSlog(t)

	mountCalled, growTblCalled, growFSCalled, rebootCalled := false, false, false, false
	mountFS = func(_, _, _ string, _ bool) error { mountCalled = true; return nil }
	growPermTable = func(string) error { growTblCalled = true; return nil }
	growPermFS = func(_, _ string) error { growFSCalled = true; return nil }
	rebootFS = func() { rebootCalled = true }

	host, port, seedHits := startRealImageHTTPServer(t, newImg)
	cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: installarg.ValueAccept}
	if code := runHTTP(cfg); code != 0 {
		t.Fatalf("runHTTP = %d, want 0; logs=%+v", code, capture.snapshot())
	}
	if *seedHits != 0 || mountCalled || growTblCalled || growFSCalled || !rebootCalled {
		t.Fatalf("seedHits=%d mount=%v growTbl=%v growFS=%v reboot=%v", *seedHits, mountCalled, growTblCalled, growFSCalled, rebootCalled)
	}

	// Verify console message came first.
	foundKeep := false
	wantKeep := "keeping the persistent partition " + partitionPath(diskPath, 4)
	for _, rec := range capture.snapshot() {
		if strings.Contains(rec.msg, wantKeep) {
			foundKeep = true
			break
		}
	}
	if !foundKeep {
		t.Fatalf("expected keep message in logs, got %+v", capture.snapshot())
	}
	if len(disk.writes) == 0 {
		t.Fatal("expected writes during update")
	}
	// Last write must be the 440-byte MBR boot code at offset 0.
	last := disk.writes[len(disk.writes)-1]
	if last.offset != 0 || len(last.data) != bootcode.CodeBytes {
		t.Fatalf("last write = offset %d len %d, want offset 0 len %d", last.offset, len(last.data), bootcode.CodeBytes)
	}
	assertDiskSliceEqual(t, "MBR boot code", disk.data[:bootcode.CodeBytes], newImg[:bootcode.CodeBytes])
	assertDiskSliceEqual(t, "MBR tail + primary GPT", disk.data[bootcode.CodeBytes:34*gptdisk.SectorBytes], before[bootcode.CodeBytes:34*gptdisk.SectorBytes])
	permOff := layout.Partitions[3].First * gptdisk.SectorBytes
	permEnd := (layout.Partitions[3].Last + 1) * gptdisk.SectorBytes
	assertDiskSliceEqual(t, "persistent partition", disk.data[permOff:permEnd], before[permOff:permEnd])
	assertDiskSliceEqual(t, "backup GPT", disk.data[permEnd:], before[permEnd:])
	rootAOff := layout.Partitions[1].First * gptdisk.SectorBytes
	rootAEnd := (layout.Partitions[1].Last + 1) * gptdisk.SectorBytes
	assertDiskSliceEqual(t, "root A", disk.data[rootAOff:rootAEnd], newImg[rootAOff:rootAEnd])
	rootBOff := layout.Partitions[2].First * gptdisk.SectorBytes
	rootBEnd := (layout.Partitions[2].Last + 1) * gptdisk.SectorBytes
	assertDiskSliceEqual(t, "root B", disk.data[rootBOff:rootBEnd], newImg[rootBOff:rootBEnd])
}

func TestRunISOUpdatesAFinishedInstallInPlace(t *testing.T) {
	oldImg, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344, rootAFill: 0x11, rootBFill: 0x22, mbrSeed: 0x30})
	newImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x55667788, rootAFill: 0xA1, rootBFill: 0xB2, mbrSeed: 0x60})
	dir := t.TempDir()
	imgPath, shaPath := writeGzipImageAndSHA(t, dir, "ze.img", newImg)

	before := bytes.Clone(oldImg)
	disk := newMemDisk(oldImg)
	stubDiskSeams(t, disk, "/dev/sda")
	updateISOInPlace = func(_, _ string, decision *diskDecision) error {
		return defaultUpdateISOInPlace(imgPath, shaPath, decision)
	}
	mountCalled, growTblCalled, growFSCalled, rereadCalled, poweroffCalled := false, false, false, false, false
	mountFS = func(_, _, _ string, _ bool) error { mountCalled = true; return nil }
	growPermTable = func(string) error { growTblCalled = true; return nil }
	growPermFS = func(_, _ string) error { growFSCalled = true; return nil }
	blkRereadPart = func(string) error { rereadCalled = true; return nil }
	poweroffFS = func() { poweroffCalled = true }

	cfg := installConfig{Source: sourceISO, Image: "ze.img.gz", MediaID: strings.Repeat("0", 32), Reformat: installarg.ValueRefuse}
	if code := runISO(cfg); code != 0 {
		t.Fatalf("runISO = %d, want 0", code)
	}
	if mountCalled || growTblCalled || growFSCalled || !rereadCalled || !poweroffCalled {
		t.Fatalf("mount=%v growTbl=%v growFS=%v reread=%v poweroff=%v", mountCalled, growTblCalled, growFSCalled, rereadCalled, poweroffCalled)
	}
	permOff := layout.Partitions[3].First * gptdisk.SectorBytes
	permEnd := (layout.Partitions[3].Last + 1) * gptdisk.SectorBytes
	assertDiskSliceEqual(t, "persistent partition", disk.data[permOff:permEnd], before[permOff:permEnd])
	assertDiskSliceEqual(t, "MBR boot code", disk.data[:bootcode.CodeBytes], newImg[:bootcode.CodeBytes])

	// A failed reread from finishISOWrite must return 1.
	disk2 := newMemDisk(oldImg)
	stubDiskSeams(t, disk2, "/dev/sda")
	updateISOInPlace = func(_, _ string, decision *diskDecision) error {
		return defaultUpdateISOInPlace(imgPath, shaPath, decision)
	}
	blkRereadPart = func(string) error { return errors.New("reread failed") }
	if code := runISO(cfg); code != 1 {
		t.Fatalf("runISO with reread failure = %d, want 1", code)
	}
}

func TestInstallRefusesAnUnusablePartitionUnlessAccepted(t *testing.T) {
	img, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	permOff := int(layout.Partitions[3].First * gptdisk.SectorBytes)
	foreignMark, _ := gptdisk.BuildMark(gptdisk.MarkFirstInstall, [16]byte{9, 9, 9}, layout.Partitions[3].First)
	reformatMark, _ := gptdisk.BuildMark(gptdisk.MarkReformat, layout.DiskGUID, layout.Partitions[3].First)

	// reason is what every message about the disk must say, refused or
	// accepted. A stopped erase is announced as an erase of the disk, and every
	// other kind as a reformat of the partition.
	unusable := []struct {
		name        string
		sb          []byte
		reason      string
		erasesAgain bool
	}{
		{name: "no checksum", sb: makeExtSuperblock(t, "perm", false), reason: "its superblock has no metadata checksum"},
		{name: "zeros", sb: make([]byte, 1024), reason: "it holds only zeros"},
		{name: "foreign mark", sb: foreignMark, reason: "it holds another disk's in-progress mark"},
		{name: "interrupted reformat", sb: reformatMark, reason: "the last accepted erase of ", erasesAgain: true},
		{name: "other content", sb: bytes.Repeat([]byte{0xEE}, 1024), reason: "it holds unrecognized content"},
	}
	refuseModes := []struct {
		name        string
		reformat    string
		interactive bool
		promptAcc   bool
	}{
		{name: "refuse", reformat: installarg.ValueRefuse},
		{name: "absent", reformat: ""},
		{name: "ask non-TTY", reformat: installarg.ValueAsk, interactive: false, promptAcc: false},
		{name: "ask TTY declined", reformat: installarg.ValueAsk, interactive: true, promptAcc: false},
	}
	for _, u := range unusable {
		base := bytes.Clone(img)
		clear(base[permOff : permOff+2048])
		copy(base[permOff+1024:], u.sb)

		for _, rm := range refuseModes {
			t.Run(u.name+"/"+rm.name, func(t *testing.T) {
				disk := newMemDisk(base)
				diskPath := newStubDiskPath(t)
				stubDiskSeams(t, disk, diskPath)
				promptReformat = func(string) (bool, bool) { return rm.promptAcc, rm.interactive }
				capture := captureDefaultSlog(t)
				host, port, _ := startRealImageHTTPServer(t, img)
				cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: rm.reformat}
				if code := runHTTP(cfg); code != 1 {
					t.Fatalf("runHTTP = %d, want 1", code)
				}
				if len(disk.writes) != 0 {
					t.Fatalf("expected 0 writes, got %d", len(disk.writes))
				}
				assertDiskSliceEqual(t, "disk", disk.data, base)
				foundFix, refusal := false, ""
				for _, rec := range capture.snapshot() {
					if strings.Contains(rec.attrs["fix"], "set service image-server reformat accept") {
						foundFix = true
						refusal = rec.msg
						for _, route := range []string{"--reformat accept", "ze.reformat=accept", "ze.target"} {
							if !strings.Contains(rec.attrs["fix"], route) {
								t.Errorf("fix = %q, want it to name %q", rec.attrs["fix"], route)
							}
						}
					}
				}
				if !foundFix {
					t.Fatalf("expected fix line in logs, got %+v", capture.snapshot())
				}
				for _, want := range []string{u.reason, "Nothing was written to " + diskPath} {
					if !strings.Contains(refusal, want) {
						t.Errorf("refusal = %q, want it to say %q", refusal, want)
					}
				}
			})
		}

		for _, accMode := range []struct {
			name     string
			reformat string
			prompt   bool
		}{
			{name: "accept", reformat: installarg.ValueAccept},
			{name: "ask TTY accepted", reformat: installarg.ValueAsk, prompt: true},
		} {
			t.Run(u.name+"/"+accMode.name, func(t *testing.T) {
				disk := newMemDisk(base)
				diskPath := newStubDiskPath(t)
				stubDiskSeams(t, disk, diskPath)
				promptReformat = func(string) (bool, bool) { return accMode.prompt, true }
				capture := captureDefaultSlog(t)
				host, port, _ := startRealImageHTTPServer(t, img)
				cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: accMode.reformat}
				if code := runHTTP(cfg); code != 0 {
					t.Fatalf("runHTTP = %d, want 0; logs=%+v", code, capture.snapshot())
				}
				if len(disk.writes) == 0 {
					t.Fatal("expected writes on accepted reformat")
				}
				notice := "reformatting"
				if u.erasesAgain {
					notice = "erasing " + diskPath + " again"
				}
				logged := ""
				for _, rec := range capture.snapshot() {
					if strings.Contains(rec.msg, notice) {
						logged = rec.msg
					}
				}
				if logged == "" {
					t.Fatalf("expected %q in logs, got %+v", notice, capture.snapshot())
				}
				if !strings.Contains(logged, u.reason) {
					t.Errorf("notice = %q, want it to say %q", logged, u.reason)
				}
			})
		}
	}
}

func TestInstallRefusesALayoutItCannotUpdate(t *testing.T) {
	oldImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344, rootSectors: 64})
	newImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344, rootSectors: 80})

	for _, reformat := range []string{installarg.ValueAccept, installarg.ValueRefuse, ""} {
		t.Run("reformat="+reformat, func(t *testing.T) {
			disk := newMemDisk(oldImg)
			stubDiskSeams(t, disk, "/dev/sda")
			capture := captureDefaultSlog(t)
			host, port, _ := startRealImageHTTPServer(t, newImg)
			cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: reformat}
			if code := runHTTP(cfg); code != 1 {
				t.Fatalf("runHTTP = %d, want 1", code)
			}
			if len(disk.writes) != 0 {
				t.Fatalf("expected 0 writes on layout mismatch, got %d", len(disk.writes))
			}
			assertDiskSliceEqual(t, "disk", disk.data, oldImg)
			found := false
			for _, rec := range capture.snapshot() {
				if strings.Contains(rec.msg, "cannot be updated in place") && strings.Contains(rec.msg, "is kept") {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected layout refusal message, got %+v", capture.snapshot())
			}
		})
	}
}

func TestReformatAnswerIsOneOptionOnEveryDisk(t *testing.T) {
	img, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	permOff := int(layout.Partitions[3].First * gptdisk.SectorBytes)
	unusable := bytes.Clone(img)
	clear(unusable[permOff : permOff+2048])
	blank := make([]byte, len(img))

	host, port, _ := startRealImageHTTPServer(t, img)
	for _, tc := range []struct {
		name     string
		reformat string
		diskRaw  []byte
		wantCode int
	}{
		{name: "blank/refuse", reformat: installarg.ValueRefuse, diskRaw: blank, wantCode: 0},
		{name: "usable/refuse", reformat: installarg.ValueRefuse, diskRaw: img, wantCode: 0},
		{name: "unusable/refuse", reformat: installarg.ValueRefuse, diskRaw: unusable, wantCode: 1},
		{name: "blank/accept", reformat: installarg.ValueAccept, diskRaw: blank, wantCode: 0},
		{name: "usable/accept", reformat: installarg.ValueAccept, diskRaw: img, wantCode: 0},
		{name: "unusable/accept", reformat: installarg.ValueAccept, diskRaw: unusable, wantCode: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk := newMemDisk(tc.diskRaw)
			stubDiskSeams(t, disk, newStubDiskPath(t))
			cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: tc.reformat}
			if err := validateConfig(cfg); err != nil {
				t.Fatalf("validateConfig: %v", err)
			}
			if code := runHTTP(cfg); code != tc.wantCode {
				t.Fatalf("runHTTP = %d, want %d", code, tc.wantCode)
			}
		})
	}

	// Malformed value refused before any disk selection.
	badCfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: "maybe"}
	if err := validateConfig(badCfg); err == nil {
		t.Fatal("validateConfig accepted invalid ze.reformat=maybe")
	}
}

func TestWholeImageWriteHoldsTheSuperblockSectorToTheEnd(t *testing.T) {
	img, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	permFirst := layout.Partitions[3].First
	firstMark, markLBA := gptdisk.BuildMark(gptdisk.MarkFirstInstall, layout.DiskGUID, permFirst)
	reformatMark, _ := gptdisk.BuildMark(gptdisk.MarkReformat, layout.DiskGUID, permFirst)
	sbOff := int64(markLBA * gptdisk.SectorBytes)
	geom := gptdisk.Geometry{DiskBytes: uint64(len(img)), SectorBytes: gptdisk.SectorBytes}

	// Full write: mark written and synced first; image superblock written last after SHA check and sync.
	disk := newMemDisk(make([]byte, len(img)))
	dec := diskDecision{action: actionFirstInstall, markKind: gptdisk.MarkFirstInstall, diskPath: "/dev/sda", geometry: geom}
	shaCheckedBeforeFinal := false
	verifySHA := func() error {
		if bytes.Equal(disk.data[sbOff:sbOff+gptdisk.SectorBytes], firstMark) {
			shaCheckedBeforeFinal = true
		}
		return nil
	}
	if err := writeWholeImageFromStream(disk, bytes.NewReader(img), verifySHA, &dec); err != nil {
		t.Fatalf("writeWholeImageFromStream: %v", err)
	}
	if !shaCheckedBeforeFinal {
		t.Fatal("superblock sector was written before verifySHA ran")
	}
	if disk.writes[0].offset != sbOff || !bytes.Equal(disk.writes[0].data, firstMark) {
		t.Fatalf("first write was not the first-install mark at sector %d", markLBA)
	}
	last := disk.writes[len(disk.writes)-1]
	if last.offset != sbOff || !bytes.Equal(last.data, img[sbOff:sbOff+gptdisk.SectorBytes]) {
		t.Fatalf("last write was not the image superblock sector at %d", markLBA)
	}
	if disk.syncCount <= last.syncAt || last.syncAt == 0 {
		t.Fatalf("expected sync before and after final superblock write (syncAt=%d syncCount=%d)", last.syncAt, disk.syncCount)
	}
	assertDiskSliceEqual(t, "whole image", disk.data, img)

	// Checksum mismatch leaves the mark on disk and next judgment resumes instead of updating.
	diskBad := newMemDisk(make([]byte, len(img)))
	if err := writeWholeImageFromStream(diskBad, bytes.NewReader(img), func() error { return errors.New("sha256 mismatch") }, &dec); err == nil {
		t.Fatal("expected sha256 mismatch error")
	}
	afterBad := judgeDisk(diskBad, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
	if afterBad.action != actionResumeFirstInstall {
		t.Fatalf("after failed checksum: got action=%v, want actionResumeFirstInstall", afterBad.action)
	}

	// Accepted reformat writes reformatMark; stopped mid-write refuses under refuse and resumes under accept.
	diskRef := newMemDisk(make([]byte, len(img)))
	refDec := diskDecision{action: actionReformat, markKind: gptdisk.MarkReformat, diskPath: "/dev/sda", geometry: geom}
	if err := writeWholeImageFromStream(diskRef, bytes.NewReader(img), func() error { return errors.New("stopped") }, &refDec); err == nil {
		t.Fatal("expected error on stopped reformat")
	}
	if !bytes.Equal(diskRef.data[sbOff:sbOff+gptdisk.SectorBytes], reformatMark) {
		t.Fatal("reformat mark not left on disk after failed checksum")
	}
	jRef := judgeDisk(diskRef, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
	if jRef.action != actionRefuse || !strings.Contains(jRef.fixLine, "set service image-server reformat accept") {
		t.Fatalf("stopped reformat with refuse: action=%v fix=%q", jRef.action, jRef.fixLine)
	}
	jAcc := judgeDisk(diskRef, "/dev/sda", geom, installarg.ModeAccept, sourceHTTP)
	if jAcc.action != actionReformat || jAcc.markKind != gptdisk.MarkReformat {
		t.Fatalf("stopped reformat with accept: action=%v mark=%v", jAcc.action, jAcc.markKind)
	}

	// Stopped inside head write (unreadable GPT, valid mark at image's perm sector) resumes via actionInspectHeadForMark.
	tornHead := make([]byte, len(img))
	copy(tornHead[gptdisk.SectorBytes:2*gptdisk.SectorBytes], img[gptdisk.SectorBytes:])
	copy(tornHead[sbOff:sbOff+gptdisk.SectorBytes], firstMark)
	diskTorn := newMemDisk(tornHead)
	inspect := judgeDisk(diskTorn, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
	if inspect.action != actionInspectHeadForMark {
		t.Fatalf("got action=%v, want actionInspectHeadForMark", inspect.action)
	}
	if err := writeWholeImageFromStream(diskTorn, bytes.NewReader(img), func() error { return nil }, &inspect); err != nil {
		t.Fatalf("resume torn head with mark: %v", err)
	}
	assertDiskSliceEqual(t, "resumed torn head", diskTorn.data, img)
}

func TestUpdateStoppedAtAnyWriteKeepsTableAndPartition(t *testing.T) {
	oldImg, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344, rootAFill: 0x11, rootBFill: 0x22, mbrSeed: 0x30})
	newImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x55667788, rootAFill: 0xA1, rootBFill: 0xB2, mbrSeed: 0x60})
	geom := gptdisk.Geometry{DiskBytes: uint64(len(oldImg)), SectorBytes: gptdisk.SectorBytes}
	permOff := layout.Partitions[3].First * gptdisk.SectorBytes
	permEnd := (layout.Partitions[3].Last + 1) * gptdisk.SectorBytes

	// Count total writes on a clean update.
	probe := newMemDisk(oldImg)
	j, err := gptdisk.Judge(probe, geom)
	if err != nil {
		t.Fatal(err)
	}
	if err := updateFromStream(probe, "/dev/sda", bytes.NewReader(newImg), func() error { return nil }, &j); err != nil {
		t.Fatal(err)
	}
	totalWrites := probe.writeCalls

	for failAt := 1; failAt <= totalWrites; failAt++ {
		d := newMemDisk(oldImg)
		d.failWriteNth = failAt
		d.failWriteErr = errors.New("power cut")
		if err := updateFromStream(d, "/dev/sda", bytes.NewReader(newImg), func() error { return nil }, &j); err == nil {
			t.Fatalf("failAt=%d: expected write error", failAt)
		}
		assertDiskSliceEqual(t, "primary GPT", d.data[bootcode.CodeBytes:34*gptdisk.SectorBytes], oldImg[bootcode.CodeBytes:34*gptdisk.SectorBytes])
		assertDiskSliceEqual(t, "persistent partition", d.data[permOff:permEnd], oldImg[permOff:permEnd])
		assertDiskSliceEqual(t, "backup GPT", d.data[permEnd:], oldImg[permEnd:])
		// Next run still judges usable and completes the update.
		d.failWriteNth = 0
		nextDec := judgeDisk(d, "/dev/sda", geom, installarg.ModeRefuse, sourceHTTP)
		if nextDec.action != actionUpdate {
			t.Fatalf("failAt=%d: next action=%v, want actionUpdate", failAt, nextDec.action)
		}
		if err := updateFromStream(d, "/dev/sda", bytes.NewReader(newImg), func() error { return nil }, &nextDec.judgment); err != nil {
			t.Fatalf("failAt=%d: recovery update failed: %v", failAt, err)
		}
	}

	// Failed checksum must NOT write MBR boot code.
	dBad := newMemDisk(oldImg)
	if err := updateFromStream(dBad, "/dev/sda", bytes.NewReader(newImg), func() error { return errors.New("sha mismatch") }, &j); err == nil {
		t.Fatal("expected checksum error")
	}
	assertDiskSliceEqual(t, "MBR boot code after bad SHA", dBad.data[:bootcode.CodeBytes], oldImg[:bootcode.CodeBytes])
	assertDiskSliceEqual(t, "persistent partition after bad SHA", dBad.data[permOff:permEnd], oldImg[permOff:permEnd])
}

func TestInstallRewritesATornPrimaryFromTheBackupAndKeepsThePartition(t *testing.T) {
	oldImg, layout := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344, rootAFill: 0x11, rootBFill: 0x22, mbrSeed: 0x30})
	newImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x55667788, rootAFill: 0xA1, rootBFill: 0xB2, mbrSeed: 0x60})
	torn := bytes.Clone(oldImg)
	torn[gptdisk.SectorBytes+16] ^= 0xff // corrupt primary header checksum

	disk := newMemDisk(torn)
	stubDiskSeams(t, disk, "/dev/sda")
	capture := captureDefaultSlog(t)
	host, port, seedHits := startRealImageHTTPServer(t, newImg)
	cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: installarg.ValueRefuse}
	if code := runHTTP(cfg); code != 0 {
		t.Fatalf("runHTTP = %d, want 0; logs=%+v", code, capture.snapshot())
	}
	if *seedHits != 0 {
		t.Fatalf("seedHits = %d, want 0", *seedHits)
	}
	// First writes repair the primary header (offset 512) and entries (offset 1024), never backup or perm.
	if len(disk.writes) == 0 || disk.writes[0].offset != gptdisk.SectorBytes {
		t.Fatalf("first write was not primary header at sector 1: %+v", disk.writes[0])
	}
	permOff := layout.Partitions[3].First * gptdisk.SectorBytes
	permEnd := (layout.Partitions[3].Last + 1) * gptdisk.SectorBytes
	assertDiskSliceEqual(t, "persistent partition", disk.data[permOff:permEnd], oldImg[permOff:permEnd])
	assertDiskSliceEqual(t, "backup GPT", disk.data[permEnd:], oldImg[permEnd:])
	// Primary table parses cleanly afterwards.
	if _, err := gptdisk.Parse(disk, uint64(len(disk.data))); err != nil {
		t.Fatalf("Parse primary after repair: %v", err)
	}
	assertDiskSliceEqual(t, "MBR boot code", disk.data[:bootcode.CodeBytes], newImg[:bootcode.CodeBytes])
}

func TestInstallWritesTheWholeImageOverALoneBootPartition(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	lone := gptfixture.WithForeign([]gptfixture.Partition{
		{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(0x99887766, 1), First: 64, Last: 191, Name: "boot"},
	}, 512).Image()
	if len(lone) < len(img) {
		padded := make([]byte, len(img))
		copy(padded, lone)
		lone = padded
	}

	for _, reformat := range []string{installarg.ValueRefuse, installarg.ValueAccept} {
		t.Run("reformat="+reformat, func(t *testing.T) {
			disk := newMemDisk(lone)
			stubDiskSeams(t, disk, newStubDiskPath(t))
			capture := captureDefaultSlog(t)
			host, port, _ := startRealImageHTTPServer(t, img)
			cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: reformat}
			if code := runHTTP(cfg); code != 0 {
				t.Fatalf("runHTTP = %d, want 0; logs=%+v", code, capture.snapshot())
			}
			found := false
			for _, rec := range capture.snapshot() {
				if strings.Contains(rec.msg, "only the boot partition an uninstall left") {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected lone boot console notice, got %+v", capture.snapshot())
			}
		})
	}
}

func TestInstallWritesNothingWhenTheTableCannotBeRead(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})
	for _, reformat := range []string{installarg.ValueRefuse, installarg.ValueAccept, ""} {
		t.Run("reformat="+reformat, func(t *testing.T) {
			disk := newMemDisk(img)
			disk.hasFailRead = true
			disk.failReadAtLBA = 1
			disk.failReadErr = errors.New("input/output error")
			stubDiskSeams(t, disk, "/dev/sda")
			capture := captureDefaultSlog(t)
			host, port, _ := startRealImageHTTPServer(t, img)
			cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: reformat}
			if code := runHTTP(cfg); code != 1 {
				t.Fatalf("runHTTP = %d, want 1", code)
			}
			if len(disk.writes) != 0 {
				t.Fatalf("expected 0 writes on read error, got %d", len(disk.writes))
			}
			found := false
			for _, rec := range capture.snapshot() {
				if strings.Contains(rec.msg, "sector 1") && strings.Contains(rec.msg, "input/output error") && rec.attrs["fix"] != "" {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected read error log with sector/cause/fix, got %+v", capture.snapshot())
			}
		})
	}
}

// TestInstallRefusesToWriteTheWholeImageOverONIE proves AC-12 across every
// ONIE, diagnostic, MSDOS, non-512-byte, unreadable-GPT, and read-error case
// under accept, refuse, and absent answers, and proves a usable Ze run after
// ONIE BIOS updates in place without touching ONIE's sectors.
//
// RFC requirement: ONIE-NOS-INTERFACE-x-2 positive -- an HTTP install under accept, refuse or no answer writes nothing to a disk with a -DIAG partition in its GPT, or to an MBR disk with the 55 AA signature whose record names an ext filesystem labelled -DIAG or a partition that is not ext.
// RFC requirement: ONIE-NOS-INTERFACE-x-4 positive -- an HTTP install under accept, refuse or no answer writes nothing to a disk that names ONIE-BOOT (BIOS, UEFI, MSDOS, both headers bad, zeroed MBR), and an in-place update of a usable Ze run beside ONIE-BOOT under refuse leaves ONIE's partitions byte for byte.
func TestInstallRefusesToWriteTheWholeImageOverONIE(t *testing.T) {
	img, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x11223344})

	onieBIOS := gptfixture.ONIEBIOS(1024).Image()
	onieUEFI := gptfixture.ONIEUEFI(1024).Image()
	loneBoot := gptfixture.Partition{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(0x44444444, 1), First: 2048 + 192, Last: 2048 + 319, Name: "boot"}
	onieBIOSLone := gptfixture.WithForeign(append(gptfixture.ONIEBIOS(0).Partitions, loneBoot), 512).Image()
	onieUEFILone := gptfixture.WithForeign(append(gptfixture.ONIEUEFI(0).Partitions, gptfixture.Partition{
		Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(0x44444444, 1), First: 2048 + 256, Last: 2048 + 383, Name: "boot",
	}), 512).Image()

	// ONIE BIOS/UEFI with unusable Ze run after them.
	onieBIOSWithUnusable := gptfixture.WithForeign(append(gptfixture.ONIEBIOS(0).Partitions,
		gptfixture.Partition{Type: gptfixture.TypeEFISystem, GUID: gptfixture.GokrazyGUID(0x11111111, 1), First: 2048 + 192, Last: 2048 + 319, Name: "boot"},
		gptfixture.Partition{Type: gptfixture.TypeLinuxRootAMD64, GUID: gptfixture.GokrazyGUID(0x11111111, 2), First: 2048 + 320, Last: 2048 + 383, Name: "rootA"},
		gptfixture.Partition{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(0x11111111, 3), First: 2048 + 384, Last: 2048 + 447, Name: "rootB"},
		gptfixture.Partition{Type: gptfixture.TypeLinuxFilesystem, GUID: gptfixture.GokrazyGUID(0x11111111, 4), First: 2048 + 448, Last: 2048 + 511, Name: "perm"},
	), 64).Image()

	diagGPT := gptfixture.WithForeign([]gptfixture.Partition{gptfixture.DiagPartition("ACME-DIAG", 2048, 2111)}, 256).Image()

	onieBothBad := bytes.Clone(onieBIOS)
	onieBothBad[gptdisk.SectorBytes+16] ^= 0xff
	onieBothBad[len(onieBothBad)-gptdisk.SectorBytes+16] ^= 0xff

	onieBIOSZeroMBR := bytes.Clone(onieBIOS)
	clear(onieBIOSZeroMBR[:gptdisk.SectorBytes])
	onieUEFIZeroMBR := bytes.Clone(onieUEFI)
	clear(onieUEFIZeroMBR[:gptdisk.SectorBytes])

	msdosONIE := gptfixture.MSDOSDisk(128, []gptfixture.MSDOSRecord{{Type: 0x83, FirstLBA: 34, Sectors: 64}})
	copy(msdosONIE[34*gptdisk.SectorBytes+1024:], makeExtSuperblock(t, "ONIE-BOOT", true))

	msdosDiag := gptfixture.MSDOSDisk(128, []gptfixture.MSDOSRecord{{Type: 0x83, FirstLBA: 34, Sectors: 64}})
	copy(msdosDiag[34*gptdisk.SectorBytes+1024:], makeExtSuperblock(t, "ACME-DIAG", false))

	msdosFAT := gptfixture.MSDOSDisk(128, []gptfixture.MSDOSRecord{{Type: 0x0c, FirstLBA: 34, Sectors: 64}})

	disk4kEE := make([]byte, 8*4096)
	disk4kEE[446+4] = 0xee
	disk4kSig := make([]byte, 8*4096)
	copy(disk4kSig[4096:], "EFI PART")

	unreadableNoONIE := bytes.Clone(img)
	unreadableNoONIE[gptdisk.SectorBytes+16] ^= 0xff
	unreadableNoONIE[len(unreadableNoONIE)-gptdisk.SectorBytes+16] ^= 0xff

	cases := []struct {
		name        string
		raw         []byte
		sectorBytes uint32
		failLBA     uint64
		hasFail     bool
		wantSub     string
	}{
		{name: "ONIE BIOS", raw: onieBIOS, wantSub: "ONIE-BOOT"},
		{name: "ONIE UEFI", raw: onieUEFI, wantSub: "ONIE-BOOT"},
		{name: "ONIE BIOS with lone boot", raw: onieBIOSLone, wantSub: "ONIE-BOOT"},
		{name: "ONIE UEFI with lone boot", raw: onieUEFILone, wantSub: "ONIE-BOOT"},
		{name: "ONIE BIOS with unusable Ze run", raw: onieBIOSWithUnusable, wantSub: "ONIE-BOOT"},
		{name: "GPT ACME-DIAG", raw: diagGPT, wantSub: "ACME-DIAG"},
		{name: "ONIE BIOS both headers bad", raw: onieBothBad, wantSub: "ONIE-BOOT"},
		{name: "ONIE BIOS zeroed MBR", raw: onieBIOSZeroMBR, wantSub: "ONIE-BOOT"},
		{name: "ONIE UEFI zeroed MBR", raw: onieUEFIZeroMBR, wantSub: "ONIE-BOOT"},
		{name: "MSDOS ext4 ONIE-BOOT", raw: msdosONIE, wantSub: "ONIE-BOOT"},
		{name: "MSDOS ext2 ACME-DIAG", raw: msdosDiag, wantSub: "ACME-DIAG"},
		{name: "MSDOS FAT refused", raw: msdosFAT, wantSub: "record 1"},
		{name: "4k disk with 0xEE", raw: disk4kEE, sectorBytes: 4096, wantSub: "4096-byte sectors"},
		{name: "4k disk with EFI PART", raw: disk4kSig, sectorBytes: 4096, wantSub: "4096-byte sectors"},
		{name: "512 unreadable GPT no ONIE no mark", raw: unreadableNoONIE, wantSub: "cannot read"},
		{name: "ONIE UEFI read error on entry sector", raw: onieUEFI, failLBA: 2, hasFail: true, wantSub: "sector 2"},
	}

	host, port, _ := startRealImageHTTPServer(t, img)
	for _, tc := range cases {
		sec := tc.sectorBytes
		if sec == 0 {
			sec = gptdisk.SectorBytes
		}
		for _, reformat := range []string{installarg.ValueAccept, installarg.ValueRefuse, ""} {
			t.Run(tc.name+"/reformat="+reformat, func(t *testing.T) {
				disk := newMemDisk(tc.raw)
				if tc.hasFail {
					disk.hasFailRead = true
					disk.failReadAtLBA = tc.failLBA
					disk.failReadErr = errors.New("read error")
				}
				stubDiskSeams(t, disk, "/dev/sda")
				openDiskSectorBytes = func(gptdisk.Disk) (uint32, error) { return sec, nil }
				capture := captureDefaultSlog(t)
				cfg := installConfig{Source: sourceHTTP, Server: host, Port: port, Image: "ze.img", Wait: "0", Reformat: reformat}
				if code := runHTTP(cfg); code != 1 {
					t.Fatalf("runHTTP = %d, want 1", code)
				}
				if len(disk.writes) != 0 {
					t.Fatalf("expected 0 writes, got %d", len(disk.writes))
				}
				assertDiskSliceEqual(t, "disk", disk.data, tc.raw)
				found := false
				for _, rec := range capture.snapshot() {
					if strings.Contains(rec.msg, tc.wantSub) {
						found = true
					}
				}
				if !found {
					t.Fatalf("expected %q in logs, got %+v", tc.wantSub, capture.snapshot())
				}
			})
		}
	}

	// Usable Ze run after ONIE BIOS updates in place and leaves ONIE sectors untouched.
	t.Run("usable Ze run after ONIE BIOS updates in place", func(t *testing.T) {
		onieParts := []gptfixture.Partition{
			{
				Type:  gptfixture.TypeGRUBBoot,
				GUID:  [16]byte{0x11, 0x11, 0x11, 0x11, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1},
				First: 2048,
				Last:  2048 + 64 - 1,
				Name:  "GRUB-BOOT",
			},
			{
				Type:  gptfixture.TypeONIEBoot,
				GUID:  [16]byte{0x22, 0x22, 0x22, 0x22, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 2},
				First: 2048 + 64,
				Last:  bootcode.PackerBootStartLBA + 127,
				Name:  "ONIE-BOOT",
			},
		}
		base := gptfixture.WithForeign(onieParts, 1024).Image()
		onieDisk := newMemDisk(base)
		geom := gptdisk.Geometry{DiskBytes: uint64(len(base)), SectorBytes: gptdisk.SectorBytes}
		plan, err := gptdisk.Place(onieDisk, geom, bytes.NewReader(img), uint64(len(img)), gptdisk.ReformatRefuse, gptdisk.BootTypeEFISystem)
		if err != nil {
			t.Fatalf("Place: %v", err)
		}
		if _, err := gptdisk.Perform(&plan, onieDisk, bytes.NewReader(img)); err != nil {
			t.Fatalf("Perform: %v", err)
		}
		beforeUpdate := bytes.Clone(onieDisk.data)

		stubDiskSeams(t, onieDisk, newStubDiskPath(t))
		newImg, _ := buildFixtureImage(t, fixtureImageOpts{host: 0x55667788, rootAFill: 0xF1, rootBFill: 0xF2, mbrSeed: 0x70})
		origKernelLBA := binary.LittleEndian.Uint32(newImg[432:436])
		nhost, nport, _ := startRealImageHTTPServer(t, newImg)
		cfg := installConfig{Source: sourceHTTP, Server: nhost, Port: nport, Image: "ze.img", Wait: "0", Reformat: installarg.ValueRefuse}
		if code := runHTTP(cfg); code != 0 {
			t.Fatalf("runHTTP update beside ONIE = %d, want 0", code)
		}
		// ONIE's two partitions must remain byte for byte identical.
		for _, p := range onieParts {
			start := p.First * gptdisk.SectorBytes
			end := (p.Last + 1) * gptdisk.SectorBytes
			assertDiskSliceEqual(t, p.Name, onieDisk.data[start:end], beforeUpdate[start:end])
		}
		// MBR boot code must be re-targeted by the run shift.
		jAfter, err := gptdisk.Judge(newMemDisk(onieDisk.data), geom)
		if err != nil {
			t.Fatal(err)
		}
		if jAfter.Run.Shift <= 0 {
			t.Fatalf("expected positive run shift beside ONIE, got %d", jAfter.Run.Shift)
		}
		wantKernelLBA := uint32(int64(origKernelLBA) + jAfter.Run.Shift)
		gotKernelLBA := binary.LittleEndian.Uint32(onieDisk.data[432:436])
		if gotKernelLBA != wantKernelLBA {
			t.Fatalf("retargeted kernel LBA = %d, want %d (shift=%d)", gotKernelLBA, wantKernelLBA, jAfter.Run.Shift)
		}
	})
}
