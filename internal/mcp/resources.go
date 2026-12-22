package mcp

// Resources & prompts (PLAN/12 slice 6). Dua primitive tersisa dari MCP
// yang v1 sengaja tunda. Batasnya tetap dijaga:
//
//   - Resources = CONTEXT INJECTION read-only lewat pipeline attachment
//     yang sudah ada. Tidak ada permukaan model baru: user membaca
//     resource di Settings, isinya disimpan sebagai attachment workspace,
//     dan masuk konteks dengan aturan attachment biasa (R5/R2). Server
//     tidak bisa memompa data ke model tanpa keputusan user.
//   - Prompts = template pesan milik USER, bukan model. Teks jadinya
//     diketik ke composer dan dikirim sebagai pesan user biasa; agent
//     lalu menjalankan tool seperti biasa lewat gateway.
//
// Keduanya di-cache per server saat sesi hidup (refresh startup atau
// ensure lazy) — listing tidak pernah men-spawn server baru.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// MCPResource satu resource yang diekspos sebuah server.
type MCPResource struct {
	Server      string `json:"server"`
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	MIMEType    string `json:"mime_type,omitempty"`
	Size        int64  `json:"size,omitempty"`
}

// MCPPrompt satu template prompt milik server.
type MCPPrompt struct {
	Server      string         `json:"server"`
	Name        string         `json:"name"`
	Title       string         `json:"title,omitempty"`
	Description string         `json:"description,omitempty"`
	Arguments   []MCPPromptArg `json:"arguments,omitempty"`
}

// MCPPromptArg satu argumen template.
type MCPPromptArg struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// refreshExtrasLocked mengambil daftar resources + prompts dari sesi
// yang baru hidup. Server TANPA capability itu menjawab error metodanya
// — itu bukan kegagalan server, daftarnya dibiarkan kosong. WAJIB
// dipanggil dengan mu dipegang, sesudah tools/list.
func (s *server) refreshExtrasLocked(ctx context.Context) {
	s.resources = nil
	s.prompts = nil
	if res, err := s.sess.ListResources(ctx, nil); err == nil {
		for _, r := range res.Resources {
			s.resources = append(s.resources, MCPResource{
				Server:      s.cfg.Name,
				URI:         r.URI,
				Name:        r.Name,
				Title:       r.Title,
				Description: r.Description,
				MIMEType:    r.MIMEType,
				Size:        r.Size,
			})
		}
	}
	if res, err := s.sess.ListPrompts(ctx, nil); err == nil {
		for _, p := range res.Prompts {
			pr := MCPPrompt{Server: s.cfg.Name, Name: p.Name, Title: p.Title, Description: p.Description}
			for _, a := range p.Arguments {
				pr.Arguments = append(pr.Arguments, MCPPromptArg{
					Name: a.Name, Description: a.Description, Required: a.Required,
				})
			}
			s.prompts = append(s.prompts, pr)
		}
	}
}

// Resources mengembalikan resource dari semua server yang sesinya
// hidup (urut server + URI). Tidak men-spawn apa pun: server yang
// belum pernah hidup menyumbang daftar kosong.
func (m *Manager) Resources() []MCPResource {
	m.mu.Lock()
	servers := make([]*server, 0, len(m.servers))
	for _, s := range m.servers {
		servers = append(servers, s)
	}
	m.mu.Unlock()
	var out []MCPResource
	for _, s := range servers {
		s.mu.Lock()
		out = append(out, s.resources...)
		s.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Server != out[j].Server {
			return out[i].Server < out[j].Server
		}
		return out[i].URI < out[j].URI
	})
	return out
}

