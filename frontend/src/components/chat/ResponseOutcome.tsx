import type { ReactNode } from "react";
import type { ChatMessageRow, ToolResultRecord } from "../../lib/wails";

const titles = {
  iteration_cap: "Iteration limit reached",
  output_limit: "Model output limit reached",
  context_limit: "Context budget reached",
  no_progress: "No answer received",
  incomplete_reply: "No complete text reply",
  partial: "Response ended early",
  interrupted: "Response interrupted",
  provider_error: "Provider error interrupted the response",
  waiting_approval: "Turn ended while waiting for approval",
} as const;

type Outcome = keyof typeof titles;

export function responseOutcome(state: ChatMessageRow["responseState"]): Outcome | undefined {
  if (!state || state === "complete" || state === "unsaved") return undefined;
  return Object.hasOwn(titles, state) ? state : undefined;
}

function savedWorkSummary(results: ReadonlyArray<ToolResultRecord | undefined>): string {
  const counts = { completed: 0, unsuccessful: 0, approval: 0, unconfirmed: 0 };
  for (const result of results) {
    const status = result?.summary?.status || result?.status;
    switch (status) {
      case "completed":
        counts.completed++;
        break;
      case "ok":
        if (result?.taskId && !result.summary?.status) counts.unconfirmed++;
        else counts.completed++;
        break;
      case "completed_with_errors":
      case "failed":
      case "error":
      case "rejected":
      case "denied":
      case "canceled":
        counts.unsuccessful++;
        break;
      case "pending_confirmation":
        counts.approval++;
        break;
      default:
        counts.unconfirmed++;
    }
  }
  return [
    counts.completed ? `${counts.completed} completed` : "",
    counts.unsuccessful ? `${counts.unsuccessful} ended with issues` : "",
    counts.approval ? `${counts.approval} awaiting approval` : "",
    counts.unconfirmed ? `${counts.unconfirmed} without a confirmed result` : "",
  ].filter(Boolean).join(" · ");
}

interface ResponseOutcomeProps {
  outcome: Outcome;
  results?: ReadonlyArray<ToolResultRecord | undefined>;
  hasAnswer?: boolean;
  live?: boolean;
  action?: ReactNode;
}

export function ResponseOutcome({ outcome, results, hasAnswer, live, action }: ResponseOutcomeProps) {
  const summary = results ? savedWorkSummary(results) : "";
  return (
    <div className="chat-response-outcome">
      <div className="chat-response-outcome-heading">
        <span className="chat-response-outcome-label" role={live ? "status" : undefined}>{titles[outcome]}</span>
        {action}
      </div>
      {summary && <p>Recorded work · {summary}</p>}
      {outcome === "context_limit" && <p>The next request would have exceeded the model’s input budget.</p>}
      {outcome === "no_progress" && <p>The provider returned no answer. You can send the request again.</p>}
      {results && outcome !== "waiting_approval" && outcome !== "no_progress" && (
        <p>{hasAnswer ? "The partial response is saved below." : "No final answer was saved for this turn."}</p>
      )}
    </div>
  );
}
