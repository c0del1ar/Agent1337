package tools

// credential_exposed: pola nilai, aturan set (required/conditional),
// filter placeholder, masking, pemindaian URL/file, dan invarian bahwa
// nilai rahasia tidak pernah muncul di row/artifact/summary.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agent1337/internal/registry"
)

// TestCredentialPatternVectors: satu vektor valid per pola nilai.
func TestCredentialPatternVectors(t *testing.T) {
	cases := []struct {
		name   string
		text   string
		rule   string
		secret string
	}{
		{"aws", "creds AKIAIOSFODNN7EXAMPLE end", "aws_access_key_id", "AKIAIOSFODNN7EXAMPLE"},
		{"github", "token ghp_1234567890abcdefghijklmnopqrstuvwxyz done", "github_token",
			"ghp_1234567890abcdefghijklmnopqrstuvwxyz"},
		{"github_pat", "github_pat_11ABCDEFG0123456789_abcdefghijklmnop", "github_token",
			"github_pat_11ABCDEFG0123456789_abcdefghijklmnop"},
		{"gitlab", "glpat-abcdefghij0123456789", "gitlab_token", "glpat-abcdefghij0123456789"},
		{"slack", "xoxb-123456789012-abcdefghijklmnop", "slack_token",
			"xoxb-123456789012-abcdefghijklmnop"},
		{"slack_hook", "https://hooks.slack.com/services/T00000000/B00000000/abcdefghijklmnopqrstuvwx",
			"slack_webhook", "https://hooks.slack.com/services/T00000000/B00000000/abcdefghijklmnopqrstuvwx"},
		{"discord_hook", "https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwx",
			"discord_webhook", "https://discord.com/api/webhooks/123456789012345678/abcdefghijklmnopqrstuvwx"},
		{"pypi", "pypi-AgEIcHlwaS5vcmcCJGFiY2RlZmdoaWprbG1ub3BxcnN0dXZ3eHl6MDEyMzQ1Njc4OQ",
			"pypi_token", "pypi-AgEIcHlwaS5vcmcCJGFiY2RlZmdoaWprbG1ub3BxcnN0dXZ3eHl6MDEyMzQ1Njc4OQ"},
		{"stripe_live", "sk_live_abcdefghijklmnopqrstuvwx", "stripe_live_key",
			"sk_live_abcdefghijklmnopqrstuvwx"},
		{"stripe_test", "rk_test_abcdefghijklmnopqrstuvwx", "stripe_test_key",
			"rk_test_abcdefghijklmnopqrstuvwx"},
		{"sendgrid", "SG.abcdefghijklmnop.qrstuvwxyz012345", "sendgrid_api_key",
			"SG.abcdefghijklmnop.qrstuvwxyz012345"},
		{"mailgun", "key-0123456789abcdef0123456789abcdef", "mailgun_key",
			"key-0123456789abcdef0123456789abcdef"},
		{"google", "AIzaSyA1234567890abcdefghijklmnopqrstuv", "google_api_key",
			"AIzaSyA1234567890abcdefghijklmnopqrstuv"},
		{"google_oauth", "GOCSPX-abcdefghijklmnopqrstuvwxyz12", "google_oauth_client_secret",
			"GOCSPX-abcdefghijklmnopqrstuvwxyz12"},
		{"digitalocean", "dop_v1_" + strings.Repeat("a", 64), "digitalocean_token",
			"dop_v1_" + strings.Repeat("a", 64)},
		{"npm", "npm_abcdefghijklmnopqrstuvwxyz0123456789", "npm_token",
			"npm_abcdefghijklmnopqrstuvwxyz0123456789"},
		{"shopify", "shpat_" + strings.Repeat("0f", 16), "shopify_token",
			"shpat_" + strings.Repeat("0f", 16)},
		{"square", "sq0atp-abcdefghijklmnopqrstuv", "square_token", "sq0atp-abcdefghijklmnopqrstuv"},
		{"razorpay", "rzp_live_abcdefghijklmn", "razorpay_key", "rzp_live_abcdefghijklmn"},
		{"paddle", "pdl_live_apikey_abcdefghijklmnopqrst", "paddle_key",
			"pdl_live_apikey_abcdefghijklmnopqrst"},
		{"telegram", "123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghi", "telegram_bot_token",
			"123456789:ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghi"},
		{"anthropic", "sk-ant-api03-abcdefghijklmnopqrstuvwx", "anthropic_api_key",
			"sk-ant-api03-abcdefghijklmnopqrstuvwx"},
		{"openai", "sk-proj-abcdefghijklmnopqrstuvwxyz012345", "openai_api_key",
			"sk-proj-abcdefghijklmnopqrstuvwxyz012345"},
		{"huggingface", "hf_abcdefghijklmnopqrstuvwxyz012345", "huggingface_token",
			"hf_abcdefghijklmnopqrstuvwxyz012345"},
		{"private_key", "-----BEGIN RSA PRIVATE KEY-----\nMIIabc\n-----END RSA PRIVATE KEY-----\n",
			"private_key", "-----BEGIN RSA PRIVATE KEY-----"},

		// Forge / source code
		{"atlassian", "ATATT3xFfGF0abcdefghijklmnopqrstuv", "atlassian_api_token",
			"ATATT3xFfGF0abcdefghijklmnopqrstuv"},
		{"bitbucket", "ATBBabcdefghijklmnopqrstuvwx", "bitbucket_app_password",
			"ATBBabcdefghijklmnopqrstuvwx"},
		{"gitlab_trigger", "glptt-0123456789abcdef0123456789abcdef01234567",
			"gitlab_trigger_token", "glptt-0123456789abcdef0123456789abcdef01234567"},
		{"gitlab_runner", "GR1348941abcdefghij0123456789", "gitlab_runner_token",
			"GR1348941abcdefghij0123456789"},
		{"postman", "PMAK-0123456789abcdef01234567-0123456789abcdef0123456789abcdef01",
			"postman_api_key", "PMAK-0123456789abcdef01234567-0123456789abcdef0123456789abcdef01"},

		// Observability
		{"grafana_service", "glsa_abcdefghijklmnopqrstuvwxyz012345_0123abcd",
			"grafana_service_token", "glsa_abcdefghijklmnopqrstuvwxyz012345_0123abcd"},
		{"grafana_cloud", "glc_abcdefghijklmnopqrstuvwxyz012345", "grafana_cloud_token",
			"glc_abcdefghijklmnopqrstuvwxyz012345"},
		{"sentry_dsn", "https://0123456789abcdef0123456789abcdef@o123456.ingest.sentry.io/1234567",
			"sentry_dsn", "https://0123456789abcdef0123456789abcdef@o123456.ingest.sentry.io/1234567"},
		{"sentry_auth", "sntrys_abcdefghijklmnopqrstuvwxyz012345", "sentry_auth_token",
			"sntrys_abcdefghijklmnopqrstuvwxyz012345"},
		{"newrelic", "NRAK-ABCDEFGHIJKLMNOPQRSTUVWXYZ0", "newrelic_user_key",
			"NRAK-ABCDEFGHIJKLMNOPQRSTUVWXYZ0"},
		{"datadog", "datadog_api_key=0123456789abcdef0123456789abcdef", "datadog_api_key",
			"0123456789abcdef0123456789abcdef"},

		// Config / secrets managers
		{"launchdarkly", "sdk-01234567-89ab-cdef-0123-456789abcdef", "launchdarkly_token",
			"sdk-01234567-89ab-cdef-0123-456789abcdef"},
		{"vault", "hvs.CAESIJabcdefghijklmnopqrstuvwxyz012345", "hashicorp_vault_token",
			"hvs.CAESIJabcdefghijklmnopqrstuvwxyz012345"},
		{"terraform", "0123456789abcd.atlasv1." + strings.Repeat("abcdefghij", 6),
			"terraform_cloud_token", "0123456789abcd.atlasv1." + strings.Repeat("abcdefghij", 6)},
		{"doppler", "dp.pt.abcdefghijklmnopqrstuvwxyz0123456789ABCD", "doppler_token",
			"dp.pt.abcdefghijklmnopqrstuvwxyz0123456789ABCD"},
		{"onepassword", "ops_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG",
			"onepassword_service_token", "ops_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"},

		// Hosting / platform
		{"netlify", "nfp_abcdefghijklmnopqrstuvwxyz0123456789ABCD", "netlify_token",
			"nfp_abcdefghijklmnopqrstuvwxyz0123456789ABCD"},
		{"flyio", "fo1_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJ", "flyio_token",
			"fo1_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFGHIJ"},
		{"render", "rnd_abcdefghijklmnopqrstuvwxyz0123", "render_token",
			"rnd_abcdefghijklmnopqrstuvwxyz0123"},
		{"planetscale", "pscale_tkn_abcdefghijklmnopqrstuvwxyz0123456789ABCDEF",
			"planetscale_token", "pscale_tkn_abcdefghijklmnopqrstuvwxyz0123456789ABCDEF"},
		{"buildkite", "bkua_0123456789abcdef0123456789abcdef01234567", "buildkite_token",
			"bkua_0123456789abcdef0123456789abcdef01234567"},

		// AI / data
		{"groq", "gsk_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ", "groq_api_key",
			"gsk_abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"},
		{"replicate", "r8_abcdefghijklmnopqrstuvwxyz0123456789ABC", "replicate_token",
			"r8_abcdefghijklmnopqrstuvwxyz0123456789ABC"},
		{"perplexity", "pplx-0123456789abcdef0123456789abcdef0123456789abcdef",
			"perplexity_api_key", "pplx-0123456789abcdef0123456789abcdef0123456789abcdef"},
		{"openrouter", "sk-or-v1-" + strings.Repeat("0123456789abcdef", 4), "openrouter_api_key",
			"sk-or-v1-" + strings.Repeat("0123456789abcdef", 4)},
		{"notion", "secret_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "notion_token",
			"secret_abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"},
		{"linear", "lin_api_abcdefghijklmnopqrstuvwxyz0123456789ABCD", "linear_api_key",
			"lin_api_abcdefghijklmnopqrstuvwxyz0123456789ABCD"},
		{"airtable", "patabcdefghijklmn." + strings.Repeat("0123456789abcdef", 4), "airtable_pat",
			"patabcdefghijklmn." + strings.Repeat("0123456789abcdef", 4)},
		{"hubspot", "pat-na1-01234567-89ab-cdef-0123-456789abcdef", "hubspot_token",
			"pat-na1-01234567-89ab-cdef-0123-456789abcdef"},
		{"contentful", "CFPAT-abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "contentful_token",
			"CFPAT-abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"},

		// Messaging / social
		{"slack_app", "xapp-1-A0123456789-9876543210987-0123456789abcdef", "slack_app_token",
			"xapp-1-A0123456789-9876543210987-0123456789abcdef"},
		{"discord_bot", "MTAxMDEwMTAxMDEwMTAxMDEw.abcdef.abcdefghijklmnopqrstuvwxyz0",
			"discord_bot_token", "MTAxMDEwMTAxMDEwMTAxMDEw.abcdef.abcdefghijklmnopqrstuvwxyz0"},
		{"facebook", "EAA" + strings.Repeat("Ab1", 17), "facebook_access_token",
			"EAA" + strings.Repeat("Ab1", 17)},
		{"firebase", "AAAAabcdefg:" + strings.Repeat("Ab1Cd2Ef3Gh4", 12), "firebase_server_key",
			"AAAAabcdefg:" + strings.Repeat("Ab1Cd2Ef3Gh4", 12)},

		// Google / cloud
		{"google_refresh", "1//abcdefghijklmnopqrstuvwxyz0123456789ABCD", "google_oauth_refresh_token",
			"1//abcdefghijklmnopqrstuvwxyz0123456789ABCD"},
		{"google_access", "ya29.abcdefghijklmnopqrstuvwxyz012345", "google_oauth_access_token",
			"ya29.abcdefghijklmnopqrstuvwxyz012345"},
		{"azure_storage", "AccountKey=" + strings.Repeat("Ab1Cd2Ef3Gh4", 7) + "Ab==",
			"azure_storage_key", strings.Repeat("Ab1Cd2Ef3Gh4", 7) + "Ab=="},
		{"cloudinary", "cloudinary://123456789012345:abcdefghijklmnopqrstuvwx@my-cloud",
			"cloudinary_url", "cloudinary://123456789012345:abcdefghijklmnopqrstuvwx@my-cloud"},

		// Payment
		{"braintree", "access_token$production$abcdefghijklmnop$0123456789abcdef0123456789abcdef",
			"braintree_access_token",
			"access_token$production$abcdefghijklmnop$0123456789abcdef0123456789abcdef"},
		{"checkout", "sk_sbox_abcdefghijklmnopqrstuvwx", "checkout_api_key",
			"sk_sbox_abcdefghijklmnopqrstuvwx"},
		{"adyen", "AQEabcdefghijklmnopqrstuvwxyz0123456789ABCDEFG", "adyen_api_key",
			"AQEabcdefghijklmnopqrstuvwxyz0123456789ABCDEFG"},

		// Generic shapes
		{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk",
			"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk"},
		{"bearer", "Authorization: Bearer abcdefghijklmnopqrstuvwxyz012345", "authorization_bearer",
			"abcdefghijklmnopqrstuvwxyz012345"},
		{"basic", "Authorization: Basic YWRtaW46U3VwM3JTM2NyZXRQYXNzdzByZCE=", "authorization_basic",
			"admin:Sup3rS3cretPassw0rd!"},
		{"postgres_uri", "postgres://appuser:S3cr3tP4ssw0rd@db.internal:5432/appdb",
			"database_connection_string", "postgres://appuser:S3cr3tP4ssw0rd@db.internal:5432/appdb"},
		{"mongo_uri", "mongodb+srv://appuser:S3cr3tP4ssw0rd@cluster0.example.net/appdb",
			"database_connection_string",
			"mongodb+srv://appuser:S3cr3tP4ssw0rd@cluster0.example.net/appdb"},
		{"http_basic_url", "https://deploy:S3cr3tP4ssw0rd@example.com/path", "http_basic_url",
			"https://deploy:S3cr3tP4ssw0rd@example.com/path"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raws := credScanText("src", "body", []byte(tc.text))
			var hit *credRaw
			for i := range raws {
				if raws[i].Rule == tc.rule {
					hit = &raws[i]
					break
				}
			}
			if hit == nil {
				t.Fatalf("pola %s tidak cocok untuk %q", tc.rule, tc.text)
			}
			if !strings.HasPrefix(hit.Secret, tc.secret) && hit.Secret != tc.secret {
				t.Fatalf("secret = %q, mau %q", hit.Secret, tc.secret)
			}
			if hit.Fingerprint == "" || !strings.HasPrefix(hit.Fingerprint, "sha256:") {
				t.Fatalf("fingerprint kosong: %+v", hit)
			}
		})
	}
}

