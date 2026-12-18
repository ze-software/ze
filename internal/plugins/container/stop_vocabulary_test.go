// Design: docs/architecture/container/runtime.md -- the stop: the stop signal, the stop timeout, the kill
// Related: stop.go -- stopSignalWords, the table under test, and stopSignalNumbers beside it

package container

import (
	"slices"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"

	// The blank import registers ze-container-conf with the loader.
	_ "github.com/ze-software/ze/internal/plugins/container/yang"
)

// TestStopSignalWordsMatchTheModel compares the stop-signal enumeration of
// ze-container-conf with stopSignalWords, both ways. The module decides which
// words an operator can type and the Go side decides which kernel signal each
// word sends, so neither derives from the other.
//
// VALIDATES: every word the module admits parses to a value that has a kernel
// signal, and every word the table holds is one the module admits.
// PREVENTS: a signal added on one side alone, which is either a word the
// daemon refuses after the model accepted it or a signal nobody can ask for.
func TestStopSignalWordsMatchTheModel(t *testing.T) {
	schema, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("load the YANG model: %v", err)
	}
	cursor := schema.ModuleRoot("ze-container-conf")
	for _, name := range []string{"container", "instance", "stop-signal"} {
		if !cursor.Valid() {
			t.Fatalf("the loaded model has no parent of %q: there is nothing to compare against", name)
		}
		cursor = cursor.Child(name)
	}
	if !cursor.Valid() {
		t.Fatal("the loaded model has no container/instance/stop-signal leaf: there is nothing to compare against")
	}
	node := cursor.Node()
	if node.Type == nil || len(node.Type.Enums) == 0 {
		t.Fatal("container/instance/stop-signal is not an enumeration: there is nothing to compare against")
	}
	model := slices.Clone(configyang.EnumValueNames(node))
	slices.Sort(model)

	// Index zero is stopSignalFromImage, which names no signal and has no word.
	spelled := slices.Clone(stopSignalWords[stopSignalTerm:])
	slices.Sort(spelled)
	if !slices.Equal(model, spelled) {
		t.Errorf("the stop signals disagree: the model holds %v and stopSignalWords holds %v", model, spelled)
	}

	for _, word := range model {
		value, known := parseStopSignal(word)
		if !known {
			t.Errorf("the model admits stop-signal %q and parseStopSignal refuses it", word)
			continue
		}
		if stopSignalNumbers[value] == 0 {
			t.Errorf("stop-signal %q parses to value %d, which has no kernel signal", word, value)
		}
	}
}
