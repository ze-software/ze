package command

import (
	"slices"
	"strings"
	"testing"
)

// registerValueKindForTest registers kind for one test and removes it when the
// test ends, so a synthetic kind never leaks into another test.
func registerValueKindForTest(t *testing.T, kind ValueKind) {
	t.Helper()
	RegisterValueKind(kind)
	t.Cleanup(func() {
		valueKinds.mu.Lock()
		defer valueKinds.mu.Unlock()
		delete(valueKinds.byName, kind.Name)
	})
}

// testColorKind is an enumerated synthetic kind: red and green, any case.
func testColorKind() ValueKind {
	return ValueKind{
		Name: "test-color", Noun: "color", Plural: "colors", Example: "red",
		Check: func(value string) (string, ValueVerdict, string) {
			lowered := strings.ToLower(value)
			if lowered == "red" || lowered == "green" {
				return lowered, ValueAccepted, ""
			}
			return "", ValueUnknown, ""
		},
		Enumerate: func() []string { return []string{"red", "green"} },
	}
}

// mustPanic fails the test unless call panics with a message holding want.
func mustPanic(t *testing.T, want string, call func()) {
	t.Helper()
	defer func() {
		recovered := recover()
		if recovered == nil {
			t.Fatalf("no panic; want one holding %q", want)
		}
		message, isString := recovered.(string)
		if !isString || !strings.Contains(message, want) {
			t.Fatalf("panic %v does not hold %q", recovered, want)
		}
	}()
	call()
}

// widgetFilters declares `show widget | limit` with a typed color, a typed
// size, an untyped label and a key naming a kind nobody registers.
func widgetFilters(t *testing.T) {
	t.Helper()
	t.Cleanup(EmptyPipeFiltersForTest())
	RegisterPipeFilters([]string{"show widget"}, PipeFilter{
		Name: "limit", Argument: ArgText,
		Keys:     []string{"color", "size", "label", "shade"},
		KeyKinds: map[string]string{"color": "test-color", "size": ValueKindUnsignedID, "shade": "test-missing"},
	})
}

// VALIDATES: a value its key's kind accepts answers the kind's canonical
// value (AC-11).
// PREVENTS: the dispatcher forwarding the spelling typed in place of the one
// the handler filters on.
func TestJudgeKeyValueAccepts(t *testing.T) {
	registerValueKindForTest(t, testColorKind())
	widgetFilters(t)
	canonical, verdict, refusal := JudgeKeyValue("show widget", "show widget", "limit", "color", "RED")
	if refusal != nil || verdict != KeyValueAccepted || canonical != "red" {
		t.Fatalf("JudgeKeyValue = %q, %v, %v; want red, accepted", canonical, verdict, refusal)
	}
	canonical, verdict, refusal = JudgeKeyValue("show widget", "show widget", "limit", "size", "007")
	if refusal != nil || verdict != KeyValueAccepted || canonical != "7" {
		t.Fatalf("unsigned-id = %q, %v, %v; want 7, accepted", canonical, verdict, refusal)
	}
}

// VALIDATES: a value an enumerated kind does not hold is refused with
// "unknown <noun> <value>", the sorted enumeration as the why, and the fix
// carrying the kind's example after the pipe typed before the key (AC-11).
// PREVENTS: an unknown value answering no rows.
func TestJudgeKeyValueRefusesUnknown(t *testing.T) {
	registerValueKindForTest(t, testColorKind())
	widgetFilters(t)
	// The fix head is the command and the operations typed before the
	// refused `| limit`: a `| limit` before it, since the partition hands the
	// command no `| limit` typed after a view such as `| status`.
	_, verdict, refusal := JudgeKeyValue("show widget", "show widget | limit color green", "limit", "color", "blue")
	if verdict != KeyValueRefused || refusal == nil {
		t.Fatalf("verdict %v, refusal %v; want refused", verdict, refusal)
	}
	if refusal.Problem() != "unknown color blue" {
		t.Errorf("problem %q", refusal.Problem())
	}
	if refusal.Why() != "Registered colors are green, red" {
		t.Errorf("why %q", refusal.Why())
	}
	if refusal.Fix() != "show widget | limit color green | limit color red" {
		t.Errorf("fix %q", refusal.Fix())
	}
}

