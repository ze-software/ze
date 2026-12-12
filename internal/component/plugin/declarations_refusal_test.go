package plugin

import (
	"errors"
	"testing"

	"github.com/ze-software/ze/internal/component/command/commandtest"
	"github.com/ze-software/ze/internal/core/opererr"
)

// TestShowPluginDeclarationsRefusalIsReturned proves `show plugin declarations`
// given a value answers its refusal in the LocalAnswer, naming the keyword
// that takes a config file, rather than writing it.
// Method: one stray value, the refusal compared whole.
func TestShowPluginDeclarationsRefusalIsReturned(t *testing.T) {
	want := "error: show plugin declarations takes no value, and stray follows it: name a config file with " +
		keywordConfig + " <path>\n"

	answer := dataDeclarations(commandtest.Args("stray"))
	if answer.Payload != nil || answer.Code != 1 {
		t.Errorf("answer = payload %v, code %d; want nil, 1", answer.Payload, answer.Code)
	}
	if answer.Diagnostic != want {
		t.Errorf("diagnostic:\n got %q\nwant %q", answer.Diagnostic, want)
	}
}

// TestDeclarationRefusalKeepsTheFix requires a recovery command when the
// reader supplied only a cause and preserves a complete refusal unchanged.
func TestDeclarationRefusalKeepsTheFix(t *testing.T) {
	const fix = "ze show plugin declarations"
	answer := declarationRefusal(errors.New("cannot read router.conf"))
	want := "error: show plugin declarations could not list the configured plugins\n" +
		"only the built-in plugins can be listed without reading the configuration: cannot read router.conf\n" +
		"fix: " + fix + "\n"
	if answer.Code != 1 || answer.Payload != nil || answer.Diagnostic != want {
		t.Errorf("plain cause gave %+v, want code 1 and %q", answer, want)
	}
	typed := opererr.New("plugin unavailable", "the plugin was disabled", "ze doctor")
	answer = declarationRefusal(typed)
	if answer.Code != 1 || answer.Payload != nil || answer.Diagnostic != "error: plugin unavailable\nthe plugin was disabled\nfix: ze doctor\n" {
		t.Errorf("typed refusal changed: %+v", answer)
	}
}
