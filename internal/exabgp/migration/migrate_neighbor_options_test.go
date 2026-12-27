// Design: docs/exabgp/exabgp-migration.md -- ExaBGP 4.2/5.0/6.0 neighbor options migration and refusals
// Related: migrate_neighbor_options.go -- parseExaBGPBool, applyNeighborOptions
// Related: yang/exabgp.yang -- neighbor-fields grouping

package migration

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/rib"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/role/yang"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	_ "github.com/ze-software/ze/internal/component/hub/yang"
	_ "github.com/ze-software/ze/internal/component/plugin/yang"
)

// validateMigratedZeConfig parses output against Ze's compiled BGP + role YANG
// schema and runs custom section validation to prove `ze config validate`
// accepts the migrated peer.
func validateMigratedZeConfig(t *testing.T, output string) *config.Tree {
	t.Helper()
	reparsed, err := config.ParseTreeWithYANG(output, nil)
	require.NoError(t, err, "Ze YANG parser refused migrated config:\n%s", output)
	errs, valErr := config.ValidateCustomSections(reparsed)
	require.NoError(t, valErr, "ValidateCustomSections error:\n%s", output)
	require.Empty(t, errs, "ValidateCustomSections findings:\n%s", output)
	return reparsed
}

func optionNeighbor(extra string) string {
	return "neighbor 10.0.0.1 {\n" +
		"\trouter-id 1.1.1.1;\n" +
		"\tlocal-address 10.0.0.2;\n" +
		"\tlocal-as 65001;\n" +
		"\tpeer-as 65002;\n" +
		extra +
		"}\n"
}

func migrateOptionAndValidate(t *testing.T, input string) (string, *MigrateResult) {
	t.Helper()
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err, "parse failed for:\n%s", input)
	result, err := MigrateFromExaBGP(tree)
	require.NoError(t, err, "migrate failed for:\n%s", input)
	output, err := Render(result.Tree)
	require.NoError(t, err, "render failed for:\n%s", input)
	validateMigratedZeConfig(t, output)
	return output, result
}

func requireNamedRefusal(t *testing.T, input string, mustContain ...string) {
	t.Helper()
	tree, err := ParseExaBGPConfig(input)
	require.NoError(t, err, "expected ExaBGP option to parse (never refused as unknown field):\n%s", input)
	_, err = MigrateFromExaBGP(tree)
	require.Error(t, err, "expected migration refusal for:\n%s", input)
	assert.False(t, config.RefusesUnknownNode(err), "expected named refusal, not unknown-node error: %v", err)
	assert.NotContains(t, err.Error(), "unknown field")
	for _, want := range mustContain {
		assert.Contains(t, err.Error(), want)
	}
}

