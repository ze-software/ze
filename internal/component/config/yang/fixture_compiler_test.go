package yang

import "github.com/ze-software/ze/internal/component/config/yang/model"

// FixtureCompiler is the source compiler's test-only seam for runtime tests
// that exercise private readers. The external test package binds it because
// the compiler imports this package to link fixture declarations.
type FixtureCompiler interface {
	AddCoreSources() error
	AddRegisteredSources() error
	AddModuleFromText(file, text string) error
	AddModuleFromFile(path string) error
	StageProcess() error
	Resolve() (*Resolved, error)
	Compile() ([]*model.Module, *Resolved, error)
}

var newFixtureCompiler func() FixtureCompiler
var compileExternalFixture func(*Resolved, []ExternalModule) ([]CompiledExternalModule, error)
var externalFixtureDeclaration func(string, string) (ExternalModule, error)
var externalFixtureDefinesConfig func(ExternalModule) (bool, error)

// FixtureCompilerErrors are the compiler's sentinels asserted by runtime
// tests that exercise publication as well as compilation.
type FixtureCompilerErrors struct {
	LoaderResolved        error
	UndeclaredExtension   error
	UncompilablePattern   error
	LengthOrder           error
	EnumRestriction       error
	ExtensionSubstatement error
	CyclicGrouping        error
	CyclicIdentity        error
}

var fixtureCompilerErrors FixtureCompilerErrors

// BindFixtureCompiler connects the compiler used by runtime tests without a
// production dependency on the text compiler.
func BindFixtureCompiler(
	makeCompiler func() FixtureCompiler,
	compileExternal func(*Resolved, []ExternalModule) ([]CompiledExternalModule, error),
	declareExternal func(string, string) (ExternalModule, error),
	definesConfig func(ExternalModule) (bool, error),
	errors FixtureCompilerErrors,
) {
	newFixtureCompiler = makeCompiler
	compileExternalFixture = compileExternal
	externalFixtureDeclaration = declareExternal
	externalFixtureDefinesConfig = definesConfig
	fixtureCompilerErrors = errors
}

func joinFixture(base *Resolved, external []ExternalModule, validators *ValidatorRegistry) (*Resolved, error) {
	if len(external) == 0 {
		return Join(base, nil, validators)
	}
	compiled, err := compileExternalFixture(base, external)
	if err != nil {
		return nil, err
	}
	return Join(base, compiled, validators)
}

func publishFixture(external []ExternalModule, validators *ValidatorRegistry) error {
	return PublishExternalModules(external, func(base *Resolved) (*Resolved, error) {
		return joinFixture(base, external, validators)
	})
}
