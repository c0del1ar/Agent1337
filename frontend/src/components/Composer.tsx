import { useEffect, useRef, useState } from "react";
import { PaperclipIcon, SendIcon } from "./icons";

export interface ComposerProps {
  disabled: boolean;
  onSend: (text: string) => void;
}

export function Composer({ disabled, onSend }: ComposerProps) {
  const [value, setValue] = useState("");
  const ref = useRef<HTMLTextAreaElement>(null);

  // Autosize: tinggi mengikuti konten, maksimum 8 baris.
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 200)}px`;
  }, [value]);

  const submit = () => {
    const text = value.trim();
    if (!text || disabled) return;
    onSend(text);
    setValue("");
  };

  return (
    <div className="composer-bar">
      <div className="composer">
        <button
          className="icon-btn"
          disabled
          title="Attach target list — coming in Phase 1"
          aria-label="Attach file"
        >
          <PaperclipIcon />
        </button>
        <textarea
          ref={ref}
          className="composer-input"
          placeholder="Describe your task…"
          rows={1}
          value={value}
          disabled={disabled}
          onChange={(e) => setValue(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && !e.shiftKey) {
              e.preventDefault();
              submit();
            }
          }}
          aria-label="Message"
        />
        <button
          className="btn-send"
          onClick={submit}
          disabled={disabled || value.trim().length === 0}
          title="Send (Enter)"
          aria-label="Send message"
        >
          <SendIcon />
        </button>
      </div>
      <p className="composer-hint">
        Enter to send · Shift+Enter for a new line — Phase 0 skeleton: replies are
        placeholders, the agent runtime lands in Phase 2.
      </p>
    </div>
  );
}
