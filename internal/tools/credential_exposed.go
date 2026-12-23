package tools

// credential_exposed — deteksi kredensial yang TERBUKA di respons HTTP
// atau di file yang dilampirkan user (T1552.001, Unsecured Credentials).
//
// DETEKSI SAJA (DESIGN/SECURITY.md §5):
//   - Tool tidak pernah memakai, menguji, atau memvalidasi kredensial ke
//     penyedianya. Tidak ada request ke API AWS/GitHub/Stripe/dst —
//     satu-satunya koneksi adalah GET ke target yang user tentukan.
//   - Nilai kredensial DILAPORKAN APA ADANYA di findings (row, artifact,
//     summary) supaya operator bisa langsung merotasi/memakainya. Ini
//     keputusan produk yang disengaja: tool ini dipakai pada target yang
//     user tentukan sendiri, dan temuan tanpa nilai utuh tidak berguna.
//     `redact=true` mengembalikan mode samar (prefix/suffix + SHA-256)
//     untuk artifact yang akan dibagikan.
//   - Row memakai state exposed/suspected dan tool TIDAK mendeklarasikan
//     ChainStates: temuan kredensial tidak boleh dirantai otomatis ke
//     tool lain (itu akan berarti memakai kredensial).
//
// Sumber:
//   - targets (URL): satu GET per URL; body + header dipindai. Set-Cookie
//     sengaja dilewati — nilai sesi user bukan cakupan tool ini.
//   - sample (file lampiran): dipindai apa adanya. Dipakai untuk hasil
//     tool lain yang sudah menyimpan respons (LFI/SSRF/backup/config),
//     yaitu jalur "dari vulnerability" tanpa melakukan eksploitasi ulang.
//
// Dua lapis deteksi, mengikuti pustaka pola Python (provider schema):
//  1. Pola nilai yang MENANDAI DIRI SENDIRI (prefix khas: AKIA…, ghp_…,
//     sk_live_…, SG.…, AIza…, blok private key). Key-nya tidak perlu ada.
//  2. Pola berbasis NAMA KEY (env/YAML/JSON/TOML/PHP): password, api_key,
//     secret, token, AWS secret, dan SET kredensial SMTP per penyedia
//     (host/user/password harus muncul bersama). Nilai difilter dulu
//     terhadap placeholder (changeme, ${VAR}, <your-password>, dst) dan
//     entropy minimum supaya konfigurasi contoh tidak jadi temuan palsu.

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"agent1337/internal/registry"
)

// Batas keras credential_exposed.
const (
	credMaxTargets = 16
	credMaxBytes   = 2 << 20 // default body/file yang dipindai
	credMinBytes   = 64 << 10
	credMaxBytesCa = 8 << 20
	// credMaxMatchesPerRule membatasi kerja regex per rule per sumber;
	// file 2 MB berisi ribuan hex tidak boleh menghasilkan ribuan temuan.
	credMaxMatchesPerRule = 64
	credMaxFindings       = 500
	credMaxLocations      = 8
	credMaxRows           = 100
	credMaxLogLines       = 50
	credPrivateKeyWindow  = 64 << 10
)

// credPattern satu pola nilai yang menandai dirinya sendiri.
type credPattern struct {
	ID         string
	Provider   string
	Kind       string // api_key | secret_key | token | webhook | dsn | private_key | connection_string
	Severity   string // critical | high | medium
	Confidence string // high | medium
	// Group memilih submatch yang dilaporkan (0 = seluruh match). Dipakai
	// pola ber-prefiks seperti "Bearer <token>", di mana prefiksnya bukan
	// bagian dari rahasia.
	Group int
	// Validate menunjuk submatch yang harus lolos credPlausible sebelum
	// match dilaporkan (0 = tanpa validasi). Dipakai URI koneksi: yang
	// divalidasi password-nya, tapi yang dilaporkan seluruh URI karena
	// host/user juga bagian dari kredensial yang bocor.
	Validate int
	Re       *regexp.Regexp
}

// credJWTRe dipakai dua kali: pola `jwt` dan pengecualian agar token JWT
// di header Authorization tidak dilaporkan dua kali.
var credJWTRe = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)

