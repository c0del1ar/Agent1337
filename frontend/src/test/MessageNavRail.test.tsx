import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { ChatArea } from "../components/ChatArea";
import { useChatStore } from "../stores/chatStore";
import type { ChatContextEvent, ChatMessageRow } from "../lib/wails";

/**
 * Rail riwayat: peta pesan user di tepi kanan chat. Klik satu tanda
 * berarti lompat ke pesan itu — perilaku yang lazim di harness agent
 * (garis putus-putus di samping riwayat panjang).
 */

function msg(over: Partial<ChatMessageRow> & { id: string }): ChatMessageRow {
  return {
    conversationId: "c1",
    role: "user",
    content: "hello",
    createdAt: 1700000000,
    ...over,
  } as ChatMessageRow;
}

function conversation(n: number): ChatMessageRow[] {
  const rows: ChatMessageRow[] = [];
  for (let i = 0; i < n; i++) {
    rows.push(msg({ id: `u${i}`, role: "user", content: `question ${i}`, createdAt: 1700000000 + i * 2 }));
    rows.push(
      msg({ id: `a${i}`, role: "assistant", content: `answer ${i}`, createdAt: 1700000000 + i * 2 + 1 }),
    );
  }
  return rows;
}

function mount(rows: ChatMessageRow[]) {
  useChatStore.setState(useChatStore.getInitialState(), true);
  useChatStore.getState().setActive({
    id: "c1",
    title: "T",
    createdAt: 1,
    updatedAt: 1,
    messages: rows,
  });
  return render(<ChatArea busy={false} onRetry={() => undefined} onContinue={() => undefined} />);
}

/**
 * The production UI formats numbers with the user's locale (toLocaleString
 * with no explicit locale). Expectations are built the SAME way, so they
 * stay exact under any host locale (id_ID renders 9.001, en_US renders
 * 9,001) instead of assuming one separator.
 */
const fmt = (n: number) => n.toLocaleString();