// VALIDATES: an enumerated kind whose enumeration answers no value says only
// that none is present now, a sentence true of a registry init() filled and of
// state the host holds at run time alike (the interface types of the
// interfaces present); a kind judged by form gives its form sentence.
// PREVENTS: a why claiming a build registered nothing when the values are run
// time state, such as an interface type on a host with no interface yet.
func TestKindWhyEmptyEnumeration(t *testing.T) {
	empty := testColorKind()
	empty.Enumerate = func() []string { return nil }
	if why := KindWhy(empty); why != "No colors are present now" {
		t.Errorf("empty enumeration why %q", why)
	}
	if why := KindWhy(testColorKind()); why != "Registered colors are green, red" {
		t.Errorf("enumeration why %q", why)
	}
	form := testColorKind()
	form.Enumerate = nil
	form.Form = "A color is a word such as red"
	if why := KindWhy(form); why != form.Form {
		t.Errorf("form why %q", why)
	}
}

// VALIDATES: a kind that declares both an enumeration and a Form refuses a
// malformed value with its Form as the why and an unknown value with its
// enumeration; an enumerated kind with no Form refuses a malformed value with
// its enumeration.
// PREVENTS: a value wrong in its shape (an event selection with a ! inside
// the list) refused with the list of registered values, which names no
// mistake the operator made, while the Form that names it is never shown.
func TestKindRefusalWhyMalformedGivesTheForm(t *testing.T) {
	both := testColorKind()
	both.Form = "A color selection is a comma-separated list of colors"
	malformed := kindRefusal(both, ValueMalformed, "", "show widget", "limit", "color", "red,,green", KindExample(both))
	if malformed.Why() != both.Form {
		t.Errorf("malformed why %q, want the form", malformed.Why())
	}
	unknown := kindRefusal(both, ValueUnknown, "", "show widget", "limit", "color", "blue", KindExample(both))
	if unknown.Why() != "Registered colors are green, red" {
		t.Errorf("unknown why %q, want the enumeration", unknown.Why())
	}
	enumerated := kindRefusal(testColorKind(), ValueMalformed, "", "show widget", "limit", "color", "red,,green", KindExample(testColorKind()))
	if enumerated.Why() != "Registered colors are green, red" {
		t.Errorf("malformed why with no form %q, want the enumeration", enumerated.Why())
	}
}

// VALIDATES: a value of the wrong form is refused with "invalid <noun> in |
// <op> <key>", the form sentence as the why, and the value not echoed (AC-11).
// PREVENTS: a malformed word copied back to the operator as if it named
// something.
func TestJudgeKeyValueRefusesMalformed(t *testing.T) {
	widgetFilters(t)
	_, verdict, refusal := JudgeKeyValue("show widget", "show widget", "limit", "size", "x1")
	if verdict != KeyValueRefused || refusal == nil {
		t.Fatalf("verdict %v, refusal %v; want refused", verdict, refusal)
	}
	if refusal.Problem() != "invalid ID in | limit size" {
		t.Errorf("problem %q", refusal.Problem())
	}
	if strings.Contains(refusal.Error(), "x1") {
		t.Errorf("refusal echoes the malformed value: %q", refusal.Error())
	}
	if refusal.Why() != "An ID is a decimal number from 0 to 4294967295" {
		t.Errorf("why %q", refusal.Why())
	}
	if refusal.Fix() != "show widget | limit size 1" {
		t.Errorf("fix %q", refusal.Fix())
	}
}