// credPatterns: urutan tetap (determinisme). Semua regex RE2 — linear,
// tidak bisa dijadikan vector ReDoS oleh konten target.
var credPatterns = []credPattern{
	{ID: "aws_access_key_id", Provider: "AWS", Kind: "api_key", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`\b(?:AKIA|ASIA|AGPA|AIDA|AROA|AIPA|ANPA|ANVA|ASCA)[A-Z0-9]{16}\b`)},
	{ID: "github_token", Provider: "GitHub", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,255}|github_pat_[A-Za-z0-9_]{22,255})\b`)},
	{ID: "gitlab_token", Provider: "GitLab", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,255}\b`)},
	{ID: "slack_token", Provider: "Slack", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,250}\b`)},
	{ID: "slack_webhook", Provider: "Slack", Kind: "webhook", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`https://hooks\.slack\.com/services/T[A-Z0-9]{8,}/B[A-Z0-9]{8,}/[A-Za-z0-9]{20,}`)},
	{ID: "discord_webhook", Provider: "Discord", Kind: "webhook", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`https://(?:discord|discordapp)\.com/api/webhooks/\d{15,25}/[A-Za-z0-9_-]{20,}`)},
	{ID: "stripe_live_key", Provider: "Stripe", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\b(?:sk|rk)_live_[A-Za-z0-9]{16,99}\b`)},
	{ID: "stripe_test_key", Provider: "Stripe", Kind: "api_key", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`\b(?:sk|rk)_test_[A-Za-z0-9]{16,99}\b`)},
	{ID: "sendgrid_api_key", Provider: "SendGrid", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bSG\.[A-Za-z0-9_-]{16,64}\.[A-Za-z0-9_-]{16,64}\b`)},
	{ID: "mailgun_key", Provider: "Mailgun", Kind: "api_key", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`\bkey-[0-9a-f]{32}\b`)},
	{ID: "google_api_key", Provider: "Google", Kind: "api_key", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{ID: "google_oauth_client_secret", Provider: "Google", Kind: "secret_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bGOCSPX-[A-Za-z0-9_-]{28}\b`)},
	{ID: "digitalocean_token", Provider: "DigitalOcean", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\b(?:dop_v1|doo_v1|dor_v1)_[0-9a-f]{64}\b`)},
	{ID: "npm_token", Provider: "npm", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bnpm_[A-Za-z0-9]{36}\b`)},
	{ID: "pypi_token", Provider: "PyPI", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bpypi-AgEIcHlwaS5vcmc[A-Za-z0-9_-]{50,}\b`)},
	{ID: "shopify_token", Provider: "Shopify", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bshp(?:at|ca|pa|ss)_[0-9a-fA-F]{32}\b`)},
	{ID: "square_token", Provider: "Square", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bsq0(?:atp|csp)-[A-Za-z0-9_-]{22,}\b`)},
	{ID: "razorpay_key", Provider: "Razorpay", Kind: "api_key", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`\brzp_(?:live|test)_[A-Za-z0-9]{14}\b`)},
	{ID: "paddle_key", Provider: "Paddle", Kind: "api_key", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`\bpdl_(?:live|sdbx)_apikey_[A-Za-z0-9_-]{20,}\b`)},
	{ID: "telegram_bot_token", Provider: "Telegram", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\b\d{8,10}:[A-Za-z0-9_-]{35}\b`)},
	{ID: "anthropic_api_key", Provider: "Anthropic", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}\b`)},
	{ID: "openai_api_key", Provider: "OpenAI", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bsk-(?:proj-|svcacct-)?[A-Za-z0-9_-]{32,}\b`)},
	{ID: "huggingface_token", Provider: "Hugging Face", Kind: "token", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`\bhf_[A-Za-z0-9]{30,}\b`)},
	{ID: "private_key", Provider: "Generic", Kind: "private_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY(?: BLOCK)?-----`)},

	// --- Kode sumber / forge ---
	{ID: "atlassian_api_token", Provider: "Atlassian", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bATATT3xFfGF0[A-Za-z0-9_-]{20,}\b`)},
	{ID: "bitbucket_app_password", Provider: "Bitbucket", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bATBB[A-Za-z0-9]{20,}\b`)},
	{ID: "gitlab_trigger_token", Provider: "GitLab", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bglptt-[0-9a-f]{40}\b`)},
	{ID: "gitlab_runner_token", Provider: "GitLab", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bGR1348941[A-Za-z0-9_-]{20}\b`)},
	{ID: "postman_api_key", Provider: "Postman", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bPMAK-[a-f0-9]{24}-[a-f0-9]{34}\b`)},

	// --- Observability / SaaS ---
	{ID: "grafana_service_token", Provider: "Grafana", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bglsa_[A-Za-z0-9]{32}_[A-Fa-f0-9]{8}\b`)},
	{ID: "grafana_cloud_token", Provider: "Grafana", Kind: "token", Severity: "high", Confidence: "medium",
		Re: regexp.MustCompile(`\bglc_[A-Za-z0-9+/]{32,}={0,2}`)},
	{ID: "sentry_dsn", Provider: "Sentry", Kind: "dsn", Severity: "medium", Confidence: "high",
		Re: regexp.MustCompile(`\bhttps://[a-f0-9]{32}@(?:o\d+\.ingest\.(?:us\.|de\.)?sentry\.io|sentry\.io)/\d+\b`)},
	{ID: "sentry_auth_token", Provider: "Sentry", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bsntrys_[A-Za-z0-9_=-]{20,}`)},
	{ID: "newrelic_user_key", Provider: "New Relic", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bNRAK-[A-Z0-9]{27}\b`)},
	{ID: "datadog_api_key", Provider: "Datadog", Kind: "api_key", Severity: "high", Confidence: "medium",
		Group: 1,
		Re:    regexp.MustCompile(`\bdatadog[_-]?(?:api[_-]?key|app[_-]?key)[ \t]*[:=][ \t]*["']?([a-f0-9]{32,40})`)},

	// --- Feature flags / config / secrets manager ---
	{ID: "launchdarkly_token", Provider: "LaunchDarkly", Kind: "token", Severity: "high", Confidence: "medium",
		Re: regexp.MustCompile(`\b(?:sdk|api)-[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}\b`)},
	{ID: "hashicorp_vault_token", Provider: "HashiCorp Vault", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bhv[sb]\.[A-Za-z0-9_-]{20,}\b`)},
	{ID: "terraform_cloud_token", Provider: "Terraform Cloud", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\b[A-Za-z0-9]{14}\.atlasv1\.[A-Za-z0-9_-]{60,}\b`)},
	{ID: "doppler_token", Provider: "Doppler", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bdp\.pt\.[A-Za-z0-9]{40,}\b`)},
	{ID: "onepassword_service_token", Provider: "1Password", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bops_[A-Za-z0-9+/=-]{40,}`)},

	// --- Platform / hosting ---
	{ID: "netlify_token", Provider: "Netlify", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bnfp_[A-Za-z0-9]{40}\b`)},
	{ID: "flyio_token", Provider: "Fly.io", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bfo1_[A-Za-z0-9_-]{40,}\b`)},
	{ID: "render_token", Provider: "Render", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\brnd_[A-Za-z0-9]{30,}\b`)},
	{ID: "planetscale_token", Provider: "PlanetScale", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bpscale_(?:tkn|pw)_[A-Za-z0-9_-]{40,}\b`)},
	{ID: "buildkite_token", Provider: "Buildkite", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bbkua_[a-f0-9]{40}\b`)},

	// --- AI / data ---
	{ID: "groq_api_key", Provider: "Groq", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bgsk_[A-Za-z0-9]{52}\b`)},
	{ID: "replicate_token", Provider: "Replicate", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\br8_[A-Za-z0-9]{37,}\b`)},
	{ID: "perplexity_api_key", Provider: "Perplexity", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bpplx-[a-f0-9]{48}\b`)},
	{ID: "openrouter_api_key", Provider: "OpenRouter", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bsk-or-v1-[a-f0-9]{64}\b`)},
	{ID: "notion_token", Provider: "Notion", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\b(?:secret_[A-Za-z0-9]{43}|ntn_[A-Za-z0-9]{40,})\b`)},
	{ID: "linear_api_key", Provider: "Linear", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\blin_api_[A-Za-z0-9]{40}\b`)},
	{ID: "airtable_pat", Provider: "Airtable", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bpat[A-Za-z0-9]{14}\.[a-f0-9]{64}\b`)},
	{ID: "hubspot_token", Provider: "HubSpot", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bpat-(?:na1|eu1|ap1)-[a-f0-9-]{36}\b`)},
	{ID: "contentful_token", Provider: "Contentful", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bCFPAT-[A-Za-z0-9_-]{43}\b`)},

	// --- Social / messaging ---
	{ID: "slack_app_token", Provider: "Slack", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bxapp-\d-[A-Z0-9]+-\d+-[a-z0-9]+\b`)},
	{ID: "discord_bot_token", Provider: "Discord", Kind: "token", Severity: "critical", Confidence: "medium",
		Re: regexp.MustCompile(`\b[MN][A-Za-z\d]{23}\.[\w-]{6}\.[\w-]{27}\b`)},
	{ID: "facebook_access_token", Provider: "Facebook", Kind: "token", Severity: "high", Confidence: "medium",
		Re: regexp.MustCompile(`\bEAA[A-Za-z0-9]{50,}\b`)},
	{ID: "firebase_server_key", Provider: "Firebase", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bAAAA[A-Za-z0-9_-]{7}:[A-Za-z0-9_-]{140,}\b`)},

	// --- Google / cloud ---
	{ID: "google_oauth_refresh_token", Provider: "Google", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\b1//[A-Za-z0-9_-]{40,}\b`)},
	{ID: "google_oauth_access_token", Provider: "Google", Kind: "token", Severity: "high", Confidence: "high",
		Re: regexp.MustCompile(`\bya29\.[A-Za-z0-9_-]{20,}\b`)},
	{ID: "azure_storage_key", Provider: "Azure Storage", Kind: "secret_key", Severity: "critical", Confidence: "high",
		Group: 1, Validate: 1,
		Re: regexp.MustCompile(`(?i)\bAccountKey=([A-Za-z0-9+/]{86}==)`)},
	{ID: "cloudinary_url", Provider: "Cloudinary", Kind: "connection_string", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bcloudinary://\d+:[A-Za-z0-9_-]{20,}@[A-Za-z0-9_-]+`)},

	// --- Payment ---
	{ID: "braintree_access_token", Provider: "Braintree", Kind: "token", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\baccess_token\$(?:production|sandbox)\$[a-z0-9]{16}\$[a-f0-9]{32}\b`)},
	{ID: "checkout_api_key", Provider: "Checkout.com", Kind: "api_key", Severity: "critical", Confidence: "high",
		Re: regexp.MustCompile(`\bsk_sbox_[A-Za-z0-9_-]{20,}\b`)},
	{ID: "adyen_api_key", Provider: "Adyen", Kind: "api_key", Severity: "high", Confidence: "medium",
		Re: regexp.MustCompile(`\bAQE[A-Za-z0-9+/]{40,}={0,2}`)},

	// --- Token generik yang bentuknya khas ---
	{ID: "jwt", Provider: "Generic", Kind: "token", Severity: "high", Confidence: "high",
		Re: credJWTRe},
	// Prefiks `Authorization:` opsional: saat header dipindai, yang masuk
	// scanner hanya nilainya ("Bearer eyJ…"), bukan baris header utuh.
	{ID: "authorization_bearer", Provider: "Generic", Kind: "token", Severity: "high", Confidence: "high",
		Group: 1, Validate: 1,
		Re: regexp.MustCompile(`(?i)(?:Authorization["']?[ \t]*[:=][ \t]*["']?)?\bBearer[ \t]+([A-Za-z0-9._~+/=-]{16,})`)},
	{ID: "authorization_basic", Provider: "Generic", Kind: "secret_key", Severity: "critical", Confidence: "high",
		Group: 1,
		Re:    regexp.MustCompile(`(?i)(?:Authorization["']?[ \t]*[:=][ \t]*["']?)?\bBasic[ \t]+([A-Za-z0-9+/]{8,}={0,2})`)},

	// --- URI koneksi dengan password tertanam ---
	{ID: "database_connection_string", Provider: "Generic", Kind: "connection_string", Severity: "critical", Confidence: "high",
		Validate: 1,
		Re:       regexp.MustCompile(`\b(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss|amqp|amqps|mssql|sqlserver|clickhouse|neo4j|elasticsearch|couchdb|cassandra)://(?:[^\s:/@'"]{0,64}:)?([^\s/@'"]{1,128})@[^\s'"]{1,253}`)},
	{ID: "http_basic_url", Provider: "Generic", Kind: "connection_string", Severity: "high", Confidence: "high",
		Validate: 1,
		Re:       regexp.MustCompile(`\bhttps?://[^\s:/@'"]{1,64}:([^\s/@'"]{1,128})@[^\s'"]{1,253}`)},
}

// credKVRe mem-parse pasangan key=value lintas format (env/YAML/JSON/
// TOML/PHP/query string). Anchor di awal baris atau setelah pemisah
// struktur supaya `var x = y` di tengah baris tidak ikut terbaca.
var credKVRe = regexp.MustCompile(
	`(?m)(?:^|[,{;&?$\[])[ \t]*(?:export[ \t]+)?["']?([A-Za-z_][A-Za-z0-9_.-]{0,63})["']?[ \t]*(?:=>|[:=])[ \t]*` +
		`("(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|[^\s,;{}]*[^\s,;{}:])`)

// credSafeError membersihkan pesan error transport sebelum masuk row.
// Error dari net/http biasanya memuat URL lengkap — kalau URL-nya
// membawa kredensial di query, pesan mentah akan membocorkannya ke row,
// log, dan summary. Jadi URL asli diganti bentuk tersamarkan.
func credSafeError(rawURL string, err error) string {
	msg := err.Error()
	masked := credMaskURL(rawURL)
	msg = strings.ReplaceAll(msg, rawURL, masked)

	// net/http bisa mem-escape URL di dalam pesan, jadi samarkan juga
	// nilai query mentah dan bentuk ter-escape-nya.
	if u, perr := url.Parse(rawURL); perr == nil {
		msg = strings.ReplaceAll(msg, u.String(), masked)
		for _, values := range u.Query() {
			for _, v := range values {
				if len(v) < 4 {
					continue
				}
				msg = strings.ReplaceAll(msg, v, credMaskSecret(v))
				msg = strings.ReplaceAll(msg, url.QueryEscape(v), credMaskSecret(v))
			}
		}
	}
	return sanitizeDetail(msg)
}

// credBase64ishRe: bentuk AWS secret key.
var credBase64ishRe = regexp.MustCompile(`^[A-Za-z0-9/+=]{40}$`)

// credPlaceholderWords: token yang membuat nilai dianggap contoh/config,
// bukan kredensial. Dicek per-token (dipisah - _ . spasi) supaya password
// asli seperti "MyExamplePass123!" tidak ikut tertolak.
var credPlaceholderWords = map[string]bool{
	"your": true, "yours": true, "example": true, "sample": true,
	"dummy": true, "placeholder": true, "changeme": true, "change": true,
	"me": true, "password": true, "passwd": true, "secret": true,
	"token": true, "key": true, "here": true, "todo": true, "test": true,
	"demo": true, "default": true, "null": true, "none": true,
	"false": true, "true": true, "redacted": true, "empty": true,
	"unset": true, "unknown": true, "notset": true, "disabled": true,
	"enabled": true, "required": true, "optional": true, "yes": true,
	"no": true, "off": true, "on": true,
}

// credStrongPlaceholderWords menandai nilai contoh tanpa perlu seluruh
// token-nya placeholder. "your-access-token-here" bukan rahasia meski
// "access" bukan kata placeholder.
var credStrongPlaceholderWords = map[string]bool{
	"your": true, "yours": true, "here": true, "placeholder": true,
	"changeme": true, "redacted": true, "todo": true,
}

// credSensitiveParam: nama query param yang nilainya disamarkan di URL
// yang ditampilkan (selain nilai yang memang cocok pola kredensial).
var credSensitiveParam = map[string]bool{
	"key": true, "api_key": true, "apikey": true, "token": true,
	"access_token": true, "auth": true, "authorization": true,
	"password": true, "passwd": true, "pwd": true, "secret": true,
	"client_secret": true, "signature": true, "sig": true,
	"credential": true, "credentials": true, "aws_access_key_id": true,
	"session": true, "sessionid": true, "session_id": true,
}

// credSMTPProviders memetakan penyedia SMTP ke prefix env-nya. Set
// dilaporkan hanya bila user + password muncul bersama (host opsional:
// banyak config memakai default penyedia). Ini versi ringkas dari
// provider schema pustaka Python yang menjadi acuan.
var credSMTPProviders = []struct {
	Provider string
	Prefixes []string
}{
	{"SparkPost", []string{"SPARKPOST"}},
	{"SMTP2GO", []string{"SMTP2GO"}},
	{"Zimbra", []string{"ZIMBRA"}},
	{"Brevo", []string{"BREVO", "SENDINBLUE"}},
	{"Mailgun", []string{"MAILGUN"}},
	{"Mailjet", []string{"MAILJET"}},
	{"SendPulse", []string{"SENDPULSE"}},
	{"Zoho", []string{"ZOHO"}},
	{"Postmark", []string{"POSTMARK"}},
	{"Resend", []string{"RESEND"}},
	{"MailerSend", []string{"MAILERSEND"}},
	{"Elastic Email", []string{"ELASTICEMAIL", "ELASTIC_EMAIL"}},
	{"Mailtrap", []string{"MAILTRAP"}},
	{"SocketLabs", []string{"SOCKETLABS"}},
	{"Microsoft 365", []string{"MICROSOFT365", "OFFICE365"}},
	{"Gmail", []string{"GMAIL", "GOOGLE_WORKSPACE"}},
	{"Fastmail", []string{"FASTMAIL"}},
}

// credGenericSMTP: set generik MAIL_/SMTP_/EMAIL_/SENDGRID_.
var (
	credSMTPHostKeys = []string{"MAIL_HOST", "SMTP_HOST", "EMAIL_HOST", "SENDGRID_HOST"}
	credSMTPUserKeys = []string{
		"MAIL_USERNAME", "SMTP_USER", "SMTP_USERNAME", "SMTP_AUTH_USER",
		"EMAIL_HOST_USER", "EMAIL_USERNAME", "SENDGRID_USERNAME",
	}
	credSMTPPassKeys = []string{
		"MAIL_PASSWORD", "SMTP_PASSWORD", "SMTP_PASS", "SMTP_AUTH_PASS",
		"EMAIL_HOST_PASSWORD", "EMAIL_PASSWORD", "SENDGRID_PASSWORD",
	}
)

// CredentialExposed membuat tool `credential_exposed`.
func CredentialExposed() *registry.Tool {
	return &registry.Tool{
		Name:        "credential_exposed",
		Version:     "1.2.0",
		Category:    "web",
		Kind:        registry.KindScanner,
		RiskLevel:   registry.RiskMedium,
		InputKind:   registry.InputNetwork,
		MitreID:     "T1552.001",
		MitreName:   "Unsecured Credentials: Credentials In Files",
		MaxTargets:  credMaxTargets,
		Description: "Detect exposed credentials in an HTTP response or an attached file: known credential formats (AWS, GitHub/GitLab/Bitbucket, Slack/Discord/Telegram, Stripe/PayPal/Braintree/Adyen, SendGrid/Mailgun, Google/Azure/Cloudflare/Datadog/Sentry/New Relic/Grafana, OpenAI/Anthropic/Groq/OpenRouter/Hugging Face, npm/PyPI/Terraform/Vault/Doppler, JWT, HTTP Bearer/Basic, database and HTTP connection strings with embedded passwords, private-key blocks, webhooks) plus key=value secrets (passwords, API keys, tokens, AWS secret keys, SMTP/CPaaS/payment provider credential sets). Found credentials are reported in plaintext in the findings and artifacts so they can be rotated; set redact=true to mask them (prefix/suffix + SHA-256 fingerprint) for shareable output. Detection only: values are never used and never validated against the provider. One GET per URL, no crawling; Set-Cookie is skipped.",
		Params: []registry.Param{
			{Name: "targets", Type: registry.ParamURL, Required: false,
				Description: "URL(s) whose response is scanned; may reference a previous task with task:<task_id>"},
			{Name: "sample", Type: registry.ParamFile, Required: false,
				Description: "Attached file to scan (saved response, config, JS bundle), \"att:<attachment_id>\""},
			{Name: "max_bytes", Type: registry.ParamInt, Default: int64(credMaxBytes),
				Min: i64(credMinBytes), Max: i64(credMaxBytesCa),
				Description: "Bytes read per source (default 2 MiB)"},
			{Name: "timeout_ms", Type: registry.ParamInt, Default: int64(10000),
				Min: i64(1000), Max: i64(30000),
				Description: "Per-request timeout in milliseconds"},
			{Name: "include_headers", Type: registry.ParamBool, Default: true,
				Description: "Also scan response headers (Set-Cookie is always skipped)"},
			{Name: "min_confidence", Type: registry.ParamEnum, Default: "medium",
				Enum:        []string{"medium", "high"},
				Description: "high = only self-identifying token formats; medium also reports key=value context matches"},
			{Name: "redact", Type: registry.ParamBool, Default: false,
				Description: "Mask credential values (prefix/suffix + SHA-256 fingerprint) instead of reporting them in plaintext"},
		},
		Run: runCredentialExposed,
	}
}

// credRaw satu kecocokan sebelum diagregasi. Secret TIDAK PERNAH keluar
// dari file ini: hanya Masked/Fingerprint yang dipakai di output.
type credRaw struct {
	Rule         string
	Provider     string
	Kind         string
	Severity     string
	Confidence   string
	Secret       string
	Masked       string
	Fingerprint  string
	Length       int
	Detail       string
	DetailMasked string
	Source       string
	Where        string
	Offset       int
}

// credLocation lokasi satu kemunculan (sumber sudah disamarkan).
type credLocation struct {
	Source string `json:"source"`
	Where  string `json:"where"`
	Offset int    `json:"offset"`
}

// credFinding satu temuan teragregasi (semua nilai sudah disamarkan).
type credFinding struct {
	Rule         string         `json:"rule"`
	Provider     string         `json:"provider"`
	Kind         string         `json:"kind"`
	Severity     string         `json:"severity"`
	Confidence   string         `json:"confidence"`
	Value        string         `json:"value,omitempty"`
	Masked       string         `json:"masked"`
	Fingerprint  string         `json:"fingerprint"`
	Length       int            `json:"length"`
	Detail       string         `json:"detail,omitempty"`
	DetailMasked string         `json:"detail_masked,omitempty"`
	Locations    []credLocation `json:"locations"`
}

func runCredentialExposed(ctx context.Context, in registry.Input, ev registry.Emitter) (registry.Output, error) {
	urls, err := urlParams(in.Params, "targets")
	if err != nil {
		return registry.Output{}, err
	}
	samplePath := strings.TrimSpace(strParam(in.Params, "sample", ""))
	if len(urls) == 0 && samplePath == "" {
		return registry.Output{}, fmt.Errorf("tidak ada sumber: isi targets (URL) atau sample (att:<id>)")
	}
	if len(urls) > credMaxTargets {
		urls = urls[:credMaxTargets]
		ev.Log("warn", fmt.Sprintf("targets dipotong pada %d", credMaxTargets))
	}
	maxBytes := int(intParam(in.Params, "max_bytes", credMaxBytes))
	if maxBytes < credMinBytes {
		maxBytes = credMinBytes
	}
	if maxBytes > credMaxBytesCa {
		maxBytes = credMaxBytesCa
	}
	timeout := time.Duration(intParam(in.Params, "timeout_ms", 10000)) * time.Millisecond
	includeHeaders := boolParam(in.Params, "include_headers", true)
	minConf := strings.ToLower(strParam(in.Params, "min_confidence", "medium"))
	if minConf != "high" {
		minConf = "medium"
	}
	redact := boolParam(in.Params, "redact", false)

	var raws []credRaw
	var sources, errs, skippedBinary, truncated int64

	if samplePath != "" {
		content, cut, err := credReadFile(samplePath, maxBytes)
		if err != nil {
			ev.Row(registry.Row{Target: filepath.Base(samplePath), State: "error",
				Detail: sanitizeDetail("baca file: " + err.Error())})
			errs++
		} else {
			sources++
			if cut {
				truncated++
			}
			if !credLooksText(content) {
				skippedBinary++
				ev.Log("info", fmt.Sprintf("%s: bukan teks — dilewati", filepath.Base(samplePath)))
			} else {
				raws = append(raws, credScanText(filepath.Base(samplePath), "file", content)...)
			}
		}
	}

	if len(urls) > 0 {
		client := &http.Client{
			Timeout: timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return http.ErrUseLastResponse
				}
				return nil
			},
			Transport: &http.Transport{
				// Target internal sering self-signed; tool ini tidak
				// memvalidasi trust chain (preseden http_probe).
				TLSClientConfig:       &tls.Config{InsecureSkipVerify: true},
				DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
				TLSHandshakeTimeout:   timeout,
				ResponseHeaderTimeout: timeout,
			},
		}

		for i, rawURL := range urls {
			if err := ctx.Err(); err != nil {
				return registry.Output{}, fmt.Errorf("dibatalkan")
			}
			ev.Progress(int64(i), int64(len(urls)))
			raws = append(raws, credScanURL(ctx, client, rawURL, maxBytes, includeHeaders, ev,
				&sources, &errs, &skippedBinary, &truncated)...)
		}
		ev.Progress(int64(len(urls)), int64(len(urls)))
	}

	findings := credAggregate(raws, minConf)
	if len(findings) > credMaxFindings {
		findings = findings[:credMaxFindings]
		ev.Log("warn", fmt.Sprintf("temuan dipotong pada %d", credMaxFindings))
	}

	counters := map[string]int64{"sources": sources, "errors": errs}
	if skippedBinary > 0 {
		counters["skipped_binary"] = skippedBinary
	}
	if truncated > 0 {
		counters["truncated_sources"] = truncated
	}
	emitted := 0
	for _, f := range findings {
		counters["findings"]++
		counters[f.Severity]++
		detail := credDetailFor(f, redact)
		if len(f.Locations) > 0 {
			detail += fmt.Sprintf(" at %s (%s@%d)", f.Locations[0].Source,
				f.Locations[0].Where, f.Locations[0].Offset)
		}
		state := "suspected"
		if f.Confidence == "high" {
			state = "exposed"
		}
		if emitted < credMaxRows {
			ev.Row(registry.Row{
				Target: f.Locations[0].Source, State: state,
				Detail: sanitizeDetail(detail), Extra: marshalAny(credForOutput(f, redact)),
			})
			emitted++
		}
		if emitted <= credMaxLogLines && (f.Severity == "critical" || f.Severity == "high") {
			ev.Log("warn", sanitizeDetail(fmt.Sprintf("%s: %s", state, detail)))
		}
	}

	for k, v := range counters {
		ev.Counter(k, v)
	}

	refs, err := writeCredentialArtifacts(in.Workdir, findings, redact)
	if err != nil {
		return registry.Output{}, err
	}

	samples := make([]string, 0, 20)
	for _, f := range findings {
		if len(samples) >= 20 {
			break
		}
		loc := ""
		if len(f.Locations) > 0 {
			loc = " at " + f.Locations[0].Source
		}
		shown := f.Value
		if redact {
			shown = f.Masked
		}
		samples = append(samples, fmt.Sprintf("[%s] %s %s %s (%d chars)%s",
			f.Severity, f.Provider, f.Kind, shown, f.Length, loc))
	}

	notes := []string{
		"deteksi saja: kredensial TIDAK dipakai, tidak diuji, dan tidak divalidasi ke API penyedia",
		"nilai kredensial dilaporkan APA ADANYA di row/artifact/summary (redact=true untuk menyamarkannya)",
		"satu GET per URL, tanpa crawl; Set-Cookie dilewati (nilai sesi bukan cakupan)",
		"temuan = indikasi kebocoran, bukan bukti kredensial masih valid",
		"pola berbasis nama key memakai filter placeholder + entropy minimum; false positive masih mungkin pada nilai acak pendek",
	}
	if counters["findings"] == 0 {
		notes = append(notes, "tidak ada pola kredensial yang cocok pada sumber yang dipindai")
	}

	return registry.Output{
		Summary: registry.SummarySpec{
			Tool: "credential_exposed", Status: "ok",
			Counters: counters, Samples: samples, Notes: notes,
		},
		Artifacts: refs,
	}, nil
}

// credScanURL mengambil satu URL lalu memindai URL final, header, dan body.
func credScanURL(ctx context.Context, client *http.Client, rawURL string, maxBytes int,
	includeHeaders bool, ev registry.Emitter,
	sources, errs, skippedBinary, truncated *int64) []credRaw {

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		ev.Row(registry.Row{Target: credMaskURL(rawURL), State: "error",
			Detail: "URL tidak valid"})
		*errs++
		return nil
	}
	req.Header.Set("User-Agent", "Agent1337-credentialcheck/1.0")
	resp, err := client.Do(req)
	if err != nil {
		ev.Row(registry.Row{Target: credMaskURL(rawURL), State: "error",
			Detail: credSafeError(rawURL, err)})
		*errs++
		return nil
	}
	defer resp.Body.Close()
	*sources++

	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBytes)+1))
	if err != nil {
		ev.Row(registry.Row{Target: credMaskURL(rawURL), State: "error",
			Detail: credSafeError(rawURL, fmt.Errorf("baca body: %w", err))})
		*errs++
		return nil
	}
	if len(body) > maxBytes {
		body = body[:maxBytes]
		*truncated++
	}

	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	source := credMaskURL(finalURL)

	var out []credRaw
	// URL final ikut dipindai: kredensial di query string/userinfo adalah
	// kebocoran yang sama nyatanya dengan yang ada di body.
	out = append(out, credScanText(source, "url", []byte(finalURL))...)

	if includeHeaders {
		for name, values := range resp.Header {
			// Nilai sesi user bukan cakupan tool ini.
			if strings.EqualFold(name, "Set-Cookie") {
				continue
			}
			for _, v := range values {
				out = append(out, credScanText(source, "header:"+name, []byte(v))...)
			}
		}
	}

	if !credLooksText(body) {
		*skippedBinary++
		ev.Log("info", source+": body bukan teks — dilewati")
		return out
	}
	out = append(out, credScanText(source, "body", body)...)
	return out
}

