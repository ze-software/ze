// VALIDATES: the flags `show bgp decode` and `show bgp encode` read are
//            declared once in the flag registry, under the local-data path and
//            the root spelling alike, with the value each takes; and
//            `--json`, which they do not declare, gets the ordinary refusal of
//            an undeclared flag, its fix the command's help.
// PREVENTS: a local route that refuses undeclared flags refusing a flag the
//           handler reads, a value-taking flag whose value the tail judgment
//           reads as a word of the command, and `ze bgp decode --json`
//           answering in a format a flag picked (ai/rules/cli.md).

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command/registry"
)

func TestBGPToolFlagsAreDeclaredOnBothPaths(t *testing.T) {
	cases := []struct {
		paths      []string
		valueTaken []string
		switches   []string
	}{
		{
			paths:      []string{pathDecode, "bgp decode"},
			valueTaken: []string{"--nlri", "-f", "--family", "--plugin"},
			switches:   []string{"--open", "--update", "--notification", "--keepalive"},
		},
		{
			paths:      []string{pathEncode, "bgp encode"},
			valueTaken: []string{"-f", "-a", "-z"},
			switches:   []string{"-i", "-n", "--no-header", "--asn4"},
		},
	}
	for _, tc := range cases {
		for _, path := range tc.paths {
			for _, name := range tc.valueTaken {
				flag, declared := registry.CommandFlag(path, name)
				require.True(t, declared, "%s does not declare %s", path, name)
				require.True(t, flag.TakesValue(), "%s %s takes the word after it", path, name)
			}
			for _, name := range tc.switches {
				flag, declared := registry.CommandFlag(path, name)
				require.True(t, declared, "%s does not declare %s", path, name)
				require.False(t, flag.TakesValue(), "%s %s takes no value", path, name)
			}
			_, declared := registry.CommandFlag(path, "--json")
			require.False(t, declared, "%s declares the rendering flag --json", path)
		}
	}
}

func TestBGPDecodeJSONFlagGetsTheOrdinaryRefusal(t *testing.T) {
	stdout, stderr, code := run(t, func() int { return cmdDecode([]string{"--json", keepaliveHex}) })
	require.Equal(t, 1, code)
	require.Empty(t, stdout, "nothing is decoded for a refused line")
	require.Contains(t, stderr, `unexpected flag "--json"`)
	require.Contains(t, stderr, `fix: show command help "show bgp decode"`)
	require.NotContains(t, stderr, "show bgp decode | json", "the refusal names a spelling in place of the flag")

	// A declared flag still reaches the decoder, and a help request its page.
	_, _, code = run(t, func() int { return cmdDecode([]string{"--keepalive", keepaliveHex}) })
	require.Equal(t, 0, code)
	_, stderr, code = run(t, func() int { return cmdDecode([]string{"--help"}) })
	require.Equal(t, 0, code)
	require.Contains(t, stderr, "ze bgp decode")

	// The local-data handler's parser no longer knows the flag either.
	answer := dataDecode(judged(t, pathDecode, "--json", keepaliveHex))
	require.Nil(t, answer.Payload)
	require.Equal(t, 2, answer.Code)
	require.Contains(t, answer.Diagnostic, "flag provided but not defined: -json\n")
}
