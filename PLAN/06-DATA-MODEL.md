# 06 — Data Model & Storage

> Draft v1.0 · 2026-10-01

## 1. Prinsip

- **SQLite** untuk data terstruktur yang di-query UI (percakapan, pesan,
  task, hasil, artifact, audit).
- **Filesystem** untuk konten besar (artifact scan, log task, attachment).
- Semua path di bawah **satu workspace root** yang bisa dipindahkan user.
- Skema berversi via migrasi; DB tunggal `app.db`.

## 2. Layout workspace

```
~/Agent1337/                        ← workspace root (dapat diubah)
├── app.db                          ← SQLite utama
├── app.db.bak                      ← backup pra-migrasi
├── audit/
│   └── audit-2026-10.jsonl         ← append-only, per bulan
├── Attachments/
│   └── 2026-10/
│       └── a_01HX…/targets.txt     ← salinan file user (immutable)
└── Results/
    └── 2026-10-01/
        ├── t_01HX…/                ← satu folder per task
        │   ├── summary.json
        │   ├── open-ports.txt
        │   ├── open-ports.jsonl
        │   └── task.log
        └── t_01HX….tmp/            ← in-progress (rename saat selesai)
```

- Nama task folder = task ID (ULID) → sortable + unik + aman filename.
- Artifact `.txt` untuk dibaca manusia, `.jsonl` untuk mesin — keduanya
  selalu ditulis scanner tool agar output kompatibel CLI lama.
- Attachment disalin ke workspace (bukan referensi file asli) agar hasil
  reproducible bila user menghapus file sumber.

## 3. Skema SQLite

```sql
-- ============ percakapan & pesan ============
CREATE TABLE conversations (
    id          TEXT PRIMARY KEY,          -- c_01HX…
    title       TEXT NOT NULL,            -- auto dari pesan pertama
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
);

CREATE TABLE messages (
    id              TEXT PRIMARY KEY,      -- m_01HX…
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    role            TEXT NOT NULL,         -- user | assistant | system_error
    content         TEXT NOT NULL,         -- markdown
    tool_calls      TEXT,                  -- JSON: [{id,name,args}] (assistant)
    tool_results    TEXT,                  -- JSON: [{id,status,summary,…}]
    attachments     TEXT,                  -- JSON: [attachment_id]
    created_at      INTEGER NOT NULL
);
CREATE INDEX idx_messages_conv ON messages(conversation_id, created_at);

-- ============ attachment ============
CREATE TABLE attachments (
    id          TEXT PRIMARY KEY,          -- a_01HX…
    filename    TEXT NOT NULL,
    path        TEXT NOT NULL,             -- absolut di workspace
    sha256      TEXT NOT NULL,
    size_bytes  INTEGER NOT NULL,
    line_count  INTEGER,
    created_at  INTEGER NOT NULL
);

-- ============ task ============
CREATE TABLE tasks (
    id              TEXT PRIMARY KEY,      -- t_01HX…
    conversation_id TEXT REFERENCES conversations(id) ON DELETE SET NULL,
    tool            TEXT NOT NULL,         -- port_scan
    tool_version    TEXT NOT NULL,
    status          TEXT NOT NULL,         -- queued|running|canceling|
                                           -- completed|completed_with_errors|
                                           -- failed|canceled
    fail_reason     TEXT,                  -- interrupted|disk|tool|timeout
    params          TEXT NOT NULL,         -- JSON snapshot pasca-validasi
    workdir         TEXT NOT NULL,
    created_at      INTEGER NOT NULL,
    started_at      INTEGER,
    finished_at     INTEGER
);
CREATE INDEX idx_tasks_conv ON tasks(conversation_id);
CREATE INDEX idx_tasks_status ON tasks(status);

CREATE TABLE task_counters (
    task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    key     TEXT NOT NULL,                 -- targets|open|errors|…
    value   INTEGER NOT NULL,
    PRIMARY KEY (task_id, key)
);

-- hasil per-baris scanner (dipakai tabel Results UI)
CREATE TABLE task_results (
    task_id     TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    seq         INTEGER NOT NULL,
    target      TEXT NOT NULL,             -- ip / host / url
    port        INTEGER,
    state       TEXT NOT NULL,             -- open|closed|live|error|…
    detail      TEXT,                      -- service / finding utama
    extra       TEXT,                      -- JSON kolom tool-specific
    dur_ms      INTEGER,
    PRIMARY KEY (task_id, seq)
);
CREATE INDEX idx_results_task_state ON task_results(task_id, state);

CREATE TABLE task_logs (
    task_id  TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    seq      INTEGER NOT NULL,
    ts       INTEGER NOT NULL,
    level    TEXT NOT NULL,                -- debug|info|warn|error
    msg      TEXT NOT NULL
);
CREATE INDEX idx_logs_task ON task_logs(task_id, seq);
-- catatan: baris log lama dipruning (lihat §5)

CREATE TABLE artifacts (
    id          TEXT PRIMARY KEY,          -- f_01HX…
    task_id     TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,             -- open-ports.txt
    path        TEXT NOT NULL,             -- absolut
    kind        TEXT NOT NULL,             -- text|jsonl|log|summary
    size_bytes  INTEGER NOT NULL,
    entries     INTEGER,                   -- jumlah baris entri
    created_at  INTEGER NOT NULL
);
CREATE INDEX idx_artifacts_task ON artifacts(task_id);

-- ============ settings ============
-- catatan: tabel `scope` lama dihapus (PLAN/07 S9); blok berikut historis
CREATE TABLE scope (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    cidr        TEXT NOT NULL UNIQUE,
    added_at    INTEGER NOT NULL
);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL                    -- JSON; tidak untuk rahasia
);

-- ============ audit ============
CREATE TABLE audit (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    ts          INTEGER NOT NULL,
    event       TEXT NOT NULL,             -- tool.invoke|tool.reject|…
    tool        TEXT,
    task_id     TEXT,
    detail      TEXT NOT NULL,             -- JSON: args, decision, dst.
    outcome     TEXT NOT NULL              -- ok|rejected|error
);
CREATE INDEX idx_audit_ts ON audit(ts);
```

