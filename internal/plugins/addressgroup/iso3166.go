// Design: docs/architecture/address-group-owner.md -- ISO 3166-1 alpha-2 country code table and config validators
// Related: config.go -- countrySourceIdentity and RIR delegation-source parsing
// Related: register.go -- registers iso-country-code completion and entry tree validators

package addressgroup

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	isoCountryValidatorName = "iso-country-code"
	maxRIRImportFileLen     = 255
	countryCodeLen          = 2
)

type iso3166Entry struct {
	code string
	name string
}

// iso3166Entries holds all 249 officially assigned ISO 3166-1 alpha-2 country
// codes in ascending code order. Non-ISO regional and legacy RIR codes (EU,
// AP, UK) are intentionally absent.
var iso3166Entries = []iso3166Entry{
	{"AD", "Andorra"},
	{"AE", "United Arab Emirates"},
	{"AF", "Afghanistan"},
	{"AG", "Antigua and Barbuda"},
	{"AI", "Anguilla"},
	{"AL", "Albania"},
	{"AM", "Armenia"},
	{"AO", "Angola"},
	{"AQ", "Antarctica"},
	{"AR", "Argentina"},
	{"AS", "American Samoa"},
	{"AT", "Austria"},
	{"AU", "Australia"},
	{"AW", "Aruba"},
	{"AX", "Aland Islands"},
	{"AZ", "Azerbaijan"},
	{"BA", "Bosnia and Herzegovina"},
	{"BB", "Barbados"},
	{"BD", "Bangladesh"},
	{"BE", "Belgium"},
	{"BF", "Burkina Faso"},
	{"BG", "Bulgaria"},
	{"BH", "Bahrain"},
	{"BI", "Burundi"},
	{"BJ", "Benin"},
	{"BL", "Saint Barthelemy"},
	{"BM", "Bermuda"},
	{"BN", "Brunei Darussalam"},
	{"BO", "Bolivia"},
	{"BQ", "Bonaire, Sint Eustatius and Saba"},
	{"BR", "Brazil"},
	{"BS", "Bahamas"},
	{"BT", "Bhutan"},
	{"BV", "Bouvet Island"},
	{"BW", "Botswana"},
	{"BY", "Belarus"},
	{"BZ", "Belize"},
	{"CA", "Canada"},
	{"CC", "Cocos (Keeling) Islands"},
	{"CD", "Congo, Democratic Republic of the"},
	{"CF", "Central African Republic"},
	{"CG", "Congo"},
	{"CH", "Switzerland"},
	{"CI", "Cote d'Ivoire"},
	{"CK", "Cook Islands"},
	{"CL", "Chile"},
	{"CM", "Cameroon"},
	{"CN", "China"},
	{"CO", "Colombia"},
	{"CR", "Costa Rica"},
	{"CU", "Cuba"},
	{"CV", "Cabo Verde"},
	{"CW", "Curacao"},
	{"CX", "Christmas Island"},
	{"CY", "Cyprus"},
	{"CZ", "Czechia"},
	{"DE", "Germany"},
	{"DJ", "Djibouti"},
	{"DK", "Denmark"},
	{"DM", "Dominica"},
	{"DO", "Dominican Republic"},
	{"DZ", "Algeria"},
	{"EC", "Ecuador"},
	{"EE", "Estonia"},
	{"EG", "Egypt"},
	{"EH", "Western Sahara"},
	{"ER", "Eritrea"},
	{"ES", "Spain"},
	{"ET", "Ethiopia"},
	{"FI", "Finland"},
	{"FJ", "Fiji"},
	{"FK", "Falkland Islands (Malvinas)"},
	{"FM", "Micronesia"},
	{"FO", "Faroe Islands"},
	{"FR", "France"},
	{"GA", "Gabon"},
	{"GB", "United Kingdom"},
	{"GD", "Grenada"},
	{"GE", "Georgia"},
	{"GF", "French Guiana"},
	{"GG", "Guernsey"},
	{"GH", "Ghana"},
	{"GI", "Gibraltar"},
	{"GL", "Greenland"},
	{"GM", "Gambia"},
	{"GN", "Guinea"},
	{"GP", "Guadeloupe"},
	{"GQ", "Equatorial Guinea"},
	{"GR", "Greece"},
	{"GS", "South Georgia and the South Sandwich Islands"},
	{"GT", "Guatemala"},
	{"GU", "Guam"},
	{"GW", "Guinea-Bissau"},
	{"GY", "Guyana"},
	{"HK", "Hong Kong"},
	{"HM", "Heard Island and McDonald Islands"},
	{"HN", "Honduras"},
	{"HR", "Croatia"},
	{"HT", "Haiti"},
	{"HU", "Hungary"},
	{"ID", "Indonesia"},
	{"IE", "Ireland"},
	{"IL", "Israel"},
	{"IM", "Isle of Man"},
	{"IN", "India"},
	{"IO", "British Indian Ocean Territory"},
	{"IQ", "Iraq"},
	{"IR", "Iran"},
	{"IS", "Iceland"},
	{"IT", "Italy"},
	{"JE", "Jersey"},
	{"JM", "Jamaica"},
	{"JO", "Jordan"},
	{"JP", "Japan"},
	{"KE", "Kenya"},
	{"KG", "Kyrgyzstan"},
	{"KH", "Cambodia"},
	{"KI", "Kiribati"},
	{"KM", "Comoros"},
	{"KN", "Saint Kitts and Nevis"},
	{"KP", "Korea, Democratic People's Republic of"},
	{"KR", "Korea, Republic of"},
	{"KW", "Kuwait"},
	{"KY", "Cayman Islands"},
	{"KZ", "Kazakhstan"},
	{"LA", "Lao People's Democratic Republic"},
	{"LB", "Lebanon"},
	{"LC", "Saint Lucia"},
	{"LI", "Liechtenstein"},
	{"LK", "Sri Lanka"},
	{"LR", "Liberia"},
	{"LS", "Lesotho"},
	{"LT", "Lithuania"},
	{"LU", "Luxembourg"},
	{"LV", "Latvia"},
	{"LY", "Libya"},
	{"MA", "Morocco"},
	{"MC", "Monaco"},
	{"MD", "Moldova"},
	{"ME", "Montenegro"},
	{"MF", "Saint Martin (French part)"},
	{"MG", "Madagascar"},
	{"MH", "Marshall Islands"},
	{"MK", "North Macedonia"},
	{"ML", "Mali"},
	{"MM", "Myanmar"},
	{"MN", "Mongolia"},
	{"MO", "Macao"},
	{"MP", "Northern Mariana Islands"},
	{"MQ", "Martinique"},
	{"MR", "Mauritania"},
	{"MS", "Montserrat"},
	{"MT", "Malta"},
	{"MU", "Mauritius"},
	{"MV", "Maldives"},
	{"MW", "Malawi"},
	{"MX", "Mexico"},
	{"MY", "Malaysia"},
	{"MZ", "Mozambique"},
	{"NA", "Namibia"},
	{"NC", "New Caledonia"},
	{"NE", "Niger"},
	{"NF", "Norfolk Island"},
	{"NG", "Nigeria"},
	{"NI", "Nicaragua"},
	{"NL", "Netherlands"},
	{"NO", "Norway"},
	{"NP", "Nepal"},
	{"NR", "Nauru"},
	{"NU", "Niue"},
	{"NZ", "New Zealand"},
	{"OM", "Oman"},
	{"PA", "Panama"},
	{"PE", "Peru"},
	{"PF", "French Polynesia"},
	{"PG", "Papua New Guinea"},
	{"PH", "Philippines"},
	{"PK", "Pakistan"},
	{"PL", "Poland"},
	{"PM", "Saint Pierre and Miquelon"},
	{"PN", "Pitcairn"},
	{"PR", "Puerto Rico"},
	{"PS", "Palestine, State of"},
	{"PT", "Portugal"},
	{"PW", "Palau"},
	{"PY", "Paraguay"},
	{"QA", "Qatar"},
	{"RE", "Reunion"},
	{"RO", "Romania"},
	{"RS", "Serbia"},
	{"RU", "Russian Federation"},
	{"RW", "Rwanda"},
	{"SA", "Saudi Arabia"},
	{"SB", "Solomon Islands"},
	{"SC", "Seychelles"},
	{"SD", "Sudan"},
	{"SE", "Sweden"},
	{"SG", "Singapore"},
	{"SH", "Saint Helena, Ascension and Tristan da Cunha"},
	{"SI", "Slovenia"},
	{"SJ", "Svalbard and Jan Mayen"},
	{"SK", "Slovakia"},
	{"SL", "Sierra Leone"},
	{"SM", "San Marino"},
	{"SN", "Senegal"},
	{"SO", "Somalia"},
	{"SR", "Suriname"},
	{"SS", "South Sudan"},
	{"ST", "Sao Tome and Principe"},
	{"SV", "El Salvador"},
	{"SX", "Sint Maarten (Dutch part)"},
	{"SY", "Syrian Arab Republic"},
	{"SZ", "Eswatini"},
	{"TC", "Turks and Caicos Islands"},
	{"TD", "Chad"},
	{"TF", "French Southern Territories"},
	{"TG", "Togo"},
	{"TH", "Thailand"},
	{"TJ", "Tajikistan"},
	{"TK", "Tokelau"},
	{"TL", "Timor-Leste"},
	{"TM", "Turkmenistan"},
	{"TN", "Tunisia"},
	{"TO", "Tonga"},
	{"TR", "Turkiye"},
	{"TT", "Trinidad and Tobago"},
	{"TV", "Tuvalu"},
	{"TW", "Taiwan"},
	{"TZ", "Tanzania"},
	{"UA", "Ukraine"},
	{"UG", "Uganda"},
	{"UM", "United States Minor Outlying Islands"},
	{"US", "United States of America"},
	{"UY", "Uruguay"},
	{"UZ", "Uzbekistan"},
	{"VA", "Holy See"},
	{"VC", "Saint Vincent and the Grenadines"},
	{"VE", "Venezuela"},
	{"VG", "Virgin Islands (British)"},
	{"VI", "Virgin Islands (U.S.)"},
	{"VN", "Viet Nam"},
	{"VU", "Vanuatu"},
	{"WF", "Wallis and Futuna"},
	{"WS", "Samoa"},
	{"YE", "Yemen"},
	{"YT", "Mayotte"},
	{"ZA", "South Africa"},
	{"ZM", "Zambia"},
	{"ZW", "Zimbabwe"},
}

