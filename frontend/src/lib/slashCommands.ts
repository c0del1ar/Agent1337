/**
 * lib/slashCommands.ts — composer sugar (PLAN/13 §5 #5).
 *
 * A slash command is not a new feature: each command expands into a
 * message that states clearly what to do, or into a local action that
 * needs no model at all (/cancel). Everything here is pure and never
 * touches the backend, so it is testable without Wails.
 */

import type { AgentMode } from "./wails";

export interface SlashCommand {
  name: string;
  /** Argument example shown in the menu. */
  placeholder: string;
  hint: string;
}

export const SLASH_COMMANDS: SlashCommand[] = [
  {
    name: "scan",
    placeholder: "<cidr | @file>",
    hint: "Discover live hosts, then open ports across a network",
  },
  {
    name: "report",
    placeholder: "",
    hint: "Summarize this session's findings into a report",
  },
  { name: "cancel", placeholder: "", hint: "Cancel the running turn" },
  {
    name: "mode",
    placeholder: "plan|cautious|standard|full",
    hint: "Switch this conversation's approval mode",
  },
  { name: "reply", placeholder: "<message>", hint: "Send a text-only reply request with provider retries" },
  { name: "help", placeholder: "", hint: "List all slash commands" },
];

export const MODES: AgentMode[] = ["plan", "cautious", "standard", "full"];

export type SlashOutcome =
  | { kind: "message"; text: string }
  | { kind: "stop" }
  | { kind: "mode"; mode: AgentMode }
  | { kind: "error"; text: string };

/** The token being typed: "/sca 10.0" -> { name: "sca", arg: "10.0" }. */
export function parseSlash(input: string): { name: string; arg: string } | null {
  const raw = input.trim();
  if (!raw.startsWith("/") || raw.length < 2) return null;
  if (raw.includes("\n")) return null;
  const sp = raw.indexOf(" ");
  const name = (sp === -1 ? raw.slice(1) : raw.slice(1, sp)).toLowerCase();
  if (!/^[a-z][a-z-]*$/.test(name)) return null;
  return { name, arg: sp === -1 ? "" : raw.slice(sp + 1).trim() };
}

/** Autocomplete filter: the prefix being typed, without the leading slash. */
export function filterSlash(prefix: string): SlashCommand[] {
  const p = prefix.trim().replace(/^\//, "").toLowerCase();
  if (!p) return SLASH_COMMANDS;
  return SLASH_COMMANDS.filter((c) => c.name.startsWith(p));
}

/**
 * Whether the input is still a single name token. While this is true,
 * Enter means "finish the command name", not "send" — otherwise typing
 * "/sc" and pressing Enter would fire "/sc" at the provider.
 */
export function isSlashToken(input: string): boolean {
  return /^\/[a-z-]*$/.test(input.trim().toLowerCase());
}

/** Command name finished: "/mode p" -> "/mode " so the argument can follow. */
export function completeSlash(cmd: SlashCommand): string {
  return "/" + cmd.name + (cmd.placeholder ? " " : "");
}

export function expandSlash(name: string, arg: string): SlashOutcome {
  switch (name) {
    case "scan": {
      const target = arg.trim();
      if (!target) {
        return {
          kind: "error",
          text: "Usage: /scan <cidr or host> — e.g. /scan 10.0.0.0/24, or /scan @targets.txt for an attached target list",
        };
      }
      // "@file": explicit reference to an attached target list — the
      // gateway expands the ref into the actual hosts (the model never
      // copies hundreds of IPs into context).
      if (target.startsWith("@")) {
        const ref = target.slice(1);
        if (!ref) {
          return { kind: "error", text: "Usage: /scan @<attached-file> — e.g. /scan @targets.txt" };
        }
        return {
          kind: "message",
          text:
            'Scan the targets in the attached file "' +
            ref +
            '": pass it as the hostlist parameter (hostlist="' +
            ref +
            '") to discover_hosts, then chain the live hosts into port_scan, ' +
            "then http_probe on open web ports via task:<id>. Report each stage and stop when approval is needed.",
        };
      }
      if (!looksLikeTarget(target)) {
        return {
          kind: "error",
          text:
            '"' + target + '" is not a plausible CIDR or address. Example: /scan 10.0.0.0/24 — ' +
            "or /scan @targets.txt to scan an attached target list.",
        };
      }
      return {
        kind: "message",
        text:
          "Scan the network " +
          target +
          " in stages: use discover_hosts for live hosts, then port_scan on the results, " +
          "then http_probe on open web ports. Chain results between tools via task:<id>. " +
          "Report each stage and stop when approval is needed.",
      };
    }
    case "report":
      return {
        kind: "message",
        text:
          "Write a report of this session's work: what was actually scanned, then the key findings " +
          "ordered by risk (markdown table: finding, target, evidence, impact), " +
          "then follow-up recommendations. Do not invent findings that are not in the results.",
      };
    case "cancel":
      return { kind: "stop" };
    case "mode": {
      const m = arg.trim().toLowerCase();
      if (!m) {
        return { kind: "error", text: "Usage: /mode <" + MODES.join("|") + ">" };
      }
      if (!MODES.includes(m as AgentMode)) {
        return {
          kind: "error",
          text: 'Unknown mode "' + arg.trim() + '". Options: ' + MODES.join(", "),
        };
      }
      return { kind: "mode", mode: m as AgentMode };
    }
    case "reply":
      return arg ? { kind: "message", text: "/reply " + arg }
        : { kind: "error", text: "Usage: /reply <message>" };
    case "help":
      return {
        kind: "message",
        text:
          "Slash commands: " +
          SLASH_COMMANDS.map(
            (c) => "/" + c.name + (c.placeholder ? " " + c.placeholder : "") + " — " + c.hint,
          ).join(" | "),
      };
    default:
      return { kind: "error", text: 'Unknown command "/' + name + '". Try /help.' };
  }
}

/**
 * The address must look like an address: a dot, a colon, or a CIDR
 * prefix. Without this, "/scan journal" would pass and end as a scan
 * that fails at the provider.
 */
function looksLikeTarget(s: string): boolean {
  return /^[A-Za-z0-9._:-]+(\/\d{1,2})?$/.test(s) && /[.:/]/.test(s);
}
