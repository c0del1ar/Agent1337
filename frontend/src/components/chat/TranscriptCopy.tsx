import { useEffect, useId, useState } from "react";
import { CheckIcon, CopyIcon } from "../icons";

interface TranscriptCopyProps {
  label: string;
  name?: string;
  success: string;
  getText: () => string;
  className?: string;
}

/** Keep focus on the original action so a failed clipboard write can be retried. */
export function TranscriptCopy({ label, name, success, getText, className = "zcode-copy-btn" }: TranscriptCopyProps) {
  const [state, setState] = useState<"idle" | "copying" | "copied" | "failed">("idle");
  const id = useId();
  const feedback = state === "failed" ? "Copy failed. Try again." : state === "copied" ? success : "";

  useEffect(() => {
    if (state !== "copied") return;
    const timer = window.setTimeout(() => setState("idle"), 2000);
    return () => window.clearTimeout(timer);
  }, [state]);

  async function copy() {
    if (state === "copying") return;
    setState("copying");
    try {
      await navigator.clipboard.writeText(getText());
      setState("copied");
    } catch {
      setState("failed");
    }
  }

  return (
    <>
      <button type="button" className={className} aria-label={name}
        aria-disabled={state === "copying" || undefined} aria-describedby={feedback ? id : undefined}
        onClick={() => void copy()}>
        {state === "copied" ? <CheckIcon size={12} className="text-ok" /> : <CopyIcon size={12} />}
        <span>{label}</span>
      </button>
      <span id={id} className={state === "failed" ? "chat-copy-error" : "sr-only"} role="status">
        {feedback}
      </span>
    </>
  );
}