var (
	iso3166ByCode = buildISO3166Map()
	iso3166Codes  = buildISO3166Codes()
)

func buildISO3166Map() map[string]string {
	m := make(map[string]string, len(iso3166Entries))
	for _, entry := range iso3166Entries {
		m[entry.code] = entry.name
	}
	return m
}

func buildISO3166Codes() []string {
	codes := make([]string, len(iso3166Entries))
	for i, entry := range iso3166Entries {
		codes[i] = entry.code
	}
	return codes
}

// isAssignedISO3166 reports whether code is an officially assigned uppercase
// ISO 3166-1 alpha-2 country code.
func isAssignedISO3166(code string) bool {
	if len(code) != countryCodeLen {
		return false
	}
	_, ok := iso3166ByCode[code]
	return ok
}

// isoCountryCodeList returns a fresh sorted copy of all 249 assigned uppercase
// ISO 3166-1 alpha-2 country codes for editor completion.
func isoCountryCodeList() []string {
	return slices.Clone(iso3166Codes)
}

// describeISOCountryCode returns the English country name for an assigned
// ISO 3166-1 alpha-2 code, or empty string when unknown.
func describeISOCountryCode(code string) string {
	return iso3166ByCode[code]
}

// validateCountryCodes validates a policy address-group country leaf-list,
// refusing empty lists, duplicates, lowercase spellings, wrong lengths,
// unknown codes, and non-ISO regional/legacy codes (EU, AP, UK) with exact
// uppercase ISO 3166-1 alpha-2 fixes (AC-7).
func validateCountryCodes(group string, raw []string) ([]string, error) {
	target := group
	if target == "" {
		target = "<name>"
	}
	if len(raw) == 0 {
		var fix textbuf.Buffer
		fix.Str("set policy address-group ").Str(target).Str(" country [ NL ]")
		return nil, opererr.New(
			countryGroupPrefix(group)+"country list is empty",
			"A country-sourced address group requires at least one assigned uppercase ISO 3166-1 alpha-2 country code.",
			fix.String(),
		)
	}

	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, code := range raw {
		if err := validateOneCountryCode(group, target, code); err != nil {
			return nil, err
		}
		if _, dup := seen[code]; dup {
			var prob, why, fix textbuf.Buffer
			prob.Str(countryGroupPrefix(group)).Str("country code ").Quoted(code).Str(" is listed more than once")
			why.Str("Each ISO 3166-1 alpha-2 country code may appear only once in a country address group.")
			fix.Str("delete policy address-group ").Str(target).Str(" country ").Str(code)
			return nil, opererr.New(prob.String(), why.String(), fix.String())
		}
		seen[code] = struct{}{}
		out = append(out, code)
	}
	slices.Sort(out)
	return out, nil
}

