package tools

// phone_intel — OSINT nomor telepon 100% OFFLINE: parsing bentuk
// internasional/nasional, identifikasi kode negara + kode area umum,
// tipe nomor heuristik (mobile/fixed/voip), dan normalisasi E.164.
// READ-ONLY dan TANPA jaringan: tidak ada query ke layanan apa pun —
// nomor tidak pernah meninggalkan mesin ini.
//
// Batas yang disadari: tanpa libphonenumber, validasi panjang per negara
// bersifat heuristik; notes menyatakan itu.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"agent1337/internal/registry"
)

// phoneCountry kode panggil negara yang umum dipakai.
type phoneCountry struct {
	Code string // ISO 3166-1 alpha-2
	Name string
	// NSN min/max digits (national significant number, heuristik).
	Min, Max int
}

// phoneCountries peta kode panggil → negara. Beberapa negara berbagi kode
// (NANP +1) — diwakili satu entri dengan catatan.
var phoneCountries = map[string]phoneCountry{
	"1":   {Code: "US", Name: "United States/Canada (NANP)", Min: 10, Max: 10},
	"7":   {Code: "RU", Name: "Russia/Kazakhstan", Min: 10, Max: 10},
	"20":  {Code: "EG", Name: "Egypt", Min: 10, Max: 10},
	"27":  {Code: "ZA", Name: "South Africa", Min: 9, Max: 9},
	"30":  {Code: "GR", Name: "Greece", Min: 10, Max: 10},
	"31":  {Code: "NL", Name: "Netherlands", Min: 9, Max: 9},
	"32":  {Code: "BE", Name: "Belgium", Min: 8, Max: 9},
	"33":  {Code: "FR", Name: "France", Min: 9, Max: 9},
	"34":  {Code: "ES", Name: "Spain", Min: 9, Max: 9},
	"36":  {Code: "HU", Name: "Hungary", Min: 8, Max: 9},
	"39":  {Code: "IT", Name: "Italy", Min: 9, Max: 11},
	"40":  {Code: "RO", Name: "Romania", Min: 9, Max: 9},
	"41":  {Code: "CH", Name: "Switzerland", Min: 9, Max: 9},
	"43":  {Code: "AT", Name: "Austria", Min: 10, Max: 11},
	"44":  {Code: "GB", Name: "United Kingdom", Min: 10, Max: 10},
	"45":  {Code: "DK", Name: "Denmark", Min: 8, Max: 8},
	"46":  {Code: "SE", Name: "Sweden", Min: 7, Max: 9},
	"47":  {Code: "NO", Name: "Norway", Min: 8, Max: 8},
	"48":  {Code: "PL", Name: "Poland", Min: 9, Max: 9},
	"49":  {Code: "DE", Name: "Germany", Min: 10, Max: 11},
	"51":  {Code: "PE", Name: "Peru", Min: 8, Max: 9},
	"52":  {Code: "MX", Name: "Mexico", Min: 10, Max: 10},
	"54":  {Code: "AR", Name: "Argentina", Min: 10, Max: 11},
	"55":  {Code: "BR", Name: "Brazil", Min: 10, Max: 11},
	"56":  {Code: "CL", Name: "Chile", Min: 9, Max: 9},
	"57":  {Code: "CO", Name: "Colombia", Min: 10, Max: 10},
	"60":  {Code: "MY", Name: "Malaysia", Min: 9, Max: 10},
	"61":  {Code: "AU", Name: "Australia", Min: 9, Max: 9},
	"62":  {Code: "ID", Name: "Indonesia", Min: 9, Max: 12},
	"63":  {Code: "PH", Name: "Philippines", Min: 10, Max: 10},
	"64":  {Code: "NZ", Name: "New Zealand", Min: 8, Max: 10},
	"65":  {Code: "SG", Name: "Singapore", Min: 8, Max: 8},
	"66":  {Code: "TH", Name: "Thailand", Min: 9, Max: 9},
	"81":  {Code: "JP", Name: "Japan", Min: 9, Max: 10},
	"82":  {Code: "KR", Name: "South Korea", Min: 9, Max: 10},
	"84":  {Code: "VN", Name: "Vietnam", Min: 9, Max: 10},
	"86":  {Code: "CN", Name: "China", Min: 11, Max: 11},
	"90":  {Code: "TR", Name: "Turkey", Min: 10, Max: 10},
	"91":  {Code: "IN", Name: "India", Min: 10, Max: 10},
	"92":  {Code: "PK", Name: "Pakistan", Min: 10, Max: 10},
	"94":  {Code: "LK", Name: "Sri Lanka", Min: 9, Max: 9},
	"95":  {Code: "MM", Name: "Myanmar", Min: 8, Max: 10},
	"98":  {Code: "IR", Name: "Iran", Min: 10, Max: 10},
	"212": {Code: "MA", Name: "Morocco", Min: 9, Max: 9},
	"213": {Code: "DZ", Name: "Algeria", Min: 9, Max: 9},
	"216": {Code: "TN", Name: "Tunisia", Min: 8, Max: 8},
	"218": {Code: "LY", Name: "Libya", Min: 9, Max: 10},
	"220": {Code: "GM", Name: "Gambia", Min: 7, Max: 7},
	"234": {Code: "NG", Name: "Nigeria", Min: 10, Max: 10},
	"254": {Code: "KE", Name: "Kenya", Min: 9, Max: 9},
	"255": {Code: "TZ", Name: "Tanzania", Min: 9, Max: 9},
	"256": {Code: "UG", Name: "Uganda", Min: 9, Max: 9},
	"263": {Code: "ZW", Name: "Zimbabwe", Min: 9, Max: 10},
	"351": {Code: "PT", Name: "Portugal", Min: 9, Max: 9},
	"352": {Code: "LU", Name: "Luxembourg", Min: 9, Max: 9},
	"353": {Code: "IE", Name: "Ireland", Min: 9, Max: 9},
	"358": {Code: "FI", Name: "Finland", Min: 9, Max: 10},
	"370": {Code: "LT", Name: "Lithuania", Min: 8, Max: 8},
	"371": {Code: "LV", Name: "Latvia", Min: 8, Max: 8},
	"372": {Code: "EE", Name: "Estonia", Min: 7, Max: 8},
	"380": {Code: "UA", Name: "Ukraine", Min: 9, Max: 9},
	"385": {Code: "HR", Name: "Croatia", Min: 8, Max: 9},
	"420": {Code: "CZ", Name: "Czechia", Min: 9, Max: 9},
	"421": {Code: "SK", Name: "Slovakia", Min: 9, Max: 9},
	"852": {Code: "HK", Name: "Hong Kong", Min: 8, Max: 8},
	"880": {Code: "BD", Name: "Bangladesh", Min: 10, Max: 10},
	"886": {Code: "TW", Name: "Taiwan", Min: 9, Max: 9},
	"961": {Code: "LB", Name: "Lebanon", Min: 7, Max: 8},
	"962": {Code: "JO", Name: "Jordan", Min: 9, Max: 9},
	"966": {Code: "SA", Name: "Saudi Arabia", Min: 9, Max: 9},
	"971": {Code: "AE", Name: "United Arab Emirates", Min: 9, Max: 9},
	"972": {Code: "IL", Name: "Israel", Min: 9, Max: 9},
	"973": {Code: "BH", Name: "Bahrain", Min: 8, Max: 8},
	"974": {Code: "QA", Name: "Qatar", Min: 8, Max: 8},
	"976": {Code: "MN", Name: "Mongolia", Min: 8, Max: 8},
	"977": {Code: "NP", Name: "Nepal", Min: 10, Max: 10},
}

