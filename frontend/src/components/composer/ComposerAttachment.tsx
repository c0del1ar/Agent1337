import { useId, type ReactNode } from "react";
import { chatInputBytes, includedTextLabel } from "../../lib/chatInputText";
import type { AttachmentInfo, ProviderInfo } from "../../lib/wails";
import { ChatInputDisclosure } from "../chat/ChatInputDisclosure";
import { FolderIcon, ImageIcon, PaperclipIcon, XIcon } from "../icons";

interface ComposerAttachmentProps {
  attachment: AttachmentInfo;
  imageInput: ProviderInfo["imageInput"];
  onChangeReference: (id: string, referenceOnly: boolean) => void;
  onPreview?: (origin: HTMLButtonElement) => void;
  onRemove: () => void;
}

export function ComposerAttachment({ attachment, imageInput, onChangeReference, onPreview, onRemove }: ComposerAttachmentProps) {
  const { id, filename, kind, excerpt, referenceOnly } = attachment;
  const labelId = useId();
  const statusId = `${labelId}-status`;
  const isImage = kind === "image";
  const isFolder = kind === "folder";
  const isPaste = kind === "paste";
  const canIncludeText = Boolean(excerpt) && !isImage && !isPaste && !isFolder;
  const includeInput = isImage ? referenceOnly === false : !referenceOnly;
  const imageUnsupported = imageInput === "unsupported";
  const Icon = isImage ? ImageIcon : isFolder ? FolderIcon : PaperclipIcon;

  let disclosure: ReactNode;
  if (excerpt && (isPaste || canIncludeText && includeInput)) {
    const label = isPaste
      ? `Review paste · ${attachment.lineCount} lines`
      : includedTextLabel(chatInputBytes(excerpt), attachment.excerptTruncated, attachment.sizeBytes);
    disclosure = (
      <ChatInputDisclosure className="chat-input-receipt" summaryId={statusId} label={label} text={excerpt} />
    );
  } else if (isImage) {
    let label = "Reference only · Image sharing is off";
    if (imageUnsupported) {
      label = `${includeInput ? "Image blocked" : "Reference only"} · The selected model does not accept images.`;
    } else if (includeInput) {
      label = imageInput === "supported" ? "Image selected for this message."
        : "Image selected · This provider has not reported image support for the selected model.";
    }
    disclosure = <span className="chat-submission-state" id={statusId}>{label}</span>;
  } else if (isFolder) {
    disclosure = <span className="chat-submission-state" id={statusId}>Reference only · Folder</span>;
  } else if (!isPaste) {
    disclosure = (
      <span className="chat-submission-state" id={statusId}>
        {referenceOnly ? "Reference only · Text inclusion is off" : "Reference only · No text excerpt available"}
      </span>
    );
  }

  return (
    <div className="composer-input-block" role="group" aria-labelledby={labelId}>
      <div className="composer-input-block-head">
        <Icon size={14} />
        {onPreview ? (
          <button type="button" className="chat-file-link composer-input-name" aria-label={`Preview ${filename}`}
            title={`Preview ${filename}`} onClick={(event) => onPreview(event.currentTarget)}>
            <span id={labelId}>{filename}</span>
          </button>
        ) : <span id={labelId} className="composer-input-name">{filename}</span>}
        {(canIncludeText || isImage) && (
          <label>
            <input
              type="checkbox"
              checked={includeInput}
              disabled={isImage && imageUnsupported && !includeInput}
              aria-describedby={statusId}
              onChange={(event) => onChangeReference(id, !event.target.checked)}
            />
            {isImage ? "Send image" : "Include text"}
          </label>
        )}
        <button type="button" className="attach-remove" onClick={onRemove} aria-label={`Remove ${filename}`}>
          <XIcon size={12} />
        </button>
      </div>
      {disclosure}
    </div>
  );
}
