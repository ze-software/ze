package instancekey_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// pluginName is longer than the buffer that Go keeps on the stack for a joined
// string, so a key that joins the instance and the name allocates in the test.
const pluginName = "a-plugin-whose-name-is-longer-than-the-stack-buffer-of-a-joined-string"

func named(tb testing.TB, instance string) instancekey.Scope {
	tb.Helper()
	scope, err := instancekey.Named(instance)
	if err != nil {
		tb.Fatal(err)
	}
	return scope
}

func pair(tb testing.TB, scope instancekey.Scope, name string) instancekey.Key {
	tb.Helper()
	key, err := instancekey.New(scope, name)
	if err != nil {
		tb.Fatal(err)
	}
	return key
}

// VALIDATES: AC-6 for the type. A scope or a key whose instance nobody stated is refused
// with an error that says so.
// PREVENTS: a caller that forgot the instance and reaches the copy of the default one.
//
// MUTATION: answer nil in Scope.Validate; drop the call of scope.Validate in New; drop the
// check of the empty name in Named; have Scope.IsDefault also accept the empty instance;
// drop the call of Validate in Wire. Each one turns its own case red.
func TestUnstatedInstanceIsRefused(t *testing.T) {
	var noScope instancekey.Scope
	if err := noScope.Validate(); !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("the zero scope: %v, want ErrUnstated", err)
	}
	if noScope.IsDefault() {
		t.Error("the zero scope is the default instance")
	}
	if noScope == instancekey.Default() {
		t.Error("the zero scope equals the default instance")
	}
	if field, err := noScope.Wire(); !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("the zero scope on the wire: %v, %v, want ErrUnstated", field, err)
	}

	var noKey instancekey.Key
	if err := noKey.Validate(); !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("the zero key: %v, want ErrUnstated", err)
	}
	if key, err := instancekey.New(noScope, "role"); !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("a key of the zero scope: %+v, %v, want ErrUnstated", key, err)
	}

	scope, err := instancekey.Named("")
	if !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("a scope with an empty name: %v, want ErrUnstated", err)
	}
	if err := scope.Validate(); !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("the scope beside the refusal of an empty name: %v, want ErrUnstated", err)
	}

	for _, stated := range []instancekey.Scope{instancekey.Default(), named(t, "red")} {
		if err := stated.Validate(); err != nil {
			t.Errorf("the scope %q is refused: %v", stated.Name(), err)
		}
		if err := pair(t, stated, "role").Validate(); err != nil {
			t.Errorf("a key of the scope %q is refused: %v", stated.Name(), err)
		}
	}
}

// VALIDATES: the default instance is stated with Default alone, which is where
// TestDefaultScopeCallersAreNamed will look for it.
// PREVENTS: a caller that writes the default instance as a named one, past that list.
//
// MUTATION: drop the check of defaultName in Named.
func TestDefaultInstanceIsNotANamedOne(t *testing.T) {
	scope, err := instancekey.Named(networkinstance.DefaultName)
	if err == nil {
		t.Fatalf("Named(%q) = %+v, want a refusal", networkinstance.DefaultName, scope)
	}
	if err := scope.Validate(); !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("the scope beside the refusal: %v, want ErrUnstated", err)
	}
}

// VALIDATES: this package and networkinstance give the default instance one name.
// PREVENTS: a copy of the name that drifts from its source.
//
// MUTATION: change defaultName.
func TestDefaultInstanceHasOneName(t *testing.T) {
	if name := instancekey.Default().Name(); name != networkinstance.DefaultName {
		t.Errorf("the default scope is named %q, networkinstance names it %q", name, networkinstance.DefaultName)
	}
}

// VALIDATES: a key holds the two values it was made of, and an empty plugin name is
// refused.
// PREVENTS: two copies of one plugin that share a key, and a key that finds no plugin.
//
// MUTATION: leave scope or name out of the Key that New returns; drop the check of the
// empty name in New.
func TestKeyKeepsScopeAndNameApart(t *testing.T) {
	red := named(t, "red")
	inDefault, inRed := pair(t, instancekey.Default(), "role"), pair(t, red, "role")
	if inDefault == inRed {
		t.Error("the copies of role in the default instance and in red have one key")
	}
	if inRed == pair(t, red, "gr") {
		t.Error("role and gr of red have one key")
	}
	if inRed != pair(t, named(t, "red"), "role") {
		t.Error("two keys of role in red differ")
	}
	if inRed.Scope() != red || inRed.Name() != "role" {
		t.Errorf("the key of role in red holds %q and %q", inRed.Scope().Name(), inRed.Name())
	}
	if inRed.Scope().IsDefault() {
		t.Error("red is the default instance")
	}
	if !inDefault.Scope().IsDefault() {
		t.Error("the default instance is not the default one")
	}
	if key, err := instancekey.New(red, ""); err == nil {
		t.Errorf("a key with no plugin name: %+v, want a refusal", key)
	}
}

