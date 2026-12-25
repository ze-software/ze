package config

import (
	"slices"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestLoadConfigRefusesAnInvalidCustomValidatorValue is AC-1: LoadConfig applies
// the registered custom validation walk and refuses a value it rejects.
//
// The input passes the YANG schema on its own. `bus/endpoint/internal` is
// `type string` in internal/component/plugin/yang/ze-plugin-conf.yang, so this
// name is well typed and only ValidateBusConfig / InternalPluginNameValidator
// can refuse it. Revert LoadConfig's refuseInvalidCustomSections call and this
// test goes red, which is what makes it evidence rather than decoration.
func TestLoadConfigRefusesAnInvalidCustomValidatorValue(t *testing.T) {
	const src = `bus {
	endpoint p1 {
		internal no-such-plugin-here
	}
}
`
	_, err := LoadConfig(src, "test.conf", nil)
	if err == nil {
		t.Fatal("LoadConfig accepted a config the internal-plugin-name validator refuses")
	}
	msg := err.Error()
	for _, want := range []string{
		"config validation failed",
		"bus",
		"no-such-plugin-here",
		"unknown compiled-in plugin",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not name %q: %s", want, msg)
		}
	}
}

// TestLoadConfigRefusesADelegationSourceOffTheBox drives the delegation-source
// rule from the entry point an operator reaches, rather than from the
// validator function. The goal is that `ze:validate "delegation-source-url"`
// RUNS: the annotation is spelled the same whether the walk visits its section
// or not, and `system` was outside validatedSections until 2026-09-03, which
// made every rule under it inert while its unit test stayed green.
//
// Method: load a config naming a mirror on plain HTTP off the box, which the
// leaf's own `pattern "https?://.+"` accepts, so only the custom validator can
// refuse it. Drop "system" from validatedSections and this goes red.
func TestLoadConfigRefusesADelegationSourceOffTheBox(t *testing.T) {
	const src = `system {
	rir {
		delegation-source ripencc {
			url "http://mirror.example.com/delegated-ripencc-extended-latest";
			source-address auto;
		}
	}
}
`
	_, err := LoadConfig(src, "test.conf", nil)
	if err == nil {
		t.Fatal("LoadConfig accepted a delegation source the fetch rule refuses")
	}
	msg := err.Error()
	for _, want := range []string{"system", "delegation source", "mirror.example.com"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not name %q: %s", want, msg)
		}
	}
}

// TestLoadConfigAcceptsALoopbackDelegationSource is the other half: plain HTTP
// from the host itself is what an on-box mirror and the functional test both
// need, so the walk MUST NOT refuse it.
func TestLoadConfigAcceptsALoopbackDelegationSource(t *testing.T) {
	const src = `system {
	rir {
		delegation-source ripencc {
			url "http://127.0.0.1:8080/delegated-ripencc-extended-latest";
			source-address auto;
		}
	}
}
`
	if _, err := LoadConfig(src, "test.conf", nil); err != nil {
		t.Fatalf("LoadConfig refused a loopback delegation source: %v", err)
	}
}

// TestLoadConfigAcceptsAValidConfigUnchanged is AC-4: a config whose values every
// registered validator accepts still loads, and loads to the tree it always did.
// The interface section is in validatedSections and carries a mac-address
// ze:validate binding, so this input goes through the new walk, not around it.
func TestLoadConfigAcceptsAValidConfigUnchanged(t *testing.T) {
	const src = `interface {
	backend kernel;
	ethernet eth0 {
		mac {
			address 02:00:00:00:00:02;
		}
	}
}
`
	result, err := LoadConfig(src, "test.conf", nil)
	if err != nil {
		t.Fatalf("LoadConfig refused a valid config: %v", err)
	}
	if result == nil || result.Tree == nil {
		t.Fatal("LoadConfig returned no tree")
	}
	if c := result.Tree.GetContainer("interface"); c == nil {
		t.Error("the interface section did not survive the load")
	}
}

// TestSectionValidationErrorRedactsASensitiveLeaf proves a refusal never prints
// the value of a leaf the schema marks sensitive. The message reaches stderr and
// the startup log, so a validator bound to a secret must not leak it there.
func TestSectionValidationErrorRedactsASensitiveLeaf(t *testing.T) {
	e := SectionValidationError{
		Section:   "isis",
		Sensitive: true,
		Err: yang.ValidationError{
			Path:    "isis/authentication/key-chain[kc1]/key[1]/secret",
			Type:    yang.ErrTypeType,
			Message: `"hunter2" is not acceptable`,
		},
	}
	msg := e.Message()
	if strings.Contains(msg, "hunter2") {
		t.Errorf("a sensitive value reached the message: %s", msg)
	}
	if !strings.Contains(msg, "sensitive value redacted") {
		t.Errorf("message does not say the value was redacted: %s", msg)
	}
	if !strings.Contains(msg, "isis") || !strings.Contains(msg, "key[1]/secret") {
		t.Errorf("message does not name the section and the leaf: %s", msg)
	}
}

