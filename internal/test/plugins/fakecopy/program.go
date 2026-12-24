// Design: docs/architecture/testing/runner-architecture.md -- a plugin that says which process answered
// Related: fakecopy.go -- the plugin itself
// Related: cmd/ze-fakecopy/main.go -- the program that sends this declaration

package fakecopy

import (
	"strings"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// namePlaceholder stands for the name of the program in the module texts.
const namePlaceholder = "NAME"

const programConf = `module NAME-conf {
    namespace "urn:ze:test:program:NAME:conf";
    prefix NAME;
    import ze-extensions { prefix ze; }

    description "Block of the test plugin NAME, a program of its own.";

    revision 2026-12-24 {
        description "Initial revision.";
    }

    container NAME {
        presence "The test plugin NAME is configured.";
        description "The plugin answers show NAME with the word of this block.";
        ze:help "Settings of the test plugin NAME.";

        leaf word {
            type string {
                length "1..32";
            }
            description "The plugin repeats the word in the answer of show NAME.";
            ze:help "The word that show NAME answers.";
        }
    }
}
`

const programCommands = `module NAME-cmd {
    namespace "urn:ze:test:program:NAME:cmd";
    prefix NAMEcmd;
    import ze-extensions { prefix ze; }

    description "Command of the test plugin NAME, a program of its own.";

    revision 2026-12-24 {
        description "Initial revision.";
    }

    container show {
        config false;

        container NAME {
            config false;
            ze:command "NAMEcmd:show";
            ze:help "Show the instance and the word of the test plugin NAME.";
            description "The answer has the network instance that the process serves, and the word of its block.";
        }
    }
}
`

// ProgramDeclaration answers what the plugin says at Stage 1 when it runs as a
// program of its own under the given name. Its block, its command and its YANG
// modules have that name, so it is another plugin than the compiled-in one and
// both can run in one ze.
func ProgramDeclaration(name string) *sdk.Registration {
	declaration := Declaration(name)
	declaration.Schemas = []sdk.SchemaDecl{
		programModule(name, "conf", programConf),
		programModule(name, "cmd", programCommands),
	}
	return declaration
}

func programModule(name, part, text string) sdk.SchemaDecl {
	return sdk.SchemaDecl{
		Module:    name + "-" + part,
		Namespace: "urn:ze:test:program:" + name + ":" + part,
		YANGText:  strings.ReplaceAll(text, namePlaceholder, name),
	}
}
