import React from "react";

export interface TileProps {
  id: "chat" | "tasks";
  title: string;
  icon?: React.ReactNode;
  badge?: React.ReactNode;
  focused: boolean;
  onFocus: () => void;
  soloed: boolean;
  onToggleSolo?: () => void;
  actions?: React.ReactNode;
  children?: React.ReactNode;
  className?: string;
  showHeader?: boolean;
}

export function Tile({
  id,
  title,
  icon,
  badge,
  focused,
  onFocus,
  soloed,
  onToggleSolo,
  actions,
  children,
  className = "",
  showHeader = true,
}: TileProps) {
  const handleTileClick = (e: React.MouseEvent) => {
    // If the user has highlighted / selected text, never steal focus
    const selection = window.getSelection()?.toString() || "";
    if (selection.trim().length > 0) {
      return;
    }

    // Only invoke onFocus if not already focused or clicking the header
    const isHeaderClick = Boolean((e.target as HTMLElement)?.closest(".compositor-tile-header"));
    if (!focused || isHeaderClick) {
      onFocus();
    }
  };

  return (
    <section
      className={`compositor-tile ${focused ? "compositor-tile--focused" : "compositor-tile--inactive"} ${className}`}
      onClick={handleTileClick}
      aria-label={`${title} tile`}
      data-tile-id={id}
    >
      {showHeader && (
        <div className="compositor-tile-header" onDoubleClick={onToggleSolo}>
          <div className="compositor-tile-title-group">
            <div className="tile-traffic-lights" aria-hidden="true">
              <span className={`tile-traffic-dot ${focused ? "is-focused" : ""}`} />
            </div>
            {icon}
            <span className="compositor-tile-title" title={title}>{title}</span>
            {badge}
          </div>

          <div className="compositor-tile-actions" onClick={(e) => e.stopPropagation()}>
            {actions}
            {onToggleSolo && (
              <button
                type="button"
                className={`tile-action-btn ${soloed ? "is-active" : ""}`}
                onClick={onToggleSolo}
                title={soloed ? "Restore split layout (Ctrl+\\)" : "Solo tile (Ctrl+\\)"}
                aria-label={soloed ? "Restore split layout" : "Solo tile"}
              >
                {soloed ? (
                  <span style={{ fontSize: 13, fontWeight: 700 }}>⧉</span>
                ) : (
                  <span style={{ fontSize: 13, fontWeight: 700 }}>□</span>
                )}
              </button>
            )}
          </div>
        </div>
      )}

      <div className="compositor-tile-body">
        {children}
      </div>
    </section>
  );
}