// TestSectionValidationErrorKeepsAMissingSensitiveLeafReason proves a missing
// sensitive leaf is reported as missing. There is no value to redact, and the
// redacted form ("missing validation failed") told the operator neither that
// the key was absent nor how to set it.
func TestSectionValidationErrorKeepsAMissingSensitiveLeafReason(t *testing.T) {
	reason := `mandatory field "key" is missing: add it with ` + "`set system authentication tacacs server 127.0.0.1 key <value>`"
	e := SectionValidationError{
		Section:   "system",
		Sensitive: true,
		Err: yang.ValidationError{
			Path:    "system/authentication/tacacs/server[127.0.0.1]/key",
			Type:    yang.ErrTypeMissing,
			Message: reason,
		},
	}
	msg := e.Message()
	if !strings.Contains(msg, reason) {
		t.Errorf("the missing-leaf reason was replaced: %s", msg)
	}
	if strings.Contains(msg, "redacted") {
		t.Errorf("a missing leaf was redacted as if it held a value: %s", msg)
	}
}

// TestIsSensitiveLeafReadsTheProducersPathSeparator pins the redaction lookup to
// the shape the walk really emits. walkTree
// (internal/component/config/yang/validator.go) joins each child onto its parent
// with Byte('/'), and SensitiveKeys (schema.go) keys the map on the bare leaf
// name. The copy this function replaced split the path on ".", so it matched
// nothing the walk produces: every sensitive leaf that failed printed its value
// into stderr and the startup log while Message() promised it would not.
func TestIsSensitiveLeafReadsTheProducersPathSeparator(t *testing.T) {
	keys := map[string]bool{"secret": true}
	cases := []struct {
		path string
		want bool
	}{
		{"isis/authentication/key-chain[kc1]/key[1]/secret", true},
		{"l2tp/tunnel[t1]/secret", true},
		{"secret", true},
		{"isis/hostname", false},
		{"isis/authentication/key-chain[kc1]/key[1]/algorithm", false},
	}
	for _, c := range cases {
		if got := isSensitiveLeaf(c.path, keys); got != c.want {
			t.Errorf("isSensitiveLeaf(%q) = %v, want %v", c.path, got, c.want)
		}
	}
}

// TestValidatedSectionsExcludesBGP records why the list stops where it does. BGP
// is re-checked at startup by PeersFromConfigTree
// (internal/component/bgp/config/peers.go), which startup reaches directly from
// CreateReactorFromTree (internal/component/bgp/config/loader_create.go).
// infra.ValidateBGPPeers is the OFFLINE door onto the same walk, and neither of
// its two non-test callers is the startup path. Adding bgp here would arm
// AddressFamilyValidator over registry.FamilyMap(), which omits the builtin
// families (plan/journal/gate-excludes-part-of-its-population.md).
func TestValidatedSectionsExcludesBGP(t *testing.T) {
	for _, s := range validatedSections {
		if s == "bgp" || s == "redistribute" {
			t.Errorf("%q is in validatedSections; widening to it is gated on the "+
				"AddressFamilyValidator defect, not on this spec", s)
		}
	}
}

// TestValidatedSectionsIncludesService pins the 2026-09-02 widening. The goal
// is that a ze:validate annotation under `service` actually runs; the method is
// to read the list the walk iterates, because that membership is the whole
// mechanism. Before the widening, `ze config validate` accepted a DHCP
// `default-router` of 2001:db8::1 against `ze:validate "ipv4-address"`, and the
// annotation still passed CheckAllValidatorsRegistered, so nothing anywhere
// reported the gap. Drop "service" from validatedSections and this goes red.
//
// `service` is safe to walk where `bgp` and `redistribute` are not: the only
// validator names under it are ipv4-address and ipv4-prefix, both pure form
// checks that read no registry and depend on no startup order.
func TestValidatedSectionsIncludesService(t *testing.T) {
	if slices.Contains(validatedSections, "service") {
		return
	}
	t.Error("\"service\" is absent from validatedSections, so every ze:validate under it is inert")
}