// Prompts mengembalikan prompt dari semua server yang sesinya hidup
// (urut server + nama). Pola sama dengan Resources.
func (m *Manager) Prompts() []MCPPrompt {
	m.mu.Lock()
	servers := make([]*server, 0, len(m.servers))
	for _, s := range m.servers {
		servers = append(servers, s)
	}
	m.mu.Unlock()
	var out []MCPPrompt
	for _, s := range servers {
		s.mu.Lock()
		out = append(out, s.prompts...)
		s.mu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Server != out[j].Server {
			return out[i].Server < out[j].Server
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// resolve mengembalikan handle server untuk satu panggilan resources/
// prompts: config harus ada dan aktif, sesi harus hidup. Pola sama
// dengan Call — dipisah supaya ReadResource/GetPrompt tetap terbaca.
func (m *Manager) resolve(ctx context.Context, serverName string) (*server, ServerConfig, error) {
	m.mu.Lock()
	sc, found := m.cfg.Get(serverName)
	m.mu.Unlock()
	if !found || !sc.Enabled {
		return nil, ServerConfig{}, &MCPError{Kind: ErrServerDisabled, Server: serverName}
	}
	s, err := m.serverFor(sc)
	if err != nil {
		return nil, ServerConfig{}, err
	}
	if err := s.ensure(ctx); err != nil {
		return nil, ServerConfig{}, err
	}
	return s, sc, nil
}

// callCtx membangun context dengan timeout keras per-panggilan milik
// config server, dan menandai server mati bila timeout kena.
func callCtxWithTimeout(ctx context.Context, s *server) (context.Context, context.CancelFunc) {
	cctx, cancel := context.WithTimeout(ctx, time.Duration(s.cfg.Timeout())*time.Second)
	return cctx, cancel
}

// ReadResource membaca isi satu resource. Return: isi mentah (teks atau
// blob), MIME type dari content pertama, error.
func (m *Manager) ReadResource(ctx context.Context, serverName, uri string) ([]byte, string, error) {
	s, _, err := m.resolve(ctx, serverName)
	if err != nil {
		return nil, "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil || s.dead {
		return nil, "", &MCPError{Kind: ErrServerDown, Server: serverName, Detail: "sesi tidak hidup saat read"}
	}
	cctx, cancel := callCtxWithTimeout(ctx, s)
	defer cancel()
	res, err := s.sess.ReadResource(cctx, &mcp.ReadResourceParams{URI: uri})
	if err != nil {
		if cctx.Err() != nil {
			s.dead = true
			s.shutdownLocked(true)
			return nil, "", &MCPError{Kind: ErrTimeout, Server: serverName, Detail: "read timeout setelah " + fmt.Sprint(s.cfg.Timeout()) + "s"}
		}
		return nil, "", &MCPError{Kind: ErrCallFailed, Server: serverName, Detail: RedactConfigText(err.Error(), s.cfg)}
	}
	var out []byte
	mime := ""
	for _, c := range res.Contents {
		if mime == "" {
			mime = c.MIMEType
		}
		if c.Text != "" {
			out = append(out, c.Text...)
		} else if len(c.Blob) > 0 {
			out = append(out, c.Blob...)
		}
	}
	return out, mime, nil
}

// GetPrompt merender satu template prompt menjadi teks pesan user.
// Pesan assistant dalam template diberi label eksplisit — template
// boleh memuat contoh percakapan, dan model harus tahu itu contoh,
// bukan percakapan nyata. Konten non-teks dirender placeholder.
func (m *Manager) GetPrompt(ctx context.Context, serverName, name string, args map[string]string) (string, error) {
	s, _, err := m.resolve(ctx, serverName)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sess == nil || s.dead {
		return "", &MCPError{Kind: ErrServerDown, Server: serverName, Detail: "sesi tidak hidup saat get prompt"}
	}
	cctx, cancel := callCtxWithTimeout(ctx, s)
	defer cancel()
	res, err := s.sess.GetPrompt(cctx, &mcp.GetPromptParams{Name: name, Arguments: args})
	if err != nil {
		if cctx.Err() != nil {
			s.dead = true
			s.shutdownLocked(true)
			return "", &MCPError{Kind: ErrTimeout, Server: serverName, Tool: name, Detail: "get-prompt timeout setelah " + fmt.Sprint(s.cfg.Timeout()) + "s"}
		}
		return "", &MCPError{Kind: ErrCallFailed, Server: serverName, Tool: name, Detail: RedactConfigText(err.Error(), s.cfg)}
	}
	var b strings.Builder
	for i, msg := range res.Messages {
		if i > 0 {
			b.WriteString("\n\n")
		}
		text := promptContentText(msg.Content)
		if string(msg.Role) != "user" {
			b.WriteString("[assistant — part of the prompt template, not a real conversation] ")
		}
		b.WriteString(text)
	}
	return b.String(), nil
}

// promptContentText merender satu content prompt menjadi teks. Content
// non-teks tidak pernah disalin mentah (gambar → placeholder).
func promptContentText(c mcp.Content) string {
	switch v := c.(type) {
	case *mcp.TextContent:
		return v.Text
	case *mcp.ImageContent:
		return fmt.Sprintf("[image %s from prompt template — not shown]", v.MIMEType)
	case *mcp.AudioContent:
		return fmt.Sprintf("[audio %s from prompt template — not shown]", v.MIMEType)
	case *mcp.ResourceLink:
		return fmt.Sprintf("[resource %s]", v.URI)
	case *mcp.EmbeddedResource:
		if v.Resource != nil && v.Resource.Text != "" {
			return v.Resource.Text
		}
		return "[embedded resource]"
	default:
		return "[unsupported prompt content]"
	}
}