// credScanText menjalankan kedua lapis deteksi atas satu potongan teks.
func credScanText(source, where string, text []byte) []credRaw {
	s := string(text)
	var out []credRaw

	// Lapis 1: pola nilai yang menandai dirinya sendiri.
	patternFingerprints := make(map[string]bool, len(out))
	for _, r := range credPatterns {
		for _, m := range r.Re.FindAllStringSubmatchIndex(s, credMaxMatchesPerRule) {
			start, end := m[0], m[1]
			if r.Group > 0 && len(m) > 2*r.Group+1 {
				start, end = m[2*r.Group], m[2*r.Group+1]
			}
			if start < 0 || end < 0 || end > len(s) {
				continue
			}
			val := s[start:end]
			if r.Validate > 0 && len(m) > 2*r.Validate+1 {
				// Bagian yang divalidasi berbeda dari yang dilaporkan pada
				// URI koneksi: password harus plausible, tapi yang dicatat
				// adalah seluruh URI (host + user + password).
				if !credPlausible(s[m[2*r.Validate]:m[2*r.Validate+1]]) {
					continue
				}
			}
			if r.ID == "openai_api_key" && credOtherAIKey(val) {
				continue // sudah ditangani pola penyedia yang lebih spesifik
			}
			if r.ID == "authorization_bearer" && credJWTRe.MatchString(val) {
				continue // pola jwt sudah melaporkan nilai yang sama
			}
			raw := credRaw{
				Rule: r.ID, Provider: r.Provider, Kind: r.Kind,
				Severity: r.Severity, Confidence: r.Confidence,
				Secret: val, Masked: credMaskSecret(val), Length: len(val),
				Source: source, Where: where, Offset: start,
			}
			if r.ID == "private_key" {
				block := credPrivateKeyBlock(s, m[0])
				if block > 0 {
					raw.Secret = s[m[0] : m[0]+block]
					raw.Length = block
					raw.Detail = fmt.Sprintf("private key block (%d bytes) found — rotate it; the body is never stored", block)
				} else {
					raw.Detail = "private key block header found (no matching END marker within the scan window)"
				}
				raw.Masked = "-----BEGIN … PRIVATE KEY-----"
			}
			if r.ID == "authorization_basic" {
				user, pass, ok := credDecodeBasic(val)
				if !ok {
					continue // bukan base64 user:password yang masuk akal
				}
				// Yang bocor adalah pasangan user:password, bukan blob
				// base64-nya — itu yang perlu dirotasi.
				raw.Secret = user + ":" + pass
				raw.Masked = user + ":" + credMaskSecret(pass)
				raw.Length = len(raw.Secret)
				raw.Detail = "HTTP Basic credentials (decoded from the Authorization header)"
			}
			raw.Fingerprint = credFingerprint(raw.Secret)
			patternFingerprints[raw.Fingerprint] = true
			out = append(out, raw)
		}
	}

	// Lapis 2: nama key + nilai.
	//
	// Nilai yang sudah dikenali pola lapis 1 tidak dilaporkan lagi lewat
	// nama key-nya (GITHUB_TOKEN=ghp_… bukan dua kebocoran). Lapis 1
	// selalu lebih spesifik: ia tahu penyedianya tanpa bantuan nama key.
	kvs := credScanKV(s, where)
	for i := range kvs {
		// aws_temporary_credentials memakai access key ID yang sama sebagai
		// nilai, tapi temuannya fakta lain (session token ikut bocor), jadi
		// tidak dibuang sebagai duplikat.
		if kvs[i].Rule != "aws_temporary_credentials" && patternFingerprints[kvs[i].Fingerprint] {
			continue
		}
		kvs[i].Source = source
		out = append(out, kvs[i])
	}
	return out
}

