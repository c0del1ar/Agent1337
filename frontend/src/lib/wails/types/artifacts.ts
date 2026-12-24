// Domain types for artifacts — re-exported by lib/wails.ts.

// ---- hex viewer (M-A, PLAN/10 §3 item 4) ----

export interface HexRow {
  offset: number;
  hex: string;
  ascii: string;
}

export interface HexDump {
  path: string;
  filename: string;
  size: number;
  sha256: string;
  offset: number;
  eof: boolean;
  rows: HexRow[];
}
