package yang_test

import (
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
)

type runtimeFixtureCompiler struct{ *compiler.Loader }

func (loader runtimeFixtureCompiler) AddCoreSources() error {
	return loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions)
}

func (loader runtimeFixtureCompiler) AddRegisteredSources() error {
	return loader.AddModuleSources(yang.RegisteredCompiledModules()...)
}

func init() {
	yang.BindFixtureCompiler(
		func() yang.FixtureCompiler { return runtimeFixtureCompiler{compiler.NewLoader()} },
		compiler.CompileExternal,
		compiler.ExternalModuleFromText,
		compiler.DefinesConfig,
		yang.FixtureCompilerErrors{
			LoaderResolved:        compiler.ErrLoaderResolved,
			UndeclaredExtension:   compiler.ErrUndeclaredExtension,
			UncompilablePattern:   compiler.ErrUncompilablePattern,
			LengthOrder:           compiler.ErrLengthOrder,
			EnumRestriction:       compiler.ErrEnumRestriction,
			ExtensionSubstatement: compiler.ErrExtensionSubstatement,
			CyclicGrouping:        compiler.ErrCyclicGrouping,
			CyclicIdentity:        compiler.ErrCyclicIdentity,
		},
	)
}