// TestCredentialNoFalsePositives: teks jinak tidak boleh menghasilkan temuan.
func TestCredentialNoFalsePositives(t *testing.T) {
	texts := []string{
		"<html><body>Welcome to the dashboard</body></html>",
		"",
		"{\"items\":[{\"id\":1,\"name\":\"widget\"}]}",
		"the quick brown fox jumps over the lazy dog",
		"AKIAIOSFODNN7EXAMPL",               // 17 char, kurang satu
		"sk_live_short",                     // terlalu pendek
		"https://example.com/not-a-webhook", // bukan webhook Slack/Discord
		"user:password",                     // placeholder
		"PASSWORD=changeme",
		"API_KEY=<your-api-key-here>",
		"SECRET_KEY=${SECRET_KEY}",
		"DB_PASSWORD=********",
		"TOKEN=xxxxxxxxxxxxxxxx",
		"password = 'changeme'",

		// Placeholder dan bentuk yang mirip tapi bukan kredensial.
		"postgres://user:password@localhost:5432/appdb",    // password placeholder
		"postgres://localhost:5432/appdb",                  // tanpa kredensial
		"https://example.com:8443/api",                     // port, bukan userinfo
		"Authorization: Bearer ${API_TOKEN}",               // template
		"Authorization: Bearer your-access-token-here",     // placeholder
		"Authorization: Basic dXNlcjpwYXNz",                // user:pass, password terlalu lemah
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0", // JWT tanpa signature
		"xapp-1-A123",    // token Slack terpotong
		"sk-or-v1-short", // token OpenRouter terpotong
		"nfp_tooshort",   // token Netlify terpotong
		"datadog_api_key=xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx", // placeholder hex
		"mongodb://user:changeme@localhost:27017/db",       // password placeholder
		"redis://:pass@localhost:6379",                     // password terlalu pendek
	}
	for _, text := range texts {
		if got := credScanText("src", "body", []byte(text)); len(got) != 0 {
			t.Errorf("false positive untuk %q: %+v", text, got)
		}
	}
}

