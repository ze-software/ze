// Design: docs/guide/config-archive.md -- doctor check, scheduled-failure event code, and service block registration for the archive component
// Related: doctor.go -- checkArchiveDestinations, the check registered here
//
// The archive component is not a plugin, so it registers through the
// component path (diagnostic.RegisterDoctorCheck) rather than a plugin
// Registration's DoctorChecks field. Keeping the check and its registration
// under internal/component/config/archive means removing the component removes
// its diagnostic with it.

package archive

import (
	"net/url"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
)

func init() {
	registerDoctorCodes()
	// A refusal is a programmer error in the declaration beside it -- a
	// duplicate name, a phase that does not exist, a code without the doctor
	// prefix -- and none of them can be reached from a config or a peer, so it
	// stops the process rather than leaving `ze doctor` quietly short of a check.
	if err := diagnostic.RegisterDoctorCheck(archiveDoctorCheck); err != nil {
		panic("BUG: archive doctor check registration refused: " + err.Error())
	}

	// A scheduled archive that fails (scheduler.go, reportScheduled) is an
	// event with no caller to answer, so it is raised on the report bus and
	// reported by the recent-events check, which declares the code once it is
	// registered here. codes.go describes it, which the registration requires.
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: CodeDoctorArchiveScheduledFailed}); err != nil {
		panic("BUG: archive scheduled-failure event code registration refused: " + err.Error())
	}

	// system/archive[*] is an additional management service, so an invalid
	// archive entry is isolated individually at ze start under
	// doctor-service-not-started while ze config validate, commit, and reload
	// continue to refuse it.
	if err := config.RegisterServiceBlock("system/archive[*]", "config archive"); err != nil {
		panic("BUG: archive service block registration refused: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:    "system-archive-source-address",
		Path:    "system/archive[*]",
		Service: "config archive",
		Feature: "config archive uploads",
		Effect:  "keeps this archive entry in the configuration without uploading to it",
		Target: func(node *config.Tree, _ string) string {
			loc, _ := node.Get("location")
			return archiveURLHost(loc)
		},
		Required: func(node *config.Tree, _ string) bool {
			loc, _ := node.Get("location")
			return loc != "" && !strings.HasPrefix(loc, config.ArchiveSchemeFile+"://")
		},
	}); err != nil {
		panic("BUG: archive source-address registration refused: " + err.Error())
	}

	// Register the config:archive event emitted after every successful manual
	// or scheduled archive delivery so subscribers receive the archived bytes.
	if err := events.RegisterNamespace("config", "archive"); err != nil {
		panic("BUG: archive event namespace registration refused: " + err.Error())
	}
}

func archiveURLHost(rawURL string) string {
	if rawURL == "" {
		return ""
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	if parsed.Scheme == config.ArchiveSchemeFile {
		return ""
	}
	return parsed.Hostname()
}
