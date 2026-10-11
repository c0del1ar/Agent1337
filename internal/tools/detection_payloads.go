package tools

// detection_payloads — validasi konten deteksi embedded (sigma + yara)
// terhadap fixture sintetis INERT (Q4d, PLAN/10 §2.4 lanjutan). GENERATOR
// murni: tanpa jaringan, tanpa eksekusi, tanpa baca file eksternal; fixture
// hanya berisi PENANDA pola — baris log sintetis (IP dokumentasi RFC 5737)
// dan file teks marker, bukan materi yang berfungsi.
//
// Dua nilai sekaligus:
//  1. Self-check/regresi: setiap rule embedded WAJIB menangkap fixture-nya
//     sendiri — perubahan rule yang merusak deteksi = baris fail. Sampel
//     kontrol "bersih" memastikan rule tidak salah-cocok pada trafik normal.
//  2. Corpus ekspor: fixture ditulis ke samples/ supaya user bisa menguji
//     STACK DETEKSI MILIKNYA (SIEM/EDR/yara asli) dengan materi yang sama.
//
// Evaluasi memakai mesin yang PERSIS sama dengan sigma_check
// (newSigmaStates/sigmaApplyEvent/finalizeSigmaMatches) dan yara_lite
// (yaraScanRule) — satu sumber kebenaran, bukan implementasi kedua.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agent1337/internal/registry"
)

// detControlLines sampel kontrol "bersih": trafik normal tanpa penanda rule
// apa pun — dipakai memastikan rule set tidak salah-cocok (false positive).
// Urutan tetap. Bila suatu saat rule baru (sah) cocok di sini, hasilnya
// state warn + catatan — sinyal untuk ditinjau, bukan kegagalan tool.
var detControlLines = []string{
	"Oct 11 10:00:01 host sshd[9001]: Accepted password for deploy from 192.0.2.50 port 51000 ssh2",
	`192.0.2.51 - - [11/Oct/2026:10:01:01 +0000] "GET /index.html HTTP/1.1" 200 4523`,
	"Oct 11 10:02:01 host systemd[1]: Started Daily apt download activities.",
	"Oct 11 10:03:01 host sshd[9002]: Connection closed by 192.0.2.52 port 51001 [preauth]",
}

// detSigmaFixtures fixture per ID rule sigma embedded — kunci HARUS persis
// sama dengan sigmaRules[i].ID (test coverage menjaga keduanya tetap
// sinkron). Fungsi (bukan slice bersama) supaya tiap evaluasi dapat salinan
// segar. Ambang agregasi memakai konstanta asli (fixture ikut bergerak bila
// ambang diubah — jujur, bukan angka duplikat).
var detSigmaFixtures = map[string]func() []string{
	"SIGMA-001": func() []string {
		lines := make([]string, 0, sigmaBruteForceThreshold)
		for i := 0; i < sigmaBruteForceThreshold; i++ {
			lines = append(lines, fmt.Sprintf(
				"Oct 11 09:15:%02d host sshd[%d]: Failed password for labuser from 192.0.2.10 port %d ssh2",
				i, 1200+i, 40100+i))
		}
		return lines
	},
	"SIGMA-002": func() []string {
		users := []string{"alice", "bob", "carol"}
		lines := make([]string, 0, len(users))
		for i, u := range users {
			lines = append(lines, fmt.Sprintf(
				"Oct 11 09:16:%02d host sshd[%d]: Failed password for %s from 192.0.2.11 port %d ssh2",
				i, 1300+i, u, 40200+i))
		}
		return lines
	},
	"SIGMA-003": func() []string {
		return []string{
			"Oct 11 09:17:01 host sshd[1400]: Invalid user bob from 192.0.2.12 port 40300",
		}
	},
	"SIGMA-004": func() []string {
		return []string{
			"Oct 11 09:18:01 host sshd[1500]: Accepted password for root from 192.0.2.13 port 40400 ssh2",
		}
	},
	"SIGMA-005": func() []string {
		return []string{
			`192.0.2.20 - - [11/Oct/2026:09:20:01 +0000] "GET /../../etc/passwd HTTP/1.1" 200 1234`,
		}
	},
	"SIGMA-006": func() []string {
		return []string{
			`192.0.2.21 - - [11/Oct/2026:09:21:01 +0000] "GET /search?q=%27+or+1%3d1 HTTP/1.1" 200 99`,
		}
	},
	"SIGMA-007": func() []string {
		lines := make([]string, 0, sigmaWebScanThreshold)
		for i := 0; i < sigmaWebScanThreshold; i++ {
			lines = append(lines, fmt.Sprintf(
				`192.0.2.22 - - [11/Oct/2026:09:22:00 +0000] "GET /page-%d HTTP/1.1" 404 0`, i))
		}
		return lines
	},
	"SIGMA-008": func() []string {
		return []string{
			"Oct 11 09:30:01 host sudo: admin : COMMAND=/usr/bin/apt update",
		}
	},
	"SIGMA-009": func() []string {
		return []string{
			"Oct 11 09:31:01 host useradd[2345]: new user: name=labuser, UID=1001, GID=1001, home=/home/labuser",
		}
	},
	"SIGMA-010": func() []string {
		return []string{
			"Oct 11 09:32:01 host auditd: exec nc -l 127.0.0.1 8080",
		}
	},
}

