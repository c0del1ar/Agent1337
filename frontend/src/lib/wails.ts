/**
 * lib/wails.ts — stable public facade for Wails bindings.
 * Semua event dan binding diberi tipe eksplisit; komponen tidak boleh
 * meng-import wailsjs secara langsung (PLAN 01 §6).
 *
 * Modul domain tinggal di ./wails/*; file ini mempertahankan seluruh
 * export lama agar import komponen yang sudah ada tetap bekerja.
 *
 * Fallback browser: saat UI dijalankan via `npm run dev` tanpa
 * backend (window.go tidak ada), settings jatuh ke localStorage
 * agar tema tetap bisa didevelop di browser biasa.
 */
export * from "./wails/types/common";
export * from "./wails/types/workspace";
export * from "./wails/types/tasks";
export * from "./wails/types/tools";
export * from "./wails/types/mcp";
export * from "./wails/types/runs";
export * from "./wails/types/chat";
export * from "./wails/types/attachments";
export * from "./wails/types/artifacts";
export * from "./wails/types/provider";
export * from "./wails/types/agents";
export * from "./wails/types/reports";
export * from "./wails/types/scope";
export * from "./wails/types/traffic";
export * from "./wails/types/findings";
export * from "./wails/types/graph";
export * from "./wails/types/workbench";
export * from "./wails/types/playbooks";
export * from "./wails/types/browser";
export * from "./wails/types/skills";
export * from "./wails/events";
export * from "./wails/settings";
export * from "./wails/mcp";
export * from "./wails/tasks";
export * from "./wails/tools";
export * from "./wails/runs";
export * from "./wails/reports";
export * from "./wails/artifacts";
export * from "./wails/attachments";
export * from "./wails/chat";
export * from "./wails/agents";
export * from "./wails/workspaces";
export * from "./wails/scope";
export * from "./wails/traffic";
export * from "./wails/findings";
export * from "./wails/graph";
export * from "./wails/workbench";
export * from "./wails/playbooks";
export * from "./wails/providers";
export * from "./wails/browser";
