// Design: docs/architecture/plugin/plugin-system.md -- registration fields, config needs
// Related: config_need.go -- withConfigNeed and waitingNeeds, which these tests drive

package registry

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// staticNeed is the need a protocol declares on the plugin that owns the list
// of network instances, for its own block inside an instance.
func staticNeed() ConfigNeed {
	return ConfigNeed{
		Path:      []string{"network", "instance", AnyEntry, "static"},
		Value:     AnyValue,
		Providers: []string{"static-like"},
	}
}

// VALIDATES: a need declared before its owner registers gives the registration
// and the resolution of a need declared after it, and Seal refuses a need whose
// owner never registered, naming the owner, the path and the provider.
// PREVENTS: a protocol whose package Go initializes before the package of the
// owner failing to declare its need, and a wrong owner name that loads nothing
// and says nothing.
// MUTATION: remove the loop over waitingNeeds[reg.Name] in Register and
// "need first" turns red. Remove the waitingNeedsText check in Seal and
// "owner never registers" turns red.
func TestInstanceNeedIndependentOfInitOrder(t *testing.T) {
	snap := Snapshot()
	t.Cleanup(func() { Restore(snap) })

	register := func(t *testing.T) {
		t.Helper()
		owner := validReg("instance-owner")
		owner.OptionalDependencies = []string{"plain"}
		if err := Register(owner); err != nil {
			t.Fatalf("Register: %v", err)
		}
	}
	declare := func(t *testing.T) {
		t.Helper()
		if err := AddConfigNeed("instance-owner", staticNeed()); err != nil {
			t.Fatalf("AddConfigNeed: %v", err)
		}
	}
	orders := []struct {
		name  string
		steps []func(*testing.T)
	}{
		{"owner first", []func(*testing.T){register, declare}},
		{"need first", []func(*testing.T){declare, register}},
		{"need twice before the owner", []func(*testing.T){declare, declare, register}},
	}
	for _, order := range orders {
		t.Run(order.name, func(t *testing.T) {
			Reset()
			for _, name := range []string{"static-like", "plain"} {
				if err := Register(validReg(name)); err != nil {
					t.Fatalf("Register(%s): %v", name, err)
				}
			}
			for _, step := range order.steps {
				step(t)
			}
			stored := Lookup("instance-owner")
			if !slices.Equal(stored.OptionalDependencies, []string{"plain", "static-like"}) {
				t.Errorf("OptionalDependencies = %v, want [plain static-like]", stored.OptionalDependencies)
			}
			if !slices.EqualFunc(stored.ConfigNeeds, []ConfigNeed{staticNeed()}, equalConfigNeed) {
				t.Errorf("ConfigNeeds = %+v, want the one need", stored.ConfigNeeds)
			}
			for _, held := range []bool{true, false} {
				resolved, err := ResolveDependencies([]string{"instance-owner"}, nil, func(string, ConfigNeed) bool { return held })
				if err != nil {
					t.Fatalf("ResolveDependencies: %v", err)
				}
				if slices.Contains(resolved, "static-like") != held {
					t.Errorf("need held = %v, resolved = %v", held, resolved)
				}
			}
			Seal()
		})
	}

	t.Run("owner never registers", func(t *testing.T) {
		Reset()
		declare(t)
		panicked, _ := callRecovering(func() error { Seal(); return nil })
		text, isText := panicked.(string)
		if !isText {
			t.Fatalf("Seal panicked with %v, want a BUG: message", panicked)
		}
		for _, want := range []string{"BUG: registry.Seal()", `"instance-owner"`, "static-like", `"network instance * static"`} {
			if !strings.Contains(text, want) {
				t.Errorf("panic %q does not name %s", text, want)
			}
		}
	})
}

// VALIDATES: a need that waits passes the checks of one that does not: a
// provider that is empty, the owner itself, or absent, and a need with no path
// or value, are refused at the call, and nothing waits after the refusal.
// PREVENTS: a need that could never be honored reaching the owner because the
// owner registered after it, or failing the Register of the owner, which did
// nothing wrong.
// MUTATION: remove the withConfigNeed call on the synthetic Registration in
// AddConfigNeed and every case turns red.
func TestWaitingNeedIsCheckedAtTheCall(t *testing.T) {
	snap := Snapshot()
	t.Cleanup(func() { Restore(snap) })
	path := staticNeed().Path
	cases := []struct {
		name string
		need ConfigNeed
		want error
	}{
		{"empty path", ConfigNeed{Value: AnyValue, Providers: []string{"p"}}, ErrInvalidConfigNeed},
		{"empty value", ConfigNeed{Path: path, Providers: []string{"p"}}, ErrInvalidConfigNeed},
		{"no provider", ConfigNeed{Path: path, Value: AnyValue}, ErrInvalidConfigNeed},
		{"empty provider", ConfigNeed{Path: path, Value: AnyValue, Providers: []string{""}}, ErrEmptyDependency},
		{"owner as provider", ConfigNeed{Path: path, Value: AnyValue, Providers: []string{"late-owner"}}, ErrSelfDependency},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			Reset()
			if err := AddConfigNeed("late-owner", tc.need); !errors.Is(err, tc.want) {
				t.Fatalf("AddConfigNeed = %v, want %v", err, tc.want)
			}
			if err := Register(validReg("late-owner")); err != nil {
				t.Fatalf("Register after a refused need: %v", err)
			}
			if stored := Lookup("late-owner"); len(stored.ConfigNeeds) != 0 {
				t.Errorf("a refused need reached the owner: %+v", stored.ConfigNeeds)
			}
			Seal()
		})
	}
}
