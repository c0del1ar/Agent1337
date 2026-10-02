# 01 — Arsitektur Sistem

> Draft v1.0 · 2026-10-01

## 1. Gambaran besar

Satu proses Wails (Go binary) berisi backend penuh. Frontend React berjalan
di WebView sistem, komunikasi via binding Wails + event bus.

```
┌─────────────────────────────────────────────────────────────────────────┐
│ Wails Desktop Process (single binary)                                   │
│                                                                          │
│  ┌─────────────────────────── WebView ───────────────────────────────┐  │
│  │  React + TypeScript                                                │  │
│  │  Chat view · Task cards · Task detail · Settings · Scope wizard    │  │
│  └───────────────▲───────────────────────────────▲───────────────────┘  │
│                  │ Events.Wails (push)          │ Bindings (call)       │
│  ┌───────────────┴───────────────────────────────┴───────────────────┐  │
│  │ Bridge Layer (app package)                                        │  │
│  │  Conversations · Attachments · Tasks · Settings · Workspace        │  │
│  └───────┬──────────────┬───────────────┬───────────────┬───────────┘  │
│          │              │               │               │              │
│  ┌───────▼─────┐ ┌──────▼──────┐ ┌───────▼───────┐ ┌─────▼──────────┐   │
│  │ Agent       │ │ Task        │ │ Tool          │ │ Result         │   │
│  │ Runtime     │ │ Manager     │ │ Gateway       │ │ Store          │   │
│  │ (LLM loop,  │ │ (workers,  │ │ (schema,      │ │ (SQLite,       │   │
│  │  tools)      │ │  lifecycle)│ │  limit, audit)│ │  artifacts)    │   │
│  └───────┬─────┘ └──────┬──────┘ └───────▲───────┘ └─────▲──────────┘   │
│          │               │               │               │              │
│          │        ┌──────▼───────────────┴───────────────▼──────┐      │
│          │        │ Tool Registry — native compiled-in + shell   │      │
│          │        │ discover_hosts · port_scan · http_probe · …  │      │
│          │        └──────────────────────────────────────────────┘      │
│          │                                                                 │
│  ┌───────▼──────────────────────────────────────────────────────────┐   │
│  │ Event Bus (Wails Events) — task.progress, task.log, chat.delta   │   │
│  └──────────────────────────────────────────────────────────────────┘   │
└─────────────────────────────────────────────────────────────────────────┘
                    │
                    ▼  HTTPS (satu-satunya keluar-masuk jaringan selain scan)
            Provider LLM (OpenAI-compatible API)
```

## 2. Model proses

- **Satu proses utama.** Semua layanan backend berjalan sebagai goroutine
  group dalam proses aplikasi. Tidak ada daemon/IPC tambahan.
- **Worker pool per task.** Setiap task scanner mendapat worker pool sendiri
  (default: jumlah CPU, bisa dioverride per task). Cancel = context
  cancellation + `errgroup` → cleanup (close HTTP client, flush log).
- **WebView = renderer murni.** Tidak ada logika bisnis di frontend. Frontend
  hanya memanggil binding Go dan bereaksi terhadap event.
- **MVP: tidak ada privilege escalation.** Tool yang butuh raw socket
  (ping) memakai fallback pure-Go (TCP/UDP ping) agar tidak butuh admin.
  Aksi privilege > ekstra kemampuan ping ICMP di MVP.

## 3. Struktur repository

