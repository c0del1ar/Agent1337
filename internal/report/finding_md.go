package report

// Render markdown temuan per platform (issue #22): template HackerOne
// (field judul/severity/asset/steps/impact/supporting), Bugcrowd
// (description/expected-observed/severity justification VRT/
// remediation), dan generic. Jalur DEFAULT pengiriman tetap copy-paste
// manual oleh hunter; pengiriman otomatis hanya lewat sesi browser yang
// di-approve user satu per satu (tool browser_*, ADR 0002) — renderer
// ini sendiri tidak pernah mengirim ke mana pun.

import (
	"encoding/json"
	"fmt"
	"html"
	"strings"

	"agent1337/internal/cvss"
	"agent1337/internal/store"
	"agent1337/internal/vrt"
)

// Template markdown temuan.
const (
	TemplateHackerOne = "hackerone"
	TemplateBugcrowd  = "bugcrowd"
	TemplateGeneric   = "generic"
)

// RenderFindingMarkdown merender temuan menjadi markdown template
// platform. Template kosong = generic.
func RenderFindingMarkdown(f store.Finding, template string) (string, error) {
	switch template {
	case "", TemplateGeneric:
		return renderGenericMD(f), nil
	case TemplateHackerOne:
		return renderHackerOneMD(f), nil
	case TemplateBugcrowd:
		return renderBugcrowdMD(f), nil
	default:
		return "", fmt.Errorf("template %q tidak dikenal (hackerone|bugcrowd|generic)", template)
	}
}

// mdHeadingSanitize mencegah judul menyuntik heading/markdown baru.
func mdHeadingSanitize(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.TrimSpace(s)
}

// cvssLine ringkas vector + skor bila ada.
func cvssLine(f store.Finding) string {
	if f.CVSSVector == "" {
		return ""
	}
	if s, err := cvss.Parse(f.CVSSVector); err == nil {
		return fmt.Sprintf("%s — base %.1f (%s)", f.CVSSVector, s.Base, s.Severity)
	}
	return f.CVSSVector
}

// vrtLine id + nama + prioritas VRT bila ada.
func vrtLine(f store.Finding) string {
	if f.VRTID == "" {
		return ""
	}
	if n, ok := vrt.Lookup(f.VRTID); ok {
		p := fmt.Sprintf("P%d", n.Priority)
		if n.Priority == 0 {
			p = "unrated"
		}
		return fmt.Sprintf("%s (%s, %s)", f.VRTID, n.Name, p)
	}
	return f.VRTID
}

// evidenceLines memecah JSON array evidence jadi baris daftar.
func evidenceLines(f store.Finding) []string {
	var refs []string
	_ = json.Unmarshal([]byte(f.Evidence), &refs)
	return refs
}

func renderHackerOneMD(f store.Finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", mdHeadingSanitize(f.Title))
	fmt.Fprintf(&b, "**Severity:** %s", f.Severity)
	if line := cvssLine(f); line != "" {
		fmt.Fprintf(&b, " · CVSS: %s", line)
	}
	b.WriteString("\n")
	if f.CWE != "" {
		fmt.Fprintf(&b, "**CWE:** %s\n", f.CWE)
	}
	fmt.Fprintf(&b, "**Asset:** %s\n\n", mdHeadingSanitize(f.Asset))
	b.WriteString("## Steps to Reproduce\n\nInclude the numbered steps from the description below.\n\n")
	b.WriteString("## Impact\n\nStated at the end of the description below.\n\n")
	b.WriteString("## Description / Steps / Impact\n\n")
	b.WriteString(strings.TrimSpace(f.BodyMD) + "\n")
	if len(f.RemediationMD) > 0 || f.VRTID != "" {
		b.WriteString("\n## Supporting Material\n\n")
		if line := vrtLine(f); line != "" {
			fmt.Fprintf(&b, "- VRT (Bugcrowd taxonomy): %s\n", line)
		}
		if r := strings.TrimSpace(f.RemediationMD); r != "" {
			b.WriteString("\n### Remediation\n\n" + r + "\n")
		}
	}
	if refs := evidenceLines(f); len(refs) > 0 {
		b.WriteString("\n<!-- internal evidence references (do not paste into the platform): ")
		b.WriteString(strings.Join(refs, ", "))
		b.WriteString(" -->\n")
	}
	return b.String()
}

func renderBugcrowdMD(f store.Finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", mdHeadingSanitize(f.Title))
	fmt.Fprintf(&b, "**Asset:** %s\n\n", mdHeadingSanitize(f.Asset))
	b.WriteString("## Description\n\n")
	b.WriteString(strings.TrimSpace(f.BodyMD) + "\n")
	b.WriteString("\n## Expected vs Observed\n\n")
	b.WriteString("Expected: the asset rejects the input/behaves safely.\n")
	b.WriteString("Observed: see the reproduction steps above — the behavior is demonstrated by the referenced tool result.\n")
	b.WriteString("\n## Severity Justification\n\n")
	fmt.Fprintf(&b, "- Severity: %s\n", f.Severity)
	if line := cvssLine(f); line != "" {
		fmt.Fprintf(&b, "- CVSS: %s\n", line)
	}
	if line := vrtLine(f); line != "" {
		fmt.Fprintf(&b, "- VRT category: %s\n", line)
	}
	if r := strings.TrimSpace(f.RemediationMD); r != "" {
		b.WriteString("\n## Remediation\n\n" + r + "\n")
	}
	if refs := evidenceLines(f); len(refs) > 0 {
		b.WriteString("\n<!-- internal evidence references (do not paste into the platform): ")
		b.WriteString(strings.Join(refs, ", "))
		b.WriteString(" -->\n")
	}
	return b.String()
}

