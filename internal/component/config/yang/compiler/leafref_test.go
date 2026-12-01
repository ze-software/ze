// Design: docs/architecture/config/yang-config-design.md -- cross-module leafrefs at compile and join.

package compiler_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	systemyang "github.com/ze-software/ze/internal/component/config/system/yang"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	busyang "github.com/ze-software/ze/internal/component/plugin/yang"
	"github.com/ze-software/ze/internal/test/externalyang"
)

const leafrefOwner = `module leafref-owner-conf {
    namespace "urn:test:leafref:owner";
    prefix owner;
    container anchor { leaf target { type uint8 { range "10..20"; } } }
}`

const leafrefGraft = `module leafref-graft-conf {
    namespace "urn:test:leafref:graft";
    prefix graft;
    import leafref-owner-conf { prefix owner; }
    augment "/owner:anchor" {
        leaf relative { type leafref { path "../owner:target"; } }
    }
}`

const leafrefLibrary = `module leafref-library {
    namespace "urn:test:leafref:library";
    prefix source;
    import leafref-owner-conf { prefix origin; }
    typedef foreign-ref {
        type leafref { path "/origin:anchor/origin:target"; }
    }
    grouping pair {
        leaf local { type uint8 { range "30..40"; } }
        leaf grouped { type leafref { path "../local"; } }
    }
}`

const leafrefConsumer = `module leafref-consumer-conf {
    namespace "urn:test:leafref:consumer";
    prefix consumer;
    import leafref-library { prefix library; }
    container selection {
        leaf imported { type library:foreign-ref; }
        uses library:pair;
    }
}`

const systemLeafrefAugment = `module acme-system-label-conf {
    namespace "urn:acme:system-label";
    prefix overlay;
    import ze-system-conf { prefix sys; }
    augment "/sys:system" {
        leaf label-id { type uint8 { range "50..60"; } }
    }
}`

const systemLabelUser = `module acme-system-reference-conf {
    namespace "urn:acme:system-reference";
    prefix client;
    import ze-system-conf { prefix sys; }
    import acme-system-label-conf { prefix overlay; }
    container acme-system-reference {
        leaf label { type leafref { path "/sys:system/overlay:label-id"; } }
    }
}`

