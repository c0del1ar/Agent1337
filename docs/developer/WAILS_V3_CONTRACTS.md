# Inventaris kontrak desktop sebelum migrasi Wails v3

[Blueprint](WAILS_V3_BLUEPRINT.md) · [Rencana kerja](WAILS_V3_IMPLEMENTATION_PLAN.md)

Pembanding yang dapat dijalankan dan hasilnya dicatat dalam [baseline M0](WAILS_V3_M0_BASELINE.md).

Snapshot [`main` pada `b61766a`](https://github.com/c0del1ar/Agent1337/commit/b61766acd497b18602efa3c2de527db83a654f92), 1 Januari 2027. Commit hasil merge PR #122 dan kepala PR `a1a723a` memiliki Git tree yang identik (`5dccc8776826ad15c7ffbecfc0218dd5640418db`). Tabel metode di bawah tetap merekam pembanding v2. Perubahan untuk branch integrasi dicatat terpisah.

## Perubahan v3 di M3

Pada `6e468e8`, [service hasil generator](../../frontend/bindings/agent1337/app.ts) memiliki **157 metode**. Seluruh 156 signature Go pada [fixture v2](../../frontend/src/test/fixtures/wails-v2/signatures.txt) dipertahankan. Satu penambahan adalah [DesktopSnapshot() DesktopSnapshotView](../../desktop_binding.go) melalui [settings.ts](../../frontend/src/lib/wails/settings.ts). Adapter domain memanggil 156 metode. `DesktopAction` tetap dipanggil dari Go.

- `DesktopSnapshot` mengembalikan `recoveredTaskIds`, `asks` dan `elicitations`. Frontend mengubah slice nil menjadi daftar kosong. Hasil hanya berisi ID pemulihan dan formulir terbuka. Jawaban pengguna dan keputusan approval tidak disalin. `TaskList` tetap menjadi sumber approval.
- **29 nama event** tetap sama. Runtime meneruskan `event.data` sekali. `chat:turn_start.order` dan `activeTurn.order` mengurutkan giliran dalam satu proses. Nomor ini tidak menggantikan ID Run yang tersimpan. `activeTurn.playbackTruncated` menandai replay yang tidak lengkap.
- `chat:done` dengan `reason=error` dan `kind=stopped` menyatakan Stop. Run tersimpan sebagai `canceled` dan submission sebagai `interrupted`, sehingga Retry tersedia. Kegagalan provider mempertahankan klasifikasi error sendiri.
- Error Go terpilih membawa `cause.code`. [Adapter error](../../frontend/src/lib/wails/error.ts) meneruskan kode ke domain, menghapus cause dan menyaring pesan sebelum ditampilkan. `ChatSubmit` tanpa `messageId` menghasilkan `missing_receipt`.

Lihat [bukti dan batas pengujian M3](WAILS_V3_M3_CONTRACTS.md).

## Panggilan frontend ke Go

Pemeriksaan deklarasi metode ekspor `*App` dalam 31 file Go di root, dikurangi file tes, menghasilkan **156 nama**. Semua cocok dengan [App.d.ts v2](../../frontend/wailsjs/go/main/App.d.ts). Pembacaan AST TypeScript atas pemanggilan `callBinding` di modul domain menghasilkan **155 nama unik**, tanpa nama asing. `DesktopAction` digunakan dari Go pada klik toast dan tray. Pertahankan aksi itu dan tinjau secara eksplisit bila ingin menghapusnya dari API publik. Jangan menghapus otomatis karena tidak ada pemanggil TypeScript.

| Implementasi | Adapter di frontend | Jumlah | Metode |
|---|---|---:|---|
| [agents_binding.go](../../agents_binding.go) | [agents.ts](../../frontend/src/lib/wails/agents.ts), [chat.ts](../../frontend/src/lib/wails/chat.ts) | 5 | `AgentCancel`, `AgentList`, `AgentModeGet`, `AgentModeSet`, `AskUserRespond` |
| [artifacts_binding.go](../../artifacts_binding.go) | [artifacts.ts](../../frontend/src/lib/wails/artifacts.ts) | 2 | `ArtifactHex`, `ArtifactPreview` |
| [attachments_binding.go](../../attachments_binding.go) | [attachments.ts](../../frontend/src/lib/wails/attachments.ts) | 2 | `AttachmentPick`, `AttachmentPickFolder` |
| [browser_binding.go](../../browser_binding.go) | [browser.ts](../../frontend/src/lib/wails/browser.ts) | 4 | `BrowserLoginDone`, `BrowserLoginStart`, `BrowserLogout`, `BrowserStatus` |
| [chat_binding.go](../../chat_binding.go) | [chat.ts](../../frontend/src/lib/wails/chat.ts) | 11 | `ChatContinue`, `ChatContinueRun`, `ChatQueueList`, `ChatQueueRemove`, `ChatRetry`, `ChatRetryMessage`, `ChatRetrySave`, `ChatSend`, `ChatStop`, `ChatStopRun`, `ChatSubmit` |
| [chat_preview_binding.go](../../chat_preview_binding.go) | [attachments.ts](../../frontend/src/lib/wails/attachments.ts) | 5 | `ChatChoosePreview`, `ChatDraftAttachmentPreview`, `ChatOpenPreview`, `ChatPreview`, `ChatReleaseDraftAttachmentPreview` |
| [conversations_binding.go](../../conversations_binding.go) | [chat.ts](../../frontend/src/lib/wails/chat.ts) | 5 | `ConversationCreate`, `ConversationDelete`, `ConversationGet`, `ConversationList`, `ConversationSearch` |
| [custom_provider_binding.go](../../custom_provider_binding.go) | [providers.ts](../../frontend/src/lib/wails/providers.ts) | 6 | `CustomProviderActivate`, `CustomProviderDeactivate`, `CustomProviderModels`, `CustomProvidersList`, `CustomProvidersSaveWithRevision`, `ProviderPresets` |
| [desktop_binding.go](../../desktop_binding.go) | [settings.ts](../../frontend/src/lib/wails/settings.ts) | 4 | `DesktopAction`, `DesktopGet`, `DesktopSave`, `DesktopWindowState` |
| [findings_binding.go](../../findings_binding.go) | [findings.ts](../../frontend/src/lib/wails/findings.ts) | 7 | `FindingDetail`, `FindingSetState`, `FindingsDelete`, `FindingsExport`, `FindingsList`, `FindingsRender`, `FindingsSave` |
| [graph_binding.go](../../graph_binding.go) | [graph.ts](../../frontend/src/lib/wails/graph.ts) | 5 | `AssetCounts`, `AssetDetail`, `AssetsList`, `CoverageCounts`, `CoverageList` |
| [mcp_binding.go](../../mcp_binding.go) | [mcp.ts](../../frontend/src/lib/wails/mcp.ts) | 16 | `MCPElicitRespond`, `MCPImportParse`, `MCPOAuthConnect`, `MCPOAuthDisconnect`, `MCPOAuthStatus`, `MCPPresets`, `MCPPromptGet`, `MCPPrompts`, `MCPResourceRead`, `MCPResources`, `MCPServerDiag`, `MCPServerRestart`, `MCPServerTest`, `MCPServerTools`, `MCPSettings`, `MCPSettingsSave` |
| [mentions_binding.go](../../mentions_binding.go) | [attachments.ts](../../frontend/src/lib/wails/attachments.ts) | 1 | `ConversationMentions` |
| [playbook_inspect.go](../../playbook_inspect.go) | [playbooks.ts](../../frontend/src/lib/wails/playbooks.ts) | 2 | `PlaybookInspect`, `PlaybookValidate` |
| [playbooks_binding.go](../../playbooks_binding.go) | [playbooks.ts](../../frontend/src/lib/wails/playbooks.ts) | 4 | `PlaybookDelete`, `PlaybookList`, `PlaybookRun`, `PlaybookSave` |
| [private_session.go](../../private_session.go) | [chat.ts](../../frontend/src/lib/wails/chat.ts) | 1 | `ConversationCreatePrivate` |
| [programs_binding.go](../../programs_binding.go) | [scope.ts](../../frontend/src/lib/wails/scope.ts) | 7 | `AuthProfileVerify`, `AuthProfilesGet`, `AuthProfilesSave`, `BugHuntingStatus`, `ScopeGet`, `ScopeSave`, `ScopeSyncHackerOne` |
| [provider_binding.go](../../provider_binding.go) | [providers.ts](../../frontend/src/lib/wails/providers.ts) | 6 | `ProviderActivate`, `ProviderBalance`, `ProviderGet`, `ProviderModels`, `ProviderSetModel`, `ProviderTest` |
| [reports_binding.go](../../reports_binding.go) | [reports.ts](../../frontend/src/lib/wails/reports.ts) | 8 | `AuditExport`, `ConversationExportReport`, `ProjectCompareReports`, `ProjectExportReport`, `ProjectExportStix`, `ProjectReportOpen`, `ProjectReports`, `TaskExportReport` |
| [runs_binding.go](../../runs_binding.go) | [runs.ts](../../frontend/src/lib/wails/runs.ts) | 5 | `AgentListRecent`, `RunDetail`, `RunGet`, `RunList`, `RunSearch` |
| [scope_contract_binding.go](../../scope_contract_binding.go) | [scope.ts](../../frontend/src/lib/wails/scope.ts) | 2 | `AuthorizedScopeStatus`, `ScopeEvaluate` |
| [settings_binding.go](../../settings_binding.go) | [settings.ts](../../frontend/src/lib/wails/settings.ts) | 6 | `PathDenyGet`, `PathDenySet`, `SettingsGet`, `SettingsSave`, `ToolDenyGet`, `ToolDenySet` |
| [skills_binding.go](../../skills_binding.go) | [settings.ts](../../frontend/src/lib/wails/settings.ts) | 4 | `ChatSkills`, `SkillsList`, `SkillsOpenFolder`, `SkillsToggle` |
| [task_retry.go](../../task_retry.go) | [tasks.ts](../../frontend/src/lib/wails/tasks.ts) | 1 | `TaskRetry` |
| [tasks_binding.go](../../tasks_binding.go) | [tasks.ts](../../frontend/src/lib/wails/tasks.ts) | 13 | `EngagementSummary`, `TaskApprove`, `TaskArtifacts`, `TaskCancel`, `TaskDeny`, `TaskGet`, `TaskList`, `TaskLogTail`, `TaskLogs`, `TaskPause`, `TaskResultsPage`, `TaskResume`, `TaskSetDetection` |
| [tool_metadata_binding.go](../../tool_metadata_binding.go) | [tools.ts](../../frontend/src/lib/wails/tools.ts) | 2 | `ToolAvailability`, `ToolAvailabilityAll` |
| [tools_binding.go](../../tools_binding.go) | [tools.ts](../../frontend/src/lib/wails/tools.ts) | 2 | `DevRunTool`, `ToolList` |
| [traffic_binding.go](../../traffic_binding.go) | [traffic.ts](../../frontend/src/lib/wails/traffic.ts) | 4 | `EvidenceAttachmentPreview`, `EvidenceResolve`, `TrafficGet`, `TrafficList` |
| [workbench_binding.go](../../workbench_binding.go) | [workbench.ts](../../frontend/src/lib/wails/workbench.ts) | 9 | `WorkbenchArtifactPreview`, `WorkbenchArtifacts`, `WorkbenchFilePreview`, `WorkbenchFiles`, `WorkbenchTask`, `WorkbenchTaskArtifacts`, `WorkbenchTaskLogs`, `WorkbenchTaskResults`, `WorkbenchTasks` |
| [workspace_managed.go](../../workspace_managed.go) | [workspaces.ts](../../frontend/src/lib/wails/workspaces.ts) | 1 | `WorkspaceCreate` |
| [workspaces_binding.go](../../workspaces_binding.go) | [workspaces.ts](../../frontend/src/lib/wails/workspaces.ts) | 6 | `WorkspaceAdd`, `WorkspaceInfo`, `WorkspaceList`, `WorkspaceOpen`, `WorkspaceOpenRoot`, `WorkspaceRemove` |

## Event dan efek samping

[useRuntimeEvents.ts](../../frontend/src/app/runtime/useRuntimeEvents.ts) berlangganan 26 nama. Ada dua nama lain di luar hook dan satu event yang dipakai kebijakan desktop Go. Hitung nama unik dan bandingkan peran masing-masing. Jangan mewajibkan React berlangganan event yang hanya dibutuhkan notifikasi OS.

| Nama lengkap | Kontrak yang diuji |
|---|---|
| `task:created`, `task:status`, `task:progress`, `task:counters`, `task:log`, `task:results`, `task:gate_decision` | Buffer selama TaskList dimuat. Status terminal tetap terminal. Hasil dan log terikat ke task yang benar. |
| `workspace:recovered` | Task yang dipulihkan tetap terlihat bila event muncul sebelum React siap. |
| `chat:turn_start`, `chat:delta`, `chat:thought`, `chat:context`, `chat:tool`, `chat:reset`, `chat:retry`, `chat:done` | Urutan stream, notice, identitas pesan dan terminal per percakapan. Sertakan jalur error awal dari binding. |
| `chat:ask`, `chat:ask_closed`, `chat:queue` | Permintaan dijawab sekali. Penghapusan antrean harus memakai ID yang benar. |
| `mcp:elicit`, `mcp:elicit_closed` | Permintaan yang ditutup tidak boleh muncul kembali setelah snapshot terlambat. |
| `provider:status`, `agent:update`, `run:update`, `run:event`, `playbook:step` | Teruskan payload lengkap dan tangani update dari proses latar tanpa mengubah fokus. |
| `programs:delta` | Beberapa pelanggan di Sidebar, ProjectWorkspace, EmptyState dan hook terkait. Unmount satu pelanggan harus menyisakan yang lain. |
| `desktop:action` | [App.tsx](../../frontend/src/App.tsx) menerima aksi tray atau toast setelah UI siap. |
| `task:approval_required` | [desktopEvent](../../desktop_binding.go) mengolah notifikasi bersama `task:status`. Pertahankan pemeriksaan fokus, visibilitas dan preferensi. |

## Cara memeriksa kesetaraan saat implementasi

1. Bekukan snapshot dari SHA v2 yang benar-benar akan dirilis. Simpan nama, tipe, urutan argumen, hasil, error, field JSON opsional dan contoh nilai sintetis. Gunakan parser Go dan TypeScript agar signature multiline, literal objek dan tipe generik tetap terhitung.
2. Jalankan generator v3 dari root pada direktori khusus. Bandingkan fungsi service dengan snapshot dan pastikan pemetaan seluruh pemanggil domain bisa dikompilasi. Bandingkan nama logis dan perilaku. ID numerik internal generator boleh berbeda. Catat semua perubahan yang disengaja beserta persetujuan review.
3. Verifikasi di kedua arah melalui adapter asli. Panggilan dari React harus sampai ke implementasi yang dituju dan payload Go harus sampai ke handler frontend dalam bentuk yang diharapkan. Gunakan layanan lokal sintetis dan stub untuk operasi berefek samping. Jangan mengeksekusi semua metode secara buta.
4. Uji bentuk hasil paling rawan di bawah. Ulangi untuk mode dev dan production. Kaitkan bukti dengan SHA, platform, versi tool, perintah, hasil dan perbedaan yang disetujui.
5. Ketika menghapus `frontend/wailsjs`, ganti tautan ke deklarasi v2 di atas dengan permalink ke SHA acuan. Pertahankan tabel ini sebagai snapshot historis. Pemeriksaan CI berikutnya memakai kontrak aktif.

| Kasus | Input dan hasil yang wajib bertahan |
|---|---|
| Submit | `id`, `conversationId`, teks, urutan `attachmentIds`, `inputs` dan skill diteruskan persis. Receipt berisi `messageId` dan `createdAt`. Pengiriman ulang ID yang sama tidak menggandakan Run. |
| Reopen | `ConversationDetail` dengan field embedded, `activeTurn.playback[].payload` sebagai JSON dan receipt yang dipetakan ke pesan pengguna. Uji data kosong serta jawaban belum tersimpan. |
| Settings | Nilai string JSON di-encode satu kali. DesktopGet tetap membedakan dukungan platform dan mode dev. |
| Provider | Perubahan dengan revisi lama ditolak. Mask tetap mask. Error yang ditampilkan tidak mengandung token, konfigurasi mentah atau respons server sensitif. |
| Dialog | Bedakan Cancel, pilihan valid, kegagalan dialog dan file yang berubah. Tidak ada penulisan setelah Cancel. |
| Tabel dan hasil | Array nil, nol, boolean false, total halaman, byte count, Unicode dan waktu tidak berubah arti. |
| Kegagalan koneksi UI | Desktop menampilkan error bila binding hilang. Tes browser mandiri hanya memakai fallback yang dipilih secara eksplisit. |
