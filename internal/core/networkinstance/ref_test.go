package networkinstance

import (
	"strings"
	"testing"
)

// VALIDATES: a Ref names one instance and its table. The zero one, the empty name and
// DefaultName are the default instance, which has the main table and no VRF device.
// PREVENTS: an unknown name that reads the main table, and a refusal that tells a user
// the names of other instances.
//
// MUTATION: have Ref answer Ref{} and nil for an unknown name, or put the names of the
// Registry in its refusal, or return r.table for the default instance in TableID.
func TestRefOfRegistry(t *testing.T) {
	registry, err := NewRegistry([]Instance{{Name: "red", TableID: 1002}, {Name: "blue", TableID: 1001}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", DefaultName} {
		ref, err := registry.Ref(name)
		if err != nil {
			t.Fatal(err)
		}
		if ref != (Ref{}) || !ref.IsDefault() || ref.Name() != DefaultName || ref.Device() != "" || ref.TableID() != DefaultTableID {
			t.Errorf("Ref(%q) = %+v, want the default instance", name, ref)
		}
	}

	red, err := registry.Ref("red")
	if err != nil {
		t.Fatal(err)
	}
	if red.IsDefault() || red.Name() != "red" || red.Device() != "red" || red.TableID() != 1002 {
		t.Errorf("Ref(red) = %+v", red)
	}
	named := registry.NamedRefs()
	if len(named) != 2 || named[0].Name() != "blue" || named[1] != red {
		t.Errorf("NamedRefs() = %+v, want blue and red", named)
	}

	var none *Registry
	if got := none.NamedRefs(); len(got) != 0 {
		t.Errorf("a nil Registry names %+v", got)
	}
	for _, r := range []*Registry{registry, none} {
		_, err := r.Ref("green")
		if err == nil {
			t.Fatal("an instance nobody configured was answered")
		}
		if text := err.Error(); !strings.Contains(text, "green") || strings.Contains(text, "blue") {
			t.Errorf("the refusal %q must name green and no other instance", text)
		}
	}
}
