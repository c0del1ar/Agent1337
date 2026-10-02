# 11 — Shell Execution & Multi-Agent Runtime

> Draft v1.0 · 2026-10-02 · merevisi non-goal "tanpa shell bebas" (PLAN/00 §5)

## 0. Batas cakupan — tetap berlaku

`10-ALLINONE-TOOLKIT.md` §0 **tidak berubah** dan berlaku juga untuk shell:
tidak dirancang/dibangun untuk spam massal, flooding/DoS, credential
stuffing, penyebaran malware, atau C2 ke pihak tanpa izin. Membuka shell
memperluas kemampuan sah secara besar, tapi tidak mengubah batas ini.
Shell juga tidak "menghapus" tanggung jawab: audit tetap merekam setiap
perintah, dan gerbang konfirmasi tetap berlaku untuk perintah berbahaya.

## 1. Perubahan model eksekusi

| Aspek | Sebelum | Sesudah |
|---|---|---|
| Eksekusi | hanya tool registry native | tool native **+ shell tool** |
| Non-goal | "tidak ada shell bebas" | **direvisi**: shell tersedia, teraudit, tergerbang |
| Kontrol | schema + audit | schema + audit + klasifikasi risiko perintah + konfirmasi user |
| Determinisme | penuh (tool Go) | tool native tetap deterministik; shell tidak — dicatat eksplisit di laporan |

Prinsip yang **tetap**: prompt bukan lapisan keamanan; batas ditegakkan di
Go; hanya user yang bisa menyetujui aksi berisiko; audit append-only.

## 2. Shell tool

### 2.1 Kontrak

```
shell_run        (scanner-like, async task)
  params:
    command     string   wajib   — perintah penuh
    shell       enum     opsional (default: sistem) sh|bash|zsh|powershell|cmd
    cwd         string   opsional (default: workspace task)
    timeout_ms  int      opsional (default 60000, max 600000)
    env         map      opsional (allowlist: tidak boleh override PATH/HOME tanpa konfirmasi)
  output:
    exit_code, stdout_ref, stderr_ref, duration_ms
  artifact:
    stdout.txt, stderr.txt, command.meta.json
```

**Tidak ada sanitasi/pembatasan isi perintah** (sesuai keputusan produk: shell
apa pun). Yang ada adalah **klasifikasi + gerbang**, bukan larangan:

### 2.2 Klasifikasi risiko

| Tingkat | Contoh | Perlakuan |
|---|---|---|
| `low` | `ls`, `cat`, `grep`, tool baca | jalan otomatis (teraudit) |
| `medium` | menulis file, `curl` keluar, `chmod` | jalan otomatis + dicatat menonjol di UI |
| `high` | `rm -rf`, `dd`, `mkfs`, `shutdown`, `sudo`, `curl \| sh`, fork-bomb, exfil pola besar | **butuh konfirmasi user** di UI sebelum eksekusi |
| `blocked-by-policy` | tidak ada (semua boleh) | — |

Klasifikasi berbasis **pola statis** (heuristik, bukan sandbox). Klarifikasi
jujur: klasifikasi bisa dilewati; ia lapisan UX/audit, bukan jaminan.

### 2.3 Isolasi & lingkungan

- Perintah berjalan sebagai user yang sama (tanpa elevation otomatis).
- `cwd` default di workspace task; path tetap dicatat absolut di artifact.
- Timeout mematikan proses tree (proses anak ikut dimatikan).
- Env bersih + allowlist; tidak mewarisi rahasia dari proses aplikasi.
- **Tidak ada jaminan sandbox** — dokumentasikan bahwa shell punya akses
  penuh seperti user menjalankannya di terminal.

### 2.4 Audit (wajib)

`audit/audit-YYYY-MM.jsonl` mencatat: perintah utuh, cwd, exit code, durasi,
hash stdout, klasifikasi risiko, dan identitas penyetuju (user) bila high.

## 2b. Resolusi bertingkat: native-first (keputusan Q7–Q10)

Agent **tidak boleh** langsung memakai `shell_run` untuk tugas yang sudah
punya padanan tool native. Urutan diputuskan **di gateway** (bukan prompt —
prompt hanya saran, bukan jaminan).

```
tool call masuk gateway
   │
   ├─ 1. native tersedia & argumen cocok? ──► jalankan tool native (registry)
   │
   ├─ 2. shell_run? cocok pola tool native? ─┬─ ya  ──► TOLAK + sarankan native
   │                                          └─ user override? ──► lanjut (audited)
   │
   └─ 3. tidak ada padanan native ──► shell_run dijalankan (klasifikasi risiko tetap)
```

