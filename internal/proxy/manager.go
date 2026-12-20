// manager.go: kepemilikan listener proxy per proyek/percakapan. Gateway
// memegang satu Manager; proxy_listen/stop memanggil Start/Stop.
package proxy

import (
	"context"
	"fmt"
	"sync"
)

// Manager mengelola server proxy yang sedang berjalan per kunci (project).
type Manager struct {
	mu            sync.Mutex
	servers       map[string]*Server
	serversByConv map[string]*Server
	caRoot        func(projectID string) string
}

// NewManager membuat manager; caRoot mengembalikan folder data proyek
// (CA disimpan di <root>/proxy-ca).
func NewManager(caRoot func(projectID string) string) *Manager {
	return &Manager{
		servers:       map[string]*Server{},
		serversByConv: map[string]*Server{},
		caRoot:        caRoot,
	}
}

// CAFor memuat/membuat CA proyek.
func (m *Manager) CAFor(projectID string) (*CA, error) {
	root := m.caRoot(projectID)
	if root == "" {
		return nil, fmt.Errorf("proxy: folder proyek %s tidak ditemukan", projectID)
	}
	return LoadOrCreateCA(root)
}

// StartAt menjalankan proxy untuk percakapan (idempoten: bila sudah ada,
// mengembalikan yang lama). Args: addr (default 127.0.0.1:0).
func (m *Manager) StartAt(projectID, convID, addr string, o Options) (*Server, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := projectID
	if cur, ok := m.servers[key]; ok {
		return cur, nil
	}
	ca, err := m.CAFor(projectID)
	if err != nil {
		return nil, err
	}
	o.CA = ca
	o.ProjectID = projectID
	o.ConvID = convID
	if addr != "" {
		o.Addr = addr
	}
	s, err := Start(o)
	if err != nil {
		return nil, err
	}
	m.servers[key] = s
	if convID != "" {
		m.serversByConv[convID] = s
	}
	return s, nil
}

// Stop menghentikan proxy proyek (idempoten).
func (m *Manager) Stop(projectID string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.servers[projectID]
	if !ok {
		return "", false
	}
	addr := s.Addr()
	_ = s.Stop()
	delete(m.servers, projectID)
	for c, s2 := range m.serversByConv {
		if s2 == s {
			delete(m.serversByConv, c)
		}
	}
	return addr, true
}

// StopAll menghentikan semua server (shutdown app).
func (m *Manager) StopAll() {
	m.mu.Lock()
	servers := make([]*Server, 0, len(m.servers))
	for k, s := range m.servers {
		servers = append(servers, s)
		delete(m.servers, k)
	}
	m.serversByConv = map[string]*Server{}
	m.mu.Unlock()
	for _, s := range servers {
		_ = s.Stop()
	}
}

// Addr proyek sedang terdaftar? ("" bila tidak jalan).
func (m *Manager) Addr(projectID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.servers[projectID]; ok {
		return s.Addr()
	}
	return ""
}

// Running jumlah server aktif.
func (m *Manager) Running() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.servers)
}

// Ensure ctx dipertahankan untuk signature checker.
var _ = context.Background