// TestSectionValidationErrorKeepsSecretRedactedCustomValidator proves that
// CustomValidator.RedactsSecret is fail-closed across applyCustomValidators and
// SectionValidationError.Message on a ze:sensitive leaf.
//
// VALIDATES: (1) RedactsSecret: true with a secret-safe opererr refusal keeps
// its full problem/why/fix text through applyCustomValidators and Message;
// (2) RedactsSecret: false still fails closed to the generic redacted message;
// (3) RedactsSecret: true whose error accidentally echoes the non-empty secret
// still fails closed to the generic redacted message.
// PREVENTS: a sensitive custom-validator refusal either losing its operator fix
// or leaking a plaintext secret into CLI output or startup logs.
func TestSectionValidationErrorKeepsSecretRedactedCustomValidator(t *testing.T) {
	const (
		module = `module ze-secret-custom-validator-conf {
		namespace "urn:ze:secret-custom-validator:conf";
		prefix scv;
		import ze-extensions { prefix ze; }
		container probe {
			leaf secret-token {
				type string;
				ze:sensitive;
				ze:validate "probe-secret-check";
			}
		}
	}`
		secretInput     = "s3\tcret-value"
		genericRedacted = "type validation failed (sensitive value redacted)"
	)

	loader := compiler.NewLoader()
	if err := loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions); err != nil {
		t.Fatalf("load embedded YANG: %v", err)
	}
	if err := loader.AddModuleFromText("ze-secret-custom-validator-conf.yang", module); err != nil {
		t.Fatalf("add local sensitive validator module: %v", err)
	}
	resolved, err := loader.Resolve()
	if err != nil {
		t.Fatalf("resolve local sensitive validator module: %v", err)
	}

	safeRefusal := opererr.New(
		"probe secret holds a control character",
		"control characters cannot be sent over the wire",
		"set probe secret-token <a secret without control characters>",
	)
	leakyRefusal := opererr.New(
		"probe secret "+secretInput+" is rejected",
		"the value failed validation",
		"set probe secret-token <a valid secret>",
	)

	cases := []struct {
		name           string
		cv             yang.CustomValidator
		wantRedactedOK bool
		wantContains   []string
		wantAbsent     []string
	}{
		{
			name: "redacts_secret_true_preserves_safe_opererr",
			cv: yang.CustomValidator{
				RedactsSecret: true,
				ValidateFn: func(_ string, _ any) error {
					return safeRefusal
				},
			},
			wantRedactedOK: true,
			wantContains: []string{
				"probe: probe/secret-token: ",
				safeRefusal.Error(),
			},
			wantAbsent: []string{
				secretInput,
				genericRedacted,
			},
		},
		{
			name: "redacts_secret_false_fails_closed",
			cv: yang.CustomValidator{
				RedactsSecret: false,
				ValidateFn: func(_ string, _ any) error {
					return leakyRefusal
				},
			},
			wantRedactedOK: false,
			wantContains: []string{
				"probe: probe/secret-token: " + genericRedacted,
			},
			wantAbsent: []string{
				secretInput,
				"is rejected",
			},
		},
		{
			name: "redacts_secret_true_leaking_plaintext_fails_closed",
			cv: yang.CustomValidator{
				RedactsSecret: true,
				ValidateFn: func(_ string, _ any) error {
					return leakyRefusal
				},
			},
			wantRedactedOK: false,
			wantContains: []string{
				"probe: probe/secret-token: " + genericRedacted,
			},
			wantAbsent: []string{
				secretInput,
				"is rejected",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reg := yang.NewValidatorRegistry()
			reg.Register("probe-secret-check", tc.cv)
			validator := yang.NewValidator(resolved)
			validator.SetRegistry(reg)

			errs := validator.ValidateTreeAllModules("probe", map[string]any{"secret-token": secretInput})
			if len(errs) != 1 {
				t.Fatalf("ValidateTreeAllModules returned %d errors, want 1: %v", len(errs), errs)
			}
			if errs[0].HoldsOperatorError() {
				t.Errorf("ErrTypeType custom validator must keep HoldsOperatorError() false")
			}
			if got := errs[0].SecretRedacted(); got != tc.wantRedactedOK {
				t.Errorf("SecretRedacted() = %v, want %v", got, tc.wantRedactedOK)
			}

			sectionErr := SectionValidationError{Section: "probe", Sensitive: true, Err: errs[0]}
			msg := sectionErr.Message()
			for _, want := range tc.wantContains {
				if !strings.Contains(msg, want) {
					t.Errorf("Message() missing %q:\n%s", want, msg)
				}
			}
			for _, forbidden := range tc.wantAbsent {
				if strings.Contains(msg, forbidden) {
					t.Errorf("Message() must not contain %q:\n%s", forbidden, msg)
				}
			}
		})
	}
}
