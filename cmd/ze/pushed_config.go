// Design: docs/architecture/appliance/device-config.md -- the verdict on a config before the boot

//go:build ze_core

package main

import "github.com/ze-software/ze/internal/component/config"

// pushedConfigPath is the boot inbox: a loose file written by an EXTERNAL actor
// (cloud-init / operator), not by ze, so it stays a raw file. Nothing in a
// shipped build sets it. A test DUT build (zetest) names another path
// (register_pushed_path_zetest.go), because a test cannot write /perm.
var pushedConfigPath = "/perm/ze/config-pushed.conf"

// judgeConfigBeforeBoot gives the verdict on candidate that can be given
// before the daemon boots, and says whether the rest of it is boot's.
//
// The full verdict (read) is given here only when no external
// plugin is declared: not by candidate, not by plugins (the command line), and
// not by fallback, the config that boots when candidate is refused (nil when
// there is none). read is config.ReadConfig, or config.ReadConfigToStore for a
// pushed file. Both check what config.LoadConfig checks and
// publish no setting of candidate: the boot publishes those of the text it
// runs. When no external plugin is declared, read
// receives plugins so the pushed candidate is parsed with the module text of
// any command-line plugin and resolved and judged with the same command-line
// plugin selection that boot uses. A config that declares an external plugin is
// parsed against that plugin's own schema, which the daemon holds only once the
// plugin has run and declared it, inside boot; and a full parse here builds
// values that keep the module set, after which boot could no longer publish a
// declared plugin's module (yang.KeepsModuleSet). So with an external plugin
// declared anywhere, this judges the plugin declarations alone
// (config.FirstPass) and answers judgedAtBoot=true: boot is what refuses
// candidate then. A caller that stored candidate before the boot MUST set
// hub.ConfigRefused to undo that. A pushed file is stored only once Ze serves,
// so it needs no undo (hub.PushedTry).
func judgeConfigBeforeBoot(candidate, fallback []byte, plugins []string, read configReader) (judgedAtBoot bool, err error) {
	firstPass, err := config.FirstPass(string(candidate), "", plugins)
	if err != nil {
		return false, err
	}
	if len(firstPass.External) > 0 {
		return true, nil
	}
	if fallback != nil {
		if mayDeclareExternalPlugin(fallback, plugins) {
			return true, nil
		}
	}
	_, err = read(string(candidate), "", plugins)
	return false, err
}

// configReader is a load that publishes nothing: config.ReadConfig or
// config.ReadConfigToStore.
type configReader func(input, configPath string, cliPlugins []string) (*config.LoadConfigResult, error)

// mayDeclareExternalPlugin reports whether text, with the command line's
// plugins, declares an external plugin. A text whose plugin declarations
// cannot be read answers true: it cannot be shown to declare none, and its
// own refusal is boot's to report if it ever boots.
func mayDeclareExternalPlugin(text []byte, plugins []string) bool {
	firstPass, err := config.FirstPass(string(text), "", plugins)
	if err != nil {
		return true
	}
	return len(firstPass.External) > 0
}
