// Design: docs/architecture/testing/interop.md -- the command module each compiled process helper brings
// Related: check_paths_limit.go -- pathsLimitRegistration and the module of request interop paths-limit
// Related: helper_aigp_source_cost.go -- aigpSourceCostRegistration and the module of its two commands
// Related: helper_srv6_identity.go -- srv6IdentityRegistration and the module of its two commands
// Related: helper_atomic_policy.go -- atomicPolicyRegistration and the module of request interop atomic-release
// Related: ../../../component/plugin/server/stage1_commands.go -- refuseNodelessCommands and refuseUnservedCommandNodes, the Stage 1 checks these modules satisfy

package bgp

// A process helper runs as an external plugin (`run "le test interop-bgp
// process ..."` in the scenario's ze.conf), so every command it declares at
// Stage 1 must be the path of a ze:command node of a -cmd module it sends, and
// every node of that module must be reached by a command it declares
// (docs/plugin-development/commands.md). Each helper that declares a command
// therefore sends a module of its own: a module that also held another
// helper's command would be refused for the node this helper does not serve.
// The node carries the command's help, so the declaration states none.

// interopModuleImports are the imports of every helper's -cmd module:
// ze-extensions for ze:command and ze:help, and ze-types for the address
// leaves. Both are compiled into ze, so the join resolves them.
const interopModuleImports = "    import ze-extensions { prefix ze; }\n" +
	"    import ze-types { prefix zt; }\n"

// interopRequestText is the text of the interop container under request. Every
// helper module that adds a command below it states this same text, so ze
// shows one help for request interop whichever helper a scenario runs.
const interopRequestText = "            description \"The commands an interop lab process helper serves while its scenario\n" +
	"runs. Only the helper a scenario starts brings them, so no other daemon holds them.\";\n" +
	"            ze:help \"Drive the interop lab process helper.\";\n"
