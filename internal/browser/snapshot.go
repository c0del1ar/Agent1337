package browser

// Snapshot DOM ter-bound dengan ref stabil: satu eval JS menyuntikkan
// data-a1337-ref ke elemen interaktif/struktural yang TERLIHAT, lalu
// mengembalikan entri ringkas (role/name/value/href). Go menyusun teks
// jadi `- [eN] role "name"` di bawah budget char — pola snapshot
// control-browser: model membaca pohon, memilih ref, beraksi; ref mati
// dikenali instan lewat cek keberadaan elemen (ops.go).
//
// JS-nya MURNI DOM-walking tanpa API khusus browser — identik berjalan
// di keluarga chromium (CDP) maupun firefox (BiDi).

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"agent1337/internal/registry"
)

const (
	snapCharsDefault = 8000
	snapCharsMin     = 1000
	snapCharsMax     = 16000
	snapNodeMax      = 400 // juga di-hard-cap di JS
	snapTextMax      = 200 // jumlah blok teks halaman
	snapTextLineMax  = 300
	indentMax        = 10
)

// snapshotJS berjalan di konteks halaman: kumpulkan entri terlihat +
// teks blok daun. Ref attr disuntikkan di sini supaya locator-nya
// eksplisit — tidak ada selector yang ditebak di Go. Bentuk WAJIB
// arrow-function (rod.Eval maupun script.callFunction membungkus js
// jadi fungsi terpanggil — IIFE akan gagal "apply is not a function").
var snapshotJS = `() => {
  const MAX_NODES = ` + strconv.Itoa(snapNodeMax) + `;
  const MAX_VAL = 200;
  const SKIP = {script:1,style:1,noscript:1,svg:1,template:1,iframe:1,head:1,meta:1,link:1};
  const nodes = [];
  const text = [];
  let seq = 0;
  const clean = (s, max) => (s || '').replace(/\s+/g, ' ').trim().slice(0, max);
  const vis = (el) => {
    const st = getComputedStyle(el);
    if (st.display === 'none' || st.visibility === 'hidden') return false;
    if (el.offsetWidth === 0 && el.offsetHeight === 0 && el.tagName.toLowerCase() !== 'option') return false;
    return true;
  };
  const roleOf = (el) => {
    const r = el.getAttribute('role');
    if (r) return r;
    const t = el.tagName.toLowerCase();
    if (t === 'a' && el.hasAttribute('href')) return 'link';
    if (t === 'button') return 'button';
    if (t === 'input') {
      const ty = (el.getAttribute('type') || 'text').toLowerCase();
      if (ty === 'hidden') return null;
      if (ty === 'checkbox') return 'checkbox';
      if (ty === 'radio') return 'radio';
      if (ty === 'submit' || ty === 'button' || ty === 'reset') return 'button';
      return 'textbox';
    }
    if (t === 'textarea') return 'textbox';
    if (t === 'select') return 'combobox';
    if (/^h[1-6]$/.test(t)) return 'heading';
    if (t === 'img') return 'img';
    if (t === 'label') return 'label';
    if (t === 'option') return 'option';
    if (['nav','main','header','footer','aside','form','table'].includes(t)) return t;
    return null;
  };
  const nameOf = (el, role) => {
    let n = el.getAttribute('aria-label') || '';
    if (!n) {
      const lbl = el.labels && el.labels[0];
      if (lbl) n = clean(lbl.innerText, MAX_VAL);
    }
    if (!n && role === 'textbox') n = el.getAttribute('placeholder') || el.getAttribute('name') || '';
    if (!n && role === 'img') n = el.getAttribute('alt') || '';
    if (!n && role !== 'textbox' && role !== 'combobox' && role !== 'option') n = clean(el.innerText, MAX_VAL);
    if (!n && role === 'option') n = clean(el.textContent, MAX_VAL);
    if (!n) n = el.getAttribute('title') || '';
    return clean(n, MAX_VAL);
  };
  const walk = (el, depth) => {
    if (nodes.length >= MAX_NODES || depth > 30) return;
    const tag = el.tagName.toLowerCase();
    if (SKIP[tag] || el.getAttribute('aria-hidden') === 'true') return;
    if (!vis(el)) return;
    const role = roleOf(el);
    if (role) {
      const ref = 'e' + (++seq);
      el.setAttribute('data-a1337-ref', ref);
      const item = {d: depth, r: role, n: nameOf(el, role), ref: ref};
      if (role === 'textbox' || role === 'combobox') item.v = clean(el.value, MAX_VAL);
      if (role === 'link') item.h = el.getAttribute('href') || '';
      if (el.disabled === true || el.getAttribute('aria-disabled') === 'true') item.dis = 1;
      nodes.push(item);
      for (const c of el.children) walk(c, depth + 1);
      return;
    }
    if (el.children.length === 0) {
      const t = clean(el.textContent, 300);
      if (t) text.push(t);
      return;
    }
    for (const c of el.children) walk(c, depth + 1);
  };
  walk(document.body, 0);
  return {nodes: nodes, text: text.slice(0, ` + strconv.Itoa(snapTextMax) + `)};
}`