Tidak ada tabel user/kredensial target — aplikasi ini tidak menyimpan
kredensial target di MVP.

## 4. Relasi utama

```
conversations 1───n messages
conversations 1───n tasks
tasks         1───n task_results / task_logs / artifacts / task_counters
attachments   n───n messages   (via messages.attachments JSON)
audit         (berdiri sendiri, append-only)
```

Menghapus percakapan → cascade pesan + task; **artifact file tetap di
disk** (orphan dibiarkan; fitur "purge old results" pasca-MVP).

## 5. Retensi & housekeeping

| Data | Retensi |
|---|---|
| `task_logs` di DB | Prune > 7 hari (file `task.log` tetap penuh) |
| Ring buffer memori | 10k baris (lihat 04-TASK-MANAGER §9) |
| Audit JSONL | Selamanya (ukuran kecil) — user bisa export |
| `task_results` | Selamanya (sampai percakapan dihapus) |
| `.tmp` folder | Dihapus saat startup berikutnya |
| `app.db.bak` | Overwrite tiap migrasi |

Housekeeping berjalan idle (app start + tiap 24 jam).

## 5b. JSON shapes (kontrak internal)

```jsonc
// messages.tool_calls
[{"id":"call_1","name":"port_scan","args":{"targets":{"attachment":"a_01…"},"ports":"top1000"}}]

// messages.tool_results
[{"id":"call_1","status":"ok","task_id":"t_01…","summary":{"counters":{"hosts":38,"open_ports":87}},"artifacts":[{"name":"open-ports.txt","entries":87}]}]

// tasks.params (snapshot pasca-validasi)
{"targets":["10.10.0.1","…"],"ports":"top1000","concurrency":64}

// artifacts kind="jsonl" → task_results.extra
{"banner":"OpenSSH 8.9","service":"ssh"}
```

## 6. Kontrak penyimpanan hasil (flow)

```
Tool Run() selesai
  → task_results: insert batch 500 (dari aggregator)
  → task_counters: upsert final
  → artifact files: tulis .txt + .jsonl ke workdir
  → artifacts table: insert refs
  → summary.json: tulis SummarySpec final
  → tasks.status: terminal + finished_at
  → event task:status
```

Urutan ini menjamin **artifact dan hasil selalu konsisten** bila crash
terjadi di tengah: `.tmp` folder + status non-terminal di DB = indikator
kegagalan yang bisa dipulihkan `recover.go`.

## 7. Migrasi

- Folder `internal/store/migrations/` berisi `0001_init.sql`, `0002_….sql`, …
- Runner: `user_version` pragma; tiap migrasi transaksi tunggal.
- **Pra-migrasi: salin `app.db` → `app.db.bak`** otomatis.
- Migrasi tidak boleh menghapus data; hanya tambah kolom/tabel (SQLite
  `ALTER TABLE ADD COLUMN`), atau buat tabel baru + copy.

## 8. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| D1 | SQLite + artifact di filesystem | Query UI cepat; file besar fleksibel |
| D2 | Artifact `.txt` + `.jsonl` ganda | Kompatibel kebiasaan CLI lama + machine-readable |
| D3 | Attachment disalin ke workspace | Reproducibility; tidak bergantung file asli |
| D4 | ULID untuk semua ID | Sortable, unik, aman sebagai nama folder |
| D5 | Log DB dipruning, file log penuh | DB ramping; investigasi tetap bisa dari file |
| D6 | Tidak simpan kredensial target | Mengurangi permukaan risiko & kompleksitas MVP |