**Mekanisme (Q7): pencocokan POLA PERINTAH, bukan nama binary saja.**
Gateway memetakan perintah ke tugas yang dikenal, mis.:

| Pola perintah | Padanan native | Aksi |
|---|---|---|
| `nmap`, `masscan`, `nc -z`, `nc -vz`, `hping` | `port_scan` / `discover_hosts` | tolak + sarankan native |
| `dirb`, `dirbuster`, `gobuster`, `feroxbuster`, `wfuzz` (mode dir), `ffuf` | `web_fuzz` | tolak + sarankan native |
| `dig axfr`, `host -l`, `nslookup` (zone transfer) | `dns_axfr` | tolak + sarankan native |
| `dig`/`nslookup` biasa, `dnsrecon` | `dns_enum` | tolak + sarankan native |
| `curl -I` / `httpx` / `whatweb` (probe) | `http_probe` | tolak + sarankan native |
| `openssl s_client` (sertifikat) | `tls_inspect` | tolak + sarankan native |

Di luar pola itu → `shell_run` jalan normal (klasifikasi risiko §2.2 tetap).

**Override (Q8): boleh, teraudit.** User dapat memaksa shell dengan
perintah eksplisit di chat ("pakai nmap langsung") atau toggle "force
shell" di UI. Override dicatat di audit sebagai keputusan user.

**Penggunaan `shell_run` yang sah** (tidak ada padanan native): perintah
ad-hoc yang diminta user, tooling yang tidak kita implementasikan, operasi
sistem, pipeline, dsb.

**Tool eksternal (Q9): HANYA lewat `shell_run` sebagai perintah biasa.**
Tidak ada adapter/parser terstruktur, tidak dihidupkannya kembali "wrapper
tool eksternal" (non-goal yang tetap berlaku). Konsekuensi yang diterima:
output tool eksternal masuk sebagai **artifact teks**, **tidak** ke
`task_results`, sehingga **tidak ikut laporan HTML maupun matriks ATT&CK**.
Untuk hasil terstruktur, pakai tool native (mis. `web_fuzz`).

## 3. Multi-agent runtime

### 3.1 Model peran

```
                    ┌──────────────────┐
                    │   Orchestrator   │  (agent utama, 1)
                    │  pecah tugas,    │
                    │  pilih worker,   │
                    │  gabung hasil    │
                    └───────┬──────────┘
             spawn/assign   │   ▲ hasil
        ┌───────────┬────────┼────────┬───────────┐
        ▼           ▼        ▼        ▼           ▼
   ┌────────┐ ┌────────┐ ┌────────┐ … (maks 10 worker paralel)
   │Worker 1│ │Worker 2│ │Worker 3│        │   │
   │konteks │ │konteks │ │konteks │        │   │
   │sendiri │ │sendiri │ │sendiri │        │   │
   └───┬────┘ └───┬────┘ └───┬────┘        │   │
       └──────────┴──────────┴─────────────┘   │
              mailbox antar-agent (kirim pesan) │
```

- **Orchestrator** = agent utama yang sekarang sudah ada; bertambah
  kemampuan `spawn_agent`, `assign_task`, `collect`, `ask_agent`.
- **Worker** = agent otonom dengan **konteks & riwayat sendiri**, toolset
  sama (registry), menjalankan subtugas lalu melapor.
- **Maksimum 10 worker aktif** per giliran; antrean bila lebih.

### 3.2 Komunikasi antar-agent

| Mekanisme | Deskripsi |
|---|---|
| `spawn_agent(role, objective)` | buat worker + beri tujuan awal |
| `send_message(agent_id, text)` | pesan langsung (mailbox, async) |
| `ask_agent(agent_id, question)` | panggilan sinkron: kirim pertanyaan, tunggu jawaban |
| `broadcast(text)` | ke semua worker aktif |
| `collect(agent_id)` | ambil hasil akhir worker |

Mailbox persist di DB (`agent_messages`) agar tahan restart; setiap pesan
masuk audit. Orkestrator bisa mendelegasikan sub-orkestrasi (worker juga
boleh punya worker) dengan **batas total kedalaman 3** dan total 10 aktif.

### 3.3 Eksekusi paralel & batas

- Worker berjalan **bersamaan** (goroutine per agent), tiap agent loop
  sendiri dengan iteration cap.
- Batas keras: 10 aktif, kedalaman 3, total token/giliran dihitung
  orkestrator, timeout per worker.
- Cancel orkestrator → cancel seluruh tree (context propagation).
- Bila provider membatasi concurrency, runtime menyesuaikan (bukan bug).

