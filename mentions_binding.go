package main

// Mention picker (composer "@"): daftar file yang bisa disebut user di
// chat. Sumbernya SATU himpunan tertutup yang sama dengan yang di-resolve
// gateway — attachment percakapan (giliran ini + giliran sebelumnya) —
// jadi apa yang ditawarkan picker selalu bisa di-resolve saat giliran
// berjalan; tidak ada jalur file sembarang yang bocor ke UI.
//
// Attachment folder diperluas jadi referensi "folder/rel/path" satu level
// per panggilan (lazy): UI bisa meminta isi subfolder tanpa membaca
// seluruh pohon di awal. Traversal dan deny list mengikuti aturan gateway
// yang sama (path di bawah folder, bukan di wilayah dilarang).

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agent1337/internal/gateway"
	"agent1337/internal/store"
)

// MentionInfo satu kandidat mention untuk picker composer.
type MentionInfo struct {
	// Ref yang diketik user di chat: nama file ("flag.png") atau
	// "folder/rel/path" ("chal/src/main.c") — persis bentuk yang
	// di-resolve gateway lewat findAttachmentRef.
	Ref string `json:"ref"`
	// Kind mengikuti attachment asal: targets|sample|image|folder, atau
	// "file" untuk entri di dalam folder.
	Kind      string `json:"kind"`
	SizeBytes int64  `json:"sizeBytes"`
	// Dir menandai entri folder (bisa diekspansi lagi) supaya picker
	// menampilkan chevron dan memuat isinya saat dipilih.
	Dir bool `json:"dir"`
}

// maxMentionEntries membatasi jumlah entri per panggilan supaya folder
// raksasa tidak membanjiri picker (dan UI) — konsisten dengan cap
// list_files (500). Entri di luar cap dipotong, bukan digagalkan.
const maxMentionEntries = 500

// ConversationMentions mengembalikan kandidat mention untuk percakapan:
// attachment yang sedang dipegang composer (staged, belum terkirim) +
// seluruh attachment percakapan (himpunan live-reference yang sama dengan
// runtime agent), ditambah isi folder attachments. root kosong = level
// atas; root "chal" = isi folder "chal"; root "chal/src" = isi subfolder
// (lazy, satu level per panggilan).
func (a *App) ConversationMentions(convID, root string, stagedIDs []string) ([]MentionInfo, error) {
	atts, err := a.mentionableAttachments(convID, stagedIDs)
	if err != nil {
		return nil, err
	}

	root = strings.TrimSpace(root)
	if root == "" {
		out := make([]MentionInfo, 0, len(atts))
		for i := range atts {
			// Deny list juga berlaku di level atas: picker hanya
			// menawarkan yang gateway akan terima.
			if gateway.DeniedPath(a.ctx, a.db, atts[i].Path) != "" {
				continue
			}
			out = append(out, MentionInfo{
				Ref:       atts[i].Filename,
				Kind:      atts[i].Kind,
				SizeBytes: atts[i].SizeBytes,
				Dir:       atts[i].Kind == "folder",
			})
		}
		sortMentions(out)
		return out, nil
	}

	// Ekspansi isi folder: root menunjuk attachment folder persis
	// namanya, atau subfolder di bawahnya ("chal/src") — bukan path
	// sembarang; resolve lewat himpunan tertutup yang sama dengan
	// gateway.
	dir, err := resolveMentionPath(atts, root)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("mention: %q bukan folder yang dilampirkan", root)
	}
	if gateway.DeniedPath(a.ctx, a.db, dir) != "" {
		return nil, fmt.Errorf("mention: %q dilarang kebijakan path", root)
	}
	return a.listMentionDir(dir, root)
}

