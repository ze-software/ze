// Design: docs/architecture/config/yang-config-design.md -- YANG type validation.
// RFC: standards/rfc/short/rfc7950.md -- Section 9.3, decimal64.

package yang

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const maxDecimalFractionDigits = 18

// ParseDecimal64 returns the exact signed magnitude at the type's scale.
func ParseDecimal64(value string, fractionDigits int) (model.Number, error) {
	if !decimal64Lexical.MatchString(value) {
		return model.Number{}, fmt.Errorf("expected decimal64, got %q", value)
	}
	integer, fractional, _ := strings.Cut(value, ".")
	switch {
	case fractionDigits > maxDecimalFractionDigits, fractionDigits < 1, len(fractional) > fractionDigits:
		return model.Number{}, decimalPrecisionError(value, fractionDigits)
	}
	fixed := integer + fractional + strings.Repeat("0", fractionDigits-len(fractional))
	scaled, err := strconv.ParseInt(fixed, 10, 64)
	if err != nil {
		return model.Number{}, decimalPrecisionError(value, fractionDigits)
	}
	negative := scaled < 0
	if negative {
		scaled = -scaled
	}
	return model.Number{Magnitude: uint64(scaled), FractionDigits: uint8(fractionDigits), Negative: negative}, nil
}

func decimalPrecisionError(value string, fractionDigits int) error {
	return fmt.Errorf("expected decimal64 with at most %d fraction digits, got %q", fractionDigits, value)
}

// Decimal64InRange reports whether value is inside the inclusive bounds.
func Decimal64InRange(value model.Number, low, high string, fractionDigits int) (bool, error) {
	minimum, err := ParseDecimal64(low, fractionDigits)
	if err != nil {
		return false, fmt.Errorf("range bound %q: %w", low, err)
	}
	maximum, err := ParseDecimal64(high, fractionDigits)
	if err != nil {
		return false, fmt.Errorf("range bound %q: %w", high, err)
	}
	return checkYangRangeDecimal(value, []model.Interval{{Min: minimum, Max: maximum}}), nil
}

func checkYangRangeDecimal(number model.Number, ranges []model.Interval) bool {
	for _, bounds := range ranges {
		if !numberLess(number, bounds.Min) && !numberLess(bounds.Max, number) {
			return true
		}
	}
	return false
}

var decimalScales = [...]uint64{
	1, 10, 100, 1000, 10000, 100000, 1000000, 10000000, 100000000, 1000000000,
	10000000000, 100000000000, 1000000000000, 10000000000000, 100000000000000,
	1000000000000000, 10000000000000000, 100000000000000000, 1000000000000000000,
}

// numberLess compares the decimal components separately to avoid overflow
// while scaling a whole signed magnitude.
func numberLess(a, b model.Number) bool {
	if a.Negative != b.Negative {
		return a.Negative
	}
	if a.Negative {
		a, b = b, a
	}
	aScale, bScale := decimalScales[a.FractionDigits], decimalScales[b.FractionDigits]
	aWhole, bWhole := a.Magnitude/aScale, b.Magnitude/bScale
	if aWhole != bWhole {
		return aWhole < bWhole
	}
	aFraction := a.Magnitude % aScale * decimalScales[maxDecimalFractionDigits-a.FractionDigits]
	bFraction := b.Magnitude % bScale * decimalScales[maxDecimalFractionDigits-b.FractionDigits]
	return aFraction < bFraction
}

func rangeText(intervals []model.Interval) string {
	var text textbuf.Buffer
	for index, interval := range intervals {
		if index != 0 {
			text.Byte('|')
		}
		text.Str(interval.Min.String())
		if numberLess(interval.Min, interval.Max) || numberLess(interval.Max, interval.Min) {
			text.Str("..").Str(interval.Max.String())
		}
	}
	return text.String()
}