// phoneMobilePrefixes prefiks NSN yang menandakan mobile per negara
// (heuristik dari penomoran nasional; tidak lengkap). Negara tanpa entri
// (termasuk NANP — nomor portabel) dilaporkan "unknown", bukan diklaim.
var phoneMobilePrefixes = map[string][]string{
	"ID": {"8"},
	"GB": {"7"},
	"DE": {"15", "16", "17"},
	"FR": {"6", "7"},
	"NL": {"6"},
	"BE": {"4"},
	"IT": {"3"},
	"ES": {"6", "7"},
	"PT": {"9"},
	"PL": {"5", "6", "7", "8"},
	"SE": {"7"},
	"NO": {"4", "9"},
	"DK": {"2", "3", "4", "5"},
	"FI": {"4", "5"},
	"AU": {"4"},
	"NZ": {"2"},
	"SG": {"8", "9"},
	"MY": {"1"},
	"TH": {"6", "8", "9"},
	"VN": {"3", "5", "7", "8", "9"},
	"IN": {"6", "7", "8", "9"},
	"CN": {"1"},
	"JP": {"7", "8", "9"},
	"KR": {"1"},
	"BR": {"9"},
	"MX": {"5"},
	"AR": {"9"},
	"TR": {"5"},
	"RU": {"9"},
	"UA": {"5", "6", "7", "9"},
}