// TestCredentialRequiredSet: set penyedia hanya dilaporkan bila lengkap.
func TestCredentialRequiredSet(t *testing.T) {
	complete := "TWILIO_ACCOUNT_SID=AC0123456789abcdef0123456789abcdef\n" +
		"TWILIO_AUTH_TOKEN=0123456789abcdef0123456789abcdef\n"
	raws := credScanText("src", "env", []byte(complete))
	found := false
	for _, r := range raws {
		if r.Rule == "set:twilio" {
			found = true
			if r.Secret != "0123456789abcdef0123456789abcdef" {
				t.Fatalf("secret set Twilio = %q (harus auth token, bukan SID)", r.Secret)
			}
			if !strings.Contains(r.Detail, "TWILIO_ACCOUNT_SID=") {
				t.Fatalf("detail harus menyebut key SID: %q", r.Detail)
			}
		}
	}
	if !found {
		t.Fatalf("set Twilio lengkap tidak terdeteksi: %+v", raws)
	}

	// Hanya SID tanpa token → bukan temuan set.
	partial := "TWILIO_ACCOUNT_SID=AC0123456789abcdef0123456789abcdef\n"
	for _, r := range credScanText("src", "env", []byte(partial)) {
		if r.Rule == "set:twilio" {
			t.Fatalf("set Twilio dilaporkan tanpa auth token: %+v", r)
		}
	}

	// Placeholder di salah satu slot membatalkan seluruh set.
	placeholder := "BRAINTREE_MERCHANT_ID=merchant123\n" +
		"BRAINTREE_PUBLIC_KEY=public1234\n" +
		"BRAINTREE_PRIVATE_KEY=changeme\n"
	for _, r := range credScanText("src", "env", []byte(placeholder)) {
		if r.Rule == "set:braintree" {
			t.Fatalf("set dengan placeholder dilaporkan: %+v", r)
		}
	}
}

