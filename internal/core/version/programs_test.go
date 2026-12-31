package version

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
)

// restorePrograms gives the test an empty registry and puts the old one back.
func restorePrograms(t *testing.T) {
	t.Helper()
	programsMu.Lock()
	saved := programs
	programs = map[string]func() string{}
	programsMu.Unlock()
	t.Cleanup(func() {
		programsMu.Lock()
		programs = saved
		programsMu.Unlock()
	})
}

// VALIDATES: a registered program is in the build details, as data and as a
// line aligned with the others, and a build with none says nothing about any.
// PREVENTS: `ze version --extended` staying silent about a missing program.
func TestExtendedNamesTheRegisteredPrograms(t *testing.T) {
	restorePrograms(t)
	raw, err := json.Marshal(BuildIdentity())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "programs") {
		t.Errorf("no program is registered, and the details name some: %s", raw)
	}

	RegisterProgram("zz", func() string { return "none" })
	RegisterProgram("aa", func() string { return "1.2" })
	if got := BuildIdentity().Programs; !maps.Equal(got, map[string]string{"aa": "1.2", "zz": "none"}) {
		t.Errorf("Programs = %v", got)
	}
	if want := "\n  aa:       1.2\n  zz:       none"; !strings.Contains(Extended(), want) {
		t.Errorf("the details lack %q:\n%s", want, Extended())
	}
	if strings.Contains(Short(), "1.2") {
		t.Errorf("the release line names a program: %s", Short())
	}
}

// VALIDATES: a second registration of one name panics as a Ze defect.
func TestRegisterProgramRefusesADuplicate(t *testing.T) {
	restorePrograms(t)
	RegisterProgram("aa", func() string { return "1.2" })
	defer func() {
		if recover() == nil {
			t.Error("a duplicate registration was accepted")
		}
	}()
	RegisterProgram("aa", func() string { return "1.3" })
}