// TestMigrateEveryNeighborOption proves AC-11 across every neighbor option in
// ExaBGP 4.2, 5.0, and 6.0: options with Ze equivalents migrate cleanly and
// validate against Ze's compiled BGP + role schema, unsupported options and
// disallowed values refuse by name (never as unknown fields), no-op values are
// accepted, boolean spellings and bare flags work everywhere, missing
// `local-address` writes `connection { local { ip auto; } }`, removed
// `ttl-security` is refused as unknown, and bogus keys fail with KeywordHint.
//
// VALIDATES: AC-11.
// PREVENTS: declared ExaBGP neighbor options being misreported as unknown
// fields, invalid Ze output on omitted local-address or role blocks, silent
// drops of unsupported ExaBGP options, or secret leakage in MD5/TCP-AO errors.
func TestMigrateEveryNeighborOption(t *testing.T) {
	t.Run("connect-port", func(t *testing.T) {
		output, result := migrateOptionAndValidate(t, optionNeighbor("\tconnect 1179;\n"))
		port, ok := peerLeaf(t, result, "connection", "remote", "port")
		require.True(t, ok, "missing connection > remote > port:\n%s", output)
		assert.Equal(t, "1179", port)

		for _, bad := range []string{"0", "65536", "70000"} {
			_, err := ParseExaBGPConfig(optionNeighbor("\tconnect " + bad + ";\n"))
			require.Error(t, err, "connect %s must be refused", bad)
			assert.Contains(t, err.Error(), "connect")
		}
	})

	t.Run("listen-port-and-md5-ip-warning", func(t *testing.T) {
		output, result := migrateOptionAndValidate(t, optionNeighbor("\tlisten 1790;\n"))
		port, ok := peerLeaf(t, result, "connection", "local", "port")
		require.True(t, ok, "missing connection > local > port:\n%s", output)
		assert.Equal(t, "1790", port)

		_, diffResult := migrateOptionAndValidate(t, optionNeighbor("\tmd5-password secret;\n\tmd5-ip 10.0.0.3;\n\tlisten 1790;\n"))
		foundListenWarn := false
		for _, w := range diffResult.Warnings {
			if strings.Contains(w, "listen") && strings.Contains(w, "10.0.0.3") && strings.Contains(w, "10.0.0.2") {
				foundListenWarn = true
			}
		}
		assert.True(t, foundListenWarn, "expected listen warning when md5-ip differs from local-address; warnings=%v", diffResult.Warnings)

		for _, bad := range []string{"0", "70000"} {
			_, err := ParseExaBGPConfig(optionNeighbor("\tlisten " + bad + ";\n"))
			require.Error(t, err, "listen %s must be refused", bad)
			assert.Contains(t, err.Error(), "listen")
		}
	})

	t.Run("outgoing-ttl", func(t *testing.T) {
		_, res := migrateOptionAndValidate(t, optionNeighbor("\toutgoing-ttl 64;\n"))
		got, ok := peerLeaf(t, res, "connection", "ttl", "set")
		require.True(t, ok)
		assert.Equal(t, "64", got)

		_, resZero := migrateOptionAndValidate(t, optionNeighbor("\toutgoing-ttl 0;\n"))
		gotZero, ok := peerLeaf(t, resZero, "connection", "ttl", "set")
		require.True(t, ok)
		assert.Equal(t, "0", gotZero)

		for _, noop := range []string{"false", "disable", "disabled"} {
			_, r := migrateOptionAndValidate(t, optionNeighbor("\toutgoing-ttl "+noop+";\n"))
			_, hasSet := peerLeaf(t, r, "connection", "ttl", "set")
			assert.False(t, hasSet, "outgoing-ttl %s must be a no-op", noop)
		}

		for _, bad := range []string{"256", "-1", "bogus"} {
			requireNamedRefusal(t, optionNeighbor("\toutgoing-ttl "+bad+";\n"), "outgoing-ttl", bad)
		}
	})

	t.Run("incoming-ttl-and-gtsm", func(t *testing.T) {
		// incoming-ttl alone sets min AND set 255 (ExaBGP 5.0/6.0 sending_ttl GTSM).
		_, resGTSM := migrateOptionAndValidate(t, optionNeighbor("\tincoming-ttl 255;\n"))
		minTTL, ok := peerLeaf(t, resGTSM, "connection", "ttl", "min")
		require.True(t, ok)
		assert.Equal(t, "255", minTTL)
		setTTL, ok := peerLeaf(t, resGTSM, "connection", "ttl", "set")
		require.True(t, ok)
		assert.Equal(t, "255", setTTL)

		// incoming-ttl with outgoing-ttl 0 or disable still writes set 255.
		for _, outOff := range []string{"0", "disable", "disabled", "false"} {
			_, r := migrateOptionAndValidate(t, optionNeighbor("\toutgoing-ttl "+outOff+";\n\tincoming-ttl 250;\n"))
			gotMin, _ := peerLeaf(t, r, "connection", "ttl", "min")
			gotSet, _ := peerLeaf(t, r, "connection", "ttl", "set")
			assert.Equal(t, "250", gotMin)
			assert.Equal(t, "255", gotSet)
		}

		// Explicit non-zero outgoing-ttl is preserved alongside incoming-ttl.
		_, resBoth := migrateOptionAndValidate(t, optionNeighbor("\toutgoing-ttl 64;\n\tincoming-ttl 254;\n"))
		gotMin, _ := peerLeaf(t, resBoth, "connection", "ttl", "min")
		gotSet, _ := peerLeaf(t, resBoth, "connection", "ttl", "set")
		assert.Equal(t, "254", gotMin)
		assert.Equal(t, "64", gotSet)

		// 0, false, disable, disabled are no-ops.
		for _, noop := range []string{"0", "false", "disable", "disabled"} {
			_, r := migrateOptionAndValidate(t, optionNeighbor("\tincoming-ttl "+noop+";\n"))
			_, hasMin := peerLeaf(t, r, "connection", "ttl", "min")
			_, hasSet := peerLeaf(t, r, "connection", "ttl", "set")
			assert.False(t, hasMin, "incoming-ttl %s must be a no-op", noop)
			assert.False(t, hasSet, "incoming-ttl %s must not write set", noop)
		}

		for _, bad := range []string{"256", "bogus"} {
			requireNamedRefusal(t, optionNeighbor("\tincoming-ttl "+bad+";\n"), "incoming-ttl", bad)
		}
	})

	t.Run("md5-base64", func(t *testing.T) {
		// False spellings keep plain md5-password untouched.
		for _, off := range []string{"false", "disable", "disabled", "no", "0"} {
			_, r := migrateOptionAndValidate(t, optionNeighbor("\tmd5-password plainpass;\n\tmd5-base64 "+off+";\n"))
			pw, _ := peerLeaf(t, r, "connection", "md5", "password")
			assert.Equal(t, "plainpass", pw)
		}

		// True spellings and bare flag base64-decode md5-password.
		encoded := base64.StdEncoding.EncodeToString([]byte("hello world"))
		for _, line := range []string{"\tmd5-base64 true;\n", "\tmd5-base64 enabled;\n", "\tmd5-base64;\n"} {
			_, r := migrateOptionAndValidate(t, optionNeighbor("\tmd5-password \""+encoded+"\";\n"+line))
			pw, _ := peerLeaf(t, r, "connection", "md5", "password")
			assert.Equal(t, "hello world", pw)
		}

		// auto is refused by name (MD5_BASE64_AUTO_REMOVED).
		requireNamedRefusal(t, optionNeighbor("\tmd5-password secret;\n\tmd5-base64 auto;\n"), "md5-base64", "auto", "MD5_BASE64_AUTO_REMOVED")

		// Invalid base64 refused without leaking the secret value.
		badB64 := "not!!valid!!secret!!"
		tree, err := ParseExaBGPConfig(optionNeighbor("\tmd5-password \"" + badB64 + "\";\n\tmd5-base64 true;\n"))
		require.NoError(t, err)
		_, err = MigrateFromExaBGP(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "md5-base64")
		assert.NotContains(t, err.Error(), badB64)

		// >80 decoded bytes refused without leaking secret.
		tooLongPlain := strings.Repeat("Z", 81)
		tooLongB64 := base64.StdEncoding.EncodeToString([]byte(tooLongPlain))
		tree, err = ParseExaBGPConfig(optionNeighbor("\tmd5-password \"" + tooLongB64 + "\";\n\tmd5-base64 true;\n"))
		require.NoError(t, err)
		_, err = MigrateFromExaBGP(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "80 octets")
		assert.NotContains(t, err.Error(), tooLongPlain)
		assert.NotContains(t, err.Error(), tooLongB64)

		// Non-UTF-8 and NUL/control bytes refused without leaking secret.
		for _, rawBytes := range [][]byte{{0xff, 0xfe}, []byte("ab\x00cd"), []byte("ab\ncd"), []byte("ab\x7fcd")} {
			b64 := base64.StdEncoding.EncodeToString(rawBytes)
			tree, err = ParseExaBGPConfig(optionNeighbor("\tmd5-password \"" + b64 + "\";\n\tmd5-base64 true;\n"))
			require.NoError(t, err)
			_, err = MigrateFromExaBGP(tree)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "md5-password")
			assert.NotContains(t, err.Error(), b64)
		}
	})

	t.Run("peer-address", func(t *testing.T) {
		// Bare IP override.
		_, res := migrateOptionAndValidate(t, optionNeighbor("\tpeer-address 10.0.0.9;\n"))
		peer := findPeerByRemoteIP(t, res.Tree, "10.0.0.9")
		require.NotNil(t, peer, "expected remote IP overridden to 10.0.0.9")
		assert.Nil(t, findPeerByRemoteIP(t, res.Tree, "10.0.0.1"))

		// Host /32 prefix override strips mask so Ze validates it.
		_, res32 := migrateOptionAndValidate(t, optionNeighbor("\tpeer-address 10.0.0.10/32;\n"))
		require.NotNil(t, findPeerByRemoteIP(t, res32.Tree, "10.0.0.10"))

		// IPv6 peer-address override triggers writeOutRouterIDNextHop for IPv4 next-hop self.
		ipv6Override := `neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-address 2001:db8::2;
	peer-address 2001:db8::9;
	local-as 65001;
	peer-as 65002;
	static {
		route 192.0.2.0/24 next-hop self;
	}
}
`
		_, res6 := migrateOptionAndValidate(t, ipv6Override)
		assert.Equal(t, "1.1.1.1", nextHopsByRoute(t, res6, "2001:db8::9")["add 192.0.2.0/24"])

		// Invalid or subnet prefix refused by name.
		requireNamedRefusal(t, optionNeighbor("\tpeer-address not-an-ip;\n"), "peer-address")
		requireNamedRefusal(t, optionNeighbor("\tpeer-address 10.0.0.0/24;\n"), "peer-address", "dynamic")
	})

	t.Run("role", func(t *testing.T) {
		for _, r := range []string{"provider", "rs", "rs-client", "customer", "peer"} {
			output, res := migrateOptionAndValidate(t, optionNeighbor("\trole {\n\t\tlocal "+r+";\n\t\tstrict enable;\n\t\tadd-meta disable;\n\t}\n"))
			gotRole, ok := peerLeaf(t, res, "role", "import")
			require.True(t, ok, "missing role > import:\n%s", output)
			assert.Equal(t, r, gotRole)
			gotStrict, ok := peerLeaf(t, res, "role", "strict")
			require.True(t, ok)
			assert.Equal(t, "true", gotStrict)
		}

		_, resStrictOff := migrateOptionAndValidate(t, optionNeighbor("\trole {\n\t\tlocal peer;\n\t\tstrict disable;\n\t}\n"))
		gotStrict, _ := peerLeaf(t, resStrictOff, "role", "strict")
		assert.Equal(t, "false", gotStrict)

		requireNamedRefusal(t, optionNeighbor("\trole {\n\t\tlocal customer;\n\t\tadd-meta enable;\n\t}\n"), "role", "add-meta")
		requireNamedRefusal(t, optionNeighbor("\trole {\n\t\tlocal customer;\n\t\totc enable;\n\t}\n"), "role", "otc", "RFC 9234 Section 5")
		requireNamedRefusal(t, optionNeighbor("\trole {\n\t\tstrict enable;\n\t}\n"), "role", "local")
	})

	t.Run("rate-limit", func(t *testing.T) {
		for _, noop := range []string{"0", "disable", "disabled"} {
			migrateOptionAndValidate(t, optionNeighbor("\trate-limit "+noop+";\n"))
		}
		requireNamedRefusal(t, optionNeighbor("\trate-limit 100;\n"), "rate-limit", "100")
		requireNamedRefusal(t, optionNeighbor("\trate-limit bogus;\n"), "rate-limit", "bogus")
	})

	t.Run("adj-rib-in", func(t *testing.T) {
		for _, off := range []string{"false", "disable", "disabled", "no", "0"} {
			migrateOptionAndValidate(t, optionNeighbor("\tadj-rib-in "+off+";\n"))
		}
		requireNamedRefusal(t, optionNeighbor("\tadj-rib-in true;\n"), "adj-rib-in")
		requireNamedRefusal(t, optionNeighbor("\tadj-rib-in;\n"), "adj-rib-in")
	})

	t.Run("adj-rib-out", func(t *testing.T) {
		for _, off := range []string{"false", "disable"} {
			_, r := migrateOptionAndValidate(t, optionNeighbor("\tadj-rib-out "+off+";\n"))
			assert.False(t, r.RIBInjected, "adj-rib-out %s must not inject bgp-rib", off)
		}
		for _, on := range []string{"\tadj-rib-out true;\n", "\tadj-rib-out;\n", "\tadj-rib-out enabled;\n"} {
			output, r := migrateOptionAndValidate(t, optionNeighbor(on))
			assert.True(t, r.RIBInjected, "adj-rib-out enabled must inject bgp-rib")
			assert.Contains(t, output, "internal bgp-rib")
		}
	})

	t.Run("source-interface", func(t *testing.T) {
		requireNamedRefusal(t, optionNeighbor("\tsource-interface eth0;\n"), "source-interface", "SO_BINDTODEVICE")
	})

	t.Run("confederation", func(t *testing.T) {
		requireNamedRefusal(t, optionNeighbor("\tconfederation {\n\t\tidentifier 65000;\n\t\tmembers [ 65001 65002 ];\n\t}\n"), "confederation", "RFC 5065")
	})

	t.Run("flow-validation", func(t *testing.T) {
		migrateOptionAndValidate(t, optionNeighbor("\tflow-validation disable;\n"))
		requireNamedRefusal(t, optionNeighbor("\tflow-validation enable;\n"), "flow-validation", "enable")
		requireNamedRefusal(t, optionNeighbor("\tflow-validation relaxed;\n"), "flow-validation", "relaxed")
	})

	t.Run("route-target-filter", func(t *testing.T) {
		for _, off := range []string{"false", "disable"} {
			migrateOptionAndValidate(t, optionNeighbor("\troute-target-filter "+off+";\n"))
		}
		requireNamedRefusal(t, optionNeighbor("\troute-target-filter true;\n"), "route-target-filter")
		requireNamedRefusal(t, optionNeighbor("\troute-target-filter;\n"), "route-target-filter")
	})

	t.Run("tcp-ao", func(t *testing.T) {
		input := optionNeighbor("\ttcp-ao {\n\t\tkeyid 1;\n\t\talgorithm hmac-sha-1;\n\t\tpassword topsecret-ao-key;\n\t\tbase64 false;\n\t}\n")
		tree, err := ParseExaBGPConfig(input)
		require.NoError(t, err)
		_, err = MigrateFromExaBGP(tree)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "tcp-ao")
		assert.Contains(t, err.Error(), "spec-tcp-ao-rfc5925")
		assert.NotContains(t, err.Error(), "topsecret-ao-key")
	})

	t.Run("exabgp-boolean-spellings-and-bare-flags", func(t *testing.T) {
		input := `template {
	neighbor base {
		passive;
		group-updates disabled;
	}
}
neighbor 10.0.0.1 {
	inherit base;
	router-id 1.1.1.1;
	local-address 10.0.0.2;
	local-as 65001;
	peer-as 65002;
	manual-eor 1;
	auto-flush 0;
	shutdown yes;
	enforce-first-as no;
}
`
		output, res := migrateOptionAndValidate(t, input)
		connect, _ := peerLeaf(t, res, "connection", "remote", "connect")
		accept, _ := peerLeaf(t, res, "connection", "local", "accept")
		groupUpdates, _ := peerLeaf(t, res, "behavior", "group-updates")
		manualEOR, _ := peerLeaf(t, res, "behavior", "manual-eor")
		enforceFirst, _ := peerLeaf(t, res, "session", "enforce-first-as")
		assert.Equal(t, "false", connect)
		assert.Equal(t, "true", accept)
		assert.Equal(t, "false", groupUpdates)
		assert.Equal(t, "true", manualEOR)
		assert.Equal(t, "false", enforceFirst)
		assert.Contains(t, output, "shutdown {")

		requireNamedRefusal(t, optionNeighbor("\tpassive maybe;\n"), "passive", "maybe")
	})

	t.Run("missing-local-address-writes-auto", func(t *testing.T) {
		const input = `neighbor 10.0.0.1 {
	router-id 1.1.1.1;
	local-as 65001;
	peer-as 65002;
}
`
		output, res := migrateOptionAndValidate(t, input)
		localIP, ok := peerLeaf(t, res, "connection", "local", "ip")
		require.True(t, ok, "missing connection > local > ip auto:\n%s", output)
		assert.Equal(t, "auto", localIP)
	})

	t.Run("removed-ttl-security-and-unknown-key-refused-with-hint", func(t *testing.T) {
		_, err := ParseExaBGPConfig(optionNeighbor("\tttl-security 255;\n"))
		require.Error(t, err)
		assert.True(t, config.RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
		assert.Contains(t, err.Error(), "ttl-security")

		_, err = ParseExaBGPConfig(optionNeighbor("\tlocal-addresss 10.0.0.2;\n"))
		require.Error(t, err)
		assert.True(t, config.RefusesUnknownNode(err), "expected unknown-node error, got: %v", err)
		assert.Contains(t, err.Error(), "local-addresss")
		assert.Contains(t, err.Error(), "did you mean local-address?")
	})
}
