// Design: docs/contributing/running-commands.md -- fast-lane selection for single-package unit-pkg runs
package testunit

import "testing"

// VALIDATES: singlePackageUnitTestArgv returns true only for unit-pkg go test
// invocations targeting a single non-wildcard package, and false for multi-pkg,
// wildcard (`/...`), or vet-pkg invocations.
// PREVENTS: multi-package or wildcard test runs entering the 1-slot fast lane.
func TestSinglePackageUnitTestArgvSelection(t *testing.T) {
	cases := []struct {
		name  string
		label string
		argv  []string
		want  bool
	}{
		{
			name:  "single package with tags and run filter",
			label: testLabel,
			argv:  []string{"go", "test", "-timeout", "10m", "-tags", "ze_core", "-race", "-run", "TestFoo", "./internal/le/job/"},
			want:  true,
		},
		{
			name:  "two packages",
			label: testLabel,
			argv:  []string{"go", "test", "-race", "./internal/le/job/", "./internal/le/rfc/"},
			want:  false,
		},
		{
			name:  "wildcard subtree",
			label: testLabel,
			argv:  []string{"go", "test", "-race", "./internal/le/..."},
			want:  false,
		},
		{
			name:  "vet label",
			label: vetLabel,
			argv:  []string{"go", "vet", "./internal/le/job/"},
			want:  false,
		},
	}
	for _, tc := range cases {
		if got := singlePackageUnitTestArgv(tc.label, tc.argv); got != tc.want {
			t.Errorf("%s: singlePackageUnitTestArgv = %v, want %v", tc.name, got, tc.want)
		}
	}
}
