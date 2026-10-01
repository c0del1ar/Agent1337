# 04 — Task Manager

> Draft v1.0 · 2026-10-01

## 1. Tanggung jawab

Task manager adalah **satu-satunya pemilik eksekusi pekerjaan**:

- Membuat task dan task folder saat scanner tool dipanggil gateway.
- Menjalankan `Run()` tool di worker pool dengan context cancellation.
- Menyimpan progres, counter, log, dan hasil ke SQLite + filesystem.
- Mengirim event batch ke UI (via bridge).
- Menangani cancel, timeout, dan pemulihan saat app restart.
- Menulis artifact saat task selesai (terlepas dari percakapan/LLM).

## 2. Lifecycle task

```
                    ┌────────────┐
                    │  queued    │ ← dibuat; menunggu slot worker
                    └─────┬──────┘
                          │ worker tersedia
                          ▼
                    ┌────────────┐   cancel request
                    │  running   │───────────────┐
                    └─────┬──────┘                │
              selesai     │        │              ▼
        ┌─────────┬───────┴────┬─────────┐  ┌────────────┐
        ▼         ▼            ▼         ▼  └─────┬──────┘
   ┌────────┐ ┌─────────┐ ┌─────────┐ ┌────────┐  │ flush
   │completed│ │completed│ │ failed  │ │canceled│◄──┘
   │        │ │ w/errors│ │         │ │        │
   └────────┘ └─────────┘ └─────────┘ └────────┘
```

### Aturan transisi

| Transisi | Dipicu |
|---|---|
| `queued → running` | worker slot tersedia |
| `running → completed` | `Run()` return sukses (temuan ≠ failed) |
| `running → completed_with_errors` | sukses + `errors > 0` |
| `running → failed` | error fatal tool (mis. resolver mati) |
| `running → canceling` | user tekan Cancel |
| `canceling → canceled` | worker selesai cleanup ≤ 2 s (atau force) |
| `running → failed(interrupted)` | app crash/restart; ditandai `recover.go` |

**Penting secara produk:** scan yang menemukan kerentanan tetap
`completed`. `failed` hanya untuk kegagalan eksekusi, bukan kegagalan
menemukan. "Gagal memeriksa target X" adalah baris `error` di hasil,
bukan status task.

## 3. Struktur worker

```go
type Manager struct {
    mu       sync.Mutex
    tasks    map[string]*Task
    queue    chan *Task        // global; concurrency cap antar task
    events   Emitter           // → bridge → Wails events
    store    *store.DB
    db       *sql.DB
}

type Task struct {
    ID        string        // ULID: t_01J…
    Tool      string
    Params    map[string]any // snapshot pasca-validasi
    Status    Status
    Counters  *CounterSet   // atomic counters
    Progress  Progress       // done/total (bila diketahui)
    Cancel    context.CancelFunc
    Workdir   string        // …/Results/<date>/<task_id>/
    LogBuffer *RingBuffer   // 10k baris terakhir di memori
}
```

### Arsitektur konkurensi

```
Manager.queue (global cap: max(2, CPU/4) task paralel)
  │
  ├── Task worker: goroutine supervisor per task
  │     └── inner pool: goroutine per unit kerja (host/port/URL)
  │           size = params.concurrency (1–1024, divalidasi gateway)
  │           pattern: errgroup + semaphore
  │
  └── Aggregator goroutine: batch event 200 ms
        progress batch: {done, total, counters}
        log batch: lines[]
```

- **Satu task = satu supervisor** yang memegang `ctx` + `errgroup`. Unit
  kerja (per host) dikirim ke inner pool. Hasil per unit → channel hasil →
  aggregator menulis DB batch + emit event.
- **Cancel:** `CancelFunc` → semua goroutine unit menghormati `ctx.Done()`
  dalam ≤ 200 ms; supervisor memastikan file/DB flush lalu set `canceled`.

## 4. Log pipeline

