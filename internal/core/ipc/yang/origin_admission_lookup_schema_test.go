// Design: docs/architecture/api/process-protocol.md -- complete accepted-record lookup schema.
package yang

import (
	"reflect"
	"regexp"
	"testing"

	goyang "github.com/openconfig/goyang/pkg/yang"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Groupings and nested fields must describe every public value exactly, rather
// than accepting a callback name whose raw accepted source facts are missing.
func TestOriginAdmissionLookupSchemaMatchesPublicValues(t *testing.T) {
	statements, err := goyang.Parse(ZePluginCallback.SourceText(), "ze-plugin-callback.yang")
	require.NoError(t, err)
	module := identitySchemaChild(t, statements, "module", "ze-plugin-callback")
	identity := identitySchemaChild(t, module.SubStatements(), "grouping", "origin-admission-identity")
	fields := originSchemaFields(t, identity)
	require.ElementsMatch(t, append(fields, "deadline-ms"), originSchemaJSONFields(reflect.TypeFor[rpc.OriginAdmissionLookupInput]()))
	require.ElementsMatch(t, append(fields, "state", "snapshot"), originSchemaJSONFields(reflect.TypeFor[rpc.OriginAdmissionLookupOutput]()))
	snapshot := identitySchemaChild(t, module.SubStatements(), "grouping", "origin-admission-snapshot")
	require.ElementsMatch(t, originSchemaFields(t, snapshot), originSchemaJSONFields(reflect.TypeFor[rpc.OriginAdmissionSnapshot]()))
	engine, err := goyang.Parse(ZePluginEngine.SourceText(), "ze-plugin-engine.yang")
	require.NoError(t, err)
	engineModule := identitySchemaChild(t, engine, "module", "ze-plugin-engine")
	declaration := identitySchemaChild(t, engineModule.SubStatements(), "rpc", "declare-registration")
	input := identitySchemaChild(t, declaration.SubStatements(), "input", "")
	support := identitySchemaChild(t, input.SubStatements(), "leaf", "origin-admission-lookup")
	identitySchemaChild(t, support.SubStatements(), "type", "boolean")
	identitySchemaChild(t, support.SubStatements(), "default", "false")
}

// VALIDATES: origin-admission-identity leaf family admits IPv4 and IPv6 unicast
// and multicast families and rejects other family strings.
// PREVENTS: YANG schema drifting back to unicast-only length or pattern bounds.
func TestOriginAdmissionLookupFamilySchemaAdmitsMulticast(t *testing.T) {
	statements, err := goyang.Parse(ZePluginCallback.SourceText(), "ze-plugin-callback.yang")
	require.NoError(t, err)
	module := identitySchemaChild(t, statements, "module", "ze-plugin-callback")
	identity := identitySchemaChild(t, module.SubStatements(), "grouping", "origin-admission-identity")
	famLeaf := identitySchemaChild(t, identity.SubStatements(), "leaf", "family")
	famType := identitySchemaChild(t, famLeaf.SubStatements(), "type", "string")
	identitySchemaChild(t, famType.SubStatements(), "length", "12..14")
	patStmt := identitySchemaChild(t, famType.SubStatements(), "pattern", "ipv[46]/(unicast|multicast)")
	re, err := regexp.Compile("^(" + patStmt.Argument + ")$")
	require.NoError(t, err)
	for _, valid := range []string{"ipv4/unicast", "ipv6/unicast", "ipv4/multicast", "ipv6/multicast"} {
		require.True(t, re.MatchString(valid), valid)
		require.GreaterOrEqual(t, len(valid), 12)
		require.LessOrEqual(t, len(valid), 14)
	}
	for _, invalid := range []string{"ipv4/labeled-unicast", "l2vpn/evpn", "ipv4/flowspec", ""} {
		require.False(t, re.MatchString(invalid), invalid)
	}
}