func validateOneCountryCode(group, target, code string) error {
	if isAssignedISO3166(code) {
		return nil
	}
	upper := strings.ToUpper(code)
	if upper == "UK" {
		var prob, why, fix textbuf.Buffer
		prob.Str(countryGroupPrefix(group)).Str("country code ").Quoted(code).Str(" is not an assigned ISO 3166-1 alpha-2 code")
		why.Str("UK is an exceptionally reserved legacy code, not an assigned ISO 3166-1 alpha-2 country code; RIR UK records are not merged into GB. Use uppercase GB for the United Kingdom.")
		fix.Str("delete policy address-group ").Str(target).Str(" country ").Str(code).Str(", then set policy address-group ").Str(target).Str(" country [ GB ]")
		return opererr.New(prob.String(), why.String(), fix.String())
	}
	if upper == "EU" {
		return regionalCountryCodeError(group, target, code, "EU")
	}
	if upper == "AP" {
		return regionalCountryCodeError(group, target, code, "AP")
	}
	if isAssignedISO3166(upper) {
		var prob, why, fix textbuf.Buffer
		prob.Str(countryGroupPrefix(group)).Str("country code ").Quoted(code).Str(" must be uppercase ISO 3166-1 alpha-2")
		why.Str("Country codes must be two uppercase ASCII letters from ISO 3166-1 alpha-2 (for example ").Str(upper).Str(").")
		fix.Str("delete policy address-group ").Str(target).Str(" country ").Str(code).Str(", then set policy address-group ").Str(target).Str(" country [ ").Str(upper).Str(" ]")
		return opererr.New(prob.String(), why.String(), fix.String())
	}
	var prob, why, fix textbuf.Buffer
	prob.Str(countryGroupPrefix(group)).Str("country code ").Quoted(code).Str(" is not a valid ISO 3166-1 alpha-2 code")
	why.Str("Each entry must be an officially assigned two-letter uppercase ISO 3166-1 alpha-2 country code (for example NL, US, or GB).")
	fix.Str("delete policy address-group ").Str(target).Str(" country ").Str(code).Str(", then set policy address-group ").Str(target).Str(" country [ NL ]")
	return opererr.New(prob.String(), why.String(), fix.String())
}

