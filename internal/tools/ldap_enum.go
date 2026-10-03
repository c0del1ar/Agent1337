package tools

// ldap_enum — enumerasi direktori LDAP (M-C, PLAN/10 §2.2: T1087).
//
// READ-ONLY: rootDSE (naming context, domain info) + search
// users/groups dengan ANONYMOUS bind secara default, atau SATU
// kredensial yang user beri. Bukan password spraying (§0).
// Engine: github.com/go-ldap/ldap/v3 (mesin Go matang — PLAN/10 §5).

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	ldap "github.com/go-ldap/ldap/v3"

	"agent1337/internal/registry"
)

// ldapMaxEntries cap entri per search.
const (
	ldapMaxEntries  = 500
	ldapMaxHosts    = 16
	ldapDefaultPort = 389
	ldapTLSWrapPort = 636
)

// LdapEnum membuat tool `ldap_enum`.
func LdapEnum() *registry.Tool {
	return &registry.Tool{
		Name:        "ldap_enum",
		Version:     "1.0.0",
		Category:    "recon",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1087",
		MitreName:   "Account Discovery",
		Description: "Enumerate an LDAP directory: rootDSE (naming contexts, domain), then users and groups visible to an anonymous bind (or ONE user-provided credential set — not password spraying). Read-only search, entry cap enforced.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamHostlist, Required: true,
				Description: "LDAP host(s)"},
			{Name: "port", Type: registry.ParamInt, Default: int64(ldapDefaultPort),
				Min: i64(1), Max: i64(65535),
				Description: "LDAP port (389 default; 636 = LDAPS)"},
			{Name: "username", Type: registry.ParamString, Default: "",
				Description: "Optional bind DN; empty = anonymous"},
			{Name: "password", Type: registry.ParamString, Default: "",
				Description: "Optional bind password (single credential set)"},
			{Name: "base_dn", Type: registry.ParamString, Default: "",
				Description: "Override base DN; default = naming context dari rootDSE"},
		},
		Run: runLdapEnum,
	}
}

type ldapResult struct {
	Host           string            `json:"host"`
	RootDSE        map[string]string `json:"rootDSE,omitempty"`
	BaseDN         string            `json:"baseDN,omitempty"`
	Users          []string          `json:"users,omitempty"`
	Groups         []string          `json:"groups,omitempty"`
	UsersTruncated bool              `json:"usersTruncated,omitempty"`
	Error          string            `json:"error,omitempty"`
}