### 3.4 Skema data (baru)

```sql
CREATE TABLE agents (
    id              TEXT PRIMARY KEY,   -- ag_01HX…
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    parent_id       TEXT REFERENCES agents(id),   -- tree
    role            TEXT NOT NULL,      -- orchestrator|worker
    objective       TEXT NOT NULL,
    status          TEXT NOT NULL,      -- idle|running|waiting|done|failed|canceled
    created_at      INTEGER NOT NULL,
    finished_at     INTEGER
);

CREATE TABLE agent_messages (
    id          TEXT PRIMARY KEY,
    from_agent  TEXT NOT NULL REFERENCES agents(id),
    to_agent    TEXT NOT NULL REFERENCES agents(id),
    kind        TEXT NOT NULL,          -- message|question|answer|result
    content     TEXT NOT NULL,
    created_at  INTEGER NOT NULL
);
```

### 3.5 Kontrak tool untuk multiagent

Dua tool internal (kind `utility`, tapi berjalan di runtime, bukan task):

- `agentops` (name stabil `agent_spawn`/`agent_send`/`agent_ask`/`agent_collect`)
  — dimanifestasikan ke LLM sebagai function calling, sehingga model yang
  memutuskan kapan paralel & kapan sinkron.
- Pemisahan tegas: **agent orchestration bukan task manager**. Sebuah
  worker boleh memanggil `port_scan` (task), tapi spawn agent adalah
  operasi runtime (tanpa artifact sendiri, kecuali hasil akhir).

## 4. Dampak ke UI

- **Agent tree view**: panel/indentasi task card per agent
  (orchestrator → worker), status live tiap agent.
- **Shell task card**: perintah, exit code, tail stdout/stderr, tombol
  "Open terminal log"; badge risiko (`high` diberi warna peringatan).
- **Konfirmasi high-risk**: modal "Perintah ini berisiko: `<cmd>` —
  jalankan?" dengan opsi tolak/izinkan (dicatat penyetuju + waktu).
- **Message thread antar-agent** bisa dibuka untuk audit.

## 5. Urutan implementasi

1. **M-1: shell tool + audit + klasifikasi risiko + gerbang konfirmasi.**
2. **M-2: agent runtime — spawn dasar (1 worker) + mailbox + collect.**
3. **M-3: orkestrator paralel (hingga 10) + tree view + cancel tree.**
4. **M-4: hardening shell (timeout process-tree, env allowlist) + laporan
   menyertakan jejak perintah.**

## 6. Risiko & mitigasi

| Risiko | Dampak | Mitigasi |
|---|---|---|
| Shell menyalahi batas §0 | Tinggi | Batas tetap berlaku; audit; gerbang high; dokumentasi |
| Aplikasi jadi "shell agent" generik tanpa nilai beda | Sedang | Pertahankan unggulan: laporan, ATT&CK mapping, detection rating, tool native |
| Runaway multiagent (biaya/latensi) | Tinggi | Batas 10 aktif, kedalaman 3, budget token, cancel tree |
| Klasifikasi risiko dilewati | Sedang | Diterima sebagai batas UX, bukan kontrol; audit yang jadi jaminan |
| Worker saling menunggu (deadlock) | Sedang | `ask_agent` dengan timeout; mailbox tidak pernah blocking total |

## 7. Keputusan

| # | Keputusan | Alasan |
|---|---|---|
| Q1 | Shell apa pun diperbolehkan, teraudit + gerbang risiko | Kebutuhan produk (shell agent) |
| Q2 | Non-goal "tanpa shell bebas" direvisi | Mengikuti Q1 |
| Q3 | Tanpa klaim sandbox; isolasi = user yang sama | Jujur soal batas keamanan |
| Q4 | Orkestrator + maks 10 worker, kedalaman 3 | Kendali biaya & latensi |
| Q5 | Mailbox persist di DB, tiap pesan teraudit | Tahan restart, bisa diaudit |
| Q6 | Batas cakupan PLAN/10 §0 tetap berlaku | Legal & etis |
| Q7 | Native-first ditegakkan di gateway, cocok POLA perintah | Prompt bukan jaminan; deterministik & teraudit |
| Q8 | Override user boleh, teraudit | Fleksibilitas tanpa celah diam |
| Q9 | Tool eksternal hanya lewat shell_run (tanpa adapter) | Tidak menghidupkan non-goal "wrapper tool eksternal"; hasil tak masuk laporan (diterima) |
| Q10 | `web_fuzz` jadi tool native (PLAN/10 M-C) | Kasus umum fuzzing direktori wajib punya hasil terstruktur |
