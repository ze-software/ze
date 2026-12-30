//go:build linux

// Design: docs/research/vpp-deployment-reference.md -- Linux real-kernel proofs of A-15 (start record pidfd surviving exec), A-4 (cgroup read under held pidfd), and A-5 (signal-0 probe).

package vpp

import (
	"bytes"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/crashlog"
	"github.com/ze-software/ze/internal/core/systemdunit"
)

const (
	startRecordExecEnv    = "ZE_TEST_START_RECORD_EXEC"
	startRecordExecSock   = "ZE_TEST_START_RECORD_SOCK"
	startRecordExecRecord = "ZE_TEST_START_RECORD_PATH"
)

// TestHelperStartRecordExec executes a real two-stage binary image replacement
// via syscall.Exec so the parent test can prove SO_PEERPIDFD + pidfd inode
// continuity across execve(2) (A-15), cgroup read under held pidfd (A-4), and
// live signal-0 probing (A-5).
//
// test-asserts-nothing: subprocess helper for TestStartRecordPidfdSurvivesExecAndMatchesPeer.
func TestHelperStartRecordExec(t *testing.T) {
	mode := os.Getenv(startRecordExecEnv)
	if mode == "" {
		return
	}
	sockPath := os.Getenv(startRecordExecSock)
	recordPath := os.Getenv(startRecordExecRecord)

	switch mode {
	case "pre":
		inode, err := currentPidfdInode()
		if err != nil {
			t.Fatalf("currentPidfdInode: %v", err)
		}
		if err := writeStartRecordAtomic(recordPath, StartRecord{
			PID:            os.Getpid(),
			PidfdInode:     inode,
			Version:        PinnedVPPVersion,
			SourceCommit:   PinnedVPPSourceCommit,
			PatchDigest:    PinnedVPPPatchDigest,
			ManifestSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		}); err != nil {
			t.Fatalf("writeStartRecordAtomic: %v", err)
		}
		exe, err := os.Executable()
		if err != nil {
			t.Fatalf("os.Executable: %v", err)
		}
		env := make([]string, 0, len(os.Environ())+1)
		prefix := startRecordExecEnv + "="
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, prefix) {
				continue
			}
			env = append(env, kv)
		}
		env = append(env, prefix+"post")
		if err := crashlog.Exec(exe, []string{exe, "-test.run=^TestHelperStartRecordExec$"}, env); err != nil {
			t.Fatalf("crashlog.Exec: %v", err)
		}
	case "post":
		var lc net.ListenConfig
		ln, err := lc.Listen(t.Context(), "unix", sockPath)
		if err != nil {
			t.Fatalf("listen %s: %v", sockPath, err)
		}
		conn, err := ln.Accept()
		if err != nil {
			_ = ln.Close()
			t.Fatalf("accept: %v", err)
		}
		// Hold the socket open briefly while the parent inspects SO_PEERPIDFD,
		// signal 0, and /proc/<pid>/cgroup.
		buf := make([]byte, 1)
		_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		_, _ = conn.Read(buf)
		_ = conn.Close()
		_ = ln.Close()
		os.Exit(0)
	}
}

// VALIDATES: A-15, A-4, A-5: the pidfs inode captured by currentPidfdInode()
// before syscall.Exec equals SO_PEERPIDFD's pidfs inode after execve(2),
// peer.pid() resolves the PID from the held pidfd, signal 0 succeeds, and
// systemdunit.ReadProcessCgroupUnderPidfd reads /proc/<pid>/cgroup under it.
// PREVENTS: broken D-5 process proof or TOCTOU /proc read across execve(2).
func TestStartRecordPidfdSurvivesExecAndMatchesPeer(t *testing.T) {
	dir := t.TempDir()
	sockPath := filepath.Join(dir, "peer.sock")
	recordPath := filepath.Join(dir, "start-record")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestHelperStartRecordExec$") //nolint:gosec // G204: invokes current test binary helper
	var childOut bytes.Buffer
	cmd.Stdout = &childOut
	cmd.Stderr = &childOut
	cmd.Env = append(os.Environ(),
		startRecordExecEnv+"=pre",
		startRecordExecSock+"="+sockPath,
		startRecordExecRecord+"="+recordPath,
	)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	})

	var uconn *net.UnixConn
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		c, dialErr := net.DialUnix("unix", nil, &net.UnixAddr{Name: sockPath, Net: "unix"})
		if dialErr == nil {
			uconn = c
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if uconn == nil {
		t.Fatalf("timed out connecting to post-exec unix socket %s (child output:\n%s)", sockPath, childOut.String())
	}
	defer func() { _ = uconn.Close() }()

	witness, err := captureProcessWitness(uconn)
	if err != nil {
		t.Fatalf("captureProcessWitness: %v", err)
	}
	defer func() {
		if relErr := witness.release(); relErr != nil {
			t.Error(relErr)
		}
	}()

	rec, err := readStartRecord(recordPath)
	if err != nil {
		t.Fatalf("readStartRecord: %v", err)
	}
	if rec.PidfdInode == 0 || witness.identity.inode != rec.PidfdInode {
		t.Fatalf("pidfd inode after exec = %d, pre-exec start record = %d (A-15 failed)", witness.identity.inode, rec.PidfdInode)
	}
	resolvedPID, err := witness.pid()
	if err != nil {
		t.Fatalf("witness.pid(): %v", err)
	}
	if resolvedPID != cmd.Process.Pid || resolvedPID != rec.PID {
		t.Fatalf("resolvedPID = %d, child PID = %d, rec.PID = %d", resolvedPID, cmd.Process.Pid, rec.PID)
	}
	if err := witness.probeSignal(); err != nil {
		t.Fatalf("witness.probeSignal(): %v", err)
	}
	cg, err := systemdunit.ReadProcessCgroupUnderPidfd(resolvedPID, witness.alive)
	if err != nil {
		t.Fatalf("ReadProcessCgroupUnderPidfd(%s): %v", strconv.Itoa(resolvedPID), err)
	}
	if cg == "" {
		t.Fatal("ReadProcessCgroupUnderPidfd returned empty cgroup path")
	}

	// Tell helper to close cleanly.
	_, _ = uconn.Write([]byte{1})
}