func regionalCountryCodeError(group, target, rawCode, canonical string) error {
	var prob, why, fix textbuf.Buffer
	prob.Str(countryGroupPrefix(group)).Str("country code ").Quoted(rawCode).Str(" is a regional code, not an assigned ISO 3166-1 alpha-2 country code")
	why.Str(canonical).Str(" is a non-ISO regional RIR marker rather than an assigned ISO 3166-1 alpha-2 country code; list individual uppercase two-letter ISO country codes instead (for example NL, DE, or JP).")
	fix.Str("delete policy address-group ").Str(target).Str(" country ").Str(rawCode).Str(", then set policy address-group ").Str(target).Str(" country [ NL ]")
	return opererr.New(prob.String(), why.String(), fix.String())
}

func countryGroupPrefix(group string) string {
	if group == "" {
		return "policy address-group: "
	}
	var tb textbuf.Buffer
	return tb.Str("policy address-group ").Str(group).Str(": ").String()
}

// validateRIRImportFilename enforces that filename is a single clean relative
// filename under <config-dir>/rir-import/ with no separators, dot-dot
// segments, leading dots, or control characters.
func validateRIRImportFilename(registry, filename string) error {
	reg := registry
	if reg == "" {
		reg = "<registry>"
	}
	var fixBuf textbuf.Buffer
	fixBuf.Str("set system rir delegation-source ").Str(reg).Str(" file delegated-").Str(reg).Str("-extended-latest")
	fix := fixBuf.String()

	if filename == "" {
		var prob textbuf.Buffer
		prob.Str("system rir delegation-source ").Str(reg).Str(" file is empty")
		return opererr.New(prob.String(),
			"Local RIR import requires a single clean filename under <config-dir>/rir-import/.", fix)
	}
	if len(filename) > maxRIRImportFileLen {
		var prob textbuf.Buffer
		prob.Str("system rir delegation-source ").Str(reg).Str(" file exceeds 255 bytes")
		return opererr.New(prob.String(),
			"Local RIR import filenames are bounded to 255 bytes.", fix)
	}
	if filename[0] == '.' {
		return badRIRFilenameError(reg, filename, "must not start with a dot", fix)
	}
	if strings.Contains(filename, "..") {
		return badRIRFilenameError(reg, filename, "must not contain '..'", fix)
	}
	if strings.ContainsAny(filename, "/\\") {
		return badRIRFilenameError(reg, filename, "must not contain path separators", fix)
	}
	for i := range len(filename) {
		c := filename[i]
		if c < 0x20 {
			return badRIRFilenameError(reg, filename, "must not contain control characters", fix)
		}
		if c == 0x7f {
			return badRIRFilenameError(reg, filename, "must not contain control characters", fix)
		}
	}
	return nil
}

