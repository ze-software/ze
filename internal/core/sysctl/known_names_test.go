// Design: docs/architecture/core-design.md -- the sysctl section, a kernel value with two names
// Related: known.go -- Definition, Canonical

package sysctl

import "testing"

// VALIDATES: Canonical gives the one name of a kernel value, with the interface of the key in it.
// PREVENTS: two entries for one kernel value, one for each name.
// MUTATION: returning key at the end of Canonical turns the templates red, and removing the
// `!k.Template` branch "short".
func TestCanonicalNamesTheKernelValue(t *testing.T) {
	ResetRegistry()
	t.Cleanup(ResetRegistry)
	MustRegister(KeyDef{Name: "test.all.long", Type: TypeInt})
	MustRegister(KeyDef{Name: "test.short", Type: TypeInt, SameAs: "test.all.long"})
	MustRegister(KeyDef{Name: "test.dev.<iface>.time_ms", Type: TypeInt, Template: true})
	MustRegister(KeyDef{Name: "test.dev.<iface>.time", Type: TypeInt, Template: true, SameAs: "test.dev.<iface>.time_ms"})
	for key, want := range map[string]string{
		"test.short":             "test.all.long",
		"test.all.long":          "test.all.long",
		"test.dev.eth0.100.time": "test.dev.eth0.100.time_ms",
		"test.dev.default.time":  "test.dev.default.time_ms",
		"test.dev.eth0.time_ms":  "test.dev.eth0.time_ms",
		"test.unknown":           "test.unknown",
	} {
		if got := Canonical(key); got != want {
			t.Errorf("Canonical(%s) = %s, want %s", key, got, want)
		}
	}
}
