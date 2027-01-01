//go:build linux || darwin

// Design: docs/architecture/vpp-direct-start.md -- a start lock that this user may not write.
package vpp

import (
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// VALIDATES: a start lock that belongs to another user, as after a start of VPP by hand with
// sudo, is refused with the command that gives it to the user of this process. Where the file
// is not there, the run folder is what this user may not write. A folder above the run folder
// is never given away, and another failure keeps the command that shows the files.
// PREVENTS: a fix that repairs nothing, and the advice to delete a lock that a VPP holds.
func TestStartLockOfAnotherUserNamesItsFix(t *testing.T) {
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	group, err := user.LookupGroupId(account.Gid)
	if err != nil {
		t.Fatal(err)
	}
	give := "sudo chown " + account.Username + ":" + group.Name + " "
	for name, tc := range map[string]struct {
		made  bool // The lock file is there.
		cause func(lock string) error
		want  func(lock string) string
	}{
		"the file": {made: true,
			cause: func(lock string) error { return &os.PathError{Op: "open", Path: lock, Err: syscall.EACCES} },
			want:  func(lock string) string { return give + lock }},
		"the run folder": {
			cause: func(lock string) error { return &os.PathError{Op: "open", Path: lock, Err: syscall.EACCES} },
			want:  func(lock string) string { return give + filepath.Dir(lock) }},
		"a folder above it": {
			cause: func(lock string) error {
				return &os.PathError{Op: "mkdir", Path: filepath.Dir(lock), Err: syscall.EACCES}
			},
			want: func(lock string) string { return "sudo ls -la " + filepath.Dir(lock) }},
		"a full disk": {
			cause: func(lock string) error { return &os.PathError{Op: "open", Path: lock, Err: syscall.ENOSPC} },
			want:  func(lock string) string { return "sudo ls -la " + filepath.Dir(lock) }},
	} {
		t.Run(name, func(t *testing.T) {
			record := filepath.Join(t.TempDir(), vppStartRecordFile)
			lock := startLockBeside(record)
			if tc.made {
				if err := os.WriteFile(lock, nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			refusal := startVPPCommand{startRecordPath: record, stderr: io.Discard}.lockRefusal(tc.cause(lock))
			if want := tc.want(lock); refusal.Fix != want {
				t.Errorf("the fix is\n%s\nwant\n%s", refusal.Fix, want)
			}
		})
	}
}

// VALIDATES: a start lock that this user may only read gives the refusal above through the
// start command itself.
func TestStartCommandMayNotWriteTheLock(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes every file")
	}
	record := filepath.Join(t.TempDir(), vppStartRecordFile)
	lock := startLockBeside(record)
	if err := os.WriteFile(lock, nil, 0o400); err != nil {
		t.Fatal(err)
	}
	command := startVPPCommand{confPath: writeTestStartupConf(t, "", "acl_plugin.so"), startRecordPath: record, stderr: io.Discard}
	refusal := refusalOf(t, command.run())
	if !strings.HasPrefix(refusal.Fix, "sudo chown ") || !strings.HasSuffix(refusal.Fix, " "+lock) {
		t.Errorf("the fix is %q, want that it gives %s to this user", refusal.Fix, lock)
	}
}
