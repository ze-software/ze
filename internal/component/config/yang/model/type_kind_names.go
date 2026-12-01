// Design: docs/architecture/config/yang-config-design.md -- YANG type validation.

package model

import "strconv"

var typeKindNames = [...]string{
	TypeUnspecified: "none", TypeInt8: "int8", TypeInt16: "int16", TypeInt32: "int32", TypeInt64: "int64",
	TypeUint8: "uint8", TypeUint16: "uint16", TypeUint32: "uint32", TypeUint64: "uint64",
	TypeBinary: "binary", TypeBits: "bits", TypeBoolean: "boolean", TypeDecimal64: "decimal64",
	TypeEmpty: "empty", TypeEnumeration: "enumeration", TypeIdentityref: "identityref",
	TypeInstanceIdentifier: "instance-identifier", TypeLeafref: "leafref", TypeString: "string", TypeUnion: "union",
}

// String returns the YANG name for a built-in type.
func (kind TypeKind) String() string {
	if int(kind) < len(typeKindNames) && typeKindNames[kind] != "" {
		return typeKindNames[kind]
	}
	return "unknown-type-" + strconv.Itoa(int(kind))
}