describe("message history rail", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("shows one mark per user message, ignoring assistant replies", () => {
    mount(conversation(3));
    expect(screen.getByRole("navigation", { name: /message history/i })).toBeInTheDocument();
    const toggle = screen.getByRole("button", { name: "History" });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("button", { name: /jump to message/i })).toBeNull();
    fireEvent.click(toggle);
    expect(screen.getAllByRole("button", { name: /jump to message/i })).toHaveLength(3);
    // Isi pesan assistant tidak menghasilkan tanda.
    expect(screen.queryByLabelText(/answer 0/i)).toBeNull();
  });

  it("stays out of the way for a short conversation", () => {
    mount(conversation(1));
    expect(screen.queryByRole("navigation", { name: /message history/i })).toBeNull();
  });

  it("scrolls to the clicked user message", () => {
    const { container } = mount(conversation(4));
    const scroll = container.querySelector(".chat-scroll") as HTMLElement;
    const scrollTo = vi.fn();
    // jsdom tidak mengimplementasikan scroll; catat target lompatannya.
    Object.defineProperty(scroll, "scrollTo", { value: scrollTo, writable: true });

    const target = container.querySelector('[data-nav-anchor="u2"]') as HTMLElement;
    expect(target).not.toBeNull();
    target.getBoundingClientRect = () =>
      ({ top: 400, bottom: 440, left: 0, right: 0, width: 0, height: 40, x: 0, y: 400, toJSON: () => ({}) }) as DOMRect;
    scroll.getBoundingClientRect = () =>
      ({ top: 100, bottom: 700, left: 0, right: 0, width: 0, height: 600, x: 0, y: 100, toJSON: () => ({}) }) as DOMRect;
    scroll.scrollTop = 50;

    fireEvent.click(screen.getByRole("button", { name: "History" }));
    fireEvent.click(screen.getByRole("button", { name: /jump to message 3/i }));

    // 400 - 100 + 50 - 12 = 338
    expect(scrollTo).toHaveBeenCalledWith(expect.objectContaining({ top: 338 }));
  });

  it("marks the message the reader is looking at", () => {
    const { container } = mount(conversation(3));
    const scroll = container.querySelector(".chat-scroll") as HTMLElement;
    scroll.getBoundingClientRect = () =>
      ({ top: 0, bottom: 600, left: 0, right: 0, width: 0, height: 600, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect;

    const first = container.querySelector('[data-nav-anchor="u0"]') as HTMLElement;
    const second = container.querySelector('[data-nav-anchor="u1"]') as HTMLElement;
    const third = container.querySelector('[data-nav-anchor="u2"]') as HTMLElement;
    first.getBoundingClientRect = () =>
      ({ top: -200, bottom: -160, left: 0, right: 0, width: 0, height: 40, x: 0, y: -200, toJSON: () => ({}) }) as DOMRect;
    second.getBoundingClientRect = () =>
      ({ top: 20, bottom: 60, left: 0, right: 0, width: 0, height: 40, x: 0, y: 20, toJSON: () => ({}) }) as DOMRect;
    // Masih di bawah viewport — belum boleh dianggap "sedang dibaca".
    third.getBoundingClientRect = () =>
      ({ top: 300, bottom: 340, left: 0, right: 0, width: 0, height: 40, x: 0, y: 300, toJSON: () => ({}) }) as DOMRect;

    act(() => {
      scroll.dispatchEvent(new Event("scroll"));
    });

    fireEvent.click(screen.getByRole("button", { name: "History" }));
    const marks = screen.getAllByRole("button", { name: /jump to message/i });
    expect(marks[1].getAttribute("aria-current")).toBe("true");
    expect(marks[0].getAttribute("aria-current")).toBeNull();
  });

  it("shows the last request's context details and jumps to a summarized message", () => {
    const { container } = mount(conversation(3));
    const store = useChatStore.getState();
    const notice = {
      convId: "c1", runId: "active", estimatedTokens: 2800, inputBudget: 16000,
      omittedMessages: 2, compactedMessages: 1, summaryThrough: "u0",
      omittedRange: { firstMessageId: "u0", lastMessageId: "a0" },
      currentInputs: [
        { name: "notes.md", kind: "excerpt" as const, truncated: true, bytes: 512 },
        { name: "figure.png", kind: "reference" as const },
      ],
      summaryRefresh: "failed" as const,
    };
    act(() => {
      store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" });
      store.applyContextNotice({ ...notice, runId: "stale" });
    });
    expect(screen.queryByText("Context adjusted for this turn")).not.toBeInTheDocument();
    act(() => store.applyContextNotice(notice));
    act(() => store.applyLocalUser("c1", "Late acknowledgement for the current turn", { id: "current-user" }));
    expect(screen.getByText("Context adjusted for this turn")).toBeVisible();
    act(() => store.applyLocalUser("c1", "Next question", { id: "queued-user", submissionState: "queued" }));
    fireEvent.click(screen.getByText("Context adjusted for this turn"));
    expect(screen.getByText(/Excerpt included/)).toHaveTextContent(`${fmt(512)} bytes`);
    expect(screen.getByText(/Reference only/)).toHaveTextContent("figure.png");
    expect(screen.getByText(/could not be refreshed/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Show last omitted message" })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Show last summarized message" }));
    expect(container.querySelector('[data-nav-anchor="u0"]')).toHaveFocus();
    expect(screen.getByRole("button", { name: "Jump to latest messages" })).toBeInTheDocument();

    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "incompatible", compactedMessages: 0 }));
    expect(screen.getByText(/can’t read the saved summary/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Show last summarized message" })).not.toBeInTheDocument();

    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "budget_skipped", compactedMessages: 0 }));
    expect(screen.getByText(/wasn’t room for the saved summary/)).toBeInTheDocument();

    // The saved summary could not be READ from local storage. The notice
    // reports the device read failure without claiming whether the provider
    // was contacted or whether a summary was included; those are separate
    // facts (the builder may already have included a previous digest, or a
    // summary call may already have happened). No pause, no failed-request copy.
    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "unavailable", compactedMessages: 0 }));
    const unreadable = screen.getByText(/could not be read from this device/);
    expect(unreadable).toHaveTextContent("The saved summary could not be read from this device for this turn.");
    expect(unreadable).not.toHaveTextContent("Nothing was asked of the provider");
    expect(unreadable).not.toHaveTextContent("runs without it");
    expect(screen.queryByText(/could not be refreshed/)).not.toBeInTheDocument();
    expect(screen.queryByText(/paused briefly/)).not.toBeInTheDocument();
    expect(screen.queryByText(/could not be saved on this device/)).not.toBeInTheDocument();
    expect(screen.queryByText(/A saved summary based on/)).not.toBeInTheDocument();

    // Counterexample timing: a failure on the second read (after the builder
    // already included the previous digest) reports the same read failure,
    // and inclusion is communicated separately by the counts.
    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "unavailable", compactedMessages: 1 }));
    expect(screen.getByText(/could not be read from this device/)).not.toHaveTextContent("Nothing was asked of the provider");
    expect(screen.getByText(/A saved summary based on 1 message was included/)).toBeInTheDocument();

    // Counterexample timing: a failure rebuilding after a successful summary
    // call has no included summary (compactedMessages=0) but the provider was
    // still called for the refresh; the notice must not claim otherwise.
    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "unavailable", compactedMessages: 0 }));
    expect(screen.getByText(/could not be read from this device/)).not.toHaveTextContent("runs without the saved summary");
    expect(screen.queryByText(/A saved summary based on/)).not.toBeInTheDocument();

    // The provider wrote a new summary but the local save failed (Stop,
    // disk full). Honest: not a provider failure, no pause promised, and the
    // previous saved summary is what the turn still uses.
    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "unsaved", compactedMessages: 1 }));
    expect(screen.getByText(/could not be saved on this device/)).toHaveTextContent("This turn uses the previous saved summary.");
    expect(screen.queryByText(/could not be refreshed/)).not.toBeInTheDocument();
    expect(screen.queryByText(/paused briefly/)).not.toBeInTheDocument();
    expect(screen.getByText(/A saved summary based on 1 message was included/)).toBeInTheDocument();

    act(() => store.applyTurnStart({ convId: "c1", runId: "next", msgId: "next-response" }));
    expect(screen.queryByText("Context adjusted for this turn")).not.toBeInTheDocument();
  });

  it("conditions the unsaved and budget notices on the actual payload", () => {
    mount(conversation(3));
    const store = useChatStore.getState();
    const notice = {
      convId: "c1", runId: "active", estimatedTokens: 2800, inputBudget: 16000,
      omittedMessages: 3, compactedMessages: 0,
      summaryRefresh: "failed" as const,
    };
    act(() => {
      store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" });
      // First-ever save failed: no prior saved summary exists (compactedMessages=0).
      store.applyContextNotice({ ...notice, summaryRefresh: "unsaved", compactedMessages: 0 });
    });
    fireEvent.click(screen.getByText("Context adjusted for this turn"));
    expect(screen.getByText(/could not be saved on this device/)).toHaveTextContent("This turn has no saved summary included.");
    expect(screen.getByText(/could not be saved on this device/)).not.toHaveTextContent("previous saved summary");
    expect(screen.queryByText(/A saved summary based on/)).not.toBeInTheDocument();

    // A save failed after a prior saved summary was actually included.
    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "unsaved", compactedMessages: 2 }));
    expect(screen.getByText(/could not be saved on this device/)).toHaveTextContent("This turn uses the previous saved summary.");
    expect(screen.getByText(/A saved summary based on 2 messages was included/)).toBeInTheDocument();

    // Skipping a previous digest for space: no digest was included.
    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "budget_skipped", compactedMessages: 0 }));
    expect(screen.getByText(/wasn’t room for the saved summary/)).toBeInTheDocument();

    // A budget rejection of a NEW refresh while an older summary IS included:
    // the saved summary is still included; only the refresh was skipped.
    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "refresh_budget_skipped", compactedMessages: 2 }));
    expect(screen.getByText(/wasn’t room to refresh the saved summary/)).toHaveTextContent("the previous saved summary is still included");
    expect(screen.getByText(/A saved summary based on 2 messages was included/)).toBeInTheDocument();
    expect(screen.queryByText(/There wasn’t room for the saved summary after including/)).not.toBeInTheDocument();

    // A budget rejection of a new refresh with no prior summary included.
    act(() => store.applyContextNotice({ ...notice, summaryRefresh: "refresh_budget_skipped", compactedMessages: 0 }));
    expect(screen.getByText(/wasn’t room to create a saved summary/)).toBeInTheDocument();
    expect(screen.queryByText(/still included/)).not.toBeInTheDocument();
  });

  const inTurnEvent = (
    over: Partial<ChatContextEvent["inTurn"]> & { revision: number },
    runId = "active",
  ): ChatContextEvent => ({
    convId: "c1", runId, estimatedTokens: 9000 + over.revision, inputBudget: 16000,
    omittedMessages: 0, compactedMessages: 0,
    inTurn: {
      exchanges: 2, disposition: "summary", estimatedTokens: 9000 + over.revision, inputBudget: 16000,
      summaryRequest: "succeeded", ...over,
    },
  });
  const historyNotice: ChatContextEvent = {
    convId: "c1", runId: "active", estimatedTokens: 2800, inputBudget: 16000,
    omittedMessages: 2, compactedMessages: 1, summaryThrough: "u0",
    omittedRange: { firstMessageId: "u0", lastMessageId: "a0" },
    currentInputs: [{ name: "notes.md", kind: "excerpt", truncated: true, bytes: 512 }],
    summaryRefresh: "failed",
  };
  const liveRegion = () => document.querySelector(".chat-context-announce") as HTMLElement | null;

  it("shows one notice combining history and in-turn adjustments, with plain outcomes and a labeled estimate", () => {
    mount(conversation(3));
    const store = useChatStore.getState();
    act(() => {
      store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" });
      store.applyContextNotice(historyNotice);
      store.applyContextNotice(inTurnEvent({ revision: 1, exchanges: 2 }));
    });
    // Exactly one disclosure and one live region; the same compact summary.
    expect(screen.getAllByText("Context adjusted for this turn")).toHaveLength(1);
    expect(document.querySelectorAll("details.chat-context-notice")).toHaveLength(1);
    expect(document.querySelectorAll(".chat-context-announce")).toHaveLength(1);
    fireEvent.click(screen.getByText("Context adjusted for this turn"));

    // In-turn outcome in plain words, distinct from the history omission.
    // The visible paragraph and the polite announcement say the same thing.
    const outcomes = screen.getAllByText(/2 earlier exchanges were replaced with a short summary/);
    expect(outcomes).toHaveLength(2);
    for (const el of outcomes) expect(el).toHaveTextContent("They remain in the transcript.");
    expect(screen.getByText(/2 earlier messages were left out of the full-text request/)).toBeInTheDocument();
    // Evidence: a successful provider summary is stated as such.
    expect(screen.getAllByText(/The model wrote the summary\./).length).toBe(2);
    // History links and the saved-summary boundary survive the in-turn merge.
    expect(screen.getByRole("button", { name: "Show last omitted message" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Show last summarized message" })).toBeInTheDocument();
    expect(screen.getByText(/Excerpt included/)).toHaveTextContent("512 bytes");
    // The estimate is explicitly labeled and reflects the latest request.
    expect(screen.getByText(/Estimated input/)).toHaveTextContent(`${fmt(9001)} of ${fmt(16000)} tokens (estimate).`);

    // A duplicate revision is ignored entirely: no text change, no re-announce.
    const announcedBefore = liveRegion()!.textContent;
    const estimateBefore = screen.getByText(/Estimated input/).textContent;
    act(() => store.applyContextNotice(inTurnEvent({ revision: 1, exchanges: 9, disposition: "omitted" })));
    expect(screen.getByText(/Estimated input/).textContent).toBe(estimateBefore);
    expect(liveRegion()!.textContent).toBe(announcedBefore);
    expect(screen.getAllByText(/2 earlier exchanges were replaced with a short summary/).length).toBe(2);

    // Same outcome, only the token estimate changed: not announced again.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 2 })));
    expect(screen.getByText(/Estimated input/)).toHaveTextContent(`${fmt(9002)} of ${fmt(16000)} tokens (estimate).`);
    expect(liveRegion()!.textContent).toBe(announcedBefore);

    // Outcome changes to condensed AFTER a failed provider request. A failed
    // attempt proves an attempt was MADE, not that the exchanges arrived: the
    // copy must never claim they "were sent" as a settled fact, and must
    // never say "the model was not asked" either.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 3, exchanges: 3, latestExchanges: 1, disposition: "condensed", summaryRequest: "failed", paused: true })));
    expect(screen.getAllByText(/3 earlier exchanges were shortened for this request/).length).toBe(2);
    expect(screen.getAllByText(/An attempt was made to send the 1 exchange from this adjustment to the provider to summarize, but no usable summary came back/).length).toBe(2);
    expect(screen.queryByText(/was not asked to summarize/)).toBeNull();
    // Delivery is NOT inferred from a failed attempt.
    expect(screen.queryByText(/were sent to the provider/)).toBeNull();
    expect(screen.getByText(/A local outline of those exchanges is used instead/)).toBeInTheDocument();
    expect(screen.getByText(/Estimated input/)).toHaveTextContent(`${fmt(9003)} of ${fmt(16000)} tokens (estimate).`);
    expect(liveRegion()!.textContent).not.toBe(announcedBefore);
    expect(liveRegion()!.textContent).toContain("An attempt was made to send the 1 exchange from this adjustment to the provider to summarize");
    expect(liveRegion()!.textContent).not.toContain("were sent");
    // The pause is shown AND announced on the failing adjustment itself.
    expect(screen.getAllByText(/Further summary requests pause for one minute\./).length).toBe(2);
    expect(liveRegion()!.textContent).toContain("Further summary requests pause for one minute.");

    // Deferred: a later adjustment while paused. Not asked, and says why.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 4, exchanges: 4, latestExchanges: 1, disposition: "condensed", summaryRequest: "none", paused: true })));
    expect(screen.getAllByText(/was not asked to summarize the 1 exchange from this adjustment because an earlier summary request failed/).length).toBe(2);
    expect(screen.queryByText(/were sent to the provider/)).toBeNull();
    expect(liveRegion()!.textContent).toContain("Further summary requests pause for one minute.");

    // Skipped: refused locally for budget before any connection. Nothing left
    // this machine — stated as "not asked", never as a failed provider request.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 5, exchanges: 5, latestExchanges: 1, disposition: "condensed", summaryRequest: "skipped", paused: false })));
    expect(screen.getAllByText(/5 earlier exchanges were shortened for this request/).length).toBe(2);
    expect(screen.getAllByText(/The provider was not asked to summarize the 1 exchange from this adjustment; the request would not have fit the model's context budget\./).length).toBe(2);
    expect(screen.queryByText(/An attempt was made/)).toBeNull();
    expect(screen.queryByText(/no usable summary came back/)).toBeNull();
    expect(liveRegion()!.textContent).toContain("The provider was not asked to summarize the 1 exchange from this adjustment");
    // Cooldown expiry (paused false): no pause sentence any more.
    expect(screen.queryByText(/Further summary requests pause for one minute/)).toBeNull();

    // Canceled: an attempt was made, then stopped. Not described as a
    // failure, and not claimed as delivered.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 6, exchanges: 6, latestExchanges: 1, disposition: "condensed", summaryRequest: "canceled" })));
    expect(screen.getAllByText(/An attempt was made to send the 1 exchange from this adjustment to the provider to summarize, but it was stopped before a summary came back/).length).toBe(2);
    expect(screen.queryByText(/were sent to the provider/)).toBeNull();

    // Omitted for budget: a successful summary was produced, then dropped.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 7, exchanges: 7, disposition: "omitted", summaryRequest: "succeeded" })));
    expect(screen.getByText(/No summary of those exchanges is included/)).toBeInTheDocument();
    expect(screen.getAllByText(/The model wrote the summary\./).length).toBe(2);

    // Older payload without evidence: nothing is claimed about transmission.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 8, exchanges: 8, disposition: "condensed", summaryRequest: undefined, paused: undefined })));
    expect(screen.getAllByText(/8 earlier exchanges were shortened for this request/).length).toBe(2);
    // The announcement for this outcome makes no provider claim either.
    expect(liveRegion()!.textContent).not.toContain("provider");

    // History links and receipts are still intact after many merges.
    expect(screen.getByRole("button", { name: "Show last omitted message" })).toBeInTheDocument();
    expect(screen.getByText(/Excerpt included/)).toHaveTextContent("512 bytes");
  });

  it("scopes provider evidence to the latest adjustment, not every affected exchange", () => {
    mount(conversation(3));
    const store = useChatStore.getState();
    act(() => store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" }));

    // Adjustment 1: 2 exchanges, the attempt to summarize THEM failed.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 1, exchanges: 2, latestExchanges: 2, disposition: "condensed", summaryRequest: "failed", paused: true })));
    // The failing event itself already carries the pause — it must show now,
    // not only on a later event.
    const visible = (re: RegExp) => screen.getAllByText(re).find((el) => !el.closest(".chat-context-announce"))!;
    // Latest (2) equals cumulative (2) here, so the plain sentence is exact
    // and names the whole set. The pause is shown and announced with it.
    let outcome = visible(/2 earlier exchanges were shortened for this request/).parentElement!;
    expect(outcome).toHaveTextContent("An attempt was made to send those exchanges to the provider to summarize, but no usable summary came back.");
    expect(outcome).toHaveTextContent("Further summary requests pause for one minute.");
    expect(outcome).toHaveTextContent("A local outline of those exchanges is used instead.");

    // Adjustment 2: 5 cumulative exchanges, of which 3 were dropped here.
    // The provider was NOT asked about the 3 from this adjustment. The first
    // 2 WERE in the failed attempt — so "the provider was not asked to
    // summarize them" (meaning all 5) would be false.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 2, exchanges: 5, latestExchanges: 3, disposition: "condensed", summaryRequest: "none", paused: true })));
    outcome = visible(/5 earlier exchanges were shortened for this request/).parentElement!;
    expect(outcome).toHaveTextContent("The provider was not asked to summarize the 3 exchanges from this adjustment because an earlier summary request failed.");
    // It must not claim the provider was never asked about the whole set.
    expect(outcome).not.toHaveTextContent("not asked to summarize them");

    // The announcement says the same scoped thing a sighted reader sees.
    expect(liveRegion()!.textContent).toContain("the 3 exchanges from this adjustment");

    // Adjustment 3: still deferred, cumulative 7, latest batch 2.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 3, exchanges: 7, latestExchanges: 2, disposition: "condensed", summaryRequest: "none", paused: true })));
    outcome = visible(/7 earlier exchanges were shortened for this request/).parentElement!;
    expect(outcome).toHaveTextContent("not asked to summarize the 2 exchanges from this adjustment");

    // Adjustment 4: the latest batch equals the cumulative set (a fresh run's
    // first adjustment). The plain sentence is exact; no narrower wording.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 9, exchanges: 4, latestExchanges: 4, disposition: "condensed", summaryRequest: "none", paused: true })));
    outcome = visible(/4 earlier exchanges were shortened for this request/).parentElement!;
    expect(outcome).toHaveTextContent("not asked to summarize them because an earlier summary request failed");

    // Older payload with no latestExchanges: the claim is scoped to this
    // adjustment without a count, so it never implies the whole cumulative
    // batch was (or was not) sent.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 10, exchanges: 6, latestExchanges: undefined, disposition: "condensed", summaryRequest: "failed", paused: true })));
    outcome = visible(/6 earlier exchanges were shortened for this request/).parentElement!;
    expect(outcome).toHaveTextContent("An attempt was made to send the exchanges from this adjustment to the provider");
    expect(outcome).not.toHaveTextContent("send those exchanges");
  });

  it("announces when the pause state changes on its own", () => {
    mount(conversation(3));
    const store = useChatStore.getState();
    act(() => {
      store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" });
      store.applyContextNotice(inTurnEvent({ revision: 1, exchanges: 2, disposition: "condensed", summaryRequest: "none", paused: false }));
    });
    const before = liveRegion()!.textContent;

    // Same disposition, count and evidence — only the pause appeared. The
    // visible sentence changes ("because an earlier summary request
    // failed"), so the live region must announce it.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 2, exchanges: 2, disposition: "condensed", summaryRequest: "none", paused: true })));
    expect(liveRegion()!.textContent).not.toBe(before);
    expect(liveRegion()!.textContent).toContain("because an earlier summary request failed");

    // A revision that changes nothing visible is quiet.
    const announced = liveRegion()!.textContent;
    act(() => store.applyContextNotice(inTurnEvent({ revision: 3, exchanges: 2, disposition: "condensed", summaryRequest: "none", paused: true })));
    expect(liveRegion()!.textContent).toBe(announced);
  });

  it("shows and announces the pause from the first failure through deferrals and expiry, while collapsed", () => {
    mount(conversation(3));
    const store = useChatStore.getState();
    act(() => {
      store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" });
      store.applyContextNotice(historyNotice);
    });
    const details = document.querySelector("details.chat-context-notice") as HTMLDetailsElement;
    const region = liveRegion()!;
    expect(details.open).toBe(false);

    // The actual first failure: ONE exchange affected. The pause must be both
    // shown and announced on this very event (not only on a later one), and
    // singular wording is used for one exchange.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 1, exchanges: 1, latestExchanges: 1, disposition: "condensed", summaryRequest: "failed", paused: true })));
    expect(details.open).toBe(false);
    expect(region.textContent).toContain("1 earlier exchange was shortened for this request");
    expect(region.textContent).toContain("An attempt was made to send those exchanges to the provider to summarize, but no usable summary came back.");
    expect(region.textContent).toContain("Further summary requests pause for one minute.");
    expect(details.textContent).toContain("Further summary requests pause for one minute.");

    // Estimate-only update: same outcome, only the token estimate changed —
    // the live region does not re-announce.
    const announced = region.textContent;
    act(() => store.applyContextNotice(inTurnEvent({ revision: 2, exchanges: 1, latestExchanges: 1, disposition: "condensed", summaryRequest: "failed", paused: true })));
    expect(region.textContent).toBe(announced);

    // Later deferral while the cooldown is active: scoped to the latest
    // adjustment (3 new exchanges of 4 cumulative), still paused.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 3, exchanges: 4, latestExchanges: 3, disposition: "condensed", summaryRequest: "none", paused: true })));
    expect(details.open).toBe(false);
    expect(region.textContent).toContain("4 earlier exchanges were shortened for this request");
    expect(region.textContent).toContain("The provider was not asked to summarize the 3 exchanges from this adjustment because an earlier summary request failed.");
    expect(region.textContent).toContain("Further summary requests pause for one minute.");

    // Cooldown expiry: the pause is gone, the claim is no longer tied to a
    // failure, and the announcement changed.
    const duringPause = region.textContent;
    act(() => store.applyContextNotice(inTurnEvent({ revision: 4, exchanges: 5, latestExchanges: 1, disposition: "condensed", summaryRequest: "none", paused: false })));
    expect(region.textContent).not.toBe(duringPause);
    expect(region.textContent).toContain("The provider was not asked to summarize the 1 exchange from this adjustment.");
    expect(region.textContent).not.toContain("Further summary requests pause");
    expect(region.textContent).not.toContain("because an earlier summary request failed");

    // Pause is independent of disposition: an omitted digest after a failed
    // attempt still announces the pause.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 5, exchanges: 6, latestExchanges: 1, disposition: "omitted", summaryRequest: "failed", paused: true })));
    expect(details.textContent).toContain("No summary of those exchanges is included");
    expect(region.textContent).toContain("6 earlier exchanges were left out of this request");
    expect(region.textContent).toContain("Further summary requests pause for one minute.");
  });

  it("keeps the live announcement accessible while the disclosure is collapsed", () => {
    mount(conversation(3));
    const store = useChatStore.getState();
    // The live region exists BEFORE any adjustment, so the first
    // announcement is a change to an existing region rather than a new node.
    act(() => {
      store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" });
      store.applyContextNotice(historyNotice);
    });
    const region = liveRegion();
    expect(region).not.toBeNull();
    expect(region!.getAttribute("aria-live")).toBe("polite");
    expect(region!.closest("details")).toBeNull();
    const details = document.querySelector("details.chat-context-notice") as HTMLDetailsElement;
    expect(details.open).toBe(false);
    expect(details.contains(region)).toBe(false);

    // First in-turn update arrives while collapsed.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 1 })));
    expect(details.open).toBe(false);
    expect(region!.textContent).toContain("2 earlier exchanges were replaced with a short summary");
    // The live region is the same node: only its text changed.
    expect(liveRegion()).toBe(region);

    // Subsequent update while collapsed, with a changed outcome.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 2, exchanges: 4, disposition: "condensed", summaryRequest: "failed", paused: true })));
    expect(details.open).toBe(false);
    expect(liveRegion()).toBe(region);
    expect(region!.textContent).toContain("4 earlier exchanges were shortened for this request");
    expect(region!.textContent).toContain("They remain in the transcript.");

    // A deferred adjustment while collapsed: the scoped evidence (the latest
    // batch, not the cumulative set) reaches assistive tech too, even though
    // the visible text is inside the closed <details>.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 3, exchanges: 6, latestExchanges: 2, disposition: "condensed", summaryRequest: "none", paused: true })));
    expect(details.open).toBe(false);
    expect(liveRegion()).toBe(region);
    expect(region!.textContent).toContain("6 earlier exchanges were shortened for this request");
    expect(region!.textContent).toContain("The provider was not asked to summarize the 2 exchanges from this adjustment because an earlier summary request failed");
    expect(region!.textContent).toContain("They remain in the transcript.");

    // Expanded disclosure: the live region is still outside and unchanged.
    fireEvent.click(screen.getByText("Context adjusted for this turn"));
    expect(details.open).toBe(true);
    expect(liveRegion()).toBe(region);
    expect(details.contains(region)).toBe(false);
  });

  it("announces once for a new run and clears on conversation switch", () => {
    mount(conversation(3));
    const store = useChatStore.getState();
    act(() => store.applyTurnStart({ convId: "c1", runId: "run-1", msgId: "m1" }));
    // Mounted by the turn start, before any adjustment: a screen reader can
    // only announce a CHANGE inside an existing live region.
    expect(liveRegion()).not.toBeNull();
    expect(liveRegion()!.textContent).toBe("");
    act(() => store.applyContextNotice(inTurnEvent({ revision: 1, exchanges: 2 }, "run-1")));
    const first = liveRegion()!.textContent;
    expect(first).toContain("2 earlier exchanges were replaced");
    // Same outcome in the same run: no re-announce for a revision bump alone.
    act(() => store.applyContextNotice(inTurnEvent({ revision: 2, exchanges: 2 }, "run-1")));
    expect(liveRegion()!.textContent).toBe(first);
    // An event from the previous run is ignored by the new run, even if its
    // outcome would differ: run ownership is enforced before anything else.
    act(() => store.applyTurnStart({ convId: "c1", runId: "run-2", msgId: "m2" }));
    expect(liveRegion()!.textContent).toBe("");
    act(() => store.applyContextNotice(inTurnEvent({ revision: 9, exchanges: 9, disposition: "omitted" }, "run-1")));
    expect(liveRegion()!.textContent).toBe("");
    act(() => store.applyContextNotice(inTurnEvent({ revision: 1, exchanges: 3 }, "run-2")));
    expect(liveRegion()!.textContent).toContain("3 earlier exchanges were replaced");
    // Switching conversations removes the notice and its live region.
    act(() => store.setActive({ id: "c2", title: "Other", createdAt: 1, updatedAt: 1, messages: [] }));
    expect(liveRegion()).toBeNull();
    expect(screen.queryByText("Context adjusted for this turn")).toBeNull();
  });

  it("renders a first in-turn adjustment with no initial notice and keeps the disclosure stable", () => {
    const { container } = mount(conversation(3));
    const store = useChatStore.getState();
    act(() => {
      store.applyTurnStart({ convId: "c1", runId: "active", msgId: "stream" });
      store.applyContextNotice(inTurnEvent({ revision: 1, exchanges: 1, disposition: "condensed", summaryRequest: "none", paused: false }));
    });
    const summary = screen.getByText("Context adjusted for this turn");
    const details = summary.closest("details") as HTMLDetailsElement;
    expect(details.open).toBe(false);
    // Open it, then deliver another update: expansion and scroll stay put.
    fireEvent.click(summary);
    expect(details.open).toBe(true);
    const scroll = container.querySelector(".chat-scroll") as HTMLElement;
    scroll.scrollTop = 320;
    act(() => store.applyContextNotice(inTurnEvent({ revision: 2, exchanges: 2, latestExchanges: 1, disposition: "condensed", summaryRequest: "none", paused: false })));
    expect(details.open).toBe(true);
    expect(scroll.scrollTop).toBe(320);
    expect(screen.queryByText(/1 earlier exchange was shortened for this request/)).toBeNull();
    expect(screen.getAllByText(/2 earlier exchanges were shortened for this request/).length).toBe(2);
    // Not asked, scoped to this adjustment, and no pause: stated plainly.
    expect(screen.getAllByText(/The provider was not asked to summarize the 1 exchange from this adjustment\./).length).toBe(2);
    // No history jumps are invented for an in-turn-only notice.
    expect(screen.queryByRole("button", { name: /Show (last|first) (omitted|summarized) message/ })).toBeNull();
  });

  it("keeps a stable mark for a user row that has no id yet", () => {
    const rows = [
      msg({ id: "", role: "user", content: "optimistic", createdAt: 1700000000 }),
      msg({ id: "a0", role: "assistant", content: "reply", createdAt: 1700000001 }),
      msg({ id: "u1", role: "user", content: "second", createdAt: 1700000002 }),
      msg({ id: "a1", role: "assistant", content: "reply 2", createdAt: 1700000003 }),
      msg({ id: "u2", role: "user", content: "third", createdAt: 1700000004 }),
      msg({ id: "a2", role: "assistant", content: "reply 3", createdAt: 1700000005 }),
    ];
    mount(rows);
    fireEvent.click(screen.getByRole("button", { name: "History" }));
    const marks = screen.getAllByRole("button", { name: /jump to message/i });
    expect(marks).toHaveLength(3);
    expect(marks[0].getAttribute("title")).toBe("optimistic");
    expect(marks[2].getAttribute("title")).toBe("third");
  });
});
