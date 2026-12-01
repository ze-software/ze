// Design: docs/architecture/config/yang-config-design.md -- per-module compiled Go.
// Related: compiled.go -- validates and collects modules before rendering.

package yangglue

import (
	"fmt"
	"go/format"
	"go/token"
	"reflect"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const modelPackageSuffix = "/internal/component/config/yang/model"

func renderCompiledSource(packageName, modulePath string, modules []*model.Module) ([]byte, error) {
	var output textbuf.Buffer
	writeCompiledHeader(&output, packageName)
	output.Str("\nimport ").Quoted(modulePath + modelPackageSuffix).Byte('\n')

	names := make(map[string]string, len(modules))
	for _, module := range modules {
		name := moduleVarName(module.Name)
		if !token.IsIdentifier(name) {
			return nil, fmt.Errorf("YANG module %q has no valid generated Go identifier", module.Name)
		}
		if previous, duplicate := names[name]; duplicate {
			return nil, fmt.Errorf("YANG modules %q and %q both generate the Go identifier %s", previous, module.Name, name)
		}
		names[name] = module.Name
		output.Str("\nvar ").Str(name).Str(" = ")
		if err := writeModelLiteral(&output, reflect.ValueOf(module)); err != nil {
			return nil, fmt.Errorf("render compiled module %s: %w", module.Name, err)
		}
		output.Byte('\n')
	}
	return format.Source(output.Bytes())
}

func renderCompiledRegistration(packageName, modulePath string, modules []*model.Module, dependencies []string) ([]byte, error) {
	var output textbuf.Buffer
	writeCompiledHeader(&output, packageName)
	output.Str("\nimport (\n")
	for _, dependency := range dependencies {
		output.Str("\t_ ").Quoted(dependency).Byte('\n')
	}
	if len(dependencies) != 0 {
		output.Byte('\n')
	}
	output.Str("\tconfigyang ").Quoted(modulePath + "/internal/component/config/yang").Str("\n)\n")
	output.Str("\nfunc init() {\n")
	for _, module := range modules {
		output.Str("\tconfigyang.RegisterCompiledModule(").Str(moduleVarName(module.Name)).Str(")\n")
	}
	output.Str("}\n")
	return format.Source(output.Bytes())
}

func writeCompiledHeader(output *textbuf.Buffer, packageName string) {
	output.Str(generatedHeader).Str("\npackage ").Str(packageName).Byte('\n')
}

// writeModelLiteral traverses the compiler's finite, acyclic model by Go field
// order. The small set of supported data shapes keeps output deterministic
// and enforces that a new kind must have an explicit encoding.
func writeModelLiteral(output *textbuf.Buffer, value reflect.Value) error {
	// The model uses only structs, pointer and slice composites, and scalar values.
	//exhaustive:ignore
	switch value.Kind() {
	case reflect.Pointer:
		if value.IsNil() {
			output.Str("nil")
			return nil
		}
		if value.Elem().Kind() != reflect.Struct {
			return fmt.Errorf("cannot emit a pointer to %s in a compiled YANG literal", value.Elem().Type())
		}
		output.Byte('&')
		return writeModelLiteral(output, value.Elem())
	case reflect.Struct:
		return writeModelStruct(output, value)
	case reflect.Slice:
		return writeModelSlice(output, value)
	case reflect.String:
		output.Quoted(value.String())
	case reflect.Bool:
		output.Bool(value.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		output.Int(value.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		output.Uint(value.Uint())
	default:
		return fmt.Errorf("cannot emit %s in a compiled YANG literal", value.Type())
	}
	return nil
}

func writeModelStruct(output *textbuf.Buffer, value reflect.Value) error {
	typ := value.Type()
	output.Str(typ.String()).Byte('{')
	multiline := value.NumField() > 5
	for index := range value.NumField() {
		field := value.Field(index)
		if field.IsZero() {
			continue
		}
		if multiline {
			output.Byte('\n')
		}
		output.Str(typ.Field(index).Name).Str(": ")
		if err := writeModelLiteral(output, field); err != nil {
			return err
		}
		output.Byte(',')
	}
	if multiline {
		output.Byte('\n')
	}
	output.Byte('}')
	return nil
}

func writeModelSlice(output *textbuf.Buffer, value reflect.Value) error {
	if value.IsNil() {
		output.Str("nil")
		return nil
	}
	output.Str(value.Type().String()).Byte('{')
	for index := range value.Len() {
		output.Byte('\n')
		if err := writeModelLiteral(output, value.Index(index)); err != nil {
			return err
		}
		output.Byte(',')
	}
	if value.Len() != 0 {
		output.Byte('\n')
	}
	output.Byte('}')
	return nil
}