// credOtherAIKey: token `sk-…` milik penyedia yang punya pola sendiri,
// sehingga pola openai_api_key yang longgar tidak melaporkannya dua kali.
func credOtherAIKey(v string) bool {
	return strings.HasPrefix(v, "sk-ant-") || strings.HasPrefix(v, "sk-or-")
}

// credDecodeBasic membuka base64 `user:password` dari header Authorization.
func credDecodeBasic(v string) (string, string, bool) {
	var raw []byte
	var err error
	if raw, err = base64.StdEncoding.DecodeString(v); err != nil {
		if raw, err = base64.RawStdEncoding.DecodeString(v); err != nil {
			return "", "", false
		}
	}
	decoded := string(raw)
	i := strings.IndexByte(decoded, ':')
	if i <= 0 {
		return "", "", false
	}
	user, pass := decoded[:i], decoded[i+1:]
	if user == "" || !credPlausible(pass) {
		return "", "", false
	}
	return user, pass, true
}

// credKV satu pasangan key=value hasil parse.
type credKV struct {
	Key    string
	Value  string
	Offset int
}

// credKVSetRule: set kredensial yang hanya dilaporkan bila SEMUA grup
// Required terpenuhi (tiap grup = salah satu dari beberapa nama key).
// Ini meniru semantik "required complete set" pustaka Python: SID tanpa
// token, atau password tanpa user, bukan bukti kredensial yang bisa
// dipakai. Nilai rahasia diambil dari grup Required terakhir.
type credKVSetRule struct {
	ID       string
	Provider string
	Kind     string
	Severity string
	Required [][]string
	Optional [][]string
}

