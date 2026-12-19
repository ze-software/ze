package config

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestIPFormValidators covers the two validators a leaf names when it takes
// either address family. The policy-route next-hop leaf names one of them in a
// section no walk reaches, so this test reads the registry, as a walk does.
//
// VALIDATES: `ip-prefix` and `ip-address` are registered, accept both families
// and every form the static parser accepts, and refuse any other value with an
// operator error that names the value and leaves the leaf's path out.
// PREVENTS: an IPv4 typo reported as a bad IPv6 value.
func TestIPFormValidators(t *testing.T) {
	const (
		path          = "routing-table[lns]/static"
		prefixProblem = " is not an IPv4 or IPv6 prefix"
		prefixAdvice  = "\nZe reads this value as an address and a prefix length" +
			"\nfix: write it as <address>/<length>, such as 10.0.0.0/8 or 2001:db8::/32"
		addressProblem = " is not an IPv4 or IPv6 address"
		addressAdvice  = "\nZe reads this value as one address, not as a host name or a prefix" +
			"\nfix: write one address, such as 192.0.2.1 or 2001:db8::1"
	)
	reg := yang.NewValidatorRegistry()
	RegisterValidators(reg)

	cases := []struct {
		validator string
		value     string
		want      string // the whole refusal; "" means accepted
	}{
		{validator: "ip-prefix", value: "10.0.0.0/8"},
		{validator: "ip-prefix", value: "10.0.0.1/8"},
		{validator: "ip-prefix", value: "0.0.0.0/0"},
		{validator: "ip-prefix", value: "2001:db8::/32"},
		{validator: "ip-prefix", value: "10.0.0.999/8", want: `"10.0.0.999/8"` + prefixProblem + prefixAdvice},
		{validator: "ip-prefix", value: "10.0.0.0/33", want: `"10.0.0.0/33"` + prefixProblem + prefixAdvice},
		{validator: "ip-prefix", value: "2001:db8::/129", want: `"2001:db8::/129"` + prefixProblem + prefixAdvice},
		{validator: "ip-prefix", value: "10.0.0.1", want: `"10.0.0.1"` + prefixProblem + prefixAdvice},
		{validator: "ip-prefix", value: "", want: `""` + prefixProblem + prefixAdvice},

		{validator: "ip-address", value: "192.0.2.1"},
		{validator: "ip-address", value: "2001:db8::1"},
		{validator: "ip-address", value: "fe80::1%eth0"},
		{validator: "ip-address", value: "192.0.2.999", want: `"192.0.2.999"` + addressProblem + addressAdvice},
		{validator: "ip-address", value: "2001:db8::g", want: `"2001:db8::g"` + addressProblem + addressAdvice},
		{validator: "ip-address", value: "192.0.2.1/32", want: `"192.0.2.1/32"` + addressProblem + addressAdvice},
		{validator: "ip-address", value: "gateway.example", want: `"gateway.example"` + addressProblem + addressAdvice},
		{validator: "ip-address", value: "", want: `""` + addressProblem + addressAdvice},
	}
	for _, tc := range cases {
		t.Run(tc.validator+" "+tc.value, func(t *testing.T) {
			validator := reg.Get(tc.validator)
			if validator == nil {
				t.Fatalf("%q is not registered, so a leaf naming it stops ze at start", tc.validator)
			}
			err := validator.ValidateFn(path, tc.value)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("a value the static parser accepts was refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("the value was accepted")
			}
			if err.Error() != tc.want {
				t.Errorf("refusal:\n%s\nwant:\n%s", err, tc.want)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("the refusal is a %T, want an operator error", err)
			}
		})
	}
}
