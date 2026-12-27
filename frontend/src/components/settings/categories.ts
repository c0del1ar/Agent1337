export const categories = {
  general: ["General", "Appearance, workspace storage and desktop behavior."],
  runtime: ["AI Runtime", "Choose the provider and model for new turns across conversations."],
  connections: ["Connections", "Connect external tools and resources through MCP servers."],
  execution: ["Execution", "Manage resource usage, shell behavior and computer control."],
  security: ["Security & Privacy", "Set tool and file boundaries, review privacy and export audit data."],
  platforms: ["Platforms", "Manage Bug Hunting mode and platform sessions."],
  skills: ["Skills", "Manage reusable skills here until they move to Library."],
} as const;

export type Category = keyof typeof categories;
const aliases = {
  basic: "general", desktop: "general", api: "runtime", "ai-runtime": "runtime",
  mcp: "connections", performance: "execution", shell: "execution",
  privacy: "security", "security-privacy": "security",
} as const;
export type SettingsTab = Category | keyof typeof aliases | "playbooks";

export function resolveCategory(tab = ""): Category {
  if (Object.hasOwn(categories, tab)) return tab as Category;
  return Object.hasOwn(aliases, tab) ? aliases[tab as keyof typeof aliases] : "general";
}