// credKVSetRules dibangun sekali saat init supaya urutan tetap.
var credKVSetRules = func() []credKVSetRule {
	var rules []credKVSetRule
	for _, p := range credSMTPProviders {
		for _, pre := range p.Prefixes {
			rules = append(rules, credKVSetRule{
				ID:       "smtp_set:" + strings.ToLower(p.Provider) + ":" + strings.ToLower(pre),
				Provider: p.Provider,
				Kind:     "smtp_credentials",
				Severity: "critical",
				Required: [][]string{
					{pre + "_USERNAME", pre + "_SMTP_USERNAME", pre + "_SMTP_LOGIN", pre + "_SMTP_USER", pre + "_USER"},
					{pre + "_PASSWORD", pre + "_SMTP_PASSWORD", pre + "_SMTP_PASS", pre + "_PASS"},
				},
				Optional: [][]string{
					{pre + "_HOST", pre + "_SMTP_HOST", pre + "_SMTP_SERVER", pre + "_SERVER"},
				},
			})
		}
	}

	rules = append(rules,
		credKVSetRule{ID: "smtp_set:generic", Provider: "Generic SMTP", Kind: "smtp_credentials",
			Severity: "critical",
			Required: [][]string{credSMTPUserKeys, credSMTPPassKeys},
			Optional: [][]string{credSMTPHostKeys}},

		// SMS / CPaaS
		credKVSetRule{ID: "set:twilio", Provider: "Twilio", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"TWILIO_ACCOUNT_SID", "TWILIO_SID"}, {"TWILIO_AUTH_TOKEN", "TWILIO_TOKEN"}}},
		credKVSetRule{ID: "set:vonage", Provider: "Vonage", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"VONAGE_API_KEY", "NEXMO_API_KEY"}, {"VONAGE_API_SECRET", "NEXMO_API_SECRET"}}},
		credKVSetRule{ID: "set:plivo", Provider: "Plivo", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"PLIVO_AUTH_ID"}, {"PLIVO_AUTH_TOKEN"}}},
		credKVSetRule{ID: "set:infobip", Provider: "Infobip", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"INFOBIP_API_KEY", "INFOBIP_TOKEN"}}},
		credKVSetRule{ID: "set:messagebird", Provider: "MessageBird", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"MESSAGEBIRD_API_KEY", "MESSAGEBIRD_ACCESS_KEY", "MESSAGEBIRD_KEY"}}},
		credKVSetRule{ID: "set:sinch", Provider: "Sinch", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"SINCH_SERVICE_PLAN_ID", "SINCH_APP_KEY", "SINCH_APPLICATION_KEY"},
				{"SINCH_API_TOKEN", "SINCH_SECRET", "SINCH_CLIENT_SECRET"}}},
		credKVSetRule{ID: "set:telesign", Provider: "Telesign", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"TELESIGN_CUSTOMER_ID", "TELESIGN_USER_ID"},
				{"TELESIGN_API_KEY", "TELESIGN_REST_API_KEY"}}},
		credKVSetRule{ID: "set:clicksend", Provider: "ClickSend", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"CLICKSEND_USERNAME"}, {"CLICKSEND_API_KEY"}}},
		credKVSetRule{ID: "set:bandwidth", Provider: "Bandwidth", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"BANDWIDTH_USERNAME", "BANDWIDTH_ACCOUNT_ID"},
				{"BANDWIDTH_PASSWORD", "BANDWIDTH_TOKEN"}}},
		credKVSetRule{ID: "set:clickatell", Provider: "Clickatell", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"CLICKATELL_API_KEY", "CLICKATELL_TOKEN"}}},

		// Payment / commerce
		credKVSetRule{ID: "set:paypal", Provider: "PayPal", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"PAYPAL_CLIENT_ID"}, {"PAYPAL_CLIENT_SECRET", "PAYPAL_SECRET"}}},
		credKVSetRule{ID: "set:braintree", Provider: "Braintree", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"BRAINTREE_MERCHANT_ID"}, {"BRAINTREE_PUBLIC_KEY"}, {"BRAINTREE_PRIVATE_KEY"}}},
		credKVSetRule{ID: "set:lemonsqueezy", Provider: "Lemon Squeezy", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"LEMONSQUEEZY_API_KEY", "LEMON_SQUEEZY_API_KEY"}}},
		credKVSetRule{ID: "set:adyen", Provider: "Adyen", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"ADYEN_API_KEY"}}},
		credKVSetRule{ID: "set:checkout", Provider: "Checkout.com", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"CHECKOUT_API_KEY", "CKO_API_KEY"}}},
		credKVSetRule{ID: "set:authorizenet", Provider: "Authorize.Net", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"AUTHORIZENET_API_LOGIN_ID", "AUTHORIZE_NET_API_LOGIN_ID"},
				{"AUTHORIZENET_TRANSACTION_KEY", "AUTHORIZE_NET_TRANSACTION_KEY"}}},
		credKVSetRule{ID: "set:twocheckout", Provider: "2Checkout", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"TWOCHECKOUT_SELLER_ID", "TWOCHEKOUT_SELLER_ID"},
				{"TWOCHECKOUT_SECRET_KEY", "TWOCHECKOUT_SECRET_WORD"}}},
		credKVSetRule{ID: "set:payu", Provider: "PayU", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"PAYU_MERCHANT_KEY", "PAYU_MERCHANT_POS_ID"}, {"PAYU_MERCHANT_SALT", "PAYU_SALT"}}},

		// Email API (nilai SendGrid juga menandai diri sendiri lewat pola SG.)
		credKVSetRule{ID: "set:sendgrid", Provider: "SendGrid", Kind: "api_key", Severity: "critical",
			Required: [][]string{{"SENDGRID_API_KEY"}}},
		credKVSetRule{ID: "set:mailgun", Provider: "Mailgun", Kind: "api_key", Severity: "high",
			Required: [][]string{{"MAILGUN_API_KEY", "MAILGUN_KEY"}},
			Optional: [][]string{{"MAILGUN_DOMAIN"}}},

		// VCS / CI. Nilai ber-prefiks khas sudah ditangkap pola nilai;
		// aturan ini menangkap token format lama/self-hosted yang hanya
		// bisa dikenali dari nama key-nya.
		credKVSetRule{ID: "set:github", Provider: "GitHub", Kind: "token", Severity: "critical",
			Required: [][]string{{"GITHUB_TOKEN", "GH_TOKEN", "GITHUB_ACCESS_TOKEN", "GITHUB_API_TOKEN"}}},
		credKVSetRule{ID: "set:gitlab", Provider: "GitLab", Kind: "token", Severity: "critical",
			Required: [][]string{{"GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "CI_JOB_TOKEN"}}},
		credKVSetRule{ID: "set:bitbucket", Provider: "Bitbucket", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"BITBUCKET_USERNAME", "BITBUCKET_USER"},
				{"BITBUCKET_APP_PASSWORD", "BITBUCKET_PASSWORD"}}},
		credKVSetRule{ID: "set:buildkite", Provider: "Buildkite", Kind: "token", Severity: "critical",
			Required: [][]string{{"BUILDKITE_API_TOKEN", "BUILDKITE_AGENT_TOKEN"}}},
		credKVSetRule{ID: "set:circleci", Provider: "CircleCI", Kind: "token", Severity: "critical",
			Required: [][]string{{"CIRCLECI_TOKEN", "CIRCLECI_API_TOKEN"}}},
		credKVSetRule{ID: "set:terraform", Provider: "Terraform Cloud", Kind: "token", Severity: "critical",
			Required: [][]string{{"TF_API_TOKEN", "TERRAFORM_TOKEN", "TFE_TOKEN"}}},

		// Cloud / infra
		credKVSetRule{ID: "set:azure_client", Provider: "Azure AD", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"AZURE_CLIENT_ID", "AZURE_AD_CLIENT_ID", "ARM_CLIENT_ID"},
				{"AZURE_CLIENT_SECRET", "AZURE_AD_CLIENT_SECRET", "ARM_CLIENT_SECRET"}},
			Optional: [][]string{{"AZURE_TENANT_ID", "AZURE_AD_TENANT_ID", "ARM_TENANT_ID"}}},
		credKVSetRule{ID: "set:cloudflare", Provider: "Cloudflare", Kind: "api_key", Severity: "critical",
			Required: [][]string{{"CLOUDFLARE_API_TOKEN", "CF_API_TOKEN", "CLOUDFLARE_API_KEY", "CF_API_KEY"}}},
		credKVSetRule{ID: "set:datadog", Provider: "Datadog", Kind: "api_credentials", Severity: "critical",
			Required: [][]string{{"DD_API_KEY", "DATADOG_API_KEY"},
				{"DD_APP_KEY", "DATADOG_APP_KEY", "DD_APPLICATION_KEY"}}},
		credKVSetRule{ID: "set:digitalocean", Provider: "DigitalOcean", Kind: "token", Severity: "critical",
			Required: [][]string{{"DIGITALOCEAN_ACCESS_TOKEN", "DIGITALOCEAN_TOKEN", "DO_API_TOKEN"}}},
		credKVSetRule{ID: "set:heroku", Provider: "Heroku", Kind: "api_key", Severity: "critical",
			Required: [][]string{{"HEROKU_API_KEY"}}},
		credKVSetRule{ID: "set:vercel", Provider: "Vercel", Kind: "token", Severity: "critical",
			Required: [][]string{{"VERCEL_TOKEN", "ZEIT_TOKEN"}}},
		credKVSetRule{ID: "set:netlify", Provider: "Netlify", Kind: "token", Severity: "critical",
			Required: [][]string{{"NETLIFY_AUTH_TOKEN"}}},
		credKVSetRule{ID: "set:vault", Provider: "HashiCorp Vault", Kind: "token", Severity: "critical",
			Required: [][]string{{"VAULT_TOKEN"}}},
		credKVSetRule{ID: "set:doppler", Provider: "Doppler", Kind: "token", Severity: "critical",
			Required: [][]string{{"DOPPLER_TOKEN"}}},

		// AI provider: nama key eksplisit untuk token yang tidak
		// ber-prefiks khas (mis. kunci dari dashboard lama).
		credKVSetRule{ID: "set:openai", Provider: "[OI]", Kind: "api_key", Severity: "critical",
			Required: [][]string{{"OPENAI_API_KEY", "OPENAI_KEY", "AZURE_OPENAI_API_KEY"}}},
		credKVSetRule{ID: "set:anthropic", Provider: "Anthropic", Kind: "api_key", Severity: "critical",
			Required: [][]string{{"ANTHROPIC_API_KEY"}}},
		credKVSetRule{ID: "set:huggingface", Provider: "Hugging Face", Kind: "token", Severity: "critical",
			Required: [][]string{{"HF_TOKEN", "HUGGING_FACE_HUB_TOKEN", "HUGGINGFACE_TOKEN"}}},

		// Commerce / SaaS
		credKVSetRule{ID: "set:stripe", Provider: "Stripe", Kind: "secret_key", Severity: "critical",
			Required: [][]string{{"STRIPE_SECRET_KEY", "STRIPE_API_KEY", "STRIPE_SK"}}},
		credKVSetRule{ID: "set:slack", Provider: "Slack", Kind: "token", Severity: "critical",
			Required: [][]string{{"SLACK_BOT_TOKEN", "SLACK_TOKEN", "SLACK_USER_TOKEN"}}},
		credKVSetRule{ID: "set:discord", Provider: "Discord", Kind: "token", Severity: "critical",
			Required: [][]string{{"DISCORD_BOT_TOKEN", "DISCORD_TOKEN"}}},
		credKVSetRule{ID: "set:telegram", Provider: "Telegram", Kind: "token", Severity: "critical",
			Required: [][]string{{"TELEGRAM_BOT_TOKEN", "TELEGRAM_TOKEN"}}},
		credKVSetRule{ID: "set:shopify", Provider: "Shopify", Kind: "token", Severity: "critical",
			Required: [][]string{{"SHOPIFY_ACCESS_TOKEN", "SHOPIFY_ADMIN_API_TOKEN"}}},
		credKVSetRule{ID: "set:algolia", Provider: "Algolia", Kind: "api_key", Severity: "critical",
			Required: [][]string{{"ALGOLIA_ADMIN_KEY", "ALGOLIA_ADMIN_API_KEY"}}},
		credKVSetRule{ID: "set:npm", Provider: "npm", Kind: "token", Severity: "critical",
			Required: [][]string{{"NPM_TOKEN", "NPM_AUTH_TOKEN"}}},
		credKVSetRule{ID: "set:pypi", Provider: "PyPI", Kind: "token", Severity: "critical",
			Required: [][]string{{"PYPI_TOKEN", "TWINE_PASSWORD", "TWINE_PASSWORD_PYPI"}}},
		credKVSetRule{ID: "set:notion", Provider: "Notion", Kind: "token", Severity: "critical",
			Required: [][]string{{"NOTION_TOKEN", "NOTION_API_KEY"}}},
		credKVSetRule{ID: "set:linear", Provider: "Linear", Kind: "api_key", Severity: "critical",
			Required: [][]string{{"LINEAR_API_KEY"}}},
		credKVSetRule{ID: "set:airtable", Provider: "Airtable", Kind: "token", Severity: "critical",
			Required: [][]string{{"AIRTABLE_API_KEY", "AIRTABLE_PAT"}}},
	)
	return rules
}()