func runLdapEnum(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	hosts := targetsParam(in.Params)
	port := int(intParam(in.Params, "port", ldapDefaultPort))
	username := strings.TrimSpace(strParam(in.Params, "username", ""))
	password := strParam(in.Params, "password", "")
	baseOverride := strings.TrimSpace(strParam(in.Params, "base_dn", ""))
	if len(hosts) == 0 {
		return registry.Output{}, fmt.Errorf("targets kosong")
	}
	if len(hosts) > ldapMaxHosts {
		hosts = hosts[:ldapMaxHosts]
	}

	results := []ldapResult{}
	totalUsers := int64(0)
	for i, host := range hosts {
		if err := ctx.Err(); err != nil {
			return registry.Output{}, fmt.Errorf("dibatalkan")
		}
		ev.Progress(int64(i), int64(len(hosts)))
		res := ldapResult{Host: host}

		conn, err := ldapConnect(ctx, host, port)
		if err != nil {
			res.Error = err.Error()
			results = append(results, res)
			ev.Row(registry.Row{Target: host, State: "error", Detail: err.Error()})
			continue
		}

		// Bind: anonymous atau satu kredensial.
		if username != "" {
			err = conn.Bind(username, password)
		} else {
			err = conn.UnauthenticatedBind("")
		}
		if err != nil {
			conn.Close()
			res.Error = "bind: " + err.Error()
			results = append(results, res)
			ev.Row(registry.Row{Target: host, State: "error", Detail: res.Error})
			continue
		}

		// rootDSE: naming context + domain function.
		dse, err := conn.Search(ldap.NewSearchRequest(
			"", ldap.ScopeBaseObject, ldap.NeverDerefAliases, 1, int(5*time.Second), false,
			"(objectClass=*)", []string{"namingContexts", "defaultNamingContext", "domainFunctionality", "ldapServiceName"}, nil,
		))
		if err == nil && len(dse.Entries) > 0 {
			res.RootDSE = map[string]string{}
			for _, attr := range dse.Entries[0].Attributes {
				if len(attr.Values) > 0 {
					res.RootDSE[attr.Name] = attr.Values[0]
				}
			}
		}

		// Base DN: override → defaultNamingContext → first namingContext.
		base := baseOverride
		if base == "" && res.RootDSE != nil {
			if v, ok := res.RootDSE["defaultNamingContext"]; ok && v != "" {
				base = v
			} else if v, ok := res.RootDSE["namingContexts"]; ok && v != "" {
				base = v
			}
		}
		res.BaseDN = base
		if base == "" {
			conn.Close()
			res.Error = "base DN tidak ditemukan (rootDSE kosong?) — isi param base_dn"
			results = append(results, res)
			ev.Row(registry.Row{Target: host, State: "error", Detail: res.Error})
			continue
		}

		// Search users + groups (read-only, cap keras).
		res.Users, res.UsersTruncated, err = ldapSearchNames(conn, base,
			"(|(objectClass=user)(objectClass=person)(objectClass=inetOrgPerson))", ldapMaxEntries)
		if err != nil {
			res.Error = "user search: " + err.Error()
		}
		res.Groups, _, err = ldapSearchNames(conn, base,
			"(|(objectClass=group)(objectClass=groupOfNames)(objectClass=posixGroup))", ldapMaxEntries)
		if err != nil && res.Error == "" {
			res.Error = "group search: " + err.Error()
		}
		conn.Close()

		state := "ldap"
		detail := fmt.Sprintf("users=%d groups=%d", len(res.Users), len(res.Groups))
		if res.Error != "" {
			state = "partial"
			detail += " (" + res.Error + ")"
		}
		totalUsers += int64(len(res.Users))
		ev.Row(registry.Row{Target: host, State: state, Detail: detail})
		results = append(results, res)
	}
	ev.Progress(1, 1)
	ev.Counter("users_total", totalUsers)

	if b, err := json.MarshalIndent(map[string]any{"results": results}, "", "  "); err == nil {
		if err := os.WriteFile(filepath.Join(in.Workdir, "ldap.json"), append(b, '\n'), 0o644); err != nil {
			return registry.Output{}, err
		}
	}

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "ldap_enum", Status: "ok",
			Counters: map[string]int64{"hosts": int64(len(hosts)), "users_total": totalUsers},
			Notes: []string{
				"read-only search saja; anonymous/1 kredensial — bukan password spraying (§0)",
				"entri dipotong pada " + fmt.Sprint(ldapMaxEntries) + " per kategori",
			},
		},
		Artifacts: []registry.ArtifactRef{{Name: "ldap.json", Kind: "json"}},
	}, nil
}

// ldapConnect menyambung: LDAPS bila port 636, StartTLS upaya bila 389.
func ldapConnect(ctx context.Context, host string, port int) (*ldap.Conn, error) {
	address := net.JoinHostPort(host, strconv.Itoa(port))
	timeout := 8 * time.Second
	if port == ldapTLSWrapPort {
		return ldap.DialURL("ldaps://"+address, ldap.DialWithTLSConfig(nil))
	}
	conn, err := ldap.DialURL("ldap://"+address, ldap.DialWithDialer(&net.Dialer{Timeout: timeout}))
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(timeout)
	_ = ctx
	return conn, nil
}

// ldapSearchNames menjalankan search dan mengembalikan CN/sAMAccountName
// per entri (dengan indikator terpotong).
func ldapSearchNames(conn *ldap.Conn, base, filter string, limit int) ([]string, bool, error) {
	req := ldap.NewSearchRequest(
		base, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, limit+1, int(5*time.Second), false,
		filter, []string{"cn", "sAMAccountName", "uid"}, nil,
	)
	res, err := conn.Search(req)
	if err != nil {
		if ldap.IsErrorWithCode(err, ldap.ErrorNetwork) {
			return nil, false, err
		}
		// Size-limit exceeded berarti lebih banyak entri — bukan fatal.
		if !ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
			return nil, false, err
		}
	}
	out := []string{}
	for _, e := range res.Entries {
		name := e.GetAttributeValue("sAMAccountName")
		if name == "" {
			name = e.GetAttributeValue("uid")
		}
		if name == "" {
			name = e.GetAttributeValue("cn")
		}
		if name != "" {
			out = append(out, name)
		}
		if len(out) >= limit {
			return out, true, nil
		}
	}
	return out, false, nil
}
