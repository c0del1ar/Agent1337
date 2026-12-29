import { useContext } from "react";
import { chatInputBytes, includedTextLabel } from "../../lib/chatInputText";
import type { ChatMessageRow, MessageInput } from "../../lib/wails";
import { OpenChatPreview } from "./PreviewWorkspace";

export function MessageInputs({ message }: { message: ChatMessageRow }) {
  const openPreview = useContext(OpenChatPreview);
  const receipts = new Map(message.attachmentReceipts?.map((receipt) => [receipt.id, receipt]));
  const inputs = message.inputs ?? [];
  const inputIds = new Set(inputs.map((input) => input.id));
  const legacyIds = [...new Set(message.attachments)].filter((id) => !inputIds.has(id));
  const canPreview = openPreview && (
    !message.submissionState || message.submissionState === "started" || message.submissionState === "finished"
  );

  const renderInput = (id: string, input?: MessageInput) => {
    if (input?.kind === "paste") {
      return (
        <details className="chat-input-receipt" key={id}>
          <summary>{input.name}</summary>
          <pre>{input.text}</pre>
        </details>
      );
    }

    const receipt = receipts.get(id);
    const name = input?.name ?? receipt?.name;
    const unavailable = !receipt && message.attachmentReceipts !== undefined && input?.kind !== "skill";
    const includedBytes = input?.kind === "excerpt" && input.text ? chatInputBytes(input.text) : undefined;
    const description = input?.kind === "excerpt"
      ? (includedBytes === undefined ? "Included text unavailable" : includedTextLabel(includedBytes, input.truncated, receipt?.sizeBytes))
      : input?.kind === "image" ? "Image requested"
      : input?.kind === "skill" ? "Skill reference"
      : input?.kind === "reference" ? "Reference only"
      : undefined;

    return (
      <div className="chat-input-receipt" key={id}>
        {name && canPreview && receipt && !receipt.folder ? (
          <button type="button" className="chat-file-link chat-receipt-link" aria-label={`Preview ${name}`}
            onClick={(event) => openPreview({
              conversationId: message.conversationId,
              reference: `att:${id}`,
              attachmentName: name,
              origin: event.currentTarget,
            })}>{name}</button>
        ) : name && <span>{name}</span>}
        {description && <span> · {description}</span>}
        {receipt?.folder && <span> · Folder</span>}
        {receipt && !receipt.folder && includedBytes === undefined && <span> · {receipt.sizeBytes.toLocaleString()} bytes</span>}
        {unavailable && <span>{name ? " · File unavailable" : "Attachment unavailable"}</span>}
        {input?.kind === "excerpt" && input.text !== undefined && (
          <details>
            <summary>{input.truncated ? "View included excerpt" : "View included text"}</summary>
            <pre>{input.text}</pre>
          </details>
        )}
      </div>
    );
  };

  return (
    <>
      {inputs.map((input) => renderInput(input.id, input))}
      {message.attachmentReceipts
        ? legacyIds.map((id) => renderInput(id))
        : legacyIds.length > 0 && <div className="chat-input-receipt">{legacyIds.length} attached</div>}
    </>
  );
}