// phoneNonDigits membersihkan pemisah umum.
var phoneNonDigits = regexp.MustCompile(`[^\d+]`)

// PhoneIntel mengembalikan definisi tool `phone_intel`.
func PhoneIntel() *registry.Tool {
	return &registry.Tool{
		Name:        "phone_intel",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskInfo,
		InputKind:   registry.InputNone,
		MitreID:     "T1589.001",
		MitreName:   "Gather Victim Identity Information: Credentials",
		MaxTargets:  32,
		Description: "Parse and classify phone numbers fully offline: country calling code, region, heuristic number type (mobile/fixed/voip by national prefixes), E.164 normalization, and validation hints. No network calls — numbers never leave the machine.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamString, Required: true,
				Description: "Phone numbers, comma/newline separated (international +CC… or national 0… with a default_region)"},
			{Name: "default_region", Type: registry.ParamString,
				Description: "ISO country code (e.g. ID, US) used for national numbers without a + prefix"},
		},
		Run: runPhoneIntel,
	}
}

type phoneResult struct {
	Input       string `json:"input"`
	E164        string `json:"e164,omitempty"`
	CountryCode string `json:"country_code,omitempty"` // kode panggil
	Region      string `json:"region,omitempty"`       // ISO alpha-2
	Country     string `json:"country,omitempty"`
	NSN         string `json:"nsn,omitempty"`  // national significant number
	Type        string `json:"type,omitempty"` // mobile | fixed | unknown
	ValidLen    bool   `json:"valid_length"`
	State       string `json:"state"` // parsed | invalid
	Detail      string `json:"detail,omitempty"`
}

func runPhoneIntel(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	raw, _ := in.Params["targets"].(string)
	targets := splitCommaList(raw)
	if len(targets) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	defaultRegion := strings.ToUpper(strings.TrimSpace(strParam(in.Params, "default_region", "")))

	total := int64(len(targets))
	ev.Progress(0, total)

	results := make([]phoneResult, 0, len(targets))
	counts := map[string]int64{}
	for i, t := range targets {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		res := parsePhoneNumber(t, defaultRegion)
		results = append(results, res)
		counts[res.State]++
		if res.State == "parsed" {
			counts["type_"+res.Type]++
			if res.ValidLen {
				counts["valid_length"]++
			}
		}
		detail := res.Detail
		if detail == "" {
			detail = fmt.Sprintf("%s %s (%s) %s", res.Country, res.Type, res.Region, res.E164)
		}
		ev.Row(registry.Row{Target: t, State: res.State, Detail: sanitizeDetail(detail), Extra: marshalAny(res)})
		ev.Progress(int64(i+1), total)
	}

	for _, c := range []struct {
		key string
		n   int64
	}{
		{"numbers", int64(len(targets))},
		{"parsed", counts["parsed"]},
		{"mobile", counts["type_mobile"]},
		{"fixed", counts["type_fixed"]},
		{"unknown_type", counts["type_unknown"]},
		{"valid_length", counts["valid_length"]},
		{"invalid", counts["invalid"]},
	} {
		if c.n > 0 {
			ev.Counter(c.key, c.n)
		}
	}

	if err := writePhoneArtifact(in.Workdir, results); err != nil {
		ev.Log("error", "failed writing artifact: "+err.Error())
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, res := range results {
		if len(samples) >= 20 {
			break
		}
		if res.State == "parsed" {
			s := fmt.Sprintf("%s → %s %s %s", res.Input, res.E164, res.Country, res.Type)
			if !res.ValidLen {
				s += " (panjang tidak lazim)"
			}
			samples = append(samples, s)
		} else {
			samples = append(samples, res.Input+" tidak bisa diparse")
		}
	}
	ev.Log("info", fmt.Sprintf("phone intel finished: %d parsed (%d mobile), %d invalid",
		counts["parsed"], counts["type_mobile"], counts["invalid"]))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "phone_intel",
			Counters: map[string]int64{
				"numbers": int64(len(targets)), "parsed": counts["parsed"],
				"mobile": counts["type_mobile"], "fixed": counts["type_fixed"],
				"valid_length": counts["valid_length"], "invalid": counts["invalid"],
			},
			Samples: samples,
			Notes: []string{
				"100% OFFLINE: tidak ada jaringan — nomor tidak pernah meninggalkan mesin ini",
				"tipe nomor (mobile/fixed) heuristik dari prefiks nasional, bukan database operator",
				"valid_length heuristik per negara; nomor bisa valid secara bentuk tapi tidak aktif",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "phone_intel.json", Kind: "json"}},
	}, nil
}