// VALIDATES: a key naming a kind no package registered refuses its value,
// naming the kind; an untyped key and an undeclared key are answered by name
// for the caller to branch on (AC-11).
// PREVENTS: a value accepted unjudged because its kind is missing from the
// build.
func TestJudgeKeyValueMissingKindAndUntyped(t *testing.T) {
	widgetFilters(t)
	_, verdict, refusal := JudgeKeyValue("show widget", "show widget", "limit", "shade", "dark")
	if verdict != KeyValueRefused || refusal == nil || !strings.Contains(refusal.Why(), "test-missing") {
		t.Fatalf("missing kind: verdict %v, refusal %v", verdict, refusal)
	}
	value, verdict, refusal := JudgeKeyValue("show widget", "show widget", "limit", "label", "anything")
	if verdict != KeyValueUntyped || refusal != nil || value != "anything" {
		t.Fatalf("untyped: %q, %v, %v", value, verdict, refusal)
	}
	if _, verdict, _ = JudgeKeyValue("show widget", "show widget", "limit", "weight", "9"); verdict != KeyValueUndeclared {
		t.Fatalf("undeclared key: verdict %v", verdict)
	}
}

// VALIDATES: a kind missing a part its refusal needs, and a name registered
// twice, are Ze defects refused at registration (AC-11).
// PREVENTS: opererr.New panicking at dispatch on an empty noun or why.
func TestRegisterValueKindRefusals(t *testing.T) {
	registerValueKindForTest(t, testColorKind())
	mustPanic(t, "registered twice", func() { RegisterValueKind(testColorKind()) })
	noNoun := testColorKind()
	noNoun.Name, noNoun.Noun = "test-no-noun", ""
	mustPanic(t, "has no noun", func() { RegisterValueKind(noNoun) })
	noForm := testColorKind()
	noForm.Name, noForm.Enumerate = "test-no-form", nil
	mustPanic(t, "neither an enumeration nor a form", func() { RegisterValueKind(noForm) })
	noCheck := testColorKind()
	noCheck.Name, noCheck.Check = "test-no-check", nil
	mustPanic(t, "has no check", func() { RegisterValueKind(noCheck) })
}

// VALIDATES: a compiled-in PipeFilter that names the kind of a key it does not
// declare is refused at registration.
// PREVENTS: a kind declared for a key the partition never accepts.
func TestPipeFilterKeyKindsRefusals(t *testing.T) {
	t.Cleanup(EmptyPipeFiltersForTest())
	mustPanic(t, "which its keys do not declare", func() {
		RegisterPipeFilters([]string{"show gadget"}, PipeFilter{
			Name: "limit", Argument: ArgText, Keys: []string{"name"},
			KeyKinds: map[string]string{"peer": ValueKindName},
		})
	})
	mustPanic(t, "names value kinds but declares no keys", func() {
		RegisterPipeFilters([]string{"show gadget"}, PipeFilter{
			Name: "limit", Argument: ArgText, KeyKinds: map[string]string{"name": ValueKindName},
		})
	})
}

// VALIDATES: each generic kind this package registers accepts its example and
// the values of its form, refuses values of another form, and answers the
// canonical spelling (AC-11, AC-13).
// PREVENTS: a generic kind widening or narrowing what a key accepted.
func TestGenericValueKinds(t *testing.T) {
	cases := []struct {
		kind      string
		accepted  map[string]string
		refused   []string
		enumerate []string
	}{
		{kind: ValueKindName, accepted: map[string]string{"eth0": "eth0", "web-servers": "web-servers"},
			refused: []string{"", "two words", "tab\there", strings.Repeat("a", 256)}},
		{kind: ValueKindUnsignedID, accepted: map[string]string{"0": "0", "7": "7", "4294967295": "4294967295", "00": "0"},
			refused: []string{"", "-1", "4294967296", "1.5", "+3", "x"}},
		{kind: ValueKindIPAddress, accepted: map[string]string{"192.0.2.1": "192.0.2.1", "2001:DB8::1": "2001:db8::1", "fe80::1%eth0": "fe80::1%eth0"},
			refused: []string{"192.0.2.0/24", "foo", "256.0.0.1"}},
		{kind: ValueKindIPAddressNoZone, accepted: map[string]string{"192.0.2.1": "192.0.2.1"},
			refused: []string{"fe80::1%eth0", "192.0.2.0/24"}},
		{kind: ValueKindPrefixOrAddress, accepted: map[string]string{"203.0.113.0/24": "203.0.113.0/24", "203.0.113.42": "203.0.113.42"},
			refused: []string{"foo", "203.0.113.0/33"}},
		{kind: ValueKindBoolean, accepted: map[string]string{"true": "true", "false": "false"},
			refused: []string{"yes", "TRUE", "1"}, enumerate: []string{"false", "true"}},
	}
	for _, tc := range cases {
		t.Run(tc.kind, func(t *testing.T) {
			kind, found := LookupValueKind(tc.kind)
			if !found {
				t.Fatalf("kind %s is not registered", tc.kind)
			}
			if _, verdict, _ := kind.Check(kind.Example); verdict != ValueAccepted {
				t.Errorf("kind refuses its own example %q", kind.Example)
			}
			for value, want := range tc.accepted {
				canonical, verdict, _ := kind.Check(value)
				if verdict != ValueAccepted || canonical != want {
					t.Errorf("Check(%q) = %q, %v; want %q, accepted", value, canonical, verdict, want)
				}
			}
			for _, value := range tc.refused {
				if _, verdict, _ := kind.Check(value); verdict == ValueAccepted {
					t.Errorf("Check(%q) accepted", value)
				}
			}
			if tc.enumerate != nil && !slices.Equal(kind.Enumerate(), tc.enumerate) {
				t.Errorf("Enumerate() = %v, want %v", kind.Enumerate(), tc.enumerate)
			}
		})
	}
}

