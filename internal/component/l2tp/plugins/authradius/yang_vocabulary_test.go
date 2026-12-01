// Design: docs/research/l2tpv2-ze-integration.md -- RADIUS attribute selection
// Related: exclude.go -- excludableAttributes and excludablePacketKinds, the two tables read here
//
// exclude.go binds each `attributes exclude` container to the RADIUS attribute it holds
// back, and each `packet-type` word to the record kind it names. The module decides which
// containers and which words an operator can write. Neither side derives from the other,
// so the two are gated against each other here: a container or a word added to the module
// alone fails the configuration load at run time, and this test says so at build time
// instead (ai/rules/principles.md).

package l2tpauthradius

import (
	"slices"
	"testing"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"

	// The radius schema registers its import of the l2tp root owner.
	_ "github.com/ze-software/ze/internal/component/l2tp/plugins/authradius/yang"
)

const (
	radiusModule = "ze-l2tp-auth-radius-conf"
	l2tpModule   = "ze-l2tp-conf"
)

// excludePath is the container holding one child for each attribute an operator can
// hold back.
var excludePath = []string{"l2tp", "auth", "radius", "attributes", "exclude"}

// TestExcludeVocabularyMatchesModel compares the two tables in exclude.go with the
// `attributes exclude` container the module declares.
func TestExcludeVocabularyMatchesModel(t *testing.T) {
	loader, err := configyang.DefaultLoader()
	if err != nil {
		t.Fatalf("load the YANG model: %v", err)
	}

	exclude := entryAt(t, loader, excludePath)
	if len(exclude.Children) == 0 {
		t.Fatalf("%s/%v holds no child: the model this binary loaded carries no attribute to compare",
			radiusModule, excludePath)
	}

	attributes := make([]string, 0, len(exclude.Children))
	kinds := map[string]bool{}
	for _, attribute := range exclude.Children {
		name := attribute.Name
		attributes = append(attributes, name)
		for _, word := range packetTypeWords(t, attribute, name) {
			kinds[word] = true
		}
	}
	slices.Sort(attributes)

	if held := sortedKeys(excludableAttributes); !slices.Equal(held, attributes) {
		t.Errorf("the attributes this plugin can hold back disagree with the module: exclude.go names %v and the module declares %v. "+
			"A container the module admits and this map lacks fails the configuration load",
			held, attributes)
	}

	if held := sortedKeys(excludablePacketKinds); !slices.Equal(held, sortedKeys(kinds)) {
		t.Errorf("the record kinds disagree with the module: exclude.go names %v and every packet-type leaf-list together declares %v. "+
			"A word only the module carries reaches this map as no kind at all, which holds the attribute back from nothing",
			held, sortedKeys(kinds))
	}
}

// packetTypeWords answers the enumeration one attribute's packet-type leaf-list
// declares. An attribute container without one is a failure rather than an empty
// set: every attribute in this container carries the leaf-list, so an absent one
// says the walk read a tree this test does not understand (ai/rules/evidence.md).
func packetTypeWords(t *testing.T, attribute *model.Node, name string) []string {
	t.Helper()

	leaf := attribute.Child("packet-type")
	if leaf == nil {
		t.Fatalf("%s holds no packet-type leaf-list: the model this binary loaded is not the one this test reads", name)
	}
	if leaf.Type == nil || len(leaf.Type.Enums) == 0 {
		t.Fatalf("the packet-type of %s is not an enumeration, so it declares no vocabulary to compare", name)
	}
	return configyang.EnumValueNames(leaf)
}

// entryAt walks one path of the loaded model, and FAILS on a name the tree does not
// carry, so a path that names nothing never answers an empty entry that every
// comparison would pass over (ai/rules/evidence.md).
func entryAt(t *testing.T, loader *configyang.Resolved, path []string) *model.Node {
	t.Helper()

	cursor := loader.ModuleRoot(l2tpModule)
	if !cursor.Valid() {
		t.Fatalf("the loaded model holds no module %s: this binary registered nothing to compare against", l2tpModule)
	}
	walked := l2tpModule
	for _, name := range path {
		cursor = cursor.Child(name)
		if !cursor.Valid() {
			t.Fatalf("%s holds no child %q: the model this binary loaded is not the one this test reads", walked, name)
		}
		walked += "/" + name
		if name == "radius" && cursor.Node().Module != radiusModule {
			t.Fatalf("%s is contributed by %s, want %s", walked, cursor.Node().Module, radiusModule)
		}
	}
	return cursor.Node()
}

func sortedKeys[V any](table map[string]V) []string {
	keys := make([]string, 0, len(table))
	for key := range table {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	return keys
}