// credScanKV mendeteksi secret berbasis nama key, termasuk set kredensial
// penyedia yang butuh beberapa key sekaligus.
func credScanKV(s, where string) []credRaw {
	kvs := credParseKV(s)
	if len(kvs) == 0 {
		return nil
	}

	// Normalisasi: key uppercase → kemunculan pertama (deterministik).
	first := make(map[string]credKV, len(kvs))
	for _, kv := range kvs {
		k := strings.ToUpper(kv.Key)
		if _, ok := first[k]; !ok {
			first[k] = kv
		}
	}

	var out []credRaw
	consumed := make(map[string]bool)

	// Set kredensial penyedia (semua grup Required wajib terpenuhi).
	for _, rule := range credKVSetRules {
		raw, keys, ok := credMatchSetRule(rule, first, where)
		if !ok {
			continue
		}
		out = append(out, raw)
		for _, k := range keys {
			consumed[k] = true
		}
	}

	// AWS secret key: hanya bermakna bila nama key-nya eksplisit.
	for _, k := range []string{"AWS_SECRET_ACCESS_KEY", "AWS_SECRET_KEY"} {
		if consumed[k] {
			continue
		}
		kv, ok := first[k]
		if !ok {
			continue
		}
		v := credCleanValue(kv.Value)
		if credBase64ishRe.MatchString(v) {
			out = append(out, credKVFinding("aws_secret_access_key", "AWS", "secret_key",
				"critical", "high", v, "key "+k, where, kv.Offset))
			consumed[k] = true
		}
	}

	// AWS temporary credential set (ASIA + session token). Kunci akses
	// sendiri sudah ditangkap pola nilai; di sini yang dilaporkan adalah
	// fakta bahwa set sementara itu lengkap.
	if ak, ok := first["AWS_ACCESS_KEY_ID"]; ok && strings.HasPrefix(credCleanValue(ak.Value), "ASIA") {
		if st, ok := first["AWS_SESSION_TOKEN"]; ok && credPlausible(credCleanValue(st.Value)) {
			v := credCleanValue(ak.Value)
			out = append(out, credKVFinding("aws_temporary_credentials", "AWS", "token",
				"critical", "high", v,
				"ASIA access key + session token (secret key and session token are not stored; mask is the access key ID)",
				where, ak.Offset))
			consumed["AWS_ACCESS_KEY_ID"] = true
			consumed["AWS_SESSION_TOKEN"] = true
		}
	}

	// Key generik: password/api_key/secret/token.
	for k, kv := range first {
		if consumed[k] {
			continue
		}
		kind, severity, ok := credKeyKind(k)
		if !ok {
			continue
		}
		v := credCleanValue(kv.Value)
		if !credPlausible(v) {
			continue
		}
		conf := "medium"
		if kind == "password" && credHighEntropy(v) {
			conf = "high"
		}
		out = append(out, credKVFinding("key:"+strings.ToLower(k), "Generic", kind,
			severity, conf, v, "key "+k, where, kv.Offset))
	}

	return out
}