// TestCrossModuleLeafrefs covers AC-22 from built-in source compilation to
// external joins, then checks values against each linked target.
func TestCrossModuleLeafrefs(t *testing.T) {
	t.Run("TACACS absolute references at generation", func(t *testing.T) {
		loader := compiler.NewLoader()
		for _, path := range []string{
			"../coreyang/ze-extensions.yang",
			"../coreyang/ze-types.yang",
			"../../system/yang/ze-system-conf.yang",
			"../../../authz/yang/ze-authz-conf.yang",
			"../../../tacacs/yang/ze-tacacs-conf.yang",
		} {
			require.NoError(t, loader.AddModuleFromFile(path))
		}
		_, linked, err := loader.Compile()
		require.NoError(t, err)
		validator := configyang.NewValidator(linked)
		mapping := map[string]any{"profile": []string{"operations"}, "login-service": "shell"}
		data := map[string]any{"system": map[string]any{
			"authentication": map[string]any{
				"tacacs-profile": map[string]any{"1": mapping},
			},
			"authorization": map[string]any{
				"profile":       map[string]any{"operations": map[string]any{}},
				"login-service": map[string]any{"shell": map[string]any{}},
			},
		}}
		require.Empty(t, validator.ValidateReferences(data))

		mapping["profile"] = []string{"missing"}
		mapping["login-service"] = "absent"
		refusals := validator.ValidateReferences(data)
		require.Len(t, refusals, 2)
		require.Equal(t, configyang.ErrTypeReference, refusals[0].Type)
		require.Equal(t, "system/authentication/tacacs-profile[1]/login-service", refusals[0].Path)
		require.Contains(t, refusals[0].Message, "/sys:system/authz:authorization/authz:login-service/authz:name")
		require.Equal(t, configyang.ErrTypeReference, refusals[1].Type)
		require.Equal(t, "system/authentication/tacacs-profile[1]/profile", refusals[1].Path)
		require.Contains(t, refusals[1].Message, "/sys:system/authz:authorization/authz:profile/authz:name")
	})

	loader := compiler.NewLoader()
	for _, source := range []struct{ file, text string }{
		{"leafref-owner-conf.yang", leafrefOwner},
		{"leafref-graft-conf.yang", leafrefGraft},
		{"leafref-library.yang", leafrefLibrary},
		{"leafref-consumer-conf.yang", leafrefConsumer},
	} {
		require.NoError(t, loader.AddModuleFromText(source.file, source.text))
	}
	_, linked, err := loader.Compile()
	require.NoError(t, err)
	validator := configyang.NewValidator(linked)
	for _, tc := range []struct {
		name     string
		path     string
		accepted string
		refused  string
	}{
		{"relative sibling in a graft", "anchor/relative", "10", "21"},
		{"typedef prefix from the defining module", "selection/imported", "20", "9"},
		{"grouping names in the using module", "selection/grouped", "30", "29"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			requireLeafrefRange(t, validator, tc.path, tc.accepted, tc.refused)
		})
	}

	builtin, err := configyang.Link([]*model.Module{
		coreyang.ZeExtensions, coreyang.ZeTypes, busyang.ZePluginConf, systemyang.ZeSystemConf,
	})
	require.NoError(t, err)
	t.Run("external reference to a built-in leaf", func(t *testing.T) {
		fixture := externalyang.Leafref()
		joined, err := joinLeafrefFixtures(builtin, configyang.ExternalModule{
			Plugin: "acme-leafref", Module: fixture.Name, Namespace: fixture.Namespace, Text: fixture.Text,
		})
		require.NoError(t, err)
		validator := configyang.NewValidator(joined)
		reference := map[string]any{"endpoint": "fixture-provider"}
		data := map[string]any{
			"acme-leafref": reference,
			"bus": map[string]any{"endpoint": map[string]any{
				"fixture-provider": map[string]any{},
			}},
		}
		require.Empty(t, validator.ValidateReferences(data))

		reference["endpoint"] = "absent"
		refusals := validator.ValidateReferences(data)
		require.Len(t, refusals, 1)
		require.Equal(t, configyang.ErrTypeReference, refusals[0].Type)
		require.Equal(t, "acme-leafref/endpoint", refusals[0].Path)
		require.Contains(t, refusals[0].Message, "/bus:bus/bus:endpoint/bus:name")
	})

	augment, err := compiler.ExternalModuleFromText("label-provider", systemLeafrefAugment)
	require.NoError(t, err)
	t.Run("external reference to a third module's augment", func(t *testing.T) {
		client, err := compiler.ExternalModuleFromText("label-client", systemLabelUser)
		require.NoError(t, err)
		joined, err := joinLeafrefFixtures(builtin, client, augment)
		require.NoError(t, err)
		requireLeafrefRange(t, configyang.NewValidator(joined), "acme-system-reference/label", "50", "61")
	})

	t.Run("prefix names a module the path's module does not import", func(t *testing.T) {
		text := strings.Replace(systemLabelUser, "    import acme-system-label-conf { prefix overlay; }\n", "", 1)
		client, err := compiler.ExternalModuleFromText("label-client", text)
		require.NoError(t, err)
		joined, err := joinLeafrefFixtures(builtin, client, augment)
		require.Nil(t, joined)
		require.ErrorIs(t, err, configyang.ErrLeafrefPath)
		require.ErrorContains(t, err, `prefix "overlay" of "overlay:label-id" is neither the prefix of module acme-system-reference-conf, where the path is written, nor one it imports`)
		require.ErrorContains(t, err, `add "import acme-system-label-conf { prefix overlay; }" to module acme-system-reference-conf and write "overlay:label-id"`)
	})
}

func requireLeafrefRange(t *testing.T, validator *configyang.Validator, path, accepted, refused string) {
	t.Helper()
	require.NoError(t, validator.Validate(path, accepted))
	err := validator.Validate(path, refused)
	var refusal *configyang.ValidationError
	require.ErrorAs(t, err, &refusal)
	require.Equal(t, configyang.ErrTypeRange, refusal.Type)
	require.Equal(t, path, refusal.Path)
}

func joinLeafrefFixtures(base *configyang.Resolved, declarations ...configyang.ExternalModule) (*configyang.Resolved, error) {
	compiled, err := compiler.CompileExternal(base, declarations)
	if err != nil {
		return nil, err
	}
	return configyang.Join(base, compiled, configyang.NewValidatorRegistry())
}
