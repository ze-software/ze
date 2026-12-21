// Design: docs/architecture/testing/qemu-integration.md -- appliance seed import proof
package testqemu

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/zefs"
)

const installImportMark = "gokrazy: imported seed into live store"

func installSeedCertificate(seed string) (certificate []byte, resultErr error) {
	store, err := storage.OpenBlob(seed, false)
	if err != nil {
		return nil, err
	}
	defer func() { resultErr = errors.Join(resultErr, store.Close()) }()
	data, err := store.ReadKey(zefs.KeyWebCert.Pattern)
	if err != nil {
		return nil, fmt.Errorf("read appliance seed certificate: %w", err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("appliance seed has no PEM certificate")
	}
	if block.Type != "CERTIFICATE" {
		return nil, errors.New("appliance seed web material is not a certificate")
	}
	return block.Bytes, nil
}

func installSeedTLS(ctx context.Context, port int, certificate []byte) (resultErr error) {
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dialer := tls.Dialer{Config: &tls.Config{
		// #nosec G402 -- the exact expected certificate is checked below.
		InsecureSkipVerify: true,
		MinVersion:         tls.VersionTLS12,
	}}
	connection, err := dialer.DialContext(deadline, "tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("seeded web listener: %w", err)
	}
	defer func() { resultErr = errors.Join(resultErr, connection.Close()) }()
	tlsConnection, ok := connection.(*tls.Conn)
	if !ok {
		return fmt.Errorf("seeded web listener: dialer returned %T, want *tls.Conn", connection)
	}
	peer := tlsConnection.ConnectionState().PeerCertificates
	if len(peer) == 0 {
		return errors.New("seeded web listener sent no certificate")
	}
	if !bytes.Equal(peer[0].Raw, certificate) {
		return errors.New("web listener certificate differs from the seed")
	}
	return nil
}

// installPerm copies the fourth GPT partition while the target VM is stopped.
// The caller MUST finish all edits before starting QEMU on the disk again.
func installPerm(disk, target string) (offset, size int64, resultErr error) {
	entries, err := installGPTEntries(disk)
	if err != nil {
		return 0, 0, err
	}
	if len(entries) < 4 {
		return 0, 0, errors.New("installed disk has no /perm partition")
	}
	entry := entries[3]
	// #nosec G304 -- disk is the installer-owned target image.
	input, err := os.Open(disk)
	if err != nil {
		return 0, 0, err
	}
	defer func() { resultErr = errors.Join(resultErr, input.Close()) }()
	info, err := input.Stat()
	if err != nil {
		return 0, 0, err
	}
	sectors := uint64(info.Size() / 512)
	if entry.Last < entry.First {
		return 0, 0, errors.New("invalid /perm partition bounds")
	}
	if entry.Last >= sectors {
		return 0, 0, errors.New("/perm partition exceeds disk image")
	}
	offset, size = int64(entry.First)*512, int64(entry.Last-entry.First+1)*512
	// #nosec G304 -- target is constructed beneath the installer-owned work directory.
	output, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, 0, err
	}
	defer func() { resultErr = errors.Join(resultErr, output.Close()) }()
	_, err = io.CopyN(output, io.NewSectionReader(input, offset, size), size)
	return offset, size, err
}

