//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- root pre-step config read tests
package loader

import (
	"errors"
	"os/user"
	"slices"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/internal/component/config/storage"
)

func TestReadStoredActiveConfigAsRootDropsToZeAndRestores(t *testing.T) {
	t.Parallel()

	var events []string
	euid := 0
	egid := 0
	groups := []int{0}
	calls := 0

	h := serviceReadHooks{
		geteuid: func() int { return euid },
		lookupUser: func(name string) (*user.User, error) {
			if name != "ze" {
				t.Fatalf("unexpected lookup user %q", name)
			}
			return &user.User{Uid: "994", Gid: "994"}, nil
		},
		statDatabase: func(storeDir string) (uint32, int, int, error) {
			return unix.S_IFDIR | 0o700, 994, 994, nil
		},
		getgroups: func() ([]int, error) { return slices.Clone(groups), nil },
		setgroups: func(g []int) error {
			groups = slices.Clone(g)
			if len(g) == 1 && g[0] == 994 {
				events = append(events, "setgroups:ze")
			} else {
				events = append(events, "setgroups:root")
			}
			return nil
		},
		setegid: func(g int) error {
			egid = g
			if g == 994 {
				events = append(events, "setegid:ze")
			} else {
				events = append(events, "setegid:root")
			}
			return nil
		},
		seteuid: func(u int) error {
			euid = u
			if u == 994 {
				events = append(events, "seteuid:ze")
			} else {
				events = append(events, "seteuid:root")
			}
			return nil
		},
		readDirect: func(storeDir string) ([]byte, string, error) {
			calls++
			if calls == 1 {
				if euid != 0 {
					t.Fatalf("first read euid = %d, want 0", euid)
				}
				return nil, "", storage.ErrPermissions
			}
			if euid != 994 || egid != 994 {
				t.Fatalf("dropped read creds = %d:%d, want 994:994", euid, egid)
			}
			events = append(events, "read:ze")
			return []byte("system {}\n"), "ze.conf", nil
		},
	}

	data, name, err := readStoredActiveConfigWithHooks("/etc/ze", h)
	if err != nil {
		t.Fatalf("readStoredActiveConfigWithHooks failed: %v", err)
	}
	if string(data) != "system {}\n" || name != "ze.conf" {
		t.Fatalf("got (%q, %q), want (system {}\\n, ze.conf)", data, name)
	}
	if euid != 0 || egid != 0 {
		t.Fatalf("restored creds = %d:%d, want 0:0", euid, egid)
	}
	wantEvents := []string{
		"setgroups:ze",
		"setegid:ze",
		"seteuid:ze",
		"read:ze",
		"seteuid:root",
		"setegid:root",
		"setgroups:root",
	}
	if !slices.Equal(events, wantEvents) {
		t.Fatalf("credential sequence = %v, want %v", events, wantEvents)
	}
}

func TestReadStoredActiveConfigRefusesForeignOwnerOrLooseMode(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		mode  uint32
		dbUID int
		dbGID int
	}{
		{name: "unrelated_uid", mode: unix.S_IFDIR | 0o700, dbUID: 1500, dbGID: 994},
		{name: "unrelated_gid", mode: unix.S_IFDIR | 0o700, dbUID: 994, dbGID: 1500},
		{name: "loose_mode", mode: unix.S_IFDIR | 0o755, dbUID: 994, dbGID: 994},
		{name: "non_directory", mode: unix.S_IFREG | 0o700, dbUID: 994, dbGID: 994},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dropped := false
			h := serviceReadHooks{
				geteuid: func() int { return 0 },
				lookupUser: func(string) (*user.User, error) {
					return &user.User{Uid: "994", Gid: "994"}, nil
				},
				statDatabase: func(string) (uint32, int, int, error) {
					return tc.mode, tc.dbUID, tc.dbGID, nil
				},
				getgroups: func() ([]int, error) { return []int{0}, nil },
				setgroups: func([]int) error { dropped = true; return nil },
				setegid:   func(int) error { dropped = true; return nil },
				seteuid:   func(int) error { dropped = true; return nil },
				readDirect: func(string) ([]byte, string, error) {
					return nil, "", storage.ErrPermissions
				},
			}
			_, _, err := readStoredActiveConfigWithHooks("/etc/ze", h)
			if !errors.Is(err, storage.ErrPermissions) {
				t.Fatalf("err = %v, want ErrPermissions", err)
			}
			if dropped {
				t.Fatal("must not drop credentials when database owner or mode does not match ze 0700")
			}
		})
	}
}
