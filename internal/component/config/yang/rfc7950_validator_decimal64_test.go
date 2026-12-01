package yang

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// decimal64Type compiles a decimal64 with the requested fraction digits and
// range so the validator receives the bounds that the compiler emits.
func decimal64Type(t *testing.T, fractionDigits uint8, rangeText string) *model.Type {
	t.Helper()
	var declaration textbuf.Buffer
	declaration.Str("decimal64 { fraction-digits ").Uint8(fractionDigits).Str("; range ").Quoted(rangeText).Str("; }")
	return numericFixtureType(t, declaration.String())
}

func numericFixtureType(t *testing.T, declaration string) *model.Type {
	t.Helper()
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddModuleFromText("numeric-probe.yang", `module numeric-probe {
		namespace "urn:test:numeric-probe";
		prefix probe;
		leaf x { type `+declaration+` }
	}`))
	resolved, err := loader.Resolve()
	require.NoError(t, err)
	leaf := resolved.ModuleRoot("numeric-probe").Child("x").Node()
	require.NotNil(t, leaf)
	require.NotNil(t, leaf.Type)
	return leaf.Type
}

// TestRFC7950Decimal64Accepted drives every lexical form of a decimal64 value
// through ValidateType and expects each to pass with the value inside
// the range.
//
// RFC requirement: RFC7950-9.1-1 positive — a decimal64 value with a sign, without a sign, with a fraction and without one is each accepted by ValidateType.
// RFC requirement: RFC7950-9.3.1-1 positive — decimal64 values with a "+" sign ("+1.5"), a "-" sign ("-1.5", "-10.5"), no sign ("1", "0.25"), digits with no period ("1") and digits, a period and digits ("0.0", "10.50") are each accepted by ValidateType.
func TestRFC7950Decimal64Accepted(t *testing.T) {
	v := &Validator{}
	typ := decimal64Type(t, 2, "-10.5..10.5")
	for _, value := range []string{"0.0", "1", "+1.5", "-1.5", "10.50", "-10.5", "0.25"} {
		assert.NoError(t, v.ValidateType("x", typ, value), "%q must be accepted", value)
	}
}

// TestRFC7950Decimal64Refused drives a decimal64 value with no digit on one
// side of the point, a non-numeric value, a value with more fraction digits
// than the type declares, and a value outside the range through
// ValidateType and expects each refusal to name the fault.
//
// RFC requirement: RFC7950-9.1-1 negative — a decimal64 value that is not in the lexical representation ("abc", "1.2.3", a bare sign) is refused with ErrTypeType, and a value beyond the type's fraction-digits or range is refused.
// RFC requirement: RFC7950-9.3.1-1 negative — decimal64 values outside the lexical representation, no digit before the period (".5"), a period with no digit after it ("1."), a sign with no digit ("+", "-"), two periods ("1.2.3"), a non-digit ("abc") and the empty string, are each refused with ErrTypeType.
func TestRFC7950Decimal64Refused(t *testing.T) {
	v := &Validator{}
	typ := decimal64Type(t, 2, "-10.5..10.5")
	for _, value := range []string{".5", "1.", "abc", "1.2.3", "+", "-", ""} {
		err := v.ValidateType("x", typ, value)
		require.Error(t, err, "%q must be refused", value)
		var verr *ValidationError
		require.ErrorAs(t, err, &verr)
		assert.Equal(t, ErrTypeType, verr.Type, "%q must be a type error", value)
		assert.Contains(t, verr.Message, "expected decimal64")
	}

	err := v.ValidateType("x", typ, "1.234")
	require.Error(t, err, "three fraction digits against fraction-digits 2 must be refused")
	assert.Contains(t, err.Error(), "at most 2 fraction digits")

	err = v.ValidateType("x", typ, "10.51")
	require.Error(t, err, "a value above the range must be refused")
	var verr *ValidationError
	require.ErrorAs(t, err, &verr)
	assert.Equal(t, ErrTypeRange, verr.Type)

	err = v.ValidateType("x", typ, 1.5)
	require.Error(t, err, "a non-string value must be refused")
}

// TestBooleanConfigSpellingRefused pins that the yang validator takes only
// the RFC 7950 lexical form of a boolean: the config spelling enable and
// disable is rewritten by NormalizeLeafValue before a value reaches it.
func TestBooleanConfigSpellingRefused(t *testing.T) {
	v := &Validator{}
	typ := &model.Type{Kind: model.TypeBoolean, Name: "boolean"}
	for _, value := range []string{"enable", "disable"} {
		require.Error(t, v.ValidateType("x", typ, value), "%q must be refused", value)
	}
}

// TestSignedRangeNegativeBound pins that a signed range whose lower bound is
// negative accepts zero and a negative value inside it, and refuses a value
// below it. goyang stores the bound as a magnitude with a sign flag, and the
// check used to read the magnitude as the bound, which put zero outside every
// int32 range.
func TestSignedRangeNegativeBound(t *testing.T) {
	v := &Validator{}
	typ := numericFixtureType(t, `int32 { range "-10..10"; }`)
	for _, value := range []string{"0", "-10", "10", "-3"} {
		assert.NoError(t, v.ValidateType("x", typ, value), "%q must be inside -10..10", value)
	}
	for _, value := range []string{"-11", "11"} {
		require.Error(t, v.ValidateType("x", typ, value), "%q must be outside -10..10", value)
	}
	typ = numericFixtureType(t, `int64 { range "-9223372036854775808..9223372036854775807"; }`)
	assert.NoError(t, v.ValidateType("x", typ, "-9223372036854775808"))
	assert.NoError(t, v.ValidateType("x", typ, "9223372036854775807"))
}
