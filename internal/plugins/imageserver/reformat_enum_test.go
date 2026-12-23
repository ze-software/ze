// Design: docs/architecture/provisioning/image-server.md -- the reformat leaf the installer command line carries

package imageserver_test

import (
	"slices"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/installarg"

	_ "github.com/ze-software/ze/internal/plugins/imageserver/yang" // registers ze-image-server-conf.yang, which declares the reformat leaf
)

// TestReformatValuesMatchTheModel ties the reformat answers of installarg to the
// enumeration of the reformat leaf.
//
// The Go side is the declaration: the installer on the target reads the word
// from its kernel command line, where no YANG model is loaded. The test is here
// because internal/core imports no plugin.
//
// VALIDATES: the enumeration at service/image-server/reformat and the values of
// installarg are one set.
// PREVENTS: an answer an operator can commit that the installer refuses, and an
// answer the installer takes that no operator can write.
func TestReformatValuesMatchTheModel(t *testing.T) {
	const path = "service/image-server/reformat"

	declared, err := configyang.EnumValues(path)
	if err != nil {
		t.Fatalf("read the enumeration at %s: %v", path, err)
	}
	if len(declared) == 0 {
		t.Fatalf("the model declares no value at %s", path)
	}

	known := []string{installarg.ValueAccept, installarg.ValueRefuse, installarg.ValueAsk}
	slices.Sort(known)
	if !slices.Equal(declared, known) {
		t.Errorf("the model declares %v at %s, and the installer takes %v", declared, path, known)
	}
}
