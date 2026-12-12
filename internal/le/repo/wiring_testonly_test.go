// Design: docs/architecture/module-tiers.md -- Test-only helpers
// Related: wiring.go -- hasCrossPackageRef

package repo

import (
	"strings"
	"testing"
)

// VALIDATES: a helper reserved by the import tier can be wired by a test
// that selects its export, including through a named import.
// PREVENTS: treating a test-only package as unused, ignoring an unused
// export of that package, or counting a test as a caller of shipped code.
func TestWiringRequiresUseOfTheDeclaredTestHelper(t *testing.T) {
	const helper = "internal/component/command/commandtest/check.go"
	const ordinary = "internal/component/command/reader.go"
	root := tree(t, map[string]string{
		helper: `package commandtest
func Checked() {}
func Mentioned() {}
func Shadowed() {}
func Unimported() {}
func Unused() {}
`,
		ordinary: "package command\nfunc Shipped() {}\n",
		"internal/a/caller_test.go": `package a
import (
	check "example.com/m/internal/component/command/commandtest"
	"example.com/m/internal/component/command"
)
func TestCaller() {
	check.Checked()
	// check.Mentioned()
	check := struct{ Shadowed func() }{Shadowed: func() {}}
	check.Shadowed()
	command.Shipped()
}
`,
		"internal/b/unrelated_test.go": `package b
import check "example.com/m/internal/other"
func TestOther() { check.Unimported() }
`,
	})
	got := messages(t, root, []string{helper, ordinary})
	want := []string{"Mentioned", "Shadowed", "Unimported", "Unused", "Shipped"}
	if len(got) != len(want) {
		t.Fatalf("findings %q, want only %q", got, want)
	}
	joined := strings.Join(got, "\n")
	for _, name := range want {
		if !strings.Contains(joined, "symbol "+name+" ") {
			t.Errorf("findings %q omit %s", got, name)
		}
	}
}
