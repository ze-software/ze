// Design: docs/architecture/config/syntax.md — config vocabulary constants
// Related: loader_extract.go — consumers of extractSections
// Related: environment_extract.go — consumer of extractSections

package config

const (
	configTrue    = "true"    // Config value for boolean true
	configFalse   = "false"   // Config value for boolean false
	configEnable  = "enable"  // Config value for enabled state
	configDisable = "disable" // Config value for disabled state

	// The type keywords a YANG leaf declares and an env.EnvEntry names are
	// one vocabulary, declared once in internal/core/env (env.TypeString,
	// TypeBool, TypeInt, TypeInt64, TypeDuration): ValueType.String and the
	// registrations in environment.go both use those.

	// valueTypeEmpty is the YANG keyword for TypeEmpty leaves (presence flags).
	valueTypeEmpty = "empty"

	// valueTypeASN is the ze-types typedef name TypeASN leaves carry.
	valueTypeASN = "asn"
)

// extractSections lists environment sections consumed by ApplyEnvConfig.
// Web, ssh, dns, mcp, looking-glass have dedicated extractors; logging lives
// under system/log rather than environment.
//
//nolint:gochecknoglobals // Package-level config constant.
var extractSections = []string{
	sectionDaemon,
	sectionBGP, sectionReactor, sectionChaos, "exabgp", "cli", sectionMTU, "backup",
}
