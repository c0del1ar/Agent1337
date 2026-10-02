package tools

import "agent1337/internal/registry"

// RegisterAll memasang seluruh tool fixed ke registry — SATU sumber
// kebenaran, dipakai main.go (produksi) dan helper test. Sebelumnya
// daftar ini terduplikasi (`main.go` + `registerAllToolsOnce` di test)
// sehingga tool baru bisa luput dari test bila lupa diperbarui.
func RegisterAll() {
	registry.Register(DiscoverHosts())
	registry.Register(PortScan())
	registry.Register(HTTPProbe())
	registry.Register(TLSInspect())
	registry.Register(ServiceBanner())
	registry.Register(DNSEnum())
	registry.Register(DNSAXFR())
	registry.Register(WebCrawl())
	registry.Register(ReadInput())
	registry.Register(ListResults())
	registry.Register(WorkspaceInfo())
}
