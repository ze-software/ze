//go:build linux

// Design: docs/architecture/container/runtime.md -- container shell mountinfo devpts verification
// Related: shell_linux.go -- hasDevptsMountAt

package container

import "testing"

func TestHasDevptsMountAt(t *testing.T) {
	tests := []struct {
		name      string
		mountinfo string
		want      bool
	}{
		{
			name: "default devpts mount",
			mountinfo: "40 35 0:30 / / rw - overlay overlay rw\n" +
				"42 40 0:32 / /dev/pts rw,nosuid,noexec - devpts devpts rw,mode=620,ptmxmode=666\n",
			want: true,
		},
		{
			name: "tmpfs shadowing devpts refuses tty",
			mountinfo: "42 40 0:32 / /dev/pts rw,nosuid,noexec - devpts devpts rw\n" +
				"43 40 0:33 / /dev/pts rw,nosuid,noexec - tmpfs tmpfs rw,size=1024k\n",
			want: false,
		},
		{
			name:      "missing devpts mount",
			mountinfo: "40 35 0:30 / / rw - overlay overlay rw\n",
			want:      false,
		},
		{
			name:      "other path does not match",
			mountinfo: "42 40 0:32 / /dev/pts2 rw - devpts devpts rw\n",
			want:      false,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasDevptsMountAt(tc.mountinfo, "/dev/pts"); got != tc.want {
				t.Errorf("hasDevptsMountAt() = %v, want %v", got, tc.want)
			}
		})
	}
}