// TestCredentialProviderSets: set penyedia tambahan (VCS/CI/cloud/AI).
func TestCredentialProviderSets(t *testing.T) {
	cases := []struct {
		name string
		text string
		rule string
	}{
		{"github", "GITHUB_TOKEN=0123456789abcdef0123456789abcdef01234567", "set:github"},
		{"gitlab", "CI_JOB_TOKEN=0123456789abcdef0123456789abcdef", "set:gitlab"},
		{"bitbucket", "BITBUCKET_USERNAME=deploy-bot\nBITBUCKET_APP_PASSWORD=Xk9mQ2vL7pR4tW1z", "set:bitbucket"},
		{"azure", "AZURE_CLIENT_ID=01234567-89ab-cdef-0123-456789abcdef\n" +
			"AZURE_CLIENT_SECRET=Xk9mQ2vL7pR4tW1zQ8yB3", "set:azure_client"},
		{"cloudflare", "CLOUDFLARE_API_TOKEN=Xk9mQ2vL7pR4tW1zQ8yB3nC5", "set:cloudflare"},
		{"datadog", "DD_API_KEY=0123456789abcdef0123456789abcdef\n" +
			"DD_APP_KEY=abcdef0123456789abcdef0123456789", "set:datadog"},
		{"stripe", "STRIPE_SECRET_KEY=Xk9mQ2vL7pR4tW1zQ8yB3", "set:stripe"},
		{"openai", "OPENAI_API_KEY=Xk9mQ2vL7pR4tW1zQ8yB3nC5dF6g", "set:openai"},
		{"slack", "SLACK_BOT_TOKEN=Xk9mQ2vL7pR4tW1zQ8yB3nC5", "set:slack"},
		{"vercel", "VERCEL_TOKEN=Xk9mQ2vL7pR4tW1zQ8yB3nC5", "set:vercel"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raws := credScanText("src", "env", []byte(tc.text))
			found := false
			for _, r := range raws {
				if r.Rule == tc.rule {
					found = true
					if r.Secret == "" || r.Fingerprint == "" {
						t.Fatalf("temuan set tanpa secret/fingerprint: %+v", r)
					}
				}
			}
			if !found {
				t.Fatalf("set %s tidak terdeteksi: %+v", tc.rule, raws)
			}
		})
	}
}

// TestCredentialSetNeedsCompleteTuple: satu key saja bukan temuan set.
func TestCredentialSetNeedsCompleteTuple(t *testing.T) {
	partial := "AZURE_CLIENT_ID=01234567-89ab-cdef-0123-456789abcdef\n" +
		"BITBUCKET_USERNAME=deploy-bot\n" +
		"DD_API_KEY=0123456789abcdef0123456789abcdef\n"
	for _, r := range credScanText("src", "env", []byte(partial)) {
		if strings.HasPrefix(r.Rule, "set:") {
			t.Fatalf("set dilaporkan tanpa tuple lengkap: %+v", r)
		}
	}
}

