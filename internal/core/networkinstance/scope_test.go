// Design: docs/architecture/iface/management.md -- network-instance scope

package networkinstance

import (
	"encoding/json"
	"errors"
	"testing"
)

// scopeWireMessage has the field network-instance as a wire payload holds it.
type scopeWireMessage struct {
	NetworkInstance *string `json:"network-instance,omitempty"`
}

// VALIDATES: spec-vrf-4e-0 AC-2: Scope distinguishes the default network
// instance, a named network instance, and an unstated zero Scope. DefaultScope
// and NamedScope validate and round-trip through Wire and ScopeFromWire, while
// zero Scope, NamedScope(""), NamedScope(DefaultName), and a present-and-empty
// wire field are refused fail-closed.
// PREVENTS: a forgotten network instance silently falling back to the default
// instance, a default instance constructed through NamedScope, or a default
// wire payload writing a non-nil network-instance field.
//
// MUTATION: return nil from Scope.Validate; accept empty or DefaultName in
// NamedScope; treat an empty wire field as default in ScopeFromWire; drop the
// IsDefault branch of Wire; allocate in Validate. Each mutation turns its
// subtest red.
func TestEndpointScopeInNetworkInstance(t *testing.T) {
	const redName = "red"

	t.Run("default scope", func(t *testing.T) {
		def := DefaultScope()
		if !def.IsDefault() {
			t.Error("DefaultScope().IsDefault() = false, want true")
		}
		if got := def.Name(); got != DefaultName {
			t.Errorf("DefaultScope().Name() = %q, want %q", got, DefaultName)
		}
		if err := def.Validate(); err != nil {
			t.Errorf("DefaultScope().Validate() = %v, want nil", err)
		}
		field, err := def.Wire()
		if err != nil {
			t.Fatalf("DefaultScope().Wire() error = %v, want nil", err)
		}
		if field != nil {
			t.Errorf("DefaultScope().Wire() = %q, want nil", *field)
		}
	})

	t.Run("named scope", func(t *testing.T) {
		red, err := NamedScope(redName)
		if err != nil {
			t.Fatalf("NamedScope(%q) error = %v, want nil", redName, err)
		}
		if red.IsDefault() {
			t.Error("NamedScope(red).IsDefault() = true, want false")
		}
		if got := red.Name(); got != redName {
			t.Errorf("NamedScope(red).Name() = %q, want %q", got, redName)
		}
		if err := red.Validate(); err != nil {
			t.Errorf("NamedScope(red).Validate() = %v, want nil", err)
		}
		field, err := red.Wire()
		if err != nil {
			t.Fatalf("NamedScope(red).Wire() error = %v, want nil", err)
		}
		if field == nil || *field != redName {
			t.Fatalf("NamedScope(red).Wire() = %v, want %q", field, redName)
		}
		roundTripped, err := ScopeFromWire(field)
		if err != nil {
			t.Fatalf("ScopeFromWire(%q) error = %v, want nil", *field, err)
		}
		if roundTripped != red {
			t.Errorf("ScopeFromWire(red.Wire()) = %+v, want %+v", roundTripped, red)
		}
	})

	t.Run("refusals", func(t *testing.T) {
		scope, err := NamedScope("")
		if !errors.Is(err, ErrUnstatedScope) {
			t.Errorf("NamedScope(\"\") error = %v, want ErrUnstatedScope", err)
		}
		if err := scope.Validate(); !errors.Is(err, ErrUnstatedScope) {
			t.Errorf("scope beside NamedScope(\"\") refusal: Validate() = %v, want ErrUnstatedScope", err)
		}

		scope, err = NamedScope(DefaultName)
		if err == nil {
			t.Fatalf("NamedScope(%q) = %+v, want error", DefaultName, scope)
		}
		if err := scope.Validate(); !errors.Is(err, ErrUnstatedScope) {
			t.Errorf("scope beside NamedScope(DefaultName) refusal: Validate() = %v, want ErrUnstatedScope", err)
		}

		var zero Scope
		if err := zero.Validate(); !errors.Is(err, ErrUnstatedScope) {
			t.Errorf("zero Scope.Validate() = %v, want ErrUnstatedScope", err)
		}
		if zero.IsDefault() {
			t.Error("zero Scope.IsDefault() = true, want false")
		}
		if got := zero.Name(); got != "" {
			t.Errorf("zero Scope.Name() = %q, want empty", got)
		}
		if zero == DefaultScope() {
			t.Error("zero Scope equals DefaultScope()")
		}
		if field, err := zero.Wire(); !errors.Is(err, ErrUnstatedScope) || field != nil {
			t.Errorf("zero Scope.Wire() = (%v, %v), want (nil, ErrUnstatedScope)", field, err)
		}
	})

	t.Run("wire round-trip", func(t *testing.T) {
		defFromNil, err := ScopeFromWire(nil)
		if err != nil {
			t.Fatalf("ScopeFromWire(nil) error = %v, want nil", err)
		}
		if defFromNil != DefaultScope() {
			t.Errorf("ScopeFromWire(nil) = %+v, want DefaultScope()", defFromNil)
		}

		empty := ""
		scope, err := ScopeFromWire(&empty)
		if err == nil {
			t.Fatalf("ScopeFromWire(&\"\") = %+v, want error", scope)
		}
		if err := scope.Validate(); !errors.Is(err, ErrUnstatedScope) {
			t.Errorf("scope beside empty wire refusal: Validate() = %v, want ErrUnstatedScope", err)
		}

		defStr := DefaultName
		defFromName, err := ScopeFromWire(&defStr)
		if err != nil {
			t.Fatalf("ScopeFromWire(&%q) error = %v, want nil", DefaultName, err)
		}
		if defFromName != DefaultScope() {
			t.Errorf("ScopeFromWire(&%q) = %+v, want DefaultScope()", DefaultName, defFromName)
		}

		red, err := NamedScope(redName)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name, read, written string
			want                Scope
		}{
			{"absent", `{}`, `{}`, DefaultScope()},
			{"default by name", `{"network-instance":"default"}`, `{}`, DefaultScope()},
			{"named", `{"network-instance":"red"}`, `{"network-instance":"red"}`, red},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var in scopeWireMessage
				if err := json.Unmarshal([]byte(tc.read), &in); err != nil {
					t.Fatal(err)
				}
				got, err := ScopeFromWire(in.NetworkInstance)
				if err != nil {
					t.Fatal(err)
				}
				if got != tc.want {
					t.Errorf("%s decoded to %+v, want %+v", tc.read, got, tc.want)
				}
				field, err := got.Wire()
				if err != nil {
					t.Fatal(err)
				}
				out, err := json.Marshal(scopeWireMessage{NetworkInstance: field})
				if err != nil {
					t.Fatal(err)
				}
				if string(out) != tc.written {
					t.Errorf("Scope(%q) encoded as %s, want %s", got.Name(), out, tc.written)
				}
			})
		}

		var emptyMsg scopeWireMessage
		if err := json.Unmarshal([]byte(`{"network-instance":""}`), &emptyMsg); err != nil {
			t.Fatal(err)
		}
		if got, err := ScopeFromWire(emptyMsg.NetworkInstance); err == nil {
			t.Errorf("JSON empty network-instance decoded to %+v, want error", got)
		}
	})

	t.Run("validate allocates nothing", func(t *testing.T) {
		red, err := NamedScope(redName)
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct {
			name  string
			scope Scope
			want  error
		}{
			{"default", DefaultScope(), nil},
			{"named", red, nil},
			{"unstated", Scope{}, ErrUnstatedScope},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var got error
				allocs := testing.AllocsPerRun(100, func() {
					got = tc.scope.Validate()
				})
				if !errors.Is(got, tc.want) {
					t.Fatalf("Validate() = %v, want %v", got, tc.want)
				}
				if allocs != 0 {
					t.Errorf("Validate() allocated %v times, want 0", allocs)
				}
			})
		}
	})
}
