// Design: docs/architecture/config/yang-config-design.md -- identityref validation.
// RFC: standards/rfc/short/rfc7950.md -- Sections 9.10.2 and 9.10.3.

package yang

import (
	"strings"

	"github.com/ze-software/ze/internal/component/config/yang/model"

	"github.com/ze-software/ze/internal/component/config/yang/internal/identifier"
)

func (v *Validator) validateIdentityref(path string, typ *model.Type, value any) error {
	name, ok := value.(string)
	if !ok {
		return referenceValidationError(path, typ, value, "expected an identity name")
	}
	switch {
	case typ.Identityref == nil, v.schema == nil:
		return referenceValidationError(path, typ, value, "the identityref type has no resolved base: this is a Ze defect, report it")
	}
	base := typ.Identityref.Base
	derived, present := v.schema.DerivedIdentities(base)
	if !present {
		return referenceValidationError(path, typ, value, "the identityref type has no resolved base: this is a Ze defect, report it")
	}
	if identifier.ReferenceLength(name) != len(name) {
		return referenceValidationError(path, typ, value, "an identity is named as name or prefix:name: write one of "+v.schema.identityChoices(base, derived))
	}
	prefix, local := nodePrefix(name), localName(name)
	matched := 0
	for _, identity := range derived {
		if identity.Local != local {
			continue
		}
		if prefix != "" {
			source, declaredPrefix := v.schema.identitySpelling(identity)
			if prefix != source && prefix != declaredPrefix {
				continue
			}
		}
		matched++
	}
	if matched == 1 {
		return nil
	}
	choices := v.schema.identityChoices(base, derived)
	if matched > 1 {
		return referenceValidationError(path, typ, value, "several modules define an identity "+local+": write it with its module prefix, one of "+choices)
	}
	return referenceValidationError(path, typ, value, "no identity derived from "+base.Local+" is called "+name+": write one of "+choices)
}

// identitySpelling returns the source name and prefix used for a value in the
// configuration syntax. A submodule declares that spelling in belongs-to.
func (r *Resolved) identitySpelling(name model.QualifiedName) (string, string) {
	module, _ := r.Module(name.Module)
	for _, identity := range module.Identities {
		if identity.Name == name {
			return identity.Origin.Source, sourcePrefix(module, identity.Origin.Source)
		}
	}
	return module.Name, module.Prefix
}

func (r *Resolved) identityChoices(base model.QualifiedName, derived []model.QualifiedName) string {
	if len(derived) == 0 {
		return "(none: no identity is derived from " + base.Local + ")"
	}
	names := make([]string, 0, len(derived))
	for _, item := range derived {
		_, prefix := r.identitySpelling(item)
		names = append(names, prefix+":"+item.Local)
	}
	return strings.Join(names, ", ")
}