func (installer *Installer) storageE2fsTool(name string) (string, error) {
	tool, err := installer.ops.Look(name)
	if err == nil {
		return tool, nil
	}
	for _, dir := range installer.brewKegDirs("e2fsprogs", "sbin") {
		candidate := filepath.Join(dir, name)
		info, statErr := installer.ops.FS.Stat(candidate)
		if statErr != nil {
			continue
		}
		if info.Mode().IsRegular() {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("appliance storage proof requires %s (install e2fsprogs)", name)
}

func (installer *Installer) storageDebugFS(ctx context.Context, perm, command string, writable bool) error {
	tool, err := installer.storageE2fsTool("debugfs")
	if err != nil {
		return err
	}
	args := []string{"-R", command, perm}
	if writable {
		args = append([]string{"-w"}, args...)
	}
	result, err := installer.run(ctx, commandSpec{Name: tool, Args: args, Env: installer.ops.Environ()})
	if err != nil {
		return err
	}
	if result.Code != 0 {
		return fmt.Errorf("debugfs %s: %s%s", command, result.Stdout, result.Stderr)
	}
	return nil
}

// replayPermJournal replays committed ext4 journal transactions into the /perm
// image copy before debugfs reads it. bootTargetSSHWithCheck stops QEMU via
// SIGINT without unmounting /perm, so committed fsync metadata sits in the
// ext4 journal un-checkpointed and debugfs does not replay the journal;
// -E journal_only replays only committed journal transactions and performs no
// repairs.
func (installer *Installer) replayPermJournal(ctx context.Context, perm string) error {
	tool, err := installer.storageE2fsTool("e2fsck")
	if err != nil {
		return err
	}
	result, err := installer.run(ctx, commandSpec{
		Name: tool,
		Args: []string{"-E", "journal_only", "-y", perm},
		Env:  installer.ops.Environ(),
	})
	if err != nil {
		return err
	}
	switch result.Code {
	case 0, 1:
		return nil
	default:
		return fmt.Errorf("e2fsck -E journal_only -y %s (exit %d): %s%s", perm, result.Code, result.Stdout, result.Stderr)
	}
}

// seedInterruptedImport places an unfinished staging tree beside the real seed.
// It exercises boot recovery through gokrazyAutoInit without a test-only daemon
// switch. Core storage tests cover interruption after live-tree publication.
func (installer *Installer) seedInterruptedImport(ctx context.Context, work, disk string) (resultErr error) {
	perm := filepath.Join(work, "import-perm.img")
	offset, size, err := installPerm(disk, perm)
	if err != nil {
		return err
	}
	partial := filepath.Join(work, "partial-frame")
	if err := os.WriteFile(partial, []byte("unfinished frame"), 0o600); err != nil {
		return err
	}
	for _, command := range []string{
		"mkdir /ze/database.import-tmp-interrupted",
		// debugfs mkdir defaults to 0755, while storage.makeStage creates 0700
		// stages and storage.removeStaleStages enforces 0700 via secureNode.
		"set_inode_field /ze/database.import-tmp-interrupted mode 040700",
		fmt.Sprintf("write %q /ze/database.import-tmp-interrupted/partial", partial),
	} {
		if err := installer.storageDebugFS(ctx, perm, command, true); err != nil {
			return err
		}
	}
	// debugfs can exit successfully after a failed command. Read the fixture
	// back before using it as evidence of an interrupted import.
	probe := filepath.Join(work, "partial-readback")
	if err := installer.storageDebugFS(ctx, perm, fmt.Sprintf("dump /ze/database.import-tmp-interrupted/partial %q", probe), false); err != nil {
		return err
	}
	// #nosec G304 -- probe is a path this run made under its work directory.
	data, err := os.ReadFile(probe)
	if err != nil {
		return err
	}
	if string(data) != "unfinished frame" {
		return errors.New("debugfs did not write the interrupted import fixture")
	}
	// #nosec G304 -- perm is the /perm extraction this run made under its work directory.
	input, err := os.Open(perm)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, input.Close()) }()
	// #nosec G304 -- disk is the installer-owned target image.
	output, err := os.OpenFile(disk, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, output.Close()) }()
	if _, err := output.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.CopyN(output, input, size); err != nil {
		return err
	}
	return output.Sync()
}

// assertImportedSeed runs only after bootTargetSSHWithCheck has stopped the VM. It checks
// on-disk results independently of the success log and SSH authentication.
func (installer *Installer) assertImportedSeed(ctx context.Context, work, disk, seed, serialPath string) (resultErr error) {
	// #nosec G304 -- serialPath is the serial log this run wrote under its work directory.
	serial, err := os.ReadFile(serialPath)
	if err != nil {
		return err
	}
	if !bytes.Contains(serial, []byte(installImportMark)) {
		return errors.New("first boot did not log the explicit seed import")
	}
	perm := filepath.Join(work, "import-perm.img")
	if _, _, err := installPerm(disk, perm); err != nil {
		return err
	}
	if err := installer.replayPermJournal(ctx, perm); err != nil {
		return err
	}
	extracted := filepath.Join(work, "import-result")
	if err := os.Mkdir(extracted, 0o700); err != nil {
		return err
	}
	if err := installer.storageDebugFS(ctx, perm, fmt.Sprintf("rdump /ze %q", extracted), false); err != nil {
		return err
	}
	root := filepath.Join(extracted, "ze")
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	retired := false
	for _, entry := range entries {
		if entry.Name() == "database.zefs" {
			return errors.New("first boot left the live seed beside the tree")
		}
		if strings.HasPrefix(entry.Name(), "database.zefs.replaced-") {
			retired = entry.Type().IsRegular()
		}
	}
	if !retired {
		return errors.New("first boot did not retain a retired seed")
	}
	source, err := storage.OpenBlob(seed, false)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, source.Close()) }()
	keys, err := source.ListKeys("")
	if err != nil {
		return err
	}
	for _, key := range keys {
		want, err := source.ReadKey(key)
		if err != nil {
			return err
		}
		// #nosec G304 -- root is the /perm extraction this run made under its work directory; key comes from the seed.
		frame, err := os.ReadFile(filepath.Join(root, "database", filepath.FromSlash(key)))
		if err != nil {
			return fmt.Errorf("imported key %s: %w", key, err)
		}
		got, _, next, err := zefs.DecodeNetcapstringRef(frame, 0)
		if err != nil {
			return fmt.Errorf("imported key %s: %w", key, err)
		}
		if next != len(frame) {
			return fmt.Errorf("imported key %s has trailing frame data", key)
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("imported key %s differs from seed", key)
		}
	}
	return nil
}

