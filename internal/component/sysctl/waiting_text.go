// Design: docs/architecture/core-design.md -- the sysctl section, a setting whose key the kernel does not have
// Related: doctor.go -- the check that reports such a setting
// Related: absent_settings.go -- the refusal of a commit

package sysctl

import (
	"errors"
	"strconv"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
)

// absentKeyText tells the operator that the kernel does not have key, and what Ze does then.
func absentKeyText(key string) string {
	split, found := ofOneDevice(key)
	if !found {
		return "the kernel does not have the key " + key + ", so its setting is not applied; the kernel module or option that gives the key is missing"
	}
	return "the kernel does not have the key " + key + ", because interface " + split.device +
		" is not there or has no such key; Ze writes the setting when the interface comes"
}

// deleteSettingFix is the command that takes the setting of key out of the config.
func deleteSettingFix(key string) string {
	return "delete sysctl setting " + configtext.QuoteCommandWord(key)
}

// deleteProfileSettingFix is the command that takes the setting of key out of a user profile.
func deleteProfileSettingFix(profile, key string) string {
	return "delete sysctl profile " + configtext.QuoteCommandWord(profile) + " setting " + configtext.QuoteCommandWord(key)
}

// refusedSetting is the text for the operator when Ze or the kernel does not take a setting. fix
// is the command that takes it out of the config. An error that already is such a text stays.
func refusedSetting(name, value string, why error, fix string) error {
	if _, told := errors.AsType[*opererr.Error](why); told {
		return why
	}
	return opererr.Wrap(why, "the sysctl setting "+name+" with the value "+strconv.Quote(value)+" is refused",
		"Ze cannot apply it", fix)
}