// parsePhoneNumber memproses satu nomor. Murni (tanpa I/O) — bisa di-fuzz.
func parsePhoneNumber(input, defaultRegion string) phoneResult {
	res := phoneResult{Input: input}
	cleaned := phoneNonDigits.ReplaceAllString(input, "")
	if strings.Count(cleaned, "+") > 1 {
		res.State = "invalid"
		res.Detail = "lebih dari satu tanda +"
		return res
	}
	// "+" hanya bermakna sebagai awalan internasional. "+" di tengah
	// (mis. "0+") bukan pemisah yang bisa dibuang — kalau lolos, dia
	// ikut masuk ke NSN dan merusak E.164 ("+880+", temuan fuzzer).
	if strings.IndexByte(cleaned, '+') > 0 {
		res.State = "invalid"
		res.Detail = "tanda + hanya boleh di awal nomor"
		return res
	}

	digits := strings.TrimPrefix(cleaned, "+")
	if digits == "" {
		res.State = "invalid"
		res.Detail = "tidak ada digit"
		return res
	}
	international := strings.HasPrefix(cleaned, "+")

	// Tanpa + : gunakan default region untuk menebak kode panggil.
	if !international {
		if defaultRegion != "" {
			if code, ok := phoneCallingCodeForRegion(strings.ToUpper(defaultRegion)); ok {
				// Buang trunk prefix "0" bila ada (konvensi nasional).
				digits = strings.TrimPrefix(digits, "0")
				digits = code + digits
				international = true
			}
		}
		if !international {
			res.State = "invalid"
			res.Detail = "tanpa awalan + dan tanpa default_region — tidak bisa menentukan kode negara"
			return res
		}
	}

	// Cari kode panggil terpanjang yang cocok (1-3 digit).
	var country phoneCountry
	codeLen := 0
	for l := 3; l >= 1; l-- {
		if len(digits) <= l {
			continue
		}
		code := digits[:l]
		if c, ok := phoneCountries[code]; ok {
			country, codeLen = c, l
			break
		}
	}
	if codeLen == 0 {
		res.State = "invalid"
		res.Detail = "kode panggil negara tidak dikenal (database mencakup ~90 negara)"
		return res
	}
	res.CountryCode = digits[:codeLen]
	res.NSN = digits[codeLen:]
	res.Region = country.Code
	res.Country = country.Name
	res.ValidLen = len(res.NSN) >= country.Min && len(res.NSN) <= country.Max
	res.E164 = "+" + res.CountryCode + res.NSN
	res.Type = phoneNumberType(country.Code, res.NSN)
	res.State = "parsed"
	if !res.ValidLen {
		res.Detail = fmt.Sprintf("panjang NSN %d di luar rentang lazim %s (%d–%d)",
			len(res.NSN), country.Name, country.Min, country.Max)
	}
	return res
}

// phoneNumberType menebak tipe nomor dari prefiks nasional. Negara yang
// tidak ada di tabel (mis. NANP) → "unknown" (jujur: tidak bisa ditebak).
func phoneNumberType(region, nsn string) string {
	prefixes, ok := phoneMobilePrefixes[region]
	if !ok {
		return "unknown"
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(nsn, prefix) {
			return "mobile"
		}
	}
	// Negara dengan tabel prefiks: tanpa kecocokan dianggap fixed.
	if len(nsn) > 0 {
		return "fixed"
	}
	return "unknown"
}

// phoneCallingCodeForRegion mencari kode panggil dari kode ISO.
func phoneCallingCodeForRegion(region string) (string, bool) {
	for code, c := range phoneCountries {
		if c.Code == region {
			return code, true
		}
	}
	return "", false
}

func writePhoneArtifact(workdir string, results []phoneResult) error {
	b, err := json.MarshalIndent(results, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(workdir+"/phone_intel.json", append(b, '\n'), 0o644)
}
