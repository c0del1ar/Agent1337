import { useId, useState } from "react";

interface ChatInputDisclosureProps {
  label: string;
  text: string;
  className?: string;
  summaryId?: string;
}

export function ChatInputDisclosure({ label, text, className, summaryId }: ChatInputDisclosureProps) {
  const generatedId = useId();
  const labelId = summaryId ?? generatedId;
  const [expanded, setExpanded] = useState(false);

  return (
    <details className={className} onToggle={(event) => setExpanded(event.currentTarget.open)}>
      <summary id={labelId} role="button" aria-expanded={expanded}>{label}</summary>
      <pre role="region" aria-labelledby={labelId} tabIndex={0}>{text}</pre>
    </details>
  );
}