// TestCredentialConnectionStrings: URI dengan password tertanam dilaporkan
// utuh, tapi hanya bila password-nya plausible.
func TestCredentialConnectionStrings(t *testing.T) {
	uri := "postgres://appuser:S3cr3tP4ssw0rd@db.internal:5432/appdb"
	raws := credScanText("src", "body", []byte("DATABASE_URL="+uri))
	var hit *credRaw
	for i := range raws {
		if raws[i].Rule == "database_connection_string" {
			hit = &raws[i]
		}
	}
	if hit == nil {
		t.Fatalf("URI koneksi tidak terdeteksi: %+v", raws)
	}
	if hit.Secret != uri {
		t.Fatalf("secret = %q, mau URI utuh %q", hit.Secret, uri)
	}

	// Password placeholder: URI tetap bukan temuan.
	for _, r := range credScanText("src", "body",
		[]byte("postgres://appuser:changeme@db.internal:5432/appdb")) {
		if r.Rule == "database_connection_string" {
			t.Fatalf("URI dengan password placeholder dilaporkan: %+v", r)
		}
	}
}

// TestCredentialAuthorizationHeader: Bearer dilaporkan tanpa prefiksnya,
// Basic didekode, dan JWT tidak dilaporkan dua kali.
func TestCredentialAuthorizationHeader(t *testing.T) {
	token := "abcdefghijklmnopqrstuvwxyz012345"
	raws := credScanText("src", "header:Authorization", []byte("Bearer "+token))
	var hit *credRaw
	for i := range raws {
		if raws[i].Rule == "authorization_bearer" {
			hit = &raws[i]
		}
	}
	if hit == nil {
		t.Fatalf("Bearer tidak terdeteksi: %+v", raws)
	}
	if hit.Secret != token {
		t.Fatalf("secret = %q, mau tanpa prefiks %q", hit.Secret, token)
	}

	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dBjftJeZ4CVPmB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	raws = credScanText("src", "header:Authorization", []byte("Bearer "+jwt))
	bearer, jwtHits := 0, 0
	for _, r := range raws {
		switch r.Rule {
		case "authorization_bearer":
			bearer++
		case "jwt":
			jwtHits++
		}
	}
	if bearer != 0 || jwtHits != 1 {
		t.Fatalf("JWT bearer: bearer=%d jwt=%d, mau 0/1", bearer, jwtHits)
	}

	basic := "YWRtaW46U3VwM3JTM2NyZXRQYXNzdzByZCE="
	raws = credScanText("src", "header:Authorization", []byte("Basic "+basic))
	var basicHit *credRaw
	for i := range raws {
		if raws[i].Rule == "authorization_basic" {
			basicHit = &raws[i]
		}
	}
	if basicHit == nil {
		t.Fatalf("Basic tidak terdeteksi: %+v", raws)
	}
	if basicHit.Secret != "admin:Sup3rS3cretPassw0rd!" {
		t.Fatalf("Basic didekode = %q", basicHit.Secret)
	}
}

// TestCredentialLayersDoNotDuplicate: nilai yang sudah dikenali pola nilai
// tidak dilaporkan lagi lewat nama key-nya.
func TestCredentialLayersDoNotDuplicate(t *testing.T) {
	text := "GITHUB_TOKEN=ghp_1234567890abcdefghijklmnopqrstuvwxyz\n"
	raws := credScanText("src", "env", []byte(text))
	count := 0
	for _, r := range raws {
		if strings.Contains(r.Secret, "ghp_") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("token GitHub dilaporkan %d kali, mau 1: %+v", count, raws)
	}
}

// TestCredentialSMTPSet: set SMTP per penyedia + generik.
func TestCredentialSMTPSet(t *testing.T) {
	cfg := "MAILGUN_SMTP_SERVER=smtp.mailgun.org\n" +
		"MAILGUN_SMTP_LOGIN=postmaster@mg.example.com\n" +
		"MAILGUN_SMTP_PASSWORD=Sup3rS3cretMailgun\n"
	raws := credScanText("src", "env", []byte(cfg))
	var hit *credRaw
	for i := range raws {
		if strings.HasPrefix(raws[i].Rule, "smtp_set:") {
			hit = &raws[i]
			break
		}
	}
	if hit == nil {
		t.Fatalf("set SMTP Mailgun tidak terdeteksi: %+v", raws)
	}
	if hit.Provider != "Mailgun" {
		t.Fatalf("provider = %q", hit.Provider)
	}
	if hit.Secret != "Sup3rS3cretMailgun" {
		t.Fatalf("secret = %q", hit.Secret)
	}
	// Detail plaintext: host, user, dan password semuanya terbaca.
	if !strings.Contains(hit.Detail, "smtp.mailgun.org") {
		t.Fatalf("detail harus memuat host: %q", hit.Detail)
	}
	if !strings.Contains(hit.Detail, "postmaster@mg.example.com") {
		t.Fatalf("detail plaintext harus memuat user: %q", hit.Detail)
	}
	if !strings.Contains(hit.Detail, "Sup3rS3cretMailgun") {
		t.Fatalf("detail plaintext harus memuat password: %q", hit.Detail)
	}
	// Detail masked: host tetap, identitas disamarkan.
	if !strings.Contains(hit.DetailMasked, "smtp.mailgun.org") {
		t.Fatalf("detail masked harus memuat host: %q", hit.DetailMasked)
	}
	if strings.Contains(hit.DetailMasked, "postmaster@mg.example.com") {
		t.Fatalf("email user tidak boleh utuh di detail masked: %q", hit.DetailMasked)
	}
	if !strings.Contains(hit.DetailMasked, "@mg.example.com") {
		t.Fatalf("domain email harus dipertahankan: %q", hit.DetailMasked)
	}
	if strings.Contains(hit.DetailMasked, "Sup3rS3cretMailgun") {
		t.Fatalf("password tidak boleh utuh di detail masked: %q", hit.DetailMasked)
	}
}

