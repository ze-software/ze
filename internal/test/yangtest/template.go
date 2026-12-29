// Design: docs/architecture/config/yang-config-design.md -- isolated test schema inputs.
// Related: yangtest.go -- UseModule, which installs this fixture

package yangtest

import "testing"

// templateProbe declares a leaf marked ze:config-template, the secrets a
// template can hold, a secret leaf of the configuration, and a leaf with the
// name of the template leaf that is no template.
//
// The masked form of token is longer than its length allows, so a template that
// was masked does not parse, and a surface that masks it twice hides all of it.
const templateProbe = `module ze-template-probe-conf {
  yang-version 1.1;
  namespace "urn:ze:template-probe";
  prefix probe;
  import ze-extensions { prefix ze; }
  container template-probe {
    list template {
      key "name";
      leaf name { type string; }
      leaf source { type string; ze:config-template; }
    }
    list rule {
      key "name";
      leaf name { type string; }
      leaf source { type string; }
    }
    container target {
      leaf host { type string; }
      leaf token { type string { length "8..16"; } ze:sensitive; }
      leaf hash { type string; ze:bcrypt; }
    }
    leaf pin { type string; ze:sensitive; }
  }
}`

// UseTemplateModule is UseModule for the module above. A test of a surface that
// shows configuration uses it to hold a template at
// template-probe/template/<name>/source, whose text sets template-probe/target.
func UseTemplateModule(t testing.TB) func() {
	t.Helper()
	return UseModule(t, "ze-template-probe-conf.yang", templateProbe)
}