// message has the field network-instance as a message of the plugin protocol holds it.
type message struct {
	NetworkInstance *string `json:"network-instance,omitempty"`
}

// VALIDATES: AC-6 on the wire. An absent field is the default instance, and the default
// instance is written as an absent field. A field that is present and empty is refused.
// PREVENTS: an empty name on the wire that reads as the default instance, and a message of
// the default instance whose bytes change.
//
// MUTATION: drop the check of the empty field in FromWire; answer Scope{} for a nil field;
// drop the IsDefault branch of Wire.
func TestInstanceOnTheWire(t *testing.T) {
	for _, test := range []struct {
		name, read, written string
		want                instancekey.Scope
	}{
		{"absent", `{}`, `{}`, instancekey.Default()},
		{"default by its name", `{"network-instance":"default"}`, `{}`, instancekey.Default()},
		{"named", `{"network-instance":"red"}`, `{"network-instance":"red"}`, named(t, "red")},
	} {
		t.Run(test.name, func(t *testing.T) {
			var in message
			if err := json.Unmarshal([]byte(test.read), &in); err != nil {
				t.Fatal(err)
			}
			scope, err := instancekey.FromWire(in.NetworkInstance)
			if err != nil {
				t.Fatal(err)
			}
			if scope != test.want {
				t.Errorf("%s is the scope %q, want %q", test.read, scope.Name(), test.want.Name())
			}
			field, err := scope.Wire()
			if err != nil {
				t.Fatal(err)
			}
			out, err := json.Marshal(message{NetworkInstance: field})
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != test.written {
				t.Errorf("the scope %q is written as %s, want %s", scope.Name(), out, test.written)
			}
		})
	}

	var empty message
	if err := json.Unmarshal([]byte(`{"network-instance":""}`), &empty); err != nil {
		t.Fatal(err)
	}
	scope, err := instancekey.FromWire(empty.NetworkInstance)
	if err == nil {
		t.Fatalf("a present and empty field is the scope %q, want a refusal", scope.Name())
	}
	if err := scope.Validate(); !errors.Is(err, instancekey.ErrUnstated) {
		t.Errorf("the scope beside the refusal: %v, want ErrUnstated", err)
	}
}

// lookup is what a holder of running plugins does for each request: make the key, check
// it, read the map.
func lookup(processes map[instancekey.Key]int, scope instancekey.Scope, name string) (int, bool, error) {
	key, err := instancekey.New(scope, name)
	if err != nil {
		return 0, false, err
	}
	if err := key.Validate(); err != nil {
		return 0, false, err
	}
	process, found := processes[key]
	return process, found, nil
}

// VALIDATES: AC-21 for the type. To make a key and to look it up in a map allocates
// nothing: found, not found, and refused.
// PREVENTS: a key that is joined into one string, and a refusal built for each lookup.
//
// MUTATION: make Key one string joined from the instance and the name in New; or build
// ErrUnstated with opererr.New inside Validate.
func TestKeyLookupDoesNotAllocate(t *testing.T) {
	red, blue := named(t, "red"), named(t, "blue")
	processes := map[instancekey.Key]int{
		pair(t, instancekey.Default(), pluginName): 1,
		pair(t, red, pluginName):                   2,
	}
	for _, test := range []struct {
		name    string
		scope   instancekey.Scope
		process int
		found   bool
		err     error
	}{
		{"default instance", instancekey.Default(), 1, true, nil},
		{"named instance", red, 2, true, nil},
		{"not found", blue, 0, false, nil},
		{"not stated", instancekey.Scope{}, 0, false, instancekey.ErrUnstated},
	} {
		t.Run(test.name, func(t *testing.T) {
			var process int
			var found bool
			var err error
			allocs := testing.AllocsPerRun(100, func() {
				process, found, err = lookup(processes, test.scope, pluginName)
			})
			if !errors.Is(err, test.err) {
				t.Fatalf("error %v, want %v", err, test.err)
			}
			if process != test.process || found != test.found {
				t.Errorf("found process %d, %v, want %d, %v", process, found, test.process, test.found)
			}
			if allocs != 0 {
				t.Errorf("a lookup allocates %v times, want 0", allocs)
			}
		})
	}
}

// BenchmarkKeyLookup measures one lookup by pair: make the key, check it, read the map.
func BenchmarkKeyLookup(b *testing.B) {
	red := named(b, "red")
	processes := map[instancekey.Key]int{
		pair(b, instancekey.Default(), pluginName): 1,
		pair(b, red, pluginName):                   2,
	}
	b.ReportAllocs()
	for b.Loop() {
		if process, _, err := lookup(processes, red, pluginName); err != nil || process != 2 {
			b.Fatalf("process %d, %v", process, err)
		}
	}
}
