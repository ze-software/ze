package managed

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	_ "github.com/ze-software/ze/internal/component/authz/yang" // the profile list a relay-profile names
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/config/system/yang" // the system section the profiles are written in
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/pkg/fleet"
	"github.com/ze-software/ze/pkg/zefs"
)

// relayProfileConfig is a managed device's configuration. RELAY stands for the
// relay-profile statement of its hub client block, PROFILES for what the system
// section holds.
const relayProfileConfig = `bus {
    hub {
        server local {
            ip 127.0.0.1;
            port 1790;
            secret "local-plugin-secret-of-32-characters";
        }
        client edge-01 {
            address 192.0.2.60;
            port 1791;
            secret "edge-01-hub-secret-of-32-characters!";
            source-address auto;
            RELAY
        }
    }
}
system {
    PROFILES
}
`

const (
	relayNocProfile = `authorization { profile noc { run { default-action allow; } } }`

	relayUnknownProblem = `bus hub client edge-01: relay-profile "ops" is not an authorization profile`
	relayFix            = `set bus hub client edge-01 relay-profile read-only`
	relayHubFix         = `on the hub: ze config edit client-edge-01.conf, then ` + relayFix + `, then commit`
	relayWhyBuiltin     = `the hub can run no command on this device until the leaf names one of: admin, read-only`
)

func relayConfig(relay, profiles string) string {
	return strings.NewReplacer("RELAY", relay, "PROFILES", profiles).Replace(relayProfileConfig)
}

// readRelayConfig reads text as validation and commit do.
func readRelayConfig(t *testing.T, text string) (*config.LoadConfigResult, error) {
	t.Helper()
	return config.ReadConfig(text, filepath.Join(t.TempDir(), "device.conf"), nil)
}