func (installer *Installer) writePermTestFile(ctx context.Context, work, disk, relPath, content string) (resultErr error) {
	perm := filepath.Join(work, "perm-edit.img")
	offset, size, err := installPerm(disk, perm)
	if err != nil {
		return err
	}
	if err := installer.replayPermJournal(ctx, perm); err != nil {
		return err
	}
	src := filepath.Join(work, "perm-test-src")
	if err := os.WriteFile(src, []byte(content), 0o600); err != nil {
		return err
	}
	var tb textbuf.Buffer
	_ = installer.storageDebugFS(ctx, perm, tb.Str("rm ").Str(relPath).String(), true)
	tb.Reset()
	if err := installer.storageDebugFS(ctx, perm, tb.Str("write ").Str(strconv.Quote(src)).Byte(' ').Str(relPath).String(), true); err != nil {
		return err
	}
	probe := filepath.Join(work, "perm-test-readback")
	tb.Reset()
	if err := installer.storageDebugFS(ctx, perm, tb.Str("dump ").Str(relPath).Byte(' ').Str(strconv.Quote(probe)).String(), false); err != nil {
		return err
	}
	// #nosec G304 -- probe is written beneath the installer-owned work directory.
	got, err := os.ReadFile(probe)
	if err != nil {
		return err
	}
	if string(got) != content {
		return errors.New("debugfs did not persist sentinel file")
	}
	// #nosec G304 -- perm is written beneath the installer-owned work directory.
	input, err := os.Open(perm)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, input.Close()) }()
	// #nosec G304 -- disk is the installer-owned target image.
	output, err := os.OpenFile(disk, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, output.Close()) }()
	if _, err := output.Seek(offset, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.CopyN(output, input, size); err != nil {
		return err
	}
	return output.Sync()
}

func (installer *Installer) assertPermTestFile(ctx context.Context, work, disk, relPath, want string) error {
	perm := filepath.Join(work, "perm-check.img")
	if _, _, err := installPerm(disk, perm); err != nil {
		return err
	}
	if err := installer.replayPermJournal(ctx, perm); err != nil {
		return err
	}
	probe := filepath.Join(work, "perm-check-readback")
	var tb textbuf.Buffer
	if err := installer.storageDebugFS(ctx, perm, tb.Str("dump ").Str(relPath).Byte(' ').Str(strconv.Quote(probe)).String(), false); err != nil {
		return err
	}
	// #nosec G304 -- probe is written beneath the installer-owned work directory.
	got, err := os.ReadFile(probe)
	if err != nil {
		return err
	}
	if string(got) != want {
		return fmt.Errorf("sentinel %s = %q, want %q", relPath, string(got), want)
	}
	return nil
}

func snapshotGPTAndPerm(disk string) (primary, backup []byte, permSHA string, resultErr error) {
	entries, err := installGPTEntries(disk)
	if err != nil {
		return nil, nil, "", err
	}
	if len(entries) < 4 {
		return nil, nil, "", errors.New("disk has fewer than 4 GPT entries")
	}
	// #nosec G304 -- disk is the installer-owned target image.
	f, err := os.Open(disk)
	if err != nil {
		return nil, nil, "", err
	}
	defer func() { resultErr = errors.Join(resultErr, f.Close()) }()
	info, err := f.Stat()
	if err != nil {
		return nil, nil, "", err
	}
	primary = make([]byte, 33*512)
	if _, err := f.ReadAt(primary, 512); err != nil {
		return nil, nil, "", err
	}
	backupLen := int64(33 * 512)
	backup = make([]byte, backupLen)
	if _, err := f.ReadAt(backup, info.Size()-backupLen); err != nil {
		return nil, nil, "", err
	}
	entry := entries[3]
	permOff := int64(entry.First) * 512 //nolint:gosec // disk image offset
	permSize := int64(entry.Last-entry.First+1) * 512
	h := sha256.New()
	if _, err := io.CopyN(h, io.NewSectionReader(f, permOff, permSize), permSize); err != nil {
		return nil, nil, "", err
	}
	return primary, backup, textbuf.StringHex(h.Sum(nil)), nil
}

func flipByteAt(path string, off int64) (resultErr error) {
	// #nosec G304 -- path is the installer-owned target image.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, f.Close()) }()
	var b [1]byte
	if _, err := f.ReadAt(b[:], off); err != nil {
		return err
	}
	b[0] ^= 0xff
	if _, err := f.WriteAt(b[:], off); err != nil {
		return err
	}
	return f.Sync()
}

func zeroRangeAt(path string, off, length int64) (resultErr error) {
	// #nosec G304 -- path is the installer-owned target image.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, f.Close()) }()
	if _, err := f.WriteAt(make([]byte, length), off); err != nil {
		return err
	}
	return f.Sync()
}
