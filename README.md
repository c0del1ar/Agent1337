# Agent1337

Aplikasi desktop red teaming jaringan internal berbasis chat: LLM memilih tool
dan mengumpulkan parameter, eksekusi dilakukan tool Go deterministik yang
ter-bundling. Desain sistem yang hidup — arsitektur, panduan menambah
tool, invarian keamanan — ada di [DESIGN/](DESIGN/README.md).

**Status:** seluruh fase build plan sudah terimplementasi (fondasi →
toolkit 4 domain, shell + multi-agent, mode otonomi, MCP, playbooks,
multi-workspace, IPv6 penuh); backlog lanjutan ada di
[DESIGN/NEXT-MILESTONE.md](DESIGN/NEXT-MILESTONE.md).

## Prasyarat

- Go 1.25+, Node 22+
- [Wails v2 CLI](https://wails.io/docs/gettingstarted/installation): `go install github.com/wailsapp/wails/v2/cmd/wails@latest`
- Linux: `libgtk-3-dev` + `libwebkit2gtk-4.1-dev` (tag `webkit2_41` sudah di `wails.json`)

## Development

```bash
wails dev            # hot reload; UI juga bisa dibuka di browser dev server
go test -race ./...  # unit test backend
```

Workspace lokal (DB, artifact, audit) default `~/Agent1337` — override dengan
env `AGENT1337_WORKSPACE`. Debug log: `AGENT1337_DEBUG=1`.

## Build

**Dev/normal build** (tanpa obfuscasi):

```bash
wails build
```

**Release build** — obfuscasi [garble](https://github.com/burrowers/garble)
(`-literals -tiny`) dengan seed acak per build yang **tercatat** di
`build/bin/agent1337.seed`; seed sama + source sama = binary byte-identik
(reproducible). Pasang garble dulu: `go install mvdan.cc/garble@latest`.

```bash
# Linux/macOS
bash build/release.sh

# Windows
pwsh build/release.ps1

# Reproduksi binary rilis tertentu
GARBLE_SEED=<isi file .seed> bash build/release.sh
```

Trade-off `-tiny`: stack trace panic tanpa line info — karena itu seed rilis
disimpan, untuk debugging crash bisa rebuild persis dengan seed yang sama.

CI (`.github/workflows/ci.yml`): push/PR menjalankan vet/gofmt/test/frontend
di 3 OS; push tag `v*` menambahkan release build garble per OS sebagai
artifact (signing menyusul Phase 4 — lihat PLAN/07 §6).

## Struktur

```
internal/store    SQLite (modernc.org/sqlite, pure Go) + migrasi + backup
internal/audit    Audit trail append-only (JSONL bulanan + tabel SQLite)
internal/secrets  Interface keychain OS + stub Phase 0
internal/logging  slog → stderr + logs/app.log
app.go            Bridge Wails (SettingsGet/Save, WorkspaceInfo)
frontend/         React + TS; design tokens di src/design, shell di src/app
```