func renderGenericMD(f store.Finding) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", mdHeadingSanitize(f.Title))
	fmt.Fprintf(&b, "- Severity: %s\n", f.Severity)
	if line := cvssLine(f); line != "" {
		fmt.Fprintf(&b, "- CVSS: %s\n", line)
	}
	if line := vrtLine(f); line != "" {
		fmt.Fprintf(&b, "- VRT: %s\n", line)
	}
	if f.CWE != "" {
		fmt.Fprintf(&b, "- CWE: %s\n", f.CWE)
	}
	fmt.Fprintf(&b, "- Asset: %s\n", mdHeadingSanitize(f.Asset))
	if f.Platform != "" {
		fmt.Fprintf(&b, "- Platform: %s\n", f.Platform)
	}
	if f.SourceTool != "" {
		fmt.Fprintf(&b, "- Confirmed by: %s\n", f.SourceTool)
	}
	b.WriteString("\n## Description / Steps / Impact\n\n")
	b.WriteString(strings.TrimSpace(f.BodyMD) + "\n")
	if r := strings.TrimSpace(f.RemediationMD); r != "" {
		b.WriteString("\n## Remediation\n\n" + r + "\n")
	}
	if refs := evidenceLines(f); len(refs) > 0 {
		b.WriteString("\n## Evidence\n\n")
		for _, ref := range refs {
			fmt.Fprintf(&b, "- %s\n", ref)
		}
	}
	return b.String()
}

// writeFindingsSection merender section HTML temuan terstruktur untuk
// report proyek. Body markdown ditampilkan apa adanya (escaped, blok
// pre) — hunter mengekspor markdown asli lewat panel Findings, report
// HTML adalah gambaran.
func writeFindingsSection(w htmlWriter, findings []store.Finding, traffic map[string][]store.TrafficFlow) {
	if len(findings) == 0 {
		return
	}
	counts := map[string]int{}
	for _, f := range findings {
		counts[f.Severity]++
	}
	w.WriteString(`<section><h2>Findings</h2>`)
	w.WriteString(`<div class="counters">`)
	for _, level := range store.FindingSeverities {
		if counts[level] == 0 {
			continue
		}
		fmt.Fprintf(w, `<div class="counter sev-%s"><span class="n">%d</span><span class="k">%s</span></div>`,
			level, counts[level], level)
	}
	w.WriteString(`</div>`)
	w.WriteString(`<table class="rows"><thead><tr><th>Severity</th><th>Title</th><th>Asset</th><th>VRT</th><th>Tool</th></tr></thead><tbody>`)
	for _, f := range findings {
		fmt.Fprintf(w, `<tr><td class="sev-%s">%s</td><td>%s</td><td class="mono">%s</td><td class="mono">%s</td><td class="mono">%s</td></tr>`,
			html.EscapeString(f.Severity), html.EscapeString(f.Severity),
			html.EscapeString(f.Title), html.EscapeString(f.Asset),
			html.EscapeString(f.VRTID), html.EscapeString(f.SourceTool))
	}
	w.WriteString(`</tbody></table>`)
	for _, f := range findings {
		fmt.Fprintf(w, `<details><summary>%s <span class="sev-%s">%s</span></summary>`,
			html.EscapeString(f.Title), html.EscapeString(f.Severity), html.EscapeString(f.Severity))
		fmt.Fprintf(w, `<pre class="mono">%s</pre>`, html.EscapeString(f.BodyMD))
		if f.RemediationMD != "" {
			w.WriteString(`<h3>Remediation</h3>`)
			fmt.Fprintf(w, `<pre class="mono">%s</pre>`, html.EscapeString(f.RemediationMD))
		}
		writeFindingTraffic(w, traffic[f.ID])
		w.WriteString(`</details>`)
	}
	w.WriteString(`</section>`)
}

// writeFindingTraffic merender bukti traffic capture (P0 core-gaps) yang
// ditautkan ke temuan: request/response HTTP mentah inline, lengkap dengan
// header dan body, supaya laporan berdiri sendiri tanpa buka app.
func writeFindingTraffic(w htmlWriter, flows []store.TrafficFlow) {
	if len(flows) == 0 {
		return
	}
	w.WriteString(`<h3>Captured traffic</h3>`)
	for _, f := range flows {
		fmt.Fprintf(w, `<details><summary class="mono">%s %s → %d (%dms) <span class="pill">%s</span></summary>`,
			html.EscapeString(f.Method), html.EscapeString(f.URL),
			f.RespStatus, f.DurationMS, html.EscapeString(f.ID))
		w.WriteString(`<h4>Request</h4>`)
		req := f.Method + " " + f.URL + "\n" + f.ReqHeaders
		if f.ReqBody != "" {
			req += "\n\n" + f.ReqBody
		}
		fmt.Fprintf(w, `<pre class="mono">%s</pre>`, html.EscapeString(req))
		w.WriteString(`<h4>Response</h4>`)
		resp := fmt.Sprintf("HTTP %d\n%s", f.RespStatus, f.RespHeaders)
		if f.RespBody != "" {
			resp += "\n\n" + f.RespBody
		}
		fmt.Fprintf(w, `<pre class="mono">%s</pre>`, html.EscapeString(resp))
		w.WriteString(`</details>`)
	}
}
