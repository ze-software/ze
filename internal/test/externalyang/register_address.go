// Design: docs/architecture/config/yang-config-design.md -- external reference projections.
// Related: ../fixture/plugin_fixture_external_yang.go -- Stage 1 declaration.

package externalyang

const addressRoot = "acme-access"

func init() {
	mustRegisterConfigDeclaration(AddressConfig())
	mustRegisterConfigDeclaration(AddressRules())
}

// AddressConfig imports the policy typedef without a plugin-specific resolver.
func AddressConfig() ConfigDeclaration {
	return ConfigDeclaration{
		Plugin:      addressRoot,
		WantsConfig: []string{addressRoot},
		Module: Module{
			Name:      "acme-access-conf",
			Namespace: "urn:acme:access:conf",
			Text: `module acme-access-conf {
    namespace "urn:acme:access:conf";
    prefix access;
    import ze-policy-conf { prefix policy; }

    container acme-access {
        leaf from { type policy:address-member; }
        leaf target { type string; }
        list zone {
            key "label id";
            leaf label { type string; }
            leaf id { type string; }
        }
    }
}`,
		},
	}
}

// AddressRules adds the keyed and mixed lists under the same requested root.
func AddressRules() ConfigDeclaration {
	return ConfigDeclaration{
		Plugin: addressRoot,
		Module: Module{
			Name:      "acme-access-rules-conf",
			Namespace: "urn:acme:access:rules:conf",
			Text: `module acme-access-rules-conf {
    namespace "urn:acme:access:rules:conf";
    prefix rules;
    import acme-access-conf { prefix access; }
    import ze-policy-conf { prefix policy; }

    grouping rules {
        leaf host { type policy:address-member; }
        leaf-list match {
            ordered-by user;
            type union {
                type enumeration { enum any; }
                type policy:address-member;
            }
        }
        list member {
            key "source";
            ordered-by user;
            leaf source { type policy:address-member; }
        }
    }
    augment "/access:acme-access/access:zone" { uses rules; }
}`,
		},
	}
}