// credMatchSetRule mencocokkan satu set kredensial penyedia.
func credMatchSetRule(rule credKVSetRule, first map[string]credKV, where string) (credRaw, []string, bool) {
	keys := make([]string, 0, len(rule.Required)+len(rule.Optional))
	vals := make([]credKV, 0, len(rule.Required))

	for _, group := range rule.Required {
		kv, key, ok := credFindKey(first, group)
		if !ok {
			return credRaw{}, nil, false
		}
		// Satu nilai placeholder membatalkan seluruh set: config contoh
		// biasanya mengisi semua slot dengan placeholder.
		if !credPlausible(credCleanValue(kv.Value)) {
			return credRaw{}, nil, false
		}
		keys = append(keys, key)
		vals = append(vals, kv)
	}

	var extrasPlain, extrasMasked []string
	for _, group := range rule.Optional {
		kv, key, ok := credFindKey(first, group)
		if !ok {
			continue
		}
		keys = append(keys, key)
		v := credCleanValue(kv.Value)
		extrasPlain = append(extrasPlain, key+"="+credShowValue(key, v, false))
		extrasMasked = append(extrasMasked, key+"="+credShowValue(key, v, true))
	}

	// Nilai rahasia = grup Required terakhir.
	secretKV := vals[len(vals)-1]
	secret := credCleanValue(secretKV.Value)

	var identPlain, identMasked []string
	for i, kv := range vals[:len(vals)-1] {
		v := credCleanValue(kv.Value)
		identPlain = append(identPlain, keys[i]+"="+credShowValue(keys[i], v, false))
		identMasked = append(identMasked, keys[i]+"="+credShowValue(keys[i], v, true))
	}

	head := fmt.Sprintf("%s credentials: keys %s", rule.Provider, strings.Join(keys, ", "))
	plain := head
	if len(identPlain) > 0 {
		plain += "; " + strings.Join(identPlain, ", ")
	}
	if len(extrasPlain) > 0 {
		plain += "; " + strings.Join(extrasPlain, ", ")
	}
	// Nilai rahasia (grup Required terakhir) ikut di detail plaintext:
	// satu baris temuan sudah cukup untuk merotasi kredensial.
	plain += "; value " + secret
	masked := head
	if len(identMasked) > 0 {
		masked += "; " + strings.Join(identMasked, ", ")
	}
	if len(extrasMasked) > 0 {
		masked += "; " + strings.Join(extrasMasked, ", ")
	}

	raw := credKVFinding(rule.ID, rule.Provider, rule.Kind, rule.Severity, "high",
		secret, plain, where, secretKV.Offset)
	raw.DetailMasked = masked
	return raw, keys, true
}

// credFindKey mengembalikan kemunculan pertama dari salah satu nama key.
func credFindKey(first map[string]credKV, names []string) (credKV, string, bool) {
	for _, n := range names {
		if kv, ok := first[n]; ok {
			return kv, n, true
		}
	}
	return credKV{}, "", false
}

// credShowValue menampilkan nilai pendamping set. Host/domain/region
// bukan rahasia; identitas (user/email) disamarkan sebagian; sisanya
// (SID, public key, merchant id) disamarkan penuh seperti secret.
func credShowValue(key, value string, redact bool) string {
	if !redact {
		return value
	}
	k := strings.ToUpper(key)
	switch {
	case strings.Contains(k, "HOST"), strings.Contains(k, "SERVER"),
		strings.Contains(k, "DOMAIN"), strings.Contains(k, "URL"),
		strings.Contains(k, "REGION"):
		return value
	case strings.Contains(k, "EMAIL"), strings.Contains(k, "USER"),
		strings.Contains(k, "LOGIN"):
		return credMaskEmail(value)
	default:
		return credMaskSecret(value)
	}
}

// credKVFinding membangun credRaw dari nilai KV yang sudah divalidasi.
func credKVFinding(rule, provider, kind, severity, confidence, secret, detail, where string, offset int) credRaw {
	return credRaw{
		Rule: rule, Provider: provider, Kind: kind,
		Severity: severity, Confidence: confidence,
		Secret: secret, Masked: credMaskSecret(secret), Length: len(secret),
		Detail: detail, Where: where, Offset: offset,
		Fingerprint: credFingerprint(secret),
	}
}

// credParseKV mengambil pasangan key=value dari teks lintas format.
func credParseKV(s string) []credKV {
	matches := credKVRe.FindAllStringSubmatchIndex(s, credMaxMatchesPerRule*4)
	out := make([]credKV, 0, len(matches))
	for _, m := range matches {
		if len(m) < 6 || m[2] < 0 || m[4] < 0 {
			continue
		}
		key := s[m[2]:m[3]]
		value := s[m[4]:m[5]]
		out = append(out, credKV{Key: key, Value: value, Offset: m[4]})
	}
	return out
}

// credCleanValue membersihkan nilai mentah hasil parse KV: kutip,
// terminator statement, dan komentar akhir baris.
func credCleanValue(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	// String berkutip penuh.
	if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
		if v[0] == '"' {
			if unq, err := strconv.Unquote(v); err == nil {
				return unq
			}
		}
		return v[1 : len(v)-1]
	}
	// Kutip pembuka tanpa penutup (nilai terpotong di tengah baris).
	if v[0] == '"' || v[0] == '\'' {
		if j := strings.IndexByte(v[1:], v[0]); j >= 0 {
			return v[1 : 1+j]
		}
		return v[1:]
	}
	v = strings.TrimRight(v, ";,")
	if i := strings.Index(v, " #"); i >= 0 {
		v = v[:i]
	}
	if i := strings.Index(v, " //"); i >= 0 {
		v = v[:i]
	}
	return strings.TrimSpace(v)
}

// credKeyKind mengklasifikasi nama key generik. Suffix `_TOKEN` sengaja
// ber-confidence medium: banyak token memang rahasia, tapi sebagian hanya
// penanda pagination/CSRF.
func credKeyKind(key string) (kind, severity string, ok bool) {
	k := strings.ToUpper(key)
	switch k {
	case "PASSWORD", "PASSWD", "PWD", "DB_PASSWORD", "DB_PASS", "DATABASE_PASSWORD",
		"MYSQL_PASSWORD", "MYSQL_ROOT_PASSWORD", "POSTGRES_PASSWORD",
		"POSTGRESQL_PASSWORD", "REDIS_PASSWORD", "MONGO_PASSWORD",
		"MONGODB_PASSWORD", "RABBITMQ_PASSWORD":
		return "password", "high", true
	case "API_KEY", "APIKEY", "API_SECRET", "API_SECRET_KEY":
		return "api_key", "high", true
	case "SECRET", "SECRET_KEY", "CLIENT_SECRET", "JWT_SECRET", "SESSION_SECRET",
		"ENCRYPTION_KEY", "APP_KEY", "MASTER_KEY", "SIGNING_KEY":
		return "secret_key", "high", true
	case "TOKEN", "AUTH_TOKEN", "ACCESS_TOKEN", "BEARER_TOKEN", "REFRESH_TOKEN":
		return "token", "high", true
	}
	switch {
	case strings.HasSuffix(k, "_PASSWORD"), strings.HasSuffix(k, "_PASSWD"),
		strings.HasSuffix(k, "_PWD"):
		return "password", "high", true
	case strings.HasSuffix(k, "_API_KEY"), strings.HasSuffix(k, "_APIKEY"),
		strings.HasSuffix(k, "_API_SECRET"):
		return "api_key", "high", true
	case strings.HasSuffix(k, "_CLIENT_SECRET"), strings.HasSuffix(k, "_SECRET_KEY"),
		strings.HasSuffix(k, "_ENCRYPTION_KEY"), strings.HasSuffix(k, "_SIGNING_KEY"):
		return "secret_key", "high", true
	case strings.HasSuffix(k, "_AUTH_TOKEN"), strings.HasSuffix(k, "_ACCESS_TOKEN"),
		strings.HasSuffix(k, "_REFRESH_TOKEN"):
		return "token", "high", true
	case strings.HasSuffix(k, "_TOKEN"):
		return "token", "medium", true
	}
	return "", "", false
}

// credPlausible menolak placeholder dan nilai ber-entropy rendah.
func credPlausible(v string) bool {
	if len(v) < 8 || len(v) > 512 {
		return false
	}
	l := strings.ToLower(v)
	for _, bad := range []string{"${", "{{", "<", ">", "%s", "xxxx", "****", "..."} {
		if strings.Contains(l, bad) {
			return false
		}
	}
	tokens := strings.FieldsFunc(l, func(r rune) bool {
		return r == '-' || r == '_' || r == '.' || r == ' ' || r == '/'
	})
	if len(tokens) == 0 {
		return false
	}
	allPlaceholder := true
	for _, t := range tokens {
		if credStrongPlaceholderWords[t] {
			return false
		}
		if !credPlaceholderWords[t] {
			allPlaceholder = false
		}
	}
	if allPlaceholder {
		return false
	}
	return credEntropy(v) >= 2.5
}

// credHighEntropy: ambang lebih tinggi untuk menaikkan confidence.
func credHighEntropy(v string) bool { return credEntropy(v) >= 3.0 }

// credEntropy Shannon (bit per byte).
func credEntropy(s string) float64 {
	if s == "" {
		return 0
	}
	var freq [256]int
	for i := 0; i < len(s); i++ {
		freq[s[i]]++
	}
	n := float64(len(s))
	var e float64
	for _, c := range freq {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		e -= p * math.Log2(p)
	}
	return e
}