// mentionableAttachments membangun himpunan kandidat mention dengan
// urutan yang sama dengan runtime agent (widenConversationAttachments):
// attachment staged giliran ini dulu, lalu seluruh attachment percakapan.
// Dengan begitu picker selalu menawarkan persis himpunan tertutup yang
// akan di-resolve gateway saat giliran dikirim.
func (a *App) mentionableAttachments(convID string, stagedIDs []string) ([]store.Attachment, error) {
	staged, err := a.db.GetAttachments(a.ctx, stagedIDs)
	if err != nil {
		return nil, err
	}
	if convID == "" {
		return staged, nil
	}
	convIDs, err := a.db.GetConversationAttachmentIDs(a.ctx, convID)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(stagedIDs)+len(convIDs))
	merged := make([]string, 0, len(stagedIDs)+len(convIDs))
	for _, id := range stagedIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			merged = append(merged, id)
		}
	}
	for _, id := range convIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			merged = append(merged, id)
		}
	}
	return a.db.GetAttachments(a.ctx, merged)
}

// listMentionDir membaca satu level direktori folder attachment,
// mengembalikan entri sebagai ref "<root>/<nama>". Deny list dicek per
// entri supaya picker tidak pernah menawarkan path yang akan ditolak
// gateway saat giliran berjalan.
func (a *App) listMentionDir(dir, root string) ([]MentionInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := make([]MentionInfo, 0, len(entries))
	for _, e := range entries {
		if len(out) >= maxMentionEntries {
			break
		}
		// Symlinks are not offered by the picker: they can point outside the
		// attached folder and the gateway rejects those escapes on resolve.
		if e.Type()&os.ModeSymlink != 0 {
			continue
		}
		ref := root + "/" + e.Name()
		kind := "file"
		var size int64
		if e.IsDir() {
			kind = "folder"
		} else if info, err := e.Info(); err == nil {
			size = info.Size()
		}
		if gateway.DeniedPath(a.ctx, a.db, filepath.Join(dir, e.Name())) != "" {
			continue
		}
		out = append(out, MentionInfo{Ref: ref, Kind: kind, SizeBytes: size, Dir: e.IsDir()})
	}
	sortMentions(out)
	return out, nil
}

// sortMentions: folder dulu, lalu nama (case-insensitive) — urutan yang
// membuat picker stabil antara panggilan.
func sortMentions(list []MentionInfo) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Dir != list[j].Dir {
			return list[i].Dir
		}
		return strings.ToLower(list[i].Ref) < strings.ToLower(list[j].Ref)
	})
}

// resolveMentionPath me-resolve ref picker ("flag.png" / "chal/src/main.c")
// ke path absolut lewat himpunan tertutup attachment percakapan. Logika
// traversal mengikuti gateway.findAttachmentRef — nama persis dulu, lalu
// "folder/rel-path" di bawah attachment folder (traversal ditolak).
func resolveMentionPath(atts []store.Attachment, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", fmt.Errorf("mention: referensi kosong")
	}
	for i := range atts {
		if atts[i].Filename == ref {
			return atts[i].Path, nil
		}
	}
	if i := strings.Index(ref, "/"); i > 0 {
		folderName, rel := ref[:i], ref[i+1:]
		for j := range atts {
			f := atts[j]
			if f.Filename != folderName || f.Kind != "folder" {
				continue
			}
			clean := filepath.Clean(rel)
			if clean == "." || clean == ".." || filepath.IsAbs(clean) ||
				strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
				return "", fmt.Errorf("mention: %q keluar dari folder %q", rel, folderName)
			}
			candidate := filepath.Join(f.Path, clean)
			if resolved, rerr := filepath.EvalSymlinks(candidate); rerr == nil {
				folderReal, ferr := filepath.EvalSymlinks(f.Path)
				if ferr != nil {
					return "", fmt.Errorf("mention: folder %q tidak bisa dibaca", folderName)
				}
				if relTo, rerr := filepath.Rel(folderReal, resolved); rerr != nil || relTo == "." || relTo == ".." ||
					strings.HasPrefix(relTo, ".."+string(filepath.Separator)) {
					return "", fmt.Errorf("mention: %q keluar dari folder %q", rel, folderName)
				}
			}
			return candidate, nil
		}
	}
	return "", fmt.Errorf("mention: tidak ada file bernama %q di percakapan ini", ref)
}