// TestRelayProfileValidation asks what becomes of each relay-profile value at
// validation, at start and in ze doctor, and whether the leaf touches the users
// who log in to the device.
//
// VALIDATES: spec-fleet-9 AC-14 -- validation, commit and reload refuse a
// relay-profile that names no profile, and a start keeps the client block and
// reports the leaf with its fix. AC-18 -- the leaf puts no command authorization
// in use for local users.
// PREVENTS: a mistyped profile that silently grants nothing; a mistyped profile
// that drops the client block, and with it the hub's configuration channel; a
// grant to the hub that locks out the device's own users.
func TestRelayProfileValidation(t *testing.T) {
	t.Run("accepted", func(t *testing.T) {
		for _, test := range []struct {
			name, relay, profiles, want string
		}{
			{"no leaf grants nothing", "", "", ""},
			{"built-in read-only", "relay-profile read-only;", "", "read-only"},
			{"built-in admin", "relay-profile admin;", "", "admin"},
			{"defined", "relay-profile noc;", relayNocProfile, "noc"},
		} {
			t.Run(test.name, func(t *testing.T) {
				result, err := readRelayConfig(t, relayConfig(test.relay, test.profiles))
				require.NoError(t, err)
				hub, err := config.ExtractHubConfig(result.Tree)
				require.NoError(t, err)
				require.Len(t, hub.Clients, 1)
				assert.Equal(t, test.want, hub.Clients[0].RelayProfile)
			})
		}
	})

	t.Run("refused", func(t *testing.T) {
		for _, test := range []struct {
			name, relay, profiles, problem, why string
		}{
			{"unknown", "relay-profile ops;", "", relayUnknownProblem, relayWhyBuiltin},
			{"unknown beside a defined one", "relay-profile ops;", relayNocProfile, relayUnknownProblem,
				`the hub can run no command on this device until the leaf names one of: admin, noc, read-only`},
			{"deactivated profile", "relay-profile noc;", strings.Replace(relayNocProfile, "profile noc", "inactive: profile noc", 1),
				`bus hub client edge-01: relay-profile "noc" is not an authorization profile`, relayWhyBuiltin},
			{"empty", `relay-profile "";`, "", `bus hub client edge-01: relay-profile is empty`, relayWhyBuiltin},
		} {
			t.Run(test.name, func(t *testing.T) {
				text := relayConfig(test.relay, test.profiles)
				_, validated := readRelayConfig(t, text)
				_, reloaded := config.LoadReloadConfig(text, filepath.Join(t.TempDir(), "device.conf"), nil, nil)
				for reader, err := range map[string]error{"validation": validated, "reload": reloaded} {
					require.Error(t, err, reader)
					refusal, ok := errors.AsType[*opererr.Error](err)
					require.True(t, ok, "%s: the refusal carries no operator error: %v", reader, err)
					assert.Equal(t, test.problem, refusal.Problem(), reader)
					assert.Equal(t, test.why, refusal.Why(), reader)
					assert.Equal(t, relayFix, refusal.Fix(), reader)
					coded, ok := errors.AsType[*config.CodedError](err)
					require.True(t, ok, "%s: the refusal carries no diagnostic code: %v", reader, err)
					assert.Equal(t, "doctor-managed-relay-profile-invalid", coded.Code, reader)
				}
			})
		}
	})

	t.Run("reserved name", func(t *testing.T) {
		tree, err := config.ParseTreeForValidation(relayConfig("relay-profile read-only;", ""))
		require.NoError(t, err)
		tree.GetContainerPath("bus/hub").GetList("client")["edge-01"].Set("relay-profile", aaa.ReservedRecoveryProfile)

		failures := validateRelayProfiles(tree)

		require.Len(t, failures, 1)
		assert.Equal(t, "bus/hub/client[edge-01]/relay-profile", failures[0].BlockPath)
		refusal, ok := errors.AsType[*opererr.Error](failures[0].Err)
		require.True(t, ok)
		assert.Equal(t, `bus hub client edge-01: relay-profile "\x00ze:recovery" is a name Ze reserves for itself`, refusal.Problem())
		assert.Equal(t, relayFix, refusal.Fix())
	})

	// MUTATION: drop either check of the name in judgeRelayProfile, or list every
	// name in the reason.
	t.Run("name the device cannot state to its hub", func(t *testing.T) {
		longest := strings.Repeat("p", fleet.RelayProfileNameMax)
		assert.Nil(t, judgeRelayProfile("edge-01", longest, []string{longest}))
		for name, problem := range map[string]string{
			longest + "p": `relay-profile names a profile of 257 bytes, and a name has at most 256 bytes`,
			"no\tc":       `relay-profile "no\tc" holds a character that does not print`,
			"no\xffc":     `relay-profile "no\xffc" holds a character that does not print`,
		} {
			refusal := judgeRelayProfile("edge-01", name, []string{"admin", name, "read-only"})
			require.NotNil(t, refusal, "%q", name)
			assert.Equal(t, "bus hub client edge-01: "+problem, refusal.Problem())
			assert.Equal(t, "the device states this name to its hub, so rename the profile to use it; "+relayWhyBuiltin, refusal.Why())
			assert.Equal(t, relayFix, refusal.Fix())
		}
	})

	t.Run("start keeps the client block and logs the leaf", func(t *testing.T) {
		lines := captureLog(t)
		result, err := config.ReadConfigForStart(relayConfig("relay-profile ops;", ""), filepath.Join(t.TempDir(), "device.conf"), nil)
		require.NoError(t, err)

		require.Len(t, result.ExcludedBlocks, 1)
		kept := result.ExcludedBlocks[0]
		assert.Equal(t, "bus/hub/client[edge-01]/relay-profile", kept.Path)
		assert.Equal(t, "the hub can run no command on this device, and still delivers its configuration", kept.KeptEffect)

		hub, err := config.ExtractHubConfig(result.Tree)
		require.NoError(t, err)
		require.Len(t, hub.Clients, 1)
		assert.Equal(t, "192.0.2.60:1791", hub.Clients[0].Address())
		assert.Equal(t, "ops", hub.Clients[0].RelayProfile)

		ReportRelayProfile(result.Tree)
		assert.Contains(t, lines.String(), "level=ERROR")
		assert.Contains(t, lines.String(), "code=doctor-managed-relay-profile-invalid")
		assert.Contains(t, lines.String(), `relay-profile \"ops\" is not an authorization profile`)
		assert.Contains(t, lines.String(), `fix="`+relayHubFix+`"`)
	})

	t.Run("start logs nothing for a profile that exists", func(t *testing.T) {
		lines := captureLog(t)
		result, err := config.ReadConfigForStart(relayConfig("relay-profile noc;", relayNocProfile), filepath.Join(t.TempDir(), "device.conf"), nil)
		require.NoError(t, err)
		assert.Empty(t, result.ExcludedBlocks)
		ReportRelayProfile(result.Tree)
		assert.NotContains(t, lines.String(), "relay-profile")
	})

	t.Run("doctor", func(t *testing.T) {
		assert.Equal(t, diagnostic.DoctorPhaseParsedConfig, relayProfileDoctorCheck.Phase,
			"a later phase never runs on a configuration the strict load refuses")

		for _, test := range []struct {
			name, relay, profiles, message string
		}{
			{"no leaf", "", "", ""},
			{"built-in", "relay-profile admin;", "", ""},
			{"deactivated leaf", "inactive: relay-profile ops;", "", ""},
			{"unknown", "relay-profile ops;", "", relayUnknownProblem},
			{"deactivated profile", "relay-profile noc;", strings.Replace(relayNocProfile, "profile noc", "inactive: profile noc", 1),
				`bus hub client edge-01: relay-profile "noc" is not an authorization profile`},
		} {
			t.Run(test.name, func(t *testing.T) {
				tree, err := config.ParseTreeForValidation(relayConfig(test.relay, test.profiles))
				require.NoError(t, err)

				found := checkRelayProfile(diagnostic.DoctorCheckContext{Tree: tree})

				if test.message == "" {
					assert.Empty(t, found)
					return
				}
				require.Len(t, found, 1)
				assert.Equal(t, diagnostic.Diagnostic{
					Code:     "doctor-managed-relay-profile-invalid",
					Severity: diagnostic.SeverityError,
					Message:  test.message,
					Help:     relayWhyBuiltin,
					Fix:      relayFix + ", then commit",
				}, found[0])
			})
		}
	})

	t.Run("doctor names where the device commits", func(t *testing.T) {
		second := strings.Replace(relayConfig("", ""), "        client edge-01 {", `        client edge-01 {
            address 192.0.2.61;
            port 1791;
            secret "edge-01-hub-secret-of-32-characters!";
            source-address auto;
        }
        client edge-02 {
            relay-profile ops;`, 1)
		for _, test := range []struct {
			name, managed, text, fix string
		}{
			{"managed device", "true", relayConfig("relay-profile ops;", ""), relayHubFix},
			{"device that left its hub", "false", relayConfig("relay-profile ops;", ""), relayFix + ", then commit"},
			{"managed device, second block refused", "true", second,
				`on the hub: ze config edit client-edge-01.conf, then set bus hub client edge-02 relay-profile read-only, then commit`},
		} {
			t.Run(test.name, func(t *testing.T) {
				store, err := storage.Create(t.TempDir())
				require.NoError(t, err)
				t.Cleanup(func() { assert.NoError(t, store.Close()) })
				require.NoError(t, store.WriteKey(zefs.KeyInstanceManaged.Pattern, []byte(test.managed)))
				tree, err := config.ParseTreeForValidation(test.text)
				require.NoError(t, err)

				found := checkRelayProfile(diagnostic.DoctorCheckContext{Tree: tree, Store: store})

				require.Len(t, found, 1)
				assert.Equal(t, test.fix, found[0].Fix)
			})
		}
	})

	t.Run("local users keep their access", func(t *testing.T) {
		const user = `authentication { user operator { password "$2a$10$abcdefghijklmnopqrstuuABCDEFGHIJKLMNOPQRSTUVWXYZ012"; PROFILE } }`
		localStore := func(relay, userProfile string) bool {
			result, err := readRelayConfig(t, relayConfig(relay, strings.Replace(user, "PROFILE", userProfile, 1)))
			require.NoError(t, err)
			store, err := infra.ExtractAuthzStore(result.Tree)
			require.NoError(t, err)
			return store != nil
		}
		assert.False(t, localStore("relay-profile read-only;", ""),
			"the grant put command authorization in use for a user who has no profile")
		assert.True(t, localStore("", "profile [ read-only ];"),
			"control: a user's own profile puts command authorization in use")
	})
}
