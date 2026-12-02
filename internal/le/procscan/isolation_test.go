// Design: docs/contributing/running-commands.md -- "When the disk is full", host-vs-guest process scope

package procscan

import (
	"errors"
	"io/fs"
	"testing"
	"time"
)

type fakeFileInfo struct{}

func (fakeFileInfo) Name() string       { return "" }
func (fakeFileInfo) Size() int64        { return 0 }
func (fakeFileInfo) Mode() fs.FileMode  { return 0 }
func (fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (fakeFileInfo) IsDir() bool        { return false }
func (fakeFileInfo) Sys() any           { return nil }

// VALIDATES: HarnessOf classifies Claude, Codex, and Antigravity (antigravity,
// agy, antigravity-cli) from comm, argv[0], path arguments, and runtime
// wrappers, while refusing unrelated commands such as `ssh claude`.
// PREVENTS: store trim or session cleanup ignoring Codex or Antigravity
// sessions, or misclassifying an SSH tunnel to host `claude` as a Claude CLI.
func TestHarnessOfClassifiesSupportedHarnessesAndRejectsUnrelatedCommands(t *testing.T) {
	for _, row := range []struct {
		name string
		comm string
		argv []string
		want Harness
	}{
		{"claude binary", "claude", []string{"/Users/u/.local/bin/claude", "--resume"}, HarnessClaude},
		{"claude via node path", "node", []string{"node", "/opt/lib/claude/cli.js"}, HarnessClaude},
		{"codex binary", "codex", []string{"codex", "agents"}, HarnessCodex},
		{"codex full path", "/Users/u/.codex/bin/codex", []string{"/Users/u/.codex/bin/codex", "app-server"}, HarnessCodex},
		{"codex via env", "env", []string{"env", "codex"}, HarnessCodex},
		{"codex via env with assignment and unset", "env", []string{"env", "-u", "FOO", "BAR=1", "/opt/homebrew/bin/codex"}, HarnessCodex},
		{"antigravity cask binary", "antigravity", []string{"/opt/homebrew/Caskroom/antigravity-cli/1.5.18/antigravity"}, HarnessAntigravity},
		{"agy binary", "agy", []string{"/opt/homebrew/bin/agy"}, HarnessAntigravity},
		{"antigravity-cli binary", "antigravity-cli", []string{"antigravity-cli"}, HarnessAntigravity},
		{"ssh to claude host is not a harness", "ssh", []string{"/usr/bin/ssh", "-N", "-T", "claude"}, HarnessNone},
		{"cat reading antigravity transcript is not a harness", "cat", []string{"cat", "/Users/u/.gemini/antigravity-cli/brain/id/transcript.jsonl"}, HarnessNone},
		{"shell mentioning claude path is not a harness", "sh", []string{"sh", "-c", "ls /Users/u/.claude/projects"}, HarnessNone},
		{"plain shell", "sh", []string{"sh", "-c", "echo hi"}, HarnessNone},
		{"go test", "go", []string{"go", "test", "./..."}, HarnessNone},
	} {
		t.Run(row.name, func(t *testing.T) {
			if got := HarnessOf(row.comm, row.argv); got != row.want {
				t.Errorf("HarnessOf(%q, %q) = %s, want %s", row.comm, row.argv, got, row.want)
			}
		})
	}
}

// VALIDATES: parsePS populates Process.Harness for Claude, Codex, and
// Antigravity processes while leaving non-harness processes as HarnessNone.
// PREVENTS: macOS/BSD process scans losing Codex or Antigravity harness flags.
func TestParsePSDetectsClaudeCodexAndAntigravity(t *testing.T) {
	output := "  101 Ss   Mon Oct 19 10:00:00 2026     01:00 claude claude --resume\n" +
		"  102 S    Mon Oct 19 10:00:00 2026     02:00 codex codex agents\n" +
		"  103 S    Mon Oct 19 10:00:00 2026     03:00 /opt/homebrew/Ca /opt/homebrew/Caskroom/antigravity-cli/1.5.18/antigravity\n" +
		"  104 S    Mon Oct 19 10:00:00 2026     04:00 ssh /usr/bin/ssh -N claude\n"
	processes := parsePS(output)
	if len(processes) != 4 {
		t.Fatalf("parsePS kept %d processes, want 4: %+v", len(processes), processes)
	}
	want := []Harness{HarnessClaude, HarnessCodex, HarnessAntigravity, HarnessNone}
	for index, expected := range want {
		if processes[index].Harness != expected {
			t.Errorf("process[%d] (pid %d) Harness = %s, want %s", index, processes[index].PID, processes[index].Harness, expected)
		}
	}
}

// VALIDATES: checkoutProcessScope identifies native hosts (macOS without /proc
// and Linux on local ext4), isolated QEMU guests (ZE_QEMU, host job stand-in,
// 9p, virtiofs) and containers (/.dockerenv, /run/.containerenv, container
// env), and fails closed with ProcessScopeUnknown when mount or marker probes
// cannot read host state.
// PREVENTS: a QEMU guest or container judging host processes absent, or a host
// without a running Claude CLI skipping liveness trims.
func TestCheckoutProcessScopeClassifiesHostIsolatedAndUnknown(t *testing.T) {
	hostMountInfo := []byte("22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n" +
		"45 22 0:30 / /home/dev/Code rw,relatime - ext4 /dev/sdb1 rw\n")
	guest9PMountInfo := []byte("22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n" +
		"45 22 0:30 / /workspace rw,relatime - 9p workspace rw,trans=virtio\n")
	virtioFSMountInfo := []byte("22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n" +
		"45 22 0:30 / /Users/dev rw,relatime - virtiofs mount0 rw\n")
	nestedMountInfo := []byte("22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n" +
		"45 22 0:30 / /Users/dev\\040work rw,relatime - 9p share rw\n")
	stackedMountInfo := []byte("22 1 8:1 / / rw,relatime - ext4 /dev/sda1 rw\n" +
		"44 22 0:29 / /workspace rw,relatime - tmpfs tmpfs rw\n" +
		"45 44 0:30 / /workspace rw,relatime - 9p workspace rw,trans=virtio\n")

	baseOps := func() scopeOps {
		return scopeOps{
			getenv:       func(string) string { return "" },
			stat:         func(string) (fs.FileInfo, error) { return nil, fs.ErrNotExist },
			readFile:     func(string) ([]byte, error) { return nil, fs.ErrNotExist },
			evalSymlinks: func(p string) (string, error) { return p, nil },
			abs:          func(p string) (string, error) { return p, nil },
		}
	}

	for _, row := range []struct {
		name  string
		root  string
		setup func(*scopeOps)
		want  ProcessScope
	}{
		{
			name: "macOS host without /proc",
			root: "/Users/dev/Code/ze",
			setup: func(*scopeOps) {
				// stat returns ErrNotExist for markers and /proc.
			},
			want: ProcessScopeHost,
		},
		{
			name: "Linux host with ext4 mount",
			root: "/home/dev/Code/ze",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == procRoot {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
				ops.readFile = func(path string) ([]byte, error) {
					if path == procMountInfoPath {
						return hostMountInfo, nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeHost,
		},
		{
			name: "QEMU guest via ZE_QEMU",
			root: "/workspace",
			setup: func(ops *scopeOps) {
				ops.getenv = func(k string) string {
					if k == qemuEnvVar {
						return "1"
					}
					return ""
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "QEMU guest via host job stand-in",
			root: "/workspace",
			setup: func(ops *scopeOps) {
				ops.getenv = func(k string) string {
					if k == qemuJobParentEnvVar {
						return "/tmp/ze-host-job"
					}
					return ""
				}
				ops.readFile = func(path string) ([]byte, error) {
					if path == "/tmp/ze-host-job" {
						return []byte("LABEL=qemu-held-by-host\n"), nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "Docker container via /.dockerenv",
			root: "/workspace",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == dockerEnvPath {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "Podman container via /run/.containerenv",
			root: "/workspace",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == podmanEnvPath {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "Container via container env",
			root: "/workspace",
			setup: func(ops *scopeOps) {
				ops.getenv = func(k string) string {
					if k == containerEnvVar {
						return "podman"
					}
					return ""
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "QEMU guest via 9p mountinfo",
			root: "/workspace/sub",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == procRoot {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
				ops.readFile = func(path string) ([]byte, error) {
					if path == procMountInfoPath {
						return guest9PMountInfo, nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "Colima guest via virtiofs mountinfo",
			root: "/Users/dev/Code/ze",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == procRoot {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
				ops.readFile = func(path string) ([]byte, error) {
					if path == procMountInfoPath {
						return virtioFSMountInfo, nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "Escaped space in 9p mount path",
			root: "/Users/dev work/ze",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == procRoot {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
				ops.readFile = func(path string) ([]byte, error) {
					if path == procMountInfoPath {
						return nestedMountInfo, nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "Unreadable mountinfo fails closed",
			root: "/home/dev/Code/ze",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == procRoot {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
				ops.readFile = func(string) ([]byte, error) {
					return nil, errors.New("permission denied")
				}
			},
			want: ProcessScopeUnknown,
		},
		{
			name: "Empty mountinfo fails closed",
			root: "/home/dev/Code/ze",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == procRoot {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
				ops.readFile = func(string) ([]byte, error) {
					return []byte(""), nil
				}
			},
			want: ProcessScopeUnknown,
		},
		{
			name: "Stacked 9p over tmpfs at same mount point is isolated",
			root: "/workspace",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == procRoot {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
				ops.readFile = func(path string) ([]byte, error) {
					if path == procMountInfoPath {
						return stackedMountInfo, nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeIsolated,
		},
		{
			name: "Relative checkout path resolves to absolute before mountinfo lookup",
			root: ".",
			setup: func(ops *scopeOps) {
				ops.abs = func(string) (string, error) { return "/home/dev/Code/ze", nil }
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == procRoot {
						return fakeFileInfo{}, nil
					}
					return nil, fs.ErrNotExist
				}
				ops.readFile = func(path string) ([]byte, error) {
					if path == procMountInfoPath {
						return hostMountInfo, nil
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeHost,
		},
		{
			name: "Unreadable container marker fails closed",
			root: "/home/dev/Code/ze",
			setup: func(ops *scopeOps) {
				ops.stat = func(path string) (fs.FileInfo, error) {
					if path == dockerEnvPath {
						return nil, fs.ErrPermission
					}
					return nil, fs.ErrNotExist
				}
			},
			want: ProcessScopeUnknown,
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			ops := baseOps()
			row.setup(&ops)
			got := checkoutProcessScope(row.root, ops)
			if got.Scope != row.want {
				t.Errorf("scope = %s (reason %q), want %s", got.Scope, got.Reason, row.want)
			}
			if row.want != ProcessScopeHost && got.Reason == "" {
				t.Errorf("non-host scope %s returned empty reason", got.Scope)
			}
		})
	}
}
