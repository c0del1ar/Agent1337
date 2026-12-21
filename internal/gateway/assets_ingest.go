package gateway

// Auto-upsert aset dari ringkasan tool recon (P1 core-gaps): tanpa
// mengubah signature tool, sampel ringkas yang sudah dibawa SummarySpec
// diurai per tool dan di-upsert ke graf aset proyek. Best-effort: error
// store tidak boleh menggagalkan pembacaan ringkasan.

import (
	"context"
	"net"
	"net/url"
	"strings"

	"agent1337/internal/store"
)

// ingestReconAssets meng-upsert aset yang ditemukan ringkasan task recon
// milik proyek wsID. Dipanggil saat ringkasan dibaca (TaskSummary).
func (g *Gateway) ingestReconAssets(ctx context.Context, wsID, taskID, convID, tool string, samples []string) {
	if wsID == "" || len(samples) == 0 {
		return
	}
	for _, a := range assetsFromSamples(tool, samples) {
		a.ProjectID = wsID
		row, err := g.db.UpsertAsset(ctx, a)
		if err != nil {
			g.log.Warn("gateway: auto-upsert asset", "tool", tool, "value", a.Value, "err", err)
			continue
		}
		if _, err := g.db.RecordAssetObservation(ctx, store.AssetObservation{
			ProjectID: wsID, AssetID: row.ID, TaskID: taskID, ConversationID: convID,
			SourceTool: tool, ObservedAt: row.LastSeen,
		}); err != nil {
			g.log.Warn("gateway: record asset observation", "tool", tool, "value", a.Value, "err", err)
		}
	}
}

// assetsFromSamples mengurai format sampel konvensi tiap tool recon:
//
//	discover_hosts:         "<ip>"
//	port_scan:              "<ip:port> <service>"
//	http_probe/web_crawl:   "<url> <status> <label>"
//	web_fuzz:               "<url> <status> <size>"
//	dns_enum:               "<name> → <ip>,<ip>"
//	dns_records:            "<name> <type> <value>"
//	cert_transparency:      "<domain> → <name>"
//	subdomain_takeover:     "[KANDIDAT|dangling] <subdomain> → <cnames> (<service>)"
func assetsFromSamples(tool string, samples []string) []store.Asset {
	var out []store.Asset
	add := func(a store.Asset) {
		if a.Value == "" {
			return
		}
		out = append(out, a)
	}
	for _, raw := range samples {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		switch tool {
		case "discover_hosts":
			if ip := net.ParseIP(line); ip != nil {
				add(store.Asset{Kind: store.AssetIP, Value: line})
			} else {
				add(hostOrDomainAsset(line))
			}
		case "port_scan":
			fields := strings.Fields(line)
			if len(fields) == 0 {
				continue
			}
			host, port, err := net.SplitHostPort(fields[0])
			if err != nil {
				continue
			}
			service := ""
			if len(fields) > 1 {
				service = fields[1]
			}
			kind := store.AssetHost
			if ip := net.ParseIP(host); ip != nil {
				kind = store.AssetIP
			}
			a := store.Asset{Kind: kind, Value: host, Host: host, Service: service}
			if kind == store.AssetIP {
				a.IP = host
			}
			add(a)
			add(store.Asset{
				Kind: store.AssetService, Value: net.JoinHostPort(host, port),
				Host: host, IP: ipOfHost(host), Service: service,
			})
		case "http_probe", "web_crawl", "web_fuzz":
			fields := strings.Fields(line)
			if len(fields) == 0 || !strings.Contains(fields[0], "://") {
				continue
			}
			u, err := url.Parse(fields[0])
			if err != nil || u.Hostname() == "" {
				continue
			}
			tech := ""
			if tool == "http_probe" && len(fields) > 2 {
				tech = strings.Join(fields[2:], " ")
			}
			add(store.Asset{
				Kind: store.AssetURL, Value: fields[0],
				Host: u.Hostname(), IP: ipOfHost(u.Hostname()), Tech: tech,
			})
			add(hostOrDomainAsset(u.Hostname()))
		case "dns_enum":
			name, ips, ok := strings.Cut(line, "→")
			if !ok {
				continue
			}
			name = strings.TrimSpace(name)
			if name != "" {
				add(store.Asset{Kind: store.AssetDomain, Value: name, Host: name})
			}
			for _, ip := range strings.Split(ips, ",") {
				if ip = strings.TrimSpace(ip); ip != "" && net.ParseIP(ip) != nil {
					add(store.Asset{
						Kind: store.AssetIP, Value: ip, IP: ip, Host: name,
					})
				}
			}
		case "dns_records":
			fields := strings.Fields(line)
			if len(fields) < 3 {
				continue
			}
			name, typ, value := fields[0], strings.ToUpper(fields[1]), strings.Join(fields[2:], " ")
			if typ == "A" || typ == "AAAA" {
				if ip := net.ParseIP(value); ip != nil {
					add(store.Asset{Kind: store.AssetIP, Value: value, IP: value, Host: name})
					continue
				}
			}
			if name = strings.TrimSuffix(name, "."); name != "" {
				add(store.Asset{Kind: store.AssetDomain, Value: name, Host: name})
			}
		case "cert_transparency":
			domain, name, ok := strings.Cut(line, "→")
			if !ok {
				continue
			}
			name = strings.TrimSpace(name)
			domain = strings.TrimSpace(domain)
			if name == "" || strings.Contains(strings.ToLower(line), " error: ") {
				continue
			}
			a := hostOrDomainAsset(name)
			if a.Value != "" {
				add(a)
			}
			if domain != "" {
				add(hostOrDomainAsset(domain))
			}
		case "subdomain_takeover":
			fields := strings.Fields(line)
			if len(fields) < 2 {
				continue
			}
			state := strings.ToLower(fields[0])
			if state != "kandidat" && state != "dangling" {
				continue
			}
			sub := fields[1]
			service := ""
			if i := strings.Index(line, "("); i >= 0 {
				if j := strings.LastIndex(line, ")"); j > i {
					service = strings.TrimSpace(line[i+1 : j])
				}
			}
			a := hostOrDomainAsset(sub)
			a.Service = service
			if a.Service == "" && state == "dangling" {
				a.Service = "dangling"
			}
			add(a)
		}
	}
	return out
}

func hostOrDomainAsset(host string) store.Asset {
	host = strings.ToLower(strings.TrimSpace(host))
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return store.Asset{}
	}
	if ip := net.ParseIP(host); ip != nil {
		return store.Asset{Kind: store.AssetIP, Value: host, IP: host}
	}
	kind := store.AssetDomain
	if strings.Count(host, ".") >= 2 {
		// Hostname multi-label (subdomain) tetap "host"; nama apex = "domain".
		kind = store.AssetHost
	}
	return store.Asset{Kind: kind, Value: host, Host: host}
}

func ipOfHost(host string) string {
	if ip := net.ParseIP(host); ip != nil {
		return host
	}
	return ""
}