// detYaraFixtures konten file marker per Name rule yara embedded. Semua
// INERT: teks penanda, bukan program — tidak pernah dieksekusi. eicar
// ditulis PERSIS string kanonik (68 byte, tanpa baris tambahan) supaya tetap
// valid untuk scanner AV nyata; yang lain pakai baris komentar penjelas.
var detYaraFixtures = map[string][]byte{
	"eicar_test_file": []byte("X5O!P%@AP[4\\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*"),
	"upx_packed_marker": []byte(
		"# inert detection fixture — marker bytes only, not a packed binary\n" +
			"UPX!\n"),
	"powershell_encoded_command": []byte(
		"# inert detection fixture — the base64 below decodes to the harmless string \"detection-test\"\n" +
			"powershell.exe -enc ZGV0ZWN0aW9uLXRlc3Q=\n"),
	"php_webshell_eval_b64": []byte(
		"# inert detection fixture — marker fragment only, not valid PHP (no <?php tag, no code)\n" +
			"eval(base64_decode\n"),
	"credential_dumping_marker": []byte(
		"# inert detection fixture — command-name marker string only, not executable\n" +
			"sekurlsa::logonpasswords\n"),
}

// detResult hasil validasi satu fixture (atau kontrol).
type detResult struct {
	Engine string `json:"engine"` // sigma | yara
	Rule   string `json:"rule"`   // SIGMA-00N | nama rule yara | control_clean
	State  string `json:"state"`  // pass | fail | warn
	File   string `json:"file,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// detReport isi artifact detection_payloads.json.
type detReport struct {
	Engine            string      `json:"engine"`
	SigmaRulesVersion string      `json:"sigmaRulesVersion"`
	YaraRulesVersion  string      `json:"yaraRulesVersion"`
	SigmaRules        int         `json:"sigmaRules"`
	YaraRules         int         `json:"yaraRules"`
	Passed            int         `json:"passed"`
	Failed            int         `json:"failed"`
	ControlMatches    int         `json:"controlMatches"`
	Results           []detResult `json:"results"`
	Control           *detResult  `json:"control,omitempty"`
	Notes             []string    `json:"notes,omitempty"`
}

// DetectionPayloads membuat tool `detection_payloads`.
func DetectionPayloads() *registry.Tool {
	return &registry.Tool{
		Name:        "detection_payloads",
		Version:     "1.0.0",
		Category:    "hardening",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNone,
		Description: "Validate the embedded detection rule sets (sigma_check " + SigmaRulesVersion + " + yara_lite " + YaraRulesVersion + ") against generated INERT fixtures — one per rule: synthetic log lines (RFC 5737 documentation IPs) and text marker files (EICAR, UPX!, -enc, eval(base64_decode, sekurlsa). Every rule must catch its own fixture (pass/fail per rule = regression check for detection content); a clean control sample must stay unmatched (false-positive check). Fixtures are exported to samples/ so you can test YOUR OWN detection stack (SIEM/EDR/real yara). Pure generator: no network, no execution, everything stays in the task workdir.",
		Params: []registry.Param{
			{Name: "engine", Type: registry.ParamEnum,
				Enum:        []string{"all", "sigma", "yara"},
				Default:     "all",
				Description: "Which rule set to validate (default all)"},
		},
		Run: runDetectionPayloads,
	}
}

func runDetectionPayloads(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	engine := strParam(in.Params, "engine", "all")
	if engine == "" {
		engine = "all"
	}
	switch engine {
	case "all", "sigma", "yara":
	default:
		return registry.Output{}, fmt.Errorf("engine %q tidak dikenal (all|sigma|yara)", engine)
	}
	ev.Log("info", "detection_payloads: engine="+engine)

	nSigma, nYara := 0, 0
	if engine != "yara" {
		nSigma = len(sigmaRules)
	}
	if engine != "sigma" {
		nYara = len(embeddedYaraRules)
	}
	total := int64(nSigma + nYara)
	if nSigma > 0 {
		total++ // kontrol bersih (hanya untuk sigma)
	}

	rep := detReport{
		Engine:            engine,
		SigmaRulesVersion: SigmaRulesVersion,
		YaraRulesVersion:  YaraRulesVersion,
		SigmaRules:        nSigma,
		YaraRules:         nYara,
	}
	var (
		passed, failed int
		controlMatches int
		samplesWritten int64
		sampleBytes    int64
		writeErrs      []string
	)
	done := int64(0)

	// writeSample menulis satu fixture ke workdir (best-effort: kegagalan
	// tulis tidak mengubah hasil validasi — mesin sudah jalan di memori).
	writeSample := func(rel string, content []byte) string {
		full := filepath.Join(in.Workdir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err.Error()
		}
		if err := os.WriteFile(full, content, 0o644); err != nil {
			return err.Error()
		}
		samplesWritten++
		sampleBytes += int64(len(content))
		return ""
	}

	// --- sigma ---
	if nSigma > 0 {
		for ri := range sigmaRules {
			if err := ctx.Err(); err != nil {
				return registry.Output{}, fmt.Errorf("dibatalkan")
			}
			r := &sigmaRules[ri]
			done++
			ev.Progress(done, total)

			build, ok := detSigmaFixtures[r.ID]
			if !ok {
				failed++
				rep.Results = append(rep.Results, detResult{
					Engine: "sigma", Rule: r.ID, State: "fail",
					Detail: "fixture belum dipetakan untuk rule ini (tambahkan di detSigmaFixtures)",
				})
				ev.Row(registry.Row{Target: r.ID, State: "fail",
					Detail: "fixture belum dipetakan (rule baru belum divalidasi)"})
				continue
			}
			lines := build()
			states := newSigmaStates()
			for _, ln := range lines {
				sigmaApplyEvent(states, ln)
			}
			matches, _ := finalizeSigmaMatches(states)
			var hits int64
			for _, m := range matches {
				if m.ID == r.ID {
					hits = m.Hits
					break
				}
			}
			rel := "samples/sigma/" + r.ID + ".log"
			content := []byte(strings.Join(lines, "\n") + "\n")
			if werr := writeSample(rel, content); werr != "" {
				writeErrs = append(writeErrs, rel+": "+werr)
				ev.Log("warn", "tulis "+rel+": "+werr)
			}
			res := detResult{Engine: "sigma", Rule: r.ID, File: rel}
			if hits > 0 {
				res.State = "pass"
				res.Detail = fmt.Sprintf("fixture %d baris terdeteksi (hits=%d)", len(lines), hits)
				passed++
			} else {
				res.State = "fail"
				res.Detail = "fixture TIDAK terdeteksi oleh rule — periksa perubahan konten deteksi"
				failed++
			}
			rep.Results = append(rep.Results, res)
			ev.Row(registry.Row{Target: r.ID, State: res.State, Detail: res.Detail})
		}

		// Kontrol bersih — false-positive check.
		done++
		ev.Progress(done, total)
		states := newSigmaStates()
		for _, ln := range detControlLines {
			sigmaApplyEvent(states, ln)
		}
		matches, _ := finalizeSigmaMatches(states)
		controlMatches = len(matches)
		rel := "samples/sigma/control_clean.log"
		if werr := writeSample(rel, []byte(strings.Join(detControlLines, "\n")+"\n")); werr != "" {
			writeErrs = append(writeErrs, rel+": "+werr)
			ev.Log("warn", "tulis "+rel+": "+werr)
		}
		ctrl := &detResult{Engine: "sigma", Rule: "control_clean", File: rel}
		if controlMatches == 0 {
			ctrl.State = "pass"
			ctrl.Detail = "tidak ada rule yang salah-cocok pada sampel kontrol bersih"
		} else {
			ctrl.State = "warn"
			ids := make([]string, 0, controlMatches)
			for _, m := range matches {
				ids = append(ids, m.ID)
			}
			if len(ids) > 5 {
				ids = ids[:5]
			}
			ctrl.Detail = fmt.Sprintf("%d rule cocok sampel kontrol bersih (%s) — periksa false positive",
				controlMatches, strings.Join(ids, ", "))
		}
		rep.Control = ctrl
		ev.Row(registry.Row{Target: "control_clean", State: ctrl.State, Detail: ctrl.Detail})
	}

	// --- yara ---
	if nYara > 0 {
		for i := range embeddedYaraRules {
			if err := ctx.Err(); err != nil {
				return registry.Output{}, fmt.Errorf("dibatalkan")
			}
			rule := embeddedYaraRules[i]
			done++
			ev.Progress(done, total)

			data, ok := detYaraFixtures[rule.Name]
			if !ok {
				failed++
				rep.Results = append(rep.Results, detResult{
					Engine: "yara", Rule: rule.Name, State: "fail",
					Detail: "fixture belum dipetakan untuk rule ini (tambahkan di detYaraFixtures)",
				})
				ev.Row(registry.Row{Target: rule.Name, State: "fail",
					Detail: "fixture belum dipetakan (rule baru belum divalidasi)"})
				continue
			}
			hits, matched := yaraScanRule(rule, data)
			rel := "samples/yara/" + rule.Name + ".txt"
			if werr := writeSample(rel, data); werr != "" {
				writeErrs = append(writeErrs, rel+": "+werr)
				ev.Log("warn", "tulis "+rel+": "+werr)
			}
			res := detResult{Engine: "yara", Rule: rule.Name, File: rel}
			if matched {
				res.State = "pass"
				res.Detail = fmt.Sprintf("fixture %d byte terdeteksi (hits=%d)", len(data), len(hits))
				passed++
			} else {
				res.State = "fail"
				res.Detail = "fixture TIDAK terdeteksi oleh rule — periksa perubahan konten deteksi"
				failed++
			}
			rep.Results = append(rep.Results, res)
			ev.Row(registry.Row{Target: rule.Name, State: res.State, Detail: res.Detail})
		}
	}

	rep.Passed = passed
	rep.Failed = failed
	rep.ControlMatches = controlMatches
	rep.Notes = []string{
		"generator murni: tanpa jaringan, tanpa eksekusi; fixture inert (penanda pola, bukan materi berfungsi)",
		"IP sampel dari blok dokumentasi RFC 5737 (192.0.2.0/24) — tidak menunjuk host nyata",
		"validasi lewat mesin yang sama dengan sigma_check & yara_lite (satu sumber kebenaran)",
		"corpus diekspor ke samples/ — pakai untuk menguji stack deteksi milikmu (SIEM/EDR/yara)",
	}
	if failed > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d rule GAGAL menangkap fixture sendiri — konten deteksi berubah/rusak", failed))
	}
	if controlMatches > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d rule cocok sampel kontrol bersih — periksa false positive", controlMatches))
	}
	if len(writeErrs) > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d file sampel gagal ditulis: %s", len(writeErrs), strings.Join(writeErrs, "; ")))
	}

	if b, err := json.MarshalIndent(rep, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "detection_payloads.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	// Counter WAJIB lewat ev.Counter: taskmgr.finalize menimpa
	// Summary.Counters dengan snapshot emitter (manager.go), jadi nilai
	// Summary saja hilang di produksi.
	counters := map[string]int64{
		"rules_total":     int64(nSigma + nYara),
		"rules_passed":    int64(passed),
		"rules_failed":    int64(failed),
		"control_matches": int64(controlMatches),
		"samples_written": samplesWritten,
		"sample_bytes":    sampleBytes,
	}
	for k, v := range counters {
		ev.Counter(k, v)
	}

	// Sampel ringkas untuk model.
	var samples []string
	if failed == 0 {
		samples = append(samples, fmt.Sprintf("semua %d rule menangkap fixture-nya", passed))
	} else {
		for _, r := range rep.Results {
			if r.State == "fail" && len(samples) < 10 {
				samples = append(samples, "GAGAL: "+r.Rule+" — "+r.Detail)
			}
		}
	}
	samples = append(samples, fmt.Sprintf("corpus: %d file di samples/ untuk uji stack deteksi milikmu", samplesWritten))

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "detection_payloads", Status: "ok",
			Counters: counters,
			Samples:  samples,
			Notes:    rep.Notes,
		},
		Artifacts: []registry.ArtifactRef{
			{Name: "samples/", Kind: "text", Entries: samplesWritten, SizeBytes: sampleBytes},
			{Name: "detection_payloads.json", Kind: "json"},
		},
	}, nil
}