func badRIRFilenameError(reg, filename, reason, fix string) error {
	var prob, why textbuf.Buffer
	prob.Str("system rir delegation-source ").Str(reg).Str(" file ").Quoted(filename).Str(" is invalid: ").Str(reason)
	why.Str("Local RIR import accepts only a single clean relative filename inside <config-dir>/rir-import/ (no paths, '..', leading '.', or symlinks).")
	return opererr.New(prob.String(), why.String(), fix)
}

// validateCountryAddressGroupEntry is the original-tree entry validator for
// policy/address-group[*], validating country codes whenever the country leaf
// is configured.
func validateCountryAddressGroupEntry(entry *config.Tree, name string) error {
	if entry == nil {
		return nil
	}
	fields := entry.ToPluginMap()
	raw, present := fields[sourceKindCountry]
	// refuse-by-default: guards config.RegisterEntryTreeValidator -- address groups without a country leaf are checked by their own source validators
	if !present {
		return nil
	}
	codes, ok := extractStringLeafList(raw)
	if !ok {
		var prob, fix textbuf.Buffer
		prob.Str(countryGroupPrefix(name)).Str("country must be a list of ISO 3166-1 alpha-2 country codes")
		fix.Str("set policy address-group ").Str(name).Str(" country [ NL ]")
		return opererr.New(prob.String(),
			"Every country entry must be a two-letter uppercase ISO 3166-1 alpha-2 country code.",
			fix.String())
	}
	_, err := validateCountryCodes(name, codes)
	return err
}

// validateRIRDelegationSourceEntry is the original-tree entry validator for
// system/rir/delegation-source[*], enforcing url/file mutual exclusivity,
// clean local import filenames, valid fetch URLs, and valid verify-md5 values.
func validateRIRDelegationSourceEntry(entry *config.Tree, reg string) error {
	if entry == nil {
		return nil
	}
	fields := entry.ToPluginMap()
	_, err := parseOneRIRSourceEntry(reg, fields)
	return err
}

func extractStringLeafList(raw any) ([]string, bool) {
	switch v := raw.(type) {
	case string:
		return []string{v}, true
	case []string:
		return slices.Clone(v), true
	case []any:
		out := make([]string, 0, len(v))
		for _, item := range v {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		return out, true
	default:
		items := configvalue.LeafList(raw)
		return items, len(items) > 0
	}
}
