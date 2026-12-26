import { Fragment, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { ChevronDownIcon, ChevronRightIcon, SearchIcon } from "../icons";
import { conversationGet, taskResults, type ResultRow } from "../../lib/wails";
import { usePromoteStore } from "../../stores/promoteStore";
import { toast } from "../../stores/toastStore";
import {
  resetLiveResults,
  seedLiveResults,
  useTaskStore,
} from "../../stores/taskStore";
import { extraFacts, groupByTarget, parseExtra } from "../../lib/resultExtra";
import { EMPTY_RESULTS } from "./constants";

const RESULT_PAGE = 50;

/**
 * LIVE_RESULT_MAX: jumlah baris live yang ditahan drawer saat run berjalan.
 * Sama dengan batas buffer store — keduanya harus sepakat, kalau tidak
 * seed awal akan langsung terpotong.
 */
const LIVE_RESULT_MAX = 500;

/**
 * GROUP_LIMIT: tampilan per-host tidak dipaginasi seperti tabel datar —
 * memotong per halaman akan memecah satu host jadi dua grup. Jadi mode
 * ini memuat satu blok besar dan menambahkannya bertahap lewat
 * "Load more".
 */
const GROUP_LIMIT = 500;

type SortDir = "asc" | "desc";

/** Machine state values → plain language for the filter and pills. */
const RESULT_STATE_LABELS: Record<string, string> = {
  live: "live host",
  open: "port open",
  responded: "responded",
  checked: "checked",
  no_response: "no response",
  closed: "closed",
  error: "error",
  found: "found",
  account: "account found",
  none: "not found",
  not_found: "not found",
  crawled: "crawled",
  fail: "failed",
  pass: "passed",
  warn: "warning",
  skip: "skipped",
  resolved: "resolved",
  rejected: "rejected",
  banner: "banner",
  repo: "repo found",
  profile: "profile found",
  candidate_redirect: "redirect",
  invalid: "invalid",
  unknown: "unknown",
};

function resultStateLabel(state: string): string {
  return RESULT_STATE_LABELS[state] ?? state.replace(/_/g, " ");
}

/**
 * ResultDetailRow — isi kolom `extra` untuk satu baris hasil.
 *
 * Tool menulis JSON yang berbeda-beda ke kolom ini; fakta yang dikenal
 * ditampilkan sebagai pasangan label/nilai, dan JSON mentahnya tetap
 * tersedia supaya tidak ada data yang tersembunyi dari user.
 */
function ResultDetailRow({
  row,
  parsed,
  colSpan,
  expanded,
}: {
  row: ResultRow;
  parsed: Record<string, unknown> | null;
  colSpan: number;
  expanded: boolean;
}) {
  const facts = useMemo(() => (parsed ? extraFacts(parsed) : []), [parsed]);
  const [showRaw, setShowRaw] = useState(false);

  if (!expanded) return null;

  return (
    <tr className="result-detail-row">
      <td colSpan={colSpan}>
        <div className="result-detail-body">
          {facts.length > 0 && (
            <dl className="result-facts">
              {facts.map((f) => (
                <div key={f.label} className="result-fact">
                  <dt>{f.label}</dt>
                  <dd className={`result-fact-value${f.tone ? ` is-${f.tone}` : ""}`}>{f.value}</dd>
                </div>
              ))}
            </dl>
          )}
          {parsed ? (
            <>
              <button
                type="button"
                className="result-raw-toggle"
                aria-expanded={showRaw}
                onClick={() => setShowRaw((v) => !v)}
              >
                {showRaw ? <ChevronDownIcon size={11} /> : <ChevronRightIcon size={11} />}
                {showRaw ? "Hide raw JSON" : "Show raw JSON"}
              </button>
              {showRaw && <pre className="result-raw mono">{JSON.stringify(parsed, null, 2)}</pre>}
            </>
          ) : (
            <span className="text-muted">
              {row.extra
                ? "This row's extra data is not valid JSON."
                : "This tool recorded no extra data for this row."}
            </span>
          )}
        </div>
      </td>
    </tr>
  );
}

export function ResultsTab({ taskId, active }: { taskId: string; active: boolean }) {
  const task = useTaskStore((s) => s.tasks[taskId]);
  const promote = usePromoteStore((r) => r.request);
  const [rows, setRows] = useState<ResultRow[]>([]);
  const [total, setTotal] = useState(0);
  const [page, setPage] = useState(0);
  const [state, setState] = useState("");
  const [search, setSearch] = useState("");
  const [sortBy, setSortBy] = useState<"target" | "port" | "state" | "dur_ms" | "seq">("seq");
  const [sortDir, setSortDir] = useState<SortDir>("asc");
  const [loaded, setLoaded] = useState(false);
  // "flat" = tabel per baris; "hosts" = pohon host → port/layanan.
  const [mode, setMode] = useState<"flat" | "hosts">("flat");
  const [groupLimit, setGroupLimit] = useState(GROUP_LIMIT);
  const [expanded, setExpanded] = useState<ReadonlySet<number>>(new Set());
  const [collapsedHosts, setCollapsedHosts] = useState<ReadonlySet<string>>(new Set());
  const reqRef = useRef(0);

  const load = useCallback(() => {
    const req = ++reqRef.current;
    // Mode per-host selalu urut target: baris satu host harus bersebelahan,
    // kalau tidak grupnya terpecah dan pohonnya berbohong.
    const query =
      mode === "hosts"
        ? { state, search, sortBy: "target" as const, sortDir: "asc" as const }
        : { state, search, sortBy, sortDir };
    const offset = mode === "hosts" ? 0 : page * RESULT_PAGE;
    const limit = mode === "hosts" ? groupLimit : RESULT_PAGE;
    taskResults(taskId, offset, limit, query)
      .then((r) => {
        if (req !== reqRef.current) return;
        setRows(r.rows);
        setTotal(r.total);
      })
      .catch(() => undefined)
      .finally(() => {
        if (req === reqRef.current) setLoaded(true);
      });
  }, [taskId, page, state, search, sortBy, sortDir, mode, groupLimit]);

  useEffect(() => {
    reqRef.current++;
    setRows([]);
    setTotal(0);
    setPage(0);
    setState("");
    setSearch("");
    setMode("flat");
    setGroupLimit(GROUP_LIMIT);
    setExpanded(new Set());
    setCollapsedHosts(new Set());
    setLoaded(false);
  }, [taskId]);

  useEffect(() => {
    load();
    return () => {
      reqRef.current++;
    };
  }, [load]);

  // ---- live feed ---------------------------------------------------------
  // Selama run berjalan, baris datang lewat event task:results dan
  // ditampilkan langsung. Begitu run selesai, buffer live dibuang dan DB
  // menjadi satu-satunya sumber: hitungan total dan paginasi hanya akurat
  // setelah semua baris tertulis.
  const liveRows = useTaskStore((s) => s.liveResults[taskId] ?? EMPTY_RESULTS);

  // Promote-to-finding (#22): pra-isi editor temuan dari satu baris
  // hasil; proyek diambil dari percakapan task. Umum (tanpa proyek) →
  // toast menjelaskan, bukan gagal diam-diam.
  const promoteRow = async (row: ResultRow) => {
    if (!task) return;
    let wsId = "";
    if (task.conversationId) {
      const conv = await conversationGet(task.conversationId);
      wsId = conv?.workspaceId ?? "";
    }
    if (!wsId) {
      toast.info("Finding needs a project", "This task's conversation has no project attached.");
      return;
    }
    const extra = parseExtra(row.extra);
    const sev = String(
      (extra?.["severity"] as string) ?? (extra?.["cvss_severity"] as string) ?? "medium",
    ).toLowerCase();
    const severity = ["critical", "high", "medium", "low", "info"].includes(sev) ? sev : "medium";
    promote({
      projectId: wsId,
      draft: {
        id: "",
        projectId: wsId,
        title: `${task.tool}: ${row.state} @ ${row.target}`,
        severity,
        asset: row.target,
        bodyMd: [row.detail ? `Tool detail: ${row.detail}` : "", `Row state: ${row.state}`]
          .filter(Boolean)
          .join("\n\n"),
        evidence: "[]",
        sourceTool: task.tool,
        createdAt: 0,
        updatedAt: 0,
      },
    });
  };
  const live = active;
  // Seq ditugaskan berurutan per task mulai dari 1, jadi seq tertinggi
  // adalah jumlah baris yang sudah dipancarkan — total yang benar tanpa
  // perlu query COUNT pada setiap event.
  const liveTotal = useMemo(
    () => liveRows.reduce((max, r) => (r.seq > max ? r.seq : max), 0),
    [liveRows],
  );

  // Seed sekali saat drawer dibuka untuk task yang sudah berjalan: tanpa
  // ini, baris yang dipancarkan sebelum drawer dibuka tidak pernah muncul
  // sampai run selesai.
  const seededRef = useRef<string | null>(null);
  useEffect(() => {
    if (!live) {
      seededRef.current = null;
      return;
    }
    if (seededRef.current === taskId) return;
    seededRef.current = taskId;
    taskResults(taskId, 0, LIVE_RESULT_MAX, { sortBy: "seq", sortDir: "desc" })
      .then((r) => seedLiveResults(taskId, r.rows))
      .catch(() => undefined);
  }, [taskId, live]);

  // Transisi running → selesai: buang buffer live, muat dari DB.
  const wasLiveRef = useRef({ taskId, live });
  useEffect(() => {
    const prev = wasLiveRef.current;
    if (prev.taskId === taskId && prev.live && !live) {
      resetLiveResults(taskId);
      load();
    }
    wasLiveRef.current = { taskId, live };
  }, [live, taskId, load]);

  // Tampilan live menyaring dan mengurutkan di klien: buffer sudah dibatasi
  // LIVE_RESULT_MAX, dan menembak query per ketikan pada run yang sedang
  // menulis justru menambah beban DB tanpa manfaat.
  const displayed = useMemo(() => {
    if (!live) return rows;
    const q = search.trim().toLowerCase();
    const filtered = liveRows.filter((r) => {
      if (state && r.state !== state) return false;
      if (!q) return true;
      return r.target.toLowerCase().includes(q) || (r.detail ?? "").toLowerCase().includes(q);
    });
    const dir = sortDir === "desc" ? -1 : 1;
    const key = (r: ResultRow) =>
      sortBy === "target"
        ? r.target
        : sortBy === "port"
          ? r.port ?? 0
          : sortBy === "state"
            ? r.state
            : sortBy === "dur_ms"
              ? r.durMs ?? 0
              : r.seq;
    return [...filtered].sort((a, b) => {
      const ka = key(a);
      const kb = key(b);
      if (ka === kb) return a.seq - b.seq;
      return (ka < kb ? -1 : 1) * dir;
    });
  }, [live, rows, liveRows, state, search, sortBy, sortDir]);

  // Ganti mode/filter = kembali ke halaman pertama supaya offset lama
  // tidak menunjuk ke baris yang sudah tidak ada.
  const resetView = () => {
    setPage(0);
    setExpanded(new Set());
    setCollapsedHosts(new Set());
  };

  const pages = Math.max(1, Math.ceil(total / RESULT_PAGE));
  const filtering = Boolean(state || search.trim());
  // Saat live, semua angka dan baris berasal dari buffer; sesudah selesai
  // dari halaman DB. Satu variabel supaya kedua jalur tidak bercampur.
  const shownTotal = live ? liveTotal : total;
  const groups = useMemo(() => groupByTarget(displayed), [displayed]);
  // Parse sekali per halaman: baris dipakai dua kali (cek tombol buka +
  // isi panel), dan JSON.parse di setiap render untuk 500 baris terasa.
  const extraBySeq = useMemo(() => {
    const map = new Map<number, Record<string, unknown>>();
    for (const r of displayed) {
      const parsed = parseExtra(r.extra);
      if (parsed) map.set(r.seq, parsed);
    }
    return map;
  }, [displayed]);
  const COLS = 7; // + kolom aksi Finding (promote)

  const toggleRow = (seq: number) =>
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(seq)) next.delete(seq);
      else next.add(seq);
      return next;
    });

  const toggleHost = (host: string) =>
    setCollapsedHosts((prev) => {
      const next = new Set(prev);
      if (next.has(host)) next.delete(host);
      else next.add(host);
      return next;
    });

  const sortable = mode === "flat";
  const columns = [
    ["target", "Target", "What was scanned or checked"],
    ["port", "Port", "Network port, when the tool reports one"],
    ["state", "Outcome", "The result for this row"],
    ["seq", "Detail", "What the tool observed"],
    ["dur_ms", "Time", "How long this row took, in milliseconds"],
  ] as const;

  return (
    <div className="drawer-section drawer-section--results">
      <div className="drawer-panel">
        <div className="drawer-panel-head">
          <span className="section-label">What this run found</span>
          {live && (
            <span className="results-live mono" title="Rows appear as the tool records them">
              <span className="signal-led is-live" />
              live
            </span>
          )}
          <span className="drawer-rule" />
          <span className="drawer-block-meta mono">
            {shownTotal.toLocaleString()} {shownTotal === 1 ? "row" : "rows"}
            {mode === "hosts" && groups.length > 0 ? ` · ${groups.length} hosts` : ""}
            {live && liveRows.length < liveTotal ? ` · showing latest ${liveRows.length}` : ""}
          </span>
        </div>
        <div className="results-toolbar">
          <div className="drawer-search">
            <SearchIcon size={12} className="drawer-search-icon" />
            <input
              className="input mono"
              placeholder="search a host, domain, or URL…"
              value={search}
              onChange={(e) => {
                resetView();
                setSearch(e.target.value);
              }}
              aria-label="Search results"
            />
          </div>
          <select
            className="select"
            value={state}
            onChange={(e) => {
              resetView();
              setState(e.target.value);
            }}
            aria-label="Filter state"
            title="Show only rows with this outcome"
          >
            <option value="">Any result</option>
            <optgroup label="Found something">
              <option value="found">found</option>
              <option value="account">account found</option>
              <option value="profile">profile found</option>
              <option value="repo">repo found</option>
              <option value="open">port open</option>
              <option value="live">live host</option>
              <option value="responded">responded</option>
              <option value="pass">passed</option>
            </optgroup>
            <optgroup label="Nothing found">
              <option value="none">not found</option>
              <option value="not_found">not found (alt)</option>
              <option value="no_response">no response</option>
              <option value="closed">closed</option>
              <option value="skip">skipped</option>
              <option value="invalid">invalid</option>
            </optgroup>
            <optgroup label="Problems">
              <option value="error">error</option>
              <option value="fail">failed</option>
              <option value="warn">warning</option>
              <option value="rejected">rejected</option>
            </optgroup>
          </select>
          <div className="results-mode" role="group" aria-label="Result layout">
            <button
              type="button"
              className={`btn btn--ghost${mode === "flat" ? " is-selected" : ""}`}
              aria-pressed={mode === "flat"}
              onClick={() => {
                resetView();
                setMode("flat");
              }}
              title="One row per result"
            >
              Rows
            </button>
            <button
              type="button"
              className={`btn btn--ghost${mode === "hosts" ? " is-selected" : ""}`}
              aria-pressed={mode === "hosts"}
              onClick={() => {
                resetView();
                setMode("hosts");
              }}
              title="Group results under their host"
            >
              By host
            </button>
          </div>
          {live ? (
            // Paginasi tidak berlaku selama run berjalan: offset halaman
            // akan menunjuk ke baris yang bergeser setiap flush, dan
            // "load more" pada data yang masih tumbuh tidak stabil.
            <>
              <span className="text-muted drawer-page-meta mono">
                streaming · newest {liveRows.length}
              </span>
              <div className="spacer" />
            </>
          ) : mode === "flat" ? (
            <>
              <span className="text-muted drawer-page-meta mono">
                page {page + 1} of {pages}
              </span>
              <div className="spacer" />
              <div className="drawer-pager">
                <button className="btn btn--ghost" disabled={page === 0} onClick={() => setPage(page - 1)}>
                  ‹ Prev
                </button>
                <button
                  className="btn btn--ghost"
                  disabled={page + 1 >= pages}
                  onClick={() => setPage(page + 1)}
                >
                  Next ›
                </button>
              </div>
            </>
          ) : (
            <>
              <span className="text-muted drawer-page-meta mono">grouped by host</span>
              <div className="spacer" />
              {rows.length < total && (
                <button
                  type="button"
                  className="btn btn--ghost"
                  onClick={() => setGroupLimit((n) => n + GROUP_LIMIT)}
                >
                  Load more
                </button>
              )}
            </>
          )}
        </div>
        <div className="result-table-wrap">
          <table className="result-table mono">
            <thead>
              <tr>
                <th className="result-expand-col" aria-label="Details" />
                {columns.map(([key, label, hint]) => (
                  <th
                    key={key}
                    className={`col-${key}` + (sortable ? " th-sort" : "")}
                    title={sortable ? hint : undefined}
                    onClick={
                      sortable
                        ? () => {
                            if (sortBy === key) setSortDir(sortDir === "asc" ? "desc" : "asc");
                            else {
                              setSortBy(key as typeof sortBy);
                              setSortDir("asc");
                            }
                            setPage(0);
                          }
                        : undefined
                    }
                  >
                    {label}
                    {sortable && sortBy === key ? (sortDir === "asc" ? " ↑" : " ↓") : ""}
                  </th>
                ))}
                <th className="col-actions" aria-label="Actions" />
              </tr>
            </thead>
            <tbody>
              {mode === "flat"
                ? displayed.map((r) => {
                    const hasExtra = extraBySeq.has(r.seq);
                    return (
                      <Fragment key={r.seq}>
                        <tr>
                          <td className="result-expand-col">
                            {hasExtra && (
                              <button
                                type="button"
                                className="result-expand-btn"
                                aria-expanded={expanded.has(r.seq)}
                                aria-label={`${expanded.has(r.seq) ? "Hide" : "Show"} details for ${r.target}${
                                  r.port ? `:${r.port}` : ""
                                }`}
                                onClick={() => toggleRow(r.seq)}
                              >
                                {expanded.has(r.seq) ? (
                                  <ChevronDownIcon size={11} />
                                ) : (
                                  <ChevronRightIcon size={11} />
                                )}
                              </button>
                            )}
                          </td>
                          <td className="col-target" data-label="Target">{r.target}</td>
                          <td className="col-port" data-label="Port">{r.port || "—"}</td>
                          <td className="col-state" data-label="Outcome">
                            <span className={`state state--${r.state}`}>{resultStateLabel(r.state)}</span>
                          </td>
                          <td className="col-detail result-detail" data-label="Detail">{r.detail}</td>
                          <td className="col-dur" data-label="Time">{r.durMs || ""}</td>
                          <td className="col-actions" data-label="Action">
                            <button
                              type="button"
                              className="btn btn--ghost"
                              title="Promote this result row to a structured finding (opens the project's Findings panel)"
                              onClick={() => void promoteRow(r)}
                            >
                              Finding
                            </button>
                          </td>
                        </tr>
                        <ResultDetailRow
                          row={r}
                          parsed={extraBySeq.get(r.seq) ?? null}
                          colSpan={COLS}
                          expanded={expanded.has(r.seq)}
                        />
                      </Fragment>
                    );
                  })
                : groups.map((g) => {
                    const open = !collapsedHosts.has(g.target);
                    return (
                      <Fragment key={g.target}>
                        <tr className="result-group-head">
                          <td className="result-expand-col">
                            <button
                              type="button"
                              className="result-expand-btn"
                              aria-expanded={open}
                              aria-label={`${open ? "Collapse" : "Expand"} ${g.target}`}
                              onClick={() => toggleHost(g.target)}
                            >
                              {open ? <ChevronDownIcon size={11} /> : <ChevronRightIcon size={11} />}
                            </button>
                          </td>
                          <td colSpan={COLS - 1}>
                            <span className="result-group-host">{g.target}</span>
                            <span className="result-group-count">
                              {g.rows.length} {g.rows.length === 1 ? "result" : "results"}
                            </span>
                          </td>
                        </tr>
                        {open &&
                          g.rows.map((r) => {
                            const hasExtra = extraBySeq.has(r.seq);
                            return (
                              <Fragment key={r.seq}>
                                <tr className="result-child">
                                  <td className="result-expand-col">
                                    {hasExtra && (
                                      <button
                                        type="button"
                                        className="result-expand-btn"
                                        aria-expanded={expanded.has(r.seq)}
                                        aria-label={`${
                                          expanded.has(r.seq) ? "Hide" : "Show"
                                        } details for ${r.target}${r.port ? `:${r.port}` : ""}`}
                                        onClick={() => toggleRow(r.seq)}
                                      >
                                        {expanded.has(r.seq) ? (
                                          <ChevronDownIcon size={11} />
                                        ) : (
                                          <ChevronRightIcon size={11} />
                                        )}
                                      </button>
                                    )}
                                  </td>
                                  <td className="col-target result-child-target" data-label="Target">{r.target}</td>
                                  <td className="col-port" data-label="Port">{r.port || "—"}</td>
                                  <td className="col-state" data-label="Outcome">
                                    <span className={`state state--${r.state}`}>
                                      {resultStateLabel(r.state)}
                                    </span>
                                  </td>
                                  <td className="col-detail result-detail" data-label="Detail">{r.detail}</td>
                                  <td className="col-dur" data-label="Time">{r.durMs || ""}</td>
                                  <td className="col-actions" data-label="Action">
                                    <button
                                      type="button"
                                      className="btn btn--ghost"
                                      title="Promote this result row to a structured finding"
                                      onClick={() => void promoteRow(r)}
                                    >
                                      Finding
                                    </button>
                                  </td>
                                </tr>
                                <ResultDetailRow
                                  row={r}
                                  parsed={extraBySeq.get(r.seq) ?? null}
                                  colSpan={COLS}
                                  expanded={expanded.has(r.seq)}
                                />
                              </Fragment>
                            );
                          })}
                      </Fragment>
                    );
                  })}
              {displayed.length === 0 && (
                <tr>
                  <td colSpan={COLS}>
                    <div className="result-empty">
                      {live ? (
                        filtering ? (
                          <>
                            <strong>No rows match this filter</strong>
                            <span>
                              The run is still going; rows that match will appear here as they
                              arrive.
                            </span>
                          </>
                        ) : (
                          <>
                            <strong>Waiting for the first result…</strong>
                            <span>
                              Rows appear here the moment the tool records them. Logs are on the
                              Logs tab.
                            </span>
                          </>
                        )
                      ) : loaded ? (
                        <>
                          <strong>
                            {filtering ? "No rows match this filter" : "This run did not record any rows"}
                          </strong>
                          <span>
                            {filtering
                              ? "Clear the search and the outcome filter to see everything the tool returned."
                              : "Some tools only write logs and files instead of structured results. Check the Logs and Files tabs."}
                          </span>
                          {filtering && (
                            <button
                              type="button"
                              className="btn btn--ghost"
                              onClick={() => {
                                resetView();
                                setSearch("");
                                setState("");
                              }}
                            >
                              Clear filters
                            </button>
                          )}
                        </>
                      ) : (
                        <span>Loading results…</span>
                      )}
                    </div>
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