// TestCredentialAWSVariants: secret key eksplisit + set sementara ASIA.
func TestCredentialAWSVariants(t *testing.T) {
	secret := "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	text := "AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE\nAWS_SECRET_ACCESS_KEY=" + secret + "\n"
	raws := credScanText("src", "env", []byte(text))
	var haveSecret bool
	for _, r := range raws {
		if r.Rule == "aws_secret_access_key" {
			haveSecret = true
			if r.Secret != secret {
				t.Fatalf("secret = %q", r.Secret)
			}
		}
	}
	if !haveSecret {
		t.Fatalf("AWS secret key tidak terdeteksi: %+v", raws)
	}

	session := "AWS_ACCESS_KEY_ID=ASIAIOSFODNN7EXAMPLE\n" +
		"AWS_SECRET_ACCESS_KEY=" + secret + "\n" +
		"AWS_SESSION_TOKEN=" + "FwoGZXIvYXdzEJr//////////wEaDK9mZ2hqazEyMzQ1NQ==" + "\n"
	var haveTemp bool
	for _, r := range credScanText("src", "env", []byte(session)) {
		if r.Rule == "aws_temporary_credentials" {
			haveTemp = true
			if r.Secret != "ASIAIOSFODNN7EXAMPLE" {
				t.Fatalf("mask set sementara harus access key id, dapat %q", r.Secret)
			}
		}
	}
	if !haveTemp {
		t.Fatalf("set sementara ASIA tidak terdeteksi")
	}
}

// TestCredentialKeyValueKinds: klasifikasi nama key generik.
func TestCredentialKeyValueKinds(t *testing.T) {
	text := "DB_PASSWORD=Xk9mQ2vL7pR4tW1z\n" +
		"ACME_API_KEY=9f8e7d6c5b4a39281706f5e4d3c2b1a0\n" +
		"JWT_SECRET=a8f5f167f44f4964e6c998dee827110c\n"
	raws := credScanText("src", "yaml", []byte(text))
	kinds := map[string]string{}
	for _, r := range raws {
		if strings.HasPrefix(r.Rule, "key:") {
			kinds[r.Rule] = r.Kind
		}
	}
	if kinds["key:db_password"] != "password" {
		t.Errorf("db_password → %q", kinds["key:db_password"])
	}
	if kinds["key:acme_api_key"] != "api_key" {
		t.Errorf("acme_api_key → %q", kinds["key:acme_api_key"])
	}
	if kinds["key:jwt_secret"] != "secret_key" {
		t.Errorf("jwt_secret → %q", kinds["key:jwt_secret"])
	}
}

// TestCredentialJSONAndYAMLFormats: nilai berkutip di JSON/YAML.
func TestCredentialJSONAndYAMLFormats(t *testing.T) {
	jsonText := `{"database":{"password":"Q7vL2mR9xT4wZ8kP"},"api_key":"Z3nB6cV1mQ8xL5pR"}`
	raws := credScanText("src", "body", []byte(jsonText))
	secrets := map[string]bool{}
	for _, r := range raws {
		secrets[r.Secret] = true
	}
	if !secrets["Q7vL2mR9xT4wZ8kP"] {
		t.Fatalf("password JSON tidak terdeteksi: %+v", raws)
	}
	if !secrets["Z3nB6cV1mQ8xL5pR"] {
		t.Fatalf("api_key JSON tidak terdeteksi: %+v", raws)
	}

	yamlText := "database:\n  password: \"Q7vL2mR9xT4wZ8kP\"\n"
	raws = credScanText("src", "body", []byte(yamlText))
	if len(raws) == 0 {
		t.Fatalf("password YAML tidak terdeteksi")
	}
	if raws[0].Secret != "Q7vL2mR9xT4wZ8kP" {
		t.Fatalf("kutip tidak dibersihkan: %q", raws[0].Secret)
	}
}

// TestCredentialMasking: nilai utuh tidak boleh muncul di output mana pun.
func TestCredentialMasking(t *testing.T) {
	secret := "sk_live_abcdefghijklmnopqrstuvwx"
	if got := credMaskSecret(secret); got != "sk_l…uvwx" {
		t.Fatalf("mask = %q", got)
	}
	if got := credMaskSecret("abcd"); got != "****" {
		t.Fatalf("mask pendek = %q", got)
	}
	if got := credMaskSecret("abcdefghij"); got != "a********j" {
		t.Fatalf("mask sedang = %q", got)
	}

	// URL: userinfo dan param sensitif disamarkan.
	got := credMaskURL("https://user:hunter2@example.com/p?api_key=abcdef1234567890&q=ok")
	if strings.Contains(got, "hunter2") || strings.Contains(got, "abcdef1234567890") {
		t.Fatalf("URL tidak disamarkan: %q", got)
	}
	if !strings.Contains(got, "q=ok") {
		t.Fatalf("param non-sensitif harus utuh: %q", got)
	}

	// Nilai yang cocok pola juga disamarkan meski nama param tak dikenal.
	got = credMaskURL("https://example.com/cb?x=sk_live_abcdefghijklmnopqrstuvwx")
	if strings.Contains(got, "abcdefghijklmnopqrstuvwx") {
		t.Fatalf("nilai berpola kredensial tidak disamarkan: %q", got)
	}
}

