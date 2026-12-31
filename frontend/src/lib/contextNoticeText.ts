import type { ChatContextEvent } from "./wails";

export type Disposition = NonNullable<ChatContextEvent["inTurn"]>["disposition"];
export type SummaryRequest = NonNullable<ChatContextEvent["inTurn"]>["summaryRequest"];

export const REASSURANCE = "They remain in the transcript.";

/**
 * Headline describes what is IN the request. It never makes a claim about
 * the provider; that belongs to the evidence sentence.
 */
export function inTurnHeadline(exchanges: number, disposition: Disposition): string {
  const what = exchanges === 1 ? "1 earlier exchange was" : `${exchanges.toLocaleString()} earlier exchanges were`;
  switch (disposition) {
    case "summary":
      return `${what} replaced with a short summary for this request.`;
    case "condensed":
      return `${what} shortened for this request.`;
    default:
      return `${what} left out of this request.`;
  }
}

/**
 * The provider-evidence sentence. Every claim about transmission is derived
 * from evidence the backend recorded; when evidence is absent (older
 * payload) nothing is claimed either way — never "not sent" without proof.
 *
 * A failed or canceled attempt proves only that an attempt was MADE. The app
 * cannot know whether the request reached the provider (a connection can
 * fail before or after the body is written), so these sentences never state
 * "were sent" as settled fact. Only "succeeded" proves delivery.
 */
export function summaryEvidenceSentence(request: SummaryRequest | undefined, paused: boolean | undefined): string {
  return summaryEvidenceSentenceFor(request, paused, undefined);
}

/**
 * `latest` is the number of exchanges THIS adjustment dropped; `cumulative`
 * is every exchange affected since the run began. A provider attempt in this
 * event could only have carried the latest batch, so the sentence names that
 * batch when it is narrower than the cumulative set — otherwise a deferred
 * adjustment after a failure would claim the provider was "not asked" about
 * exchanges that WERE in the failed attempt. When the counts agree (or the
 * latest count is unknown on an older payload) the plain sentence is exact.
 */
export function summaryEvidenceSentenceFor(
  request: SummaryRequest | undefined,
  paused: boolean | undefined,
  scope: { latest?: number; cumulative: number } | undefined,
): string {
  const narrower = scope && scope.latest !== undefined && scope.latest > 0 && scope.latest < scope.cumulative;
  const batch = narrower ? `the ${scope.latest!.toLocaleString()} exchanges from this adjustment` : "those exchanges";
  switch (request) {
    case "succeeded":
      return "The model wrote the summary.";
    case "skipped":
      // Refused locally before any connection: nothing left this machine.
      return narrower
        ? `The provider was not asked to summarize ${batch}; the request would not have fit the model's context budget.`
        : "The provider was not asked to summarize them; the request would not have fit the model's context budget.";
    case "failed":
      return `An attempt was made to send ${batch} to the provider to summarize, but no usable summary came back.`;
    case "canceled":
      return `An attempt was made to send ${batch} to the provider to summarize, but it was stopped before a summary came back.`;
    case "none":
      if (paused) {
        return narrower
          ? `The provider was not asked to summarize ${batch} because an earlier summary request failed.`
          : "The provider was not asked to summarize them because an earlier summary request failed.";
      }
      return "The provider was not asked to summarize them.";
    default:
      return "";
  }
}

/** Consequence of the disposition, independent of provider evidence. */
export const CONSEQUENCE: Record<Disposition, string> = {
  summary: "The model continues from that summary.",
  condensed: "A local outline of those exchanges is used instead.",
  omitted: "No summary of those exchanges is included, so the model is working from the most recent results only.",
};

/** What a screen reader hears: headline, evidence, reassurance. */
export function contextAnnouncementFor(inTurn: NonNullable<ChatContextEvent["inTurn"]>): string {
  return [
    inTurnHeadline(inTurn.exchanges, inTurn.disposition),
    summaryEvidenceSentenceFor(inTurn.summaryRequest, inTurn.paused, {
      latest: inTurn.latestExchanges,
      cumulative: inTurn.exchanges,
    }),
    REASSURANCE,
  ].filter(Boolean).join(" ");
}

/**
 * The visible outcome key: changes here are announced; estimate changes are
 * not. It includes every field that changes visible text — including the
 * pause state and the latest-adjustment count, which both alter the
 * evidence sentence even when disposition and evidence are unchanged.
 */
export function contextOutcomeKey(inTurn: ChatContextEvent["inTurn"]): string {
  return inTurn
    ? `${inTurn.disposition}:${inTurn.exchanges}:${inTurn.latestExchanges ?? ""}:${inTurn.summaryRequest ?? ""}:${inTurn.paused ? "1" : "0"}`
    : "";
}