```
Agent1337/
├── PLAN/                      # dokumen ini
├── build/                     # asset build per-OS (icons, manifests)
├── frontend/                  # React + TS + Vite
│   ├── src/
│   │   ├── app/               # routes, providers, layout shell
│   │   ├── components/        # TaskCard, ChatMessage, LogView, Table…
│   │   ├── features/          # chat/, tasks/, settings/
│   │   ├── lib/wails.ts       # typed wrapper untuk EventsOn/Bindings
│   │   ├── stores/            # zustand: chat, tasks, settings
│   │   └── design/            # tokens.css, theme.css, fonts
│   └── wailsjs/               # kode binding yang digenerate Wails
├── internal/
│   ├── agent/                 # runtime LLM: loop, context builder, streaming
│   │   ├── runtime.go
│   │   ├── context.go         # task ledger + system prompt assembly
│   │   ├── stream.go          # SSE parsing, delta → event
│   │   └── errors.go
│   ├── gateway/               # validasi tool call: schema, bentuk target, limits, audit
│   │   ├── gateway.go
│   │   ├── schema.go          # JSON Schema validator
│   │   ├── scope.go           # expand hostlist/url + task:<id> chaining
│   │   └── audit.go           # append-only audit log
│   ├── registry/              # fixed tool registry + manifest
│   │   ├── registry.go
│   │   └── manifest.go
│   ├── taskmgr/               # task lifecycle, workers, queue
│   │   ├── manager.go
│   │   ├── task.go
│   │   ├── pool.go
│   │   └── recover.go         # startup: tandai task interrupted
│   ├── store/                 # SQLite: conversations, tasks, messages
│   │   ├── db.go
│   │   ├── conversations.go
│   │   ├── messages.go
│   │   ├── attachments.go
│   │   ├── tasks.go
│   │   └── migrations/
│   ├── tools/                 # implementasi scanner (dipanggil registry)
│   │   ├── discover_hosts.go
│   │   ├── port_scan.go
│   │   ├── http_probe.go
│   │   ├── tls_inspect.go
│   │   ├── dns_enum.go
│   │   ├── service_banner.go
│   │   └── util/              # netx, resolver, hostlist, report
│   └── llm/                   # client provider OpenAI-compatible
│       ├── client.go
│       ├── types.go
│       └── stream.go
├── app.go                     # binding Wails: App struct + lifecycle
├── main.go
└── wails.json
```

### Aturan dependensi

```
app/bridge  →  agent → gateway → registry → tools
                    ↘ taskmgr ↗          ↘ store
llm → (hanya HTTP provider; tidak mengenal gateway/tools)
```

- `tools/` **tidak boleh** import `agent/` atau `taskmgr/`. Tool menerima
  `context.Context`, input terstruktur, dan emit event via interface.
- `agent/` memanggil tool melalui `gateway`. Registry kini juga memuat
  `shell_run` (PLAN/11). Catatan jujur: **tidak lagi bisa diklaim "tidak
  ada jalan pintas"** — perintah shell dapat melakukan hampir apa saja.
  Gateway kini menjalankan peran **audit + gerbang risiko**, bukan
  pembatas kemampuan.
- `llm/` tidak tahu apa pun tentang tool — hanya mem-parse tool call JSON.

## 4. Layanan inti

### 4.1 Bridge layer (`app.go`)

Sekumpulan method yang dibinding Wails dan dipanggil frontend:

| Method | Fungsi |
|---|---|
| `ConversationCreate/List/Get/Delete` | CRUD percakapan |
| `ChatSend(conversationID, text, attachmentIDs)` | Kirim pesan → jalankan loop agen |
| `ChatStream(conversationID)` | Re-attach stream percakapan aktif |
| `AttachmentPick(kind)` | Buka file dialog; kind: `targets` \| `any` |
| `TaskList(filter)` / `TaskGet(id)` | Query task + hasil |
| `TaskCancel(id)` | Request pembatalan |
| `TaskArtifact(id)` | Daftar artifact + path absolut |
| `SettingsGet/Save` | Provider, model, tema, concurrency default |
| `ScopeGet/Save/Test` | Scope CIDR + uji keanggotaan IP |
| `ToolList()` | Manifest publik untuk render form UI |
| `WorkspaceOpen(path)` | Buka file/folder di file manager OS |

Frontend tidak pernah memanggil tool secara langsung. Semua jalur eksekusi
lewat `ChatSend` → agent → gateway.

### 4.2 Agent runtime (`internal/agent`)

Lihat `02-AGENT-RUNTIME.md` untuk detail loop, budget, dan guardrail.

### 4.3 Task manager (`internal/taskmgr`)

Lihat `04-TASK-MANAGER.md` untuk lifecycle, worker, dan pemulihan.

### 4.4 Tool gateway (`internal/gateway`)

Lapisan wajib antara agent dan tool:

```
gateway.Execute(ctx, toolName, args) → result | error
  1. Tool ada di registry?          (native set + shell_run)
  2. Args sesuai JSON Schema?
  3. Bentuk hostlist/URL valid + batas numerik? (tanpa scope — PLAN/07 S9)
  4. Numerik dalam batas? (threads, timeout, ports ≤ cap)
  5. Rate limit / satu task per tool jenis sama?
  6. Catat invokasi ke audit log
  7. Eksekusi → kembalikan output terstruktur
```