// credRunFixture menjalankan tool terhadap satu server uji yang
// mengembalikan tiga kredensial di body, satu di header, satu di
// Set-Cookie (harus dilewati), dan satu di query URL.
func credRunFixture(t *testing.T, redact bool) (*collectEmitter, registry.Output, string) {
	t.Helper()
	const awsID = "AKIAIOSFODNN7EXAMPLE"
	const stripeKey = "sk_live_0123456789abcdefghijklmn"
	const dbPass = "Xk9mQ2vL7pR4tW1zQ8"

	body := "AWS_ACCESS_KEY_ID=" + awsID + "\n" +
		"STRIPE_SECRET=" + stripeKey + "\n" +
		"DB_PASSWORD=" + dbPass + "\n"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Debug-Token", stripeKey)
		w.Header().Set("Set-Cookie", "session="+stripeKey)
		w.Write([]byte(body))
	}))
	defer srv.Close()

	dir := t.TempDir()
	ev := &collectEmitter{}
	out, err := runCredentialExposed(context.Background(), registry.Input{
		Params: map[string]any{
			"targets": []string{srv.URL + "/config?api_key=" + stripeKey},
			"redact":  redact,
		},
		Workdir: dir,
	}, ev)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return ev, out, dir
}

// credOutputBlob menggabungkan semua permukaan keluaran tool.
func credOutputBlob(t *testing.T, ev *collectEmitter, out registry.Output, dir string) string {
	t.Helper()
	blob := strings.Join(ev.logs, "\n") + "\n"
	for _, r := range ev.rows {
		blob += r.Target + "\n" + r.Detail + "\n" + r.Extra + "\n"
	}
	for _, s := range out.Summary.Samples {
		blob += s + "\n"
	}
	for _, s := range out.Summary.Notes {
		blob += s + "\n"
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		blob += string(b)
	}
	return blob
}

// TestCredentialPlaintextByDefault: mode default melaporkan nilai utuh
// supaya kredensial bisa langsung dirotasi.
func TestCredentialPlaintextByDefault(t *testing.T) {
	const awsID = "AKIAIOSFODNN7EXAMPLE"
	const stripeKey = "sk_live_0123456789abcdefghijklmn"
	const dbPass = "Xk9mQ2vL7pR4tW1zQ8"

	ev, out, dir := credRunFixture(t, false)
	blob := credOutputBlob(t, ev, out, dir)

	for _, secret := range []string{awsID, stripeKey, dbPass} {
		if !strings.Contains(blob, secret) {
			t.Fatalf("nilai kredensial tidak dilaporkan utuh: %q", secret)
		}
	}
	// Mask/fingerprint tetap tersedia untuk korelasi.
	if !strings.Contains(blob, "sha256:") {
		t.Fatalf("fingerprint hilang dari output")
	}
	if !strings.Contains(blob, "value=") {
		t.Fatalf("artifact plaintext harus memakai label value=: %q", blob[:200])
	}
}

// TestCredentialRedactMode: redact=true mengembalikan mode samar.
func TestCredentialRedactMode(t *testing.T) {
	const awsID = "AKIAIOSFODNN7EXAMPLE"
	const stripeKey = "sk_live_0123456789abcdefghijklmn"
	const dbPass = "Xk9mQ2vL7pR4tW1zQ8"

	ev, out, dir := credRunFixture(t, true)
	blob := credOutputBlob(t, ev, out, dir)

	for _, secret := range []string{awsID, stripeKey, dbPass} {
		if strings.Contains(blob, secret) {
			t.Fatalf("nilai rahasia bocor di mode redact: %q", secret)
		}
	}
	if !strings.Contains(blob, "sha256:") {
		t.Fatalf("fingerprint hilang dari output")
	}
	if !strings.Contains(blob, "mask=") {
		t.Fatalf("artifact redact harus memakai label mask=: %q", blob[:200])
	}
}

// TestCredentialScanSurfaces: header dipindai, Set-Cookie dilewati.
func TestCredentialScanSurfaces(t *testing.T) {
	ev, _, _ := credRunFixture(t, false)

	// Lokasi header bisa bukan lokasi pertama (URL memuat kunci yang
	// sama), jadi periksa daftar lokasi di Extra.
	var headerHits, setCookieHits int
	for _, r := range ev.rows {
		var f credFinding
		if err := json.Unmarshal([]byte(r.Extra), &f); err != nil {
			t.Fatalf("Extra bukan JSON: %v", err)
		}
		for _, loc := range f.Locations {
			if strings.Contains(loc.Where, "Set-Cookie") {
				setCookieHits++
			}
			if strings.Contains(loc.Where, "X-Debug-Token") {
				headerHits++
			}
		}
	}
	if setCookieHits != 0 {
		t.Errorf("Set-Cookie tidak boleh dipindai (%d lokasi)", setCookieHits)
	}
	if headerHits == 0 {
		t.Errorf("header X-Debug-Token tidak dipindai")
	}
}

// TestCredentialArtifactsDeclared: kedua artifact terdaftar.
func TestCredentialArtifactsDeclared(t *testing.T) {
	_, out, _ := credRunFixture(t, false)
	names := map[string]bool{}
	for _, a := range out.Artifacts {
		names[a.Name] = true
	}
	if !names["credentials.txt"] || !names["credentials.jsonl"] {
		t.Fatalf("artifact tidak lengkap: %+v", out.Artifacts)
	}
}