// snapEntry satu entri dari eval JS.
type snapEntry struct {
	D   int    `json:"d"`
	R   string `json:"r"`
	N   string `json:"n,omitempty"`
	V   string `json:"v,omitempty"`
	H   string `json:"h,omitempty"`
	Dis int    `json:"dis,omitempty"`
	Ref string `json:"ref"`
}

type snapOut struct {
	Nodes []snapEntry `json:"nodes"`
	Text  []string    `json:"text"`
}

// Snapshot baca halaman: pohon role/name ter-bound dengan ref + blok
// teks halaman. Ref lama DIGANTI (map baru) — ref snapshot sebelumnya
// jadi stale secara eksplisit.
func (m *Manager) Snapshot(ctx context.Context, convID string, maxChars int) (registry.BrowserSnapshot, error) {
	s, err := m.getSession(convID)
	if err != nil {
		return registry.BrowserSnapshot{}, err
	}
	budget := clampTimeout(maxChars, snapCharsMin, snapCharsMax, snapCharsDefault)
	raw, err := s.tab.EvalJS(ctx, snapshotJS)
	if err != nil {
		return registry.BrowserSnapshot{}, fmt.Errorf("eval snapshot: %w (halaman mungkin reload — coba lagi)", err)
	}
	var out snapOut
	if err := decodeJSON(raw, &out); err != nil {
		return registry.BrowserSnapshot{}, fmt.Errorf("parse snapshot: %w", err)
	}

	info := pageInfoOf(s)
	snap := renderSnapshot(info.URL, info.Title, out, budget)
	s.setRefs(refsFrom(out))
	return snap, nil
}

// renderSnapshot susun BrowserSnapshot + teks jadi di bawah budget.
func renderSnapshot(url, title string, out snapOut, budget int) registry.BrowserSnapshot {
	snap := registry.BrowserSnapshot{
		URL:       url,
		Title:     title,
		Nodes:     []registry.BrowserNode{},
		RefsTotal: len(out.Nodes),
	}

	var b strings.Builder
	used := 0
	truncated := false
	for _, e := range out.Nodes {
		if used >= budget {
			truncated = true
			break
		}
		node := registry.BrowserNode{
			Ref:   e.Ref,
			Role:  e.R,
			Name:  e.N,
			Value: e.V,
			Href:  e.H,
		}
		snap.Nodes = append(snap.Nodes, node)
		line := renderLine(e)
		b.WriteString(line)
		used += len(line)
	}
	snap.RefsShown = len(snap.Nodes)

	// Blok teks halaman di bawah sisa budget — prosa (brief engagement,
	// panduan form) yang tidak tertangkap sebagai node.
	if rest := budget - used; rest > snapCharsMin/4 && len(out.Text) > 0 {
		b.WriteString("\n--- text ---\n")
		textUsed := 0
		for _, t := range out.Text {
			line := truncateStr(t, snapTextLineMax) + "\n"
			if textUsed+len(line) > rest {
				truncated = true
				break
			}
			b.WriteString(line)
			textUsed += len(line)
		}
	}
	snap.Truncated = truncated
	snap.Rendered = b.String()
	return snap
}

// renderLine satu baris snapshot: indentasi depth + ref + role + nama +
// nilai/href/disabled. Nama halaman UNTRUSTED — hanya teks yang di-quote,
// tidak pernah dieksekusi.
func renderLine(e snapEntry) string {
	var b strings.Builder
	indent := e.D
	if indent > indentMax {
		indent = indentMax
	}
	b.WriteString(strings.Repeat(" ", indent*2))
	b.WriteString("- [" + e.Ref + "] " + e.R)
	if e.N != "" {
		b.WriteString(" " + quoteName(e.N))
	}
	if e.V != "" {
		b.WriteString(" = " + quoteName(e.V))
	}
	if e.H != "" && e.H != "#" {
		b.WriteString(" -> " + e.H)
	}
	if e.Dis != 0 {
		b.WriteString(" (disabled)")
	}
	b.WriteString("\n")
	return b.String()
}

// quoteName quote aman teks halaman untuk baris snapshot: whitespace
// runtuh, kutip ganda di-escape — nama halaman UNTRUSTED, hanya teks
// yang ditampilkan, tidak pernah dieksekusi.
func quoteName(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\n', '\r', '\t':
			b.WriteRune(' ')
		case '"':
			b.WriteString(`\"`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// refsFrom peta ref → deskripsi (untuk resolveRef & pesan error).
func refsFrom(out snapOut) map[string]string {
	refs := make(map[string]string, len(out.Nodes))
	for _, e := range out.Nodes {
		refs[e.Ref] = describeEntry(e)
	}
	return refs
}

// describeEntry deskripsi human-readable satu elemen — dipakai pesan
// error stale dan echo kartu approval.
func describeEntry(e snapEntry) string {
	d := e.R
	if e.N != "" {
		d += " " + quoteName(e.N)
	}
	if e.V != "" {
		d += " = " + quoteName(e.V)
	}
	return d
}
