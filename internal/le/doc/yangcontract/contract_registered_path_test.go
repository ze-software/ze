// Design: docs/architecture/api/commands.md -- local commands registered from source, read by the command contract

package docyangcontract

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestARegisteredPathConstantDeclaredInTheFileIsRead: a registration whose
// path is a string constant the same file declares, in a const block or alone,
// or a literal concatenation, is read under the constant's value.
//
// VALIDATES: the command contract counts a local handler registered through a
// file constant, which `show fleet`, `show fleet divergence list` and
// `show yang tree` are registered with.
// PREVENTS: those commands reported as having no handler while their owner
// registers one. Method: scan one source file holding the three spellings and
// compare the recorded paths.
func TestARegisteredPathConstantDeclaredInTheFileIsRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "register.go")
	source := "package probe\n\n" +
		"const (\n\tprobeList = \"show probe list\"\n\tprobeMode = \"offline\"\n)\n\n" +
		"const probeShow = \"show \" + \"probe\"\n\n" +
		"func init() {\n" +
		"\tcommand.MustRegisterLocalData(probeList, nil, registry.Meta{Mode: probeMode}, nil)\n" +
		"\tcommand.MustRegisterLocalMeta(probeShow, nil, registry.Meta{})\n" +
		"\tcommand.MustRegisterLocal(\"show probe \" + \"detail\", nil)\n" +
		"}\n"
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := map[string]string{}
	if err := collectLocalHandlersFromFile(path, paths); err != nil {
		t.Fatalf("a path constant declared in the file was refused: %v", err)
	}
	for _, want := range []string{"show probe list", "show probe", "show probe detail"} {
		if _, ok := paths[want]; !ok {
			t.Errorf("registered path %q not read; got %v", want, paths)
		}
	}
	if len(paths) != 3 {
		t.Errorf("read %d paths, want 3: %v", len(paths), paths)
	}
}

// TestARegisteredPathTheFileCannotSpellIsRefusedWhereItIsWritten: a
// registration whose path is a name the file does not declare as a string
// constant (declared in a sibling file, or a variable) refuses the scan, and
// the refusal names the file and the line.
//
// VALIDATES: the command contract stops on a registration it cannot read.
// PREVENTS: the silent skip that reported `show fleet` and `show yang tree` as
// having no handler after their paths became constants, and that left the
// skills plugin's four registrations unread. Method: scan a file registering
// on its sixth line under a name no constant of the file declares.
func TestARegisteredPathTheFileCannotSpellIsRefusedWhereItIsWritten(t *testing.T) {
	dir := t.TempDir()
	for name, first := range map[string]string{
		"sibling.go":  "pathInASiblingFile",
		"variable.go": "probeVariable",
	} {
		path := filepath.Join(dir, name)
		source := "package probe\n\nvar probeVariable = \"show probe\"\n\nfunc init() {\n" +
			"\tcommand.MustRegisterLocalData(" + first + ", nil, registry.Meta{}, nil)\n}\n"
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		err := collectLocalHandlersFromFile(path, map[string]string{})
		if err == nil {
			t.Fatalf("%s: a path the file cannot spell was accepted", name)
		}
		if !errors.Is(err, errUnreadablePath) {
			t.Errorf("%s: refusal %q is not errUnreadablePath", name, err)
		}
		if !strings.Contains(err.Error(), path+":6:") {
			t.Errorf("%s: refusal %q does not name %s:6:", name, err, path)
		}
	}
}