### 4.5 Result store (`internal/store` + filesystem)

- **SQLite** untuk data terstruktur: percakapan, pesan, task, metadata
  artifact, settings (non-rahasia), audit.
- **Filesystem** untuk artifact: per task satu folder. Lihat `06-DATA-MODEL.md`.

## 5. Event bus

Semua push backend→frontend lewat Wails Events. Naming: `<domain>:<action>`.

| Event | Payload | Ketika |
|---|---|---|
| `chat:delta` | `{convId, msgId, delta}` | Streaming teks model |
| `chat:tool` | `{convId, msgId, tool, args}` | Agent memanggil tool |
| `chat:done` | `{convId, msgId, reason}` | Giliran selesai |
| `task:created` | `{task}` | Task baru dibuat |
| `task:progress` | `{taskId, done, total, counters}` | Per-batch (~200ms) |
| `task:log` | `{taskId, lines[]}` | Per-batch (~200ms) |
| ` | | |
| `task:counters` | `{taskId, counters}` | live / no-response / errors |
| `task:status` | `{taskId, status}` | status berubah |
| `provider:status` | `{ok, latency, error}` | heartbeat API LLM |

**Kontrak batching:** event progres/log dibatch ~200 ms agar UI tidak
banjir ketika ribuan target diproses per detik. Lihat §7.

## 6. Kontrak binding frontend

`frontend/src/lib/wails.ts` menjadi satu-satunya titik import Wails di UI:

```ts
// Semua event diberi tipe eksplisit — tidak ada payload any.
export type TaskProgress = { taskId: string; done: number; total: number; ... }

export const onTaskProgress = (cb: (p: TaskProgress) => void) =>
  EventsOn('task:progress', cb)
```

- Wajib `EventsOff` saat komponen unmount (Wails v2 tidak auto-cleanup).
- Setiap event punya tipe TS terdefinisi di satu file, sinkron dengan
  struct Go di `app/bridge/events.go`.

## 7. Backpressure & volume tinggi

Scan internal network mudah menghasilkan puluhan ribu event/detik. Kendalikan:

1. **Semua event progress/log dibatch** di bridge (debounce 150–250 ms).
2. **Log view virtualized** (`@tanstack/react-virtual`) — maksimum yang
   dirender ~baris terlihat + overscan.
3. **Tabel hasil pagination** — query dari SQLite, bukan in-memory array.
4. **Ring buffer** log task di memori: 10.000 baris terakhir; sisanya hanya
   di file `task.log` (dapat dibuka di tab Files).
5. **Progres dihitung di worker**, bukan di UI: worker kirim `done++` via
  channel; aggregator emit batch.

## 8. Penanganan error arsitektural

| Kegagalan | Perilaku |
|---|--- |
| API LLM putus di tengah giliran | Tool yang sedang jalan tetap selesai; UI menampilkan pesan error pada bubble; user bisa retry giliran |
| WebView crash / app restart saat task jalan | `recover.go` menandai task `failed(interrupted)`; artifact tetap; task bisa di-restart via chat atau tombol |
| DB korup | Backup otomatis `app.db.bak` tiap migrasi; error jelas ke UI |
| Target tidak valid (bentuk) | Tool call ditolak dengan alasan jelas; model menyampaikan ke user |
| Disk penuh saat menulis artifact | Task → `failed(disk)`, pesan jelas, artifact parsial tetap tercatat |

## 9. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| A1 | Wails v2, satu proses | Tanpa daemon eksternal; cross-platform matang |
| A2 | SQLite pure-Go | CGO-off build sederhana untuk 3 OS |
| A3 | Native registry compiled-in; shell_run sebagai tool tetap | Closed source, tidak ada loading dinamis; shell diperbolehkan namun teraudit (PLAN/11) |
| A4 | Event push dibatch | UI webview tidak kuat ribuan event/dtk |
| A5 | LLM hanya via gateway | Single choke point untuk validasi + audit |
| A6 | Fallback ping pure-Go | Aplikasi jalan tanpa admin rights di MVP |
