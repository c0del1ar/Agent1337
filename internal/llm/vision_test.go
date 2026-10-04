package llm

// Vision (PLAN/13 §5 #4): pesan dengan Images harus serialisasi jadi
// content-array OpenAI [{type:text},{type:image_url}]; pesan teks polos
// TIDAK boleh berubah bentuk wire-nya.

import (
	"encoding/json"
	"testing"
)

const pngDataURL = "data:image/png;base64,iVBORw0KGgo="

func TestMessageMarshalPlain(t *testing.T) {
	b, err := json.Marshal(Message{Role: RoleUser, Content: "halo"})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m["content"] != "halo" {
		t.Fatalf("content = %v, ingin string polos (bentuk wire lama tidak berubah)", m["content"])
	}
	if _, has := m["images"]; has {
		t.Error("images tidak boleh bocor ke wire format")
	}
}

func TestMessageMarshalVision(t *testing.T) {
	b, err := json.Marshal(Message{
		Role:    RoleUser,
		Content: "what is in this screenshot?",
		Images:  []string{pngDataURL},
	})
	if err != nil {
		t.Fatal(err)
	}
	var m struct {
		Role    string `json:"role"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text,omitempty"`
			ImageURL *struct {
				URL string `json:"url"`
			} `json:"image_url,omitempty"`
		} `json:"content"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("content harus array saat Images terisi: %v\nraw: %s", err, b)
	}
	if m.Role != RoleUser || len(m.Content) != 2 {
		t.Fatalf("role/parts = %s/%d, ingin user/2", m.Role, len(m.Content))
	}
	if m.Content[0].Type != "text" || m.Content[0].Text != "what is in this screenshot?" {
		t.Errorf("part[0] = %+v, ingin teks", m.Content[0])
	}
	if m.Content[1].Type != "image_url" || m.Content[1].ImageURL == nil || m.Content[1].ImageURL.URL != pngDataURL {
		t.Errorf("part[1] = %+v, ingin image_url dengan data URI", m.Content[1])
	}
}

func TestMessageMarshalVisionTextless(t *testing.T) {
	// Gambar tanpa teks: array berisi satu part image_url saja.
	b, err := json.Marshal(Message{Role: RoleUser, Images: []string{pngDataURL}})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	parts, _ := m["content"].([]any)
	if len(parts) != 1 {
		t.Fatalf("parts = %d, ingin 1", len(parts))
	}
	p0, _ := parts[0].(map[string]any)
	if p0["type"] != "image_url" {
		t.Errorf("part type = %v, ingin image_url", p0["type"])
	}
}