```
tool (per unit kerja) ─┐
tool (lifecycle)      ─┼─► logCh (buffered 4096)
                       │      │
                       ▼      ▼
                Aggregator (tick 200 ms)
                       │
        ┌──────────────┼──────────────┐
        ▼              ▼              ▼
   RingBuffer     SQLite rows     Wails event
   (memori 10k)   (t_log batch)   (task:log)
```

**Format baris log:**

```json
{"ts":"2026-10-01T14:32:02Z","lvl":"info","msg":"check completed",
 "target":"host-b.internal","dur_ms":820}
```

Level: `debug | info | warn | error`. Satu baris maksimal 2 KB — payload
besar (banner panjang) dipotong + referensi ke artifact.

## 5. Progress & counters

- **`total` diketahui** (mis. 256 IP): progress `done/total` + persen.
- **`total` tidak diketahui**: emit tahap (`"discovering…"`) + counter
  bertambah; **UI tidak menampilkan persen atau ETA palsu**.
- Counter agregat yang selalu ada:
  `targets`, `live`/`open`/`found`, `no_response`/`closed`, `errors`.
- Emit **tidak lebih dari 5 event/s per task** setelah batching.

## 6. Artifact writing

Saat task selesai (semua status terminal):

1. Tulis `summary.json` (SummarySpec) — referensi tunggal untuk LLM & UI.
2. Rename folder `Results/<date>/<task_id>.tmp/` → final (atomik-ish).
3. Tulis referensi artifact ke SQLite (`artifact` table).
4. Emit `task:status` terminal → UI update card + agent runtime bisa
   mem-build ringkasan.

Kalau disk penuh / gagal tulis → status `failed(disk)`, artifact parsial
tetap dicatat, log task mencatat penyebab.

## 7. Pemulihan crash

Saat startup (`recover.go`):

1. Query semua task dengan status `running`/`queued`/`canceling` di DB —
   mereka pasti mati (proses baru).
2. Set semua ke `failed` dengan `reason=interrupted`, selesaiikan folder
   `.tmp` (biarkan file; catat di log).
3. Emit event agar UI menampilkan banner "2 task terputus, klik untuk
   detail".

**Tidak ada resume di MVP.** Restart task = buat task baru via chat
("scan ulang yang tadi") — agent membaca ledger untuk parameter.

## 8. Cancel UX kontrak

| Aksi user | Perilaku |
|---|---|
| Klik Cancel di card | `task:status=canceling` → worker drain → `canceled`; tombol berubah disabled + spinner kecil |
| Cancel saat `queued` | Langsung `canceled`, tanpa pernah jalan |
| Chat "stop scan" | Agent memanggil `task_cancel(task_id)` — **bukan tool LLM**: binding langsung UI, karena cancel butuh latensi rendah dan tidak perlu LLM |

> `task_cancel` tidak masuk registry LLM. Pembatalan adalah operasi UI
> langsung — model hanya tahu hasilnya dari event/ledger.

## 9. Ring buffer & memory budget

| Resource | Batas |
|---|---|
| Ring buffer log per task | 10.000 baris (≈4 MB) |
| Rows in-flight per task | 50.000 lalu flush paksa |
| Batch insert DB | 500 baris / commit |
| Total goroutine unit | cap global 4.096 |

Jika task melebihi batas rows in-flight → tool tetap jalan, hanya insert
dijeda sampai drain (backpressure), progres tetap update.

## 10. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| M1 | `.tmp` folder + rename final | Anti "hasil setengah jadi terbaca selesai" |
| M2 | Canceling sebagai status eksplisit | UI jujur; drain worker butuh waktu |
| M3 | Log batch 200 ms + ring buffer 10k | Webview tidak kuat banjir event |
| M4 | Tidak ada resume task | Kompleksitas vs nilai di MVP; restart via chat cukup |
| M5 | Tombol Cancel ≠ chat | Latensi + keandalan; LLM tidak di jalur kritis |
| M6 | Temuan ≠ failed | Semantik security tool: temuan adalah produk |
