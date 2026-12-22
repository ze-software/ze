// Design: docs/architecture/le-tooling.md -- the listener default check
// Overview: portdefaults.go -- the check these cases drive
// Related: detail.go -- the failure sentences a case answers
//
// selftest.go proves the check independent of the live schema: each case names
// one thing the gate must say. A gate whose judgment broke and a gate over a
// sound schema print the same page, and this is what tells them apart.
//
// The table is declared ONCE and read twice: `le config ports selftest` runs
// it, and portdefaults_test.go runs the same rows so a failure names the case
// rather than a line of output.

package configports

import (
	"errors"

	"github.com/ze-software/ze/internal/component/config"
	leroot "github.com/ze-software/ze/internal/le/le/root"
)

// selftestCase is one synthetic schema and what the check must answer over it.
type selftestCase struct {
	// name is the word a failure names.
	name       string
	schema     schemaReader
	exemptions []exemption
	// want is the findings as describe prints them, "" for a clean schema.
	want string
	// refused says the check must answer an error, never a result.
	refused bool
}

// run answers the detail of a failure, or "" when the case behaved.
func (c selftestCase) run() string {
	result, err := Check(c.schema, c.exemptions)
	if c.refused {
		if err == nil {
			return c.name + ": the check answered a result over a schema it cannot judge"
		}
		return ""
	}
	if err != nil {
		return c.name + ": " + err.Error()
	}
	if got := describe(result.Drifts); got != c.want {
		return c.name + ": " + mismatch(got, c.want)
	}
	if result.Valid != (c.want == "") {
		return c.name + ": the verdict disagrees with the findings"
	}
	if result.Checked != 1 {
		return c.name + ": the count is not the one service of the schema"
	}
	return ""
}

// fixtureService is the service every synthetic schema declares.
const fixtureService = "x"

// oneListener answers a schema whose only ze:listener list holds the leaves.
func oneListener(leaves ...config.FieldDef) schemaReader {
	return func() (*config.Schema, error) {
		list := config.List(config.TypeString, leaves...)
		list.Listener = true
		schema := config.NewSchema()
		schema.Define("environment", config.Container(
			config.Field(fixtureService, config.Container(config.Field("server", list)))))
		return schema, nil
	}
}

// endpoint answers the ip and port leaves of a list with the given defaults.
// "" is a leaf the module gives no default.
func endpoint(ip, port string) []config.FieldDef {
	return []config.FieldDef{
		config.Field(leafIP, config.LeafWithDefault(config.TypeIP, ip)),
		config.Field(leafPort, config.LeafWithDefault(config.TypeUint16, port)),
	}
}

// fixtureReason is the reason each exemption of a selftest case gives.
const fixtureReason = "the operator names it"

// selftestCases is the whole selftest.
var selftestCases = []selftestCase{
	{name: "both-defaults", schema: oneListener(endpoint("0.0.0.0", "100")...)},
	{name: "ipv6-default", schema: oneListener(endpoint("::1", "65535")...)},
	{name: "no-port-default", schema: oneListener(endpoint("0.0.0.0", "")...),
		want: "no-refine-default x port ip=0.0.0.0 port=-1"},
	{name: "no-ip-default", schema: oneListener(endpoint("", "100")...),
		want: "no-refine-default x ip ip= port=100"},
	{name: "no-default-at-all", schema: oneListener(endpoint("", "")...),
		want: "no-refine-default x ip ip= port=-1; no-refine-default x port ip= port=-1"},
	{name: "port-zero", schema: oneListener(endpoint("0.0.0.0", "0")...),
		want: "invalid-endpoint x port ip=0.0.0.0 port=0"},
	{name: "port-not-a-number", schema: oneListener(endpoint("0.0.0.0", "http")...),
		want: "invalid-endpoint x port ip=0.0.0.0 port=-1"},
	{name: "port-out-of-range", schema: oneListener(endpoint("0.0.0.0", "65536")...),
		want: "invalid-endpoint x port ip=0.0.0.0 port=-1"},
	{name: "ip-not-an-address", schema: oneListener(endpoint("localhost", "100")...),
		want: "invalid-endpoint x ip ip=localhost port=100"},
	{name: "list-with-no-endpoint-leaves", schema: oneListener(config.Field("listen-port", config.Leaf(config.TypeUint16))),
		want: "no-refine-default x ip ip= port=-1; no-refine-default x port ip= port=-1"},
	{name: "exempt-leaf", schema: oneListener(endpoint("", "100")...),
		exemptions: []exemption{{fixtureService, leafIP, fixtureReason}}},
	{name: "exemption-covers-one-leaf", schema: oneListener(endpoint("", "")...),
		exemptions: []exemption{{fixtureService, leafIP, fixtureReason}},
		want:       "no-refine-default x port ip= port=-1"},
	{name: "exemption-does-not-excuse-an-invalid-default", schema: oneListener(endpoint("0.0.0.0", "0")...),
		exemptions: []exemption{{fixtureService, leafPort, fixtureReason}},
		want:       "invalid-endpoint x port ip=0.0.0.0 port=0; stale-exemption x port ip= port=-1"},
	{name: "stale-exemption", schema: oneListener(endpoint("0.0.0.0", "100")...),
		exemptions: []exemption{{fixtureService, leafIP, fixtureReason}},
		want:       "stale-exemption x ip ip= port=-1"},
	{name: "exemption-for-a-service-that-is-gone", schema: oneListener(endpoint("0.0.0.0", "100")...),
		exemptions: []exemption{{"gone", leafPort, fixtureReason}},
		want:       "stale-exemption gone port ip= port=-1"},
	{name: "exemption-without-reason", schema: oneListener(endpoint("", "100")...),
		exemptions: []exemption{{fixtureService, leafIP, " "}},
		want:       "no-refine-default x ip ip= port=100; exemption-without-reason x ip ip= port=-1"},
	{name: "unreadable-schema", schema: unreadableSchema, refused: true},
	{name: "schema-with-no-listener", schema: emptySchema, refused: true},
}

// unreadableSchema stands for a schema that fails to load.
func unreadableSchema() (*config.Schema, error) {
	return nil, errors.New("the synthetic schema does not load")
}

// emptySchema stands for a binary whose modules declare no listener service.
func emptySchema() (*config.Schema, error) { return config.NewSchema(), nil }

// Selftest runs every case and answers one result per case.
func Selftest() leroot.SelftestReport {
	results := make([]leroot.SelftestResult, 0, len(selftestCases))
	for _, testCase := range selftestCases {
		if failure := testCase.run(); failure != "" {
			results = append(results, leroot.Fail(testCase.name, failure))
			continue
		}
		results = append(results, leroot.Pass(testCase.name))
	}
	return leroot.NewSelftestReport("port-defaults: selftest OK", "port-defaults: SELFTEST FAILED", results...)
}

// runSelftest is the `selftest` action. A failure answers 2: a selftest that
// did not hold is a broken gate rather than a schema with a finding, and a
// caller reads the two apart.
func runSelftest() (any, int) {
	report := Selftest()
	return report, report.Code(2)
}