// TestCredentialFileSource: file lampiran dipindai; biner dilewati.
func TestCredentialFileSource(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.env")
	if err := os.WriteFile(path, []byte("API_KEY=Z3nB6cV1mQ8xL5pR\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ev := &collectEmitter{}
	out, err := runCredentialExposed(context.Background(), registry.Input{
		Params:  map[string]any{"sample": path},
		Workdir: dir,
	}, ev)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["findings"] == 0 {
		t.Fatalf("file .env tidak menghasilkan temuan: %+v", out.Summary)
	}

	// Biner: NUL byte → dilewati, tidak ada temuan.
	binPath := filepath.Join(dir, "blob.bin")
	if err := os.WriteFile(binPath, append([]byte{0, 1, 2, 3}, []byte("AKIAIOSFODNN7EXAMPLE")...), 0o644); err != nil {
		t.Fatal(err)
	}
	ev = &collectEmitter{}
	out, err = runCredentialExposed(context.Background(), registry.Input{
		Params:  map[string]any{"sample": binPath},
		Workdir: dir,
	}, ev)
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Summary.Counters["skipped_binary"] != 1 {
		t.Fatalf("biner tidak dilewati: %+v", out.Summary.Counters)
	}
	if out.Summary.Counters["findings"] != 0 {
		t.Fatalf("biner menghasilkan temuan: %+v", out.Summary)
	}
}

// TestCredentialMinConfidenceHigh: mode high membuang temuan medium.
func TestCredentialMinConfidenceHigh(t *testing.T) {
	// `..._TOKEN` ber-confidence medium.
	text := "REFRESH_TOKEN=Xk9mQ2vL7pR4tW1zQ8"
	all := credScanText("src", "env", []byte(text))
	if len(all) == 0 {
		t.Fatalf("temuan medium hilang")
	}
	if all[0].Confidence != "medium" {
		t.Fatalf("confidence = %q", all[0].Confidence)
	}
	if got := credAggregate(all, "high"); len(got) != 0 {
		t.Fatalf("min_confidence=high masih melaporkan medium: %+v", got)
	}
	if got := credAggregate(all, "medium"); len(got) != 1 {
		t.Fatalf("min_confidence=medium = %d temuan", len(got))
	}
}

// TestCredentialDedupeAndLocations: nilai sama di dua tempat → satu
// temuan dengan dua lokasi.
func TestCredentialDedupeAndLocations(t *testing.T) {
	raws := credScanText("a", "body", []byte("AKIAIOSFODNN7EXAMPLE"))
	raws = append(raws, credScanText("b", "header:X-Amz", []byte("AKIAIOSFODNN7EXAMPLE"))...)
	got := credAggregate(raws, "medium")
	var aws []credFinding
	for _, f := range got {
		if f.Rule == "aws_access_key_id" {
			aws = append(aws, f)
		}
	}
	if len(aws) != 1 {
		t.Fatalf("temuan AWS = %d, mau 1 (dedupe fingerprint)", len(aws))
	}
	if len(aws[0].Locations) != 2 {
		t.Fatalf("lokasi = %d, mau 2: %+v", len(aws[0].Locations), aws[0].Locations)
	}
}

// TestCredentialRequiresSource: tanpa targets dan sample → error.
func TestCredentialRequiresSource(t *testing.T) {
	_, err := runCredentialExposed(context.Background(), registry.Input{
		Params: map[string]any{}, Workdir: t.TempDir(),
	}, &collectEmitter{})
	if err == nil {
		t.Fatalf("harus error tanpa sumber")
	}
}

// TestCredentialErrorDoesNotLeakURLSecret: kegagalan koneksi tidak boleh
// membocorkan kredensial yang ada di query string.
func TestCredentialErrorDoesNotLeakURLSecret(t *testing.T) {
	const secret = "sk_live_0123456789abcdefghijklmn"
	// Server dinyalakan lalu dimatikan: koneksi gagal, dan pesan error
	// net/http memuat URL lengkap.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	target := srv.URL + "/x?api_key=" + secret
	srv.Close()

	ev := &collectEmitter{}
	if _, err := runCredentialExposed(context.Background(), registry.Input{
		Params:  map[string]any{"targets": []string{target}},
		Workdir: t.TempDir(),
	}, ev); err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(ev.rows) != 1 || ev.rows[0].State != "error" {
		t.Fatalf("mau satu row error: %+v", ev.rows)
	}
	blob := ev.rows[0].Target + "\n" + ev.rows[0].Detail
	for _, l := range ev.logs {
		blob += "\n" + l
	}
	if strings.Contains(blob, secret) {
		t.Fatalf("kredensial URL bocor lewat pesan error: %q", blob)
	}
	if !strings.Contains(ev.rows[0].Detail, "api_key=") {
		t.Fatalf("detail error harus tetap informatif: %q", ev.rows[0].Detail)
	}
}

// TestCredentialSummaryIsValidJSON: Extra row harus JSON valid.
func TestCredentialSummaryIsValidJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("token AKIAIOSFODNN7EXAMPLE\n"))
	}))
	defer srv.Close()

	ev := &collectEmitter{}
	if _, err := runCredentialExposed(context.Background(), registry.Input{
		Params:  map[string]any{"targets": []string{srv.URL}},
		Workdir: t.TempDir(),
	}, ev); err != nil {
		t.Fatal(err)
	}
	if len(ev.rows) == 0 {
		t.Fatalf("tidak ada row")
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(ev.rows[0].Extra), &v); err != nil {
		t.Fatalf("Extra bukan JSON: %v (%q)", err, ev.rows[0].Extra)
	}
}