// TestKindExampleArms asks which value a refusal's fix carries for a kind: the
// declared Example while the kind's check accepts it, else the first value the
// kind enumerates, sorted, else the declared Example.
//
// VALIDATES: item 19 of the Phase C audit (AC-11's fix carries a value the
// kind accepts): a kind whose values are run-time state (the interface types
// present) whose declared Example the host does not hold gives a value it does
// hold, in kindRefusal's fix too, while a kind whose Example is accepted keeps
// it (`ipv4/unicast`, not the first family in sort order).
// PREVENTS: a fix that names `device` on a host with no such interface, so
// pasting the fix is refused again; and a fix that changes with sort order
// when the owner's Example is valid.
func TestKindExampleArms(t *testing.T) {
	if got := KindExample(testColorKind()); got != "red" {
		t.Errorf("accepted example: KindExample = %q, want the declared red, not green first in sort order", got)
	}

	present := []string{"veth", "bridge", "loopback"}
	runtime := ValueKind{
		Name: "test-iftype", Noun: "interface type", Plural: "interface types", Example: "device",
		Check: func(value string) (string, ValueVerdict, string) {
			if slices.Contains(present, value) {
				return value, ValueAccepted, ""
			}
			return "", ValueUnknown, ""
		},
		Enumerate: func() []string { return slices.Clone(present) },
	}
	if got := KindExample(runtime); got != "bridge" {
		t.Errorf("refused example: KindExample = %q, want bridge, the first present type sorted", got)
	}
	registerValueKindForTest(t, runtime)
	t.Cleanup(EmptyPipeFiltersForTest())
	RegisterPipeFilters([]string{"show widget"}, PipeFilter{
		Name: "limit", Argument: ArgText, Keys: []string{"type"},
		KeyKinds: map[string]string{"type": "test-iftype"},
	})
	_, verdict, refusal := JudgeKeyValue("show widget", "show widget", "limit", "type", "tunnel")
	if verdict != KeyValueRefused || refusal == nil {
		t.Fatalf("verdict %v, refusal %v; want refused", verdict, refusal)
	}
	if refusal.Fix() != "show widget | limit type bridge" {
		t.Errorf("kindRefusal fix = %q, want the first present type", refusal.Fix())
	}

	present = nil
	if got := KindExample(runtime); got != "device" {
		t.Errorf("empty enumeration: KindExample = %q, want the declared device", got)
	}
	form := ValueKind{
		Name: "test-form-example", Noun: "pair", Plural: "pairs", Example: "a/b",
		Form:  "A pair is two words joined by a slash",
		Check: func(string) (string, ValueVerdict, string) { return "", ValueMalformed, "" },
	}
	if got := KindExample(form); got != "a/b" {
		t.Errorf("form kind: KindExample = %q, want the declared a/b", got)
	}
}
