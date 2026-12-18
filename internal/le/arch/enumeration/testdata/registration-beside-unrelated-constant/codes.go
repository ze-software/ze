package fixture

// The last constant is a text the codes' examples open with, not a code, so
// nothing registers it.
const (
	codeFirst     = "doctor-probe-first"
	codeSecond    = "doctor-probe-second"
	examplePrefix = "show diagnostic "
)

func init() {
	diagnostic.Register(diagnostic.CodeMeta{Code: codeFirst})
	diagnostic.Register(diagnostic.CodeMeta{Code: codeSecond})
}