// credMaskSecret menyamarkan nilai. Panjang ≤ 4 → semua bintang; ≤ 12 →
// hanya karakter pertama/terakhir; lebih panjang → 4 depan + 4 belakang.
func credMaskSecret(s string) string {
	n := len(s)
	switch {
	case n == 0:
		return ""
	case n <= 4:
		return strings.Repeat("*", n)
	case n <= 12:
		return s[:1] + strings.Repeat("*", n-2) + s[n-1:]
	default:
		return s[:4] + "…" + s[n-4:]
	}
}

// credMaskEmail menyamarkan alamat email tetapi mempertahankan domain,
// supaya pemilik akun bisa dikenali tanpa memuat identitas penuh.
func credMaskEmail(s string) string {
	at := strings.LastIndexByte(s, '@')
	if at <= 0 || at == len(s)-1 {
		return credMaskSecret(s)
	}
	local, domain := s[:at], s[at+1:]
	if len(local) <= 1 {
		return "*@" + domain
	}
	return local[:1] + "***@" + domain
}

// credFingerprint SHA-256 (16 hex pertama) untuk korelasi antar-temuan
// tanpa menyimpan nilai.
func credFingerprint(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return "sha256:" + hex.EncodeToString(sum[:8])
}

// credPrivateKeyBlock mengukur panjang blok private key dari posisi
// marker sampai baris END, dibatasi jendela tetap.
func credPrivateKeyBlock(s string, start int) int {
	end := start + credPrivateKeyWindow
	if end > len(s) {
		end = len(s)
	}
	idx := strings.Index(s[start:end], "-----END ")
	if idx < 0 {
		return 0
	}
	lineEnd := strings.IndexByte(s[start+idx:end], '\n')
	if lineEnd < 0 {
		return end - start
	}
	return idx + lineEnd + 1
}

// credMaskURL menyamarkan userinfo dan query param sensitif pada URL yang
// ditampilkan. Nilai yang bentuknya cocok pola kredensial juga disamarkan
// meskipun nama param-nya tidak dikenal.
func credMaskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return credMaskFallback(raw)
	}
	user := ""
	if u.User != nil {
		user = u.User.Username() + ":***@"
		u.User = nil
	}
	q := u.Query()
	for k := range q {
		sensitive := credSensitiveParam[strings.ToLower(k)]
		for i := range q[k] {
			if sensitive || credLooksSecretValue(q[k][i]) {
				q[k][i] = credMaskSecret(q[k][i])
			}
		}
	}
	u.RawQuery = q.Encode()
	out := u.Scheme + "://" + user + u.Host + u.EscapedPath()
	if u.RawQuery != "" {
		out += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		out += "#" + u.Fragment
	}
	return out
}

// credMaskFallback dipakai bila URL tidak bisa di-parse: samarkan
// pola `key=value` yang sensitif secara tekstual.
func credMaskFallback(raw string) string {
	out := raw
	for _, name := range []string{"key", "api_key", "apikey", "token", "secret", "password", "sig", "signature"} {
		re := regexp.MustCompile(`(?i)([?&;]` + regexp.QuoteMeta(name) + `=)([^&\s#]+)`)
		out = re.ReplaceAllStringFunc(out, func(m string) string {
			sub := re.FindStringSubmatch(m)
			if len(sub) != 3 {
				return m
			}
			return sub[1] + credMaskSecret(sub[2])
		})
	}
	return out
}

// credLooksSecretValue: apakah nilai tunggal cocok pola kredensial.
func credLooksSecretValue(v string) bool {
	for _, r := range credPatterns {
		if r.Re.MatchString(v) {
			return true
		}
	}
	return false
}

// credLooksText menolak body biner (NUL atau terlalu banyak byte kontrol)
// supaya pemindaian tidak menghasilkan false positive dari data acak.
func credLooksText(b []byte) bool {
	n := len(b)
	if n > 8192 {
		n = 8192
	}
	if n == 0 {
		return true
	}
	bad := 0
	for _, c := range b[:n] {
		if c == 0 {
			return false
		}
		if c < 0x09 || (c > 0x0d && c < 0x20) {
			bad++
		}
	}
	return bad*100/n < 5
}

// credReadFile membaca file sampai max byte; cut=true bila dipotong.
func credReadFile(path string, max int) ([]byte, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(max)+1))
	if err != nil {
		return nil, false, err
	}
	if len(b) > max {
		return b[:max], true, nil
	}
	return b, false, nil
}

// credAggregate menggabungkan kemunculan dengan rule+fingerprint yang
// sama, membuang confidence di bawah ambang, lalu mengurutkan stabil.
func credAggregate(raws []credRaw, minConf string) []credFinding {
	idx := make(map[string]int, len(raws))
	var out []credFinding
	for _, r := range raws {
		if minConf == "high" && r.Confidence != "high" {
			continue
		}
		key := r.Rule + "|" + r.Fingerprint
		if i, ok := idx[key]; ok {
			f := &out[i]
			loc := credLocation{Source: r.Source, Where: r.Where, Offset: r.Offset}
			if len(f.Locations) < credMaxLocations && !credHasLocation(f.Locations, loc) {
				f.Locations = append(f.Locations, loc)
			}
			continue
		}
		idx[key] = len(out)
		out = append(out, credFinding{
			Rule: r.Rule, Provider: r.Provider, Kind: r.Kind,
			Severity: r.Severity, Confidence: r.Confidence,
			Value: r.Secret, Masked: r.Masked,
			Fingerprint: r.Fingerprint, Length: r.Length,
			Detail: r.Detail, DetailMasked: r.DetailMasked,
			Locations: []credLocation{{
				Source: r.Source, Where: r.Where, Offset: r.Offset,
			}},
		})
	}

	rank := map[string]int{"critical": 0, "high": 1, "medium": 2}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank[a.Severity] != rank[b.Severity] {
			return rank[a.Severity] < rank[b.Severity]
		}
		if a.Provider != b.Provider {
			return a.Provider < b.Provider
		}
		if a.Rule != b.Rule {
			return a.Rule < b.Rule
		}
		return a.Fingerprint < b.Fingerprint
	})
	return out
}

// credDetailFor mengembalikan detail temuan sesuai mode keluaran.
// Detail plaintext memuat nilai kredensial; versi masked menggantinya
// dengan mask (host/domain tetap ditampilkan karena bukan rahasia).
func credDetailFor(f credFinding, redact bool) string {
	if redact {
		if f.DetailMasked != "" {
			return f.DetailMasked
		}
		return fmt.Sprintf("%s %s exposed (mask %s, %d chars, %s)",
			f.Provider, f.Kind, f.Masked, f.Length, f.Fingerprint)
	}
	if f.Detail != "" {
		// Detail set menyebut key dan identitas; nilai rahasianya
		// sendiri ditambahkan supaya satu baris sudah cukup untuk
		// merotasi kredensial.
		if !strings.Contains(f.Detail, f.Value) {
			return f.Detail + "; value " + f.Value
		}
		return f.Detail
	}
	return fmt.Sprintf("%s %s exposed (value %s, %d chars, %s)",
		f.Provider, f.Kind, f.Value, f.Length, f.Fingerprint)
}

// credForOutput menyiapkan salinan temuan untuk row/artifact: mode
// plaintext tidak membawa field mask/fingerprint yang sudah tidak
// relevan, mode redact membuang nilai mentah sepenuhnya.
func credForOutput(f credFinding, redact bool) credFinding {
	if redact {
		f.Value = ""
		f.Detail = ""
		return f
	}
	return f
}

// credHasLocation: dedupe lokasi identik.
func credHasLocation(locs []credLocation, want credLocation) bool {
	for _, l := range locs {
		if l == want {
			return true
		}
	}
	return false
}

// writeCredentialArtifacts menulis credentials.jsonl + credentials.txt.
// Keduanya hanya memuat nilai yang sudah disamarkan.
func writeCredentialArtifacts(workdir string, findings []credFinding, redact bool) ([]registry.ArtifactRef, error) {
	var txt strings.Builder
	rows := make([]credFinding, 0, len(findings))
	for _, f := range findings {
		f = credForOutput(f, redact)
		rows = append(rows, f)
		loc := ""
		if len(f.Locations) > 0 {
			loc = fmt.Sprintf("%s (%s@%d)", f.Locations[0].Source,
				f.Locations[0].Where, f.Locations[0].Offset)
		}
		shown := f.Value
		label := "value"
		if redact {
			shown = f.Masked
			label = "mask"
		}
		fmt.Fprintf(&txt, "[%s/%s] %s %s %s=%s len=%d fp=%s at %s",
			f.Severity, f.Confidence, f.Provider, f.Kind, label, shown, f.Length, f.Fingerprint, loc)
		detail := f.Detail
		if redact {
			detail = f.DetailMasked
		}
		if detail != "" {
			fmt.Fprintf(&txt, " — %s", detail)
		}
		txt.WriteString("\n")
	}
	txtPath := filepath.Join(workdir, "credentials.txt")
	if err := os.WriteFile(txtPath, []byte(txt.String()), 0o644); err != nil {
		return nil, err
	}
	jsonlPath := filepath.Join(workdir, "credentials.jsonl")
	if err := writeJSONL(jsonlPath, rows); err != nil {
		return nil, err
	}
	infoTxt, _ := os.Stat(txtPath)
	infoJSON, _ := os.Stat(jsonlPath)
	return []registry.ArtifactRef{
		{Name: "credentials.txt", Kind: "text", Entries: int64(len(findings)), SizeBytes: fileSize(infoTxt)},
		{Name: "credentials.jsonl", Kind: "jsonl", Entries: int64(len(findings)), SizeBytes: fileSize(infoJSON)},
	}, nil
}
