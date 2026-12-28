import { SkillsLibrary } from "../components/library/SkillsLibrary";
import { describe, expect, it, vi, beforeEach } from "vitest";
import React from "react";
import { act, render, screen, fireEvent, waitFor, within } from "@testing-library/react";
import App from "../App";
import { ToolsLibrary } from "../components/library/ToolsLibrary";
import { PlaybookLibrary } from "../components/library/PlaybookLibrary";
import { IntegrationsLibrary } from "../components/library/IntegrationsLibrary";
import { LibraryWorkspace } from "../components/LibraryWorkspace";
import { WorkbenchPanel, type WorkbenchRequest } from "../components/WorkbenchPanel";
import { TaskDetailDrawer } from "../components/TaskDetailDrawer";
import { RunsPanel } from "../components/RunsPanel";
import { useChatStore } from "../stores/chatStore";
import { useProviderStore } from "../stores/providerStore";
import { useTaskStore } from "../stores/taskStore";
import { useRunStore } from "../stores/runStore";
import * as wails from "../lib/wails";
import shellCss from "../app/shell.css?raw";
import type {
  AgentRun,
  MCPSettingsView,
  Playbook,
  PlaybookInspection,
  ProviderInfo,
  ResultRow,
  RunDetailView,
  RunSummary,
  TaskDTO,
  ToolAvailabilityInfo,
  ToolInfo,
  WorkspaceEntry,
  WorkbenchArtifact,
  WorkbenchTaskContext,
} from "../lib/wails";

const project: WorkspaceEntry = { id: "ws_1", name: "Acme", path: "/w/Projects/acme" };

type Deferred<T> = {
  promise: Promise<T>;
  resolve: (value: T) => void;
  reject: (reason?: unknown) => void;
};

function deferred<T>(): Deferred<T> {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

async function renderArtifactReports() {
  vi.spyOn(wails, "workbenchArtifacts").mockResolvedValue([]);
  vi.spyOn(wails, "projectReports").mockResolvedValue([
    {
      id: "r_a",
      projectId: "ws_1",
      path: "/w/Reports/a.html",
      file: "a.html",
      createdAt: 100,
      taskCount: 1,
    },
    {
      id: "r_b",
      projectId: "ws_1",
      path: "/w/Reports/b.html",
      file: "b.html",
      createdAt: 200,
      taskCount: 2,
    },
  ]);
  vi.spyOn(wails, "findingsList").mockResolvedValue([]);
  render(
    <WorkbenchPanel
      request={{
        projectId: "ws_1",
        projectName: "Acme",
        section: "artifacts",
        origin: { kind: "artifact", label: "Artifact · Project", artifactId: "f_1" },
      }}
      onClose={vi.fn()}
      onOpenTask={vi.fn()}
      onOpenRun={vi.fn()}
    />,
  );
  expect(await screen.findByText("a.html")).toBeTruthy();
  expect(screen.getByText("b.html")).toBeTruthy();
}

const portScan: ToolInfo = {
  name: "port_scan",
  version: "1.0.0",
  category: "service",
  kind: "scanner",
  description: "Scan TCP ports on hosts.",
  params: [
    { name: "targets", type: "hostlist", required: true, description: "Hosts/CIDR to scan" },
    { name: "ports", type: "string", required: false, default: "top1000", description: "Port spec" },
  ],
  maxTargets: 512,
  tacticRank: 1,
  mitreId: "T1046",
  mitreName: "Network Service Discovery",
  riskLevel: "medium",
  inputKind: "network",
  chainStates: ["open"],
  binaries: ["nmap"],
  requiresPrivilege: false,
  offensive: false,
};

const hashCrack: ToolInfo = {
  name: "hash_crack",
  version: "0.2.0",
  category: "binary",
  kind: "utility",
  description: "Crack hashes with an external engine.",
  params: [],
  maxTargets: 0,
  tacticRank: -1,
  riskLevel: "high",
  inputKind: "file",
  binaries: ["hashcat|john"],
  requiresPrivilege: true,
};

const portAvail: ToolAvailabilityInfo = {
  name: "port_scan",
  available: true,
  binaries: ["nmap"],
  requiresPrivilege: false,
  requirements: [{ requirement: "nmap", alternatives: [{ name: "nmap", found: true }], satisfied: true }],
};
const hashAvail: ToolAvailabilityInfo = {
  name: "hash_crack",
  available: false,
  binaries: ["hashcat|john"],
  missing: ["hashcat|john"],
  requiresPrivilege: true,
  requirements: [
    {
      requirement: "hashcat|john",
      alternatives: [
        { name: "hashcat", found: false },
        { name: "john", found: false },
      ],
      satisfied: false,
    },
  ],
};

const savedPlaybook: Playbook = {
  id: "pb_1",
  name: "Host Recon",
  description: "Discover live hosts with a chained port scan",
  steps: [
    { tool: "discover_hosts", params: { targets: "127.0.0.1/30" } },
    { tool: "port_scan", params: { targets: "{{1}}" } },
  ],
  createdAt: 1700000000,
};

function inspectionFor(pb: Playbook, valid = true): PlaybookInspection {
  const hasTargets = pb.steps[0]?.params?.targets !== undefined && String(pb.steps[0]?.params?.targets).trim() !== "";
  const ok = valid && hasTargets;
  const step1Fields = [
    {
      step: 1,
      tool: pb.steps[0]?.tool ?? "port_scan",
      name: "targets",
      type: "hostlist" as const,
      required: true,
      description: "Hosts/CIDR to scan",
      value: pb.steps[0]?.params?.targets ?? "",
      missing: !hasTargets,
    },
    {
      step: 1,
      tool: pb.steps[0]?.tool ?? "port_scan",
      name: "ports",
      type: "string" as const,
      required: false,
      default: "top100",
      description: "Port spec",
      value: pb.steps[0]?.params?.ports,
    },
  ];
  const step2Fields = [
    {
      step: 2,
      tool: pb.steps[1]?.tool ?? "port_scan",
      name: "targets",
      type: "hostlist" as const,
      required: true,
      description: "Hosts/CIDR to scan",
      value: pb.steps[1]?.params?.targets ?? "{{1}}",
      usesSlot: true,
      usesSlotRefs: [1],
    },
  ];
  return {
    id: pb.id,
    name: pb.name,
    description: pb.description,
    createdAt: pb.createdAt,
    steps: [
      {
        step: 1,
        tool: pb.steps[0]?.tool ?? "port_scan",
        description: "Find live hosts",
        riskLevel: "medium",
        availability: portAvail,
        params: pb.steps[0]?.params ?? {},
        fields: step1Fields,
      },
      {
        step: 2,
        tool: pb.steps[1]?.tool ?? "port_scan",
        description: "Scan ports",
        riskLevel: "medium",
        availability: portAvail,
        params: pb.steps[1]?.params ?? {},
        fields: step2Fields,
      },
    ],
    inputs: [...step1Fields, ...step2Fields],
    dependencies: [],
    valid: ok,
    available: true,
    ready: ok,
    errors: ok ? [] : ['langkah 1 (discover_hosts): parameter wajib "targets" hilang'],
  };
}

beforeEach(() => {
  useProviderStore.getState().reset();
});

describe("Phase 4 Tool Library", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("renders dynamic registry inventory, filters, schema, and backend availability", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([portScan, hashCrack]);
    vi.spyOn(wails, "toolAvailabilityAll").mockResolvedValue([portAvail, hashAvail]);
    const devRun = vi.spyOn(wails, "devRunTool");
    const onUse = vi.fn();
    const onWorkflow = vi.fn();

    const { container } = render(<ToolsLibrary onUseInConversation={onUse} onAddToWorkflow={onWorkflow} />);
    expect(await screen.findByText("Scan TCP ports on hosts.")).toBeTruthy();
    expect(container.querySelector(".library-split.pp-library-tools")).toBeTruthy();
    expect(container.querySelectorAll(".library-filter-field").length).toBe(4);
    expect(container.querySelectorAll(".pp-select-control select").length).toBe(5);
    expect(screen.getByRole("group", { name: "Tool filters" })).toBeTruthy();
    // Select port_scan explicitly (hash_crack sorts first and has no params).
    fireEvent.click(screen.getByText("Scan TCP ports on hosts.").closest("button")!);
    expect(screen.getAllByText("Available").length).toBeGreaterThan(0);
    expect(screen.getByText(/Availability reports external binary readiness only/i)).toBeTruthy();
    expect(screen.getAllByText("targets").length).toBeGreaterThan(0);
    expect(screen.getByText(/default: "top1000"/)).toBeTruthy();
    expect(screen.getByText("2 tools")).toBeTruthy();
    const optionalDisclosure = screen.getByText("Optional parameters (1)").closest("details");
    expect(optionalDisclosure?.hasAttribute("open")).toBe(false);

    fireEvent.click(screen.getByRole("button", { name: "Use in current conversation" }));
    expect(onUse).toHaveBeenCalledWith("port_scan");
    fireEvent.click(screen.getByRole("button", { name: "Add to workflow" }));
    expect(onWorkflow).toHaveBeenCalledWith("port_scan");

    // Filter unavailable tools and inspect alternative binary requirements.
    fireEvent.change(screen.getByLabelText("Filter tools by availability"), { target: { value: "unavailable" } });
    await waitFor(() => expect(screen.queryByText("Scan TCP ports on hosts.")).toBeNull());
    expect(screen.getAllByText("Crack hashes with an external engine.").length).toBeGreaterThan(0);
    expect(screen.getAllByText("Unavailable").length).toBeGreaterThan(0);
    expect(screen.getByText("hashcat|john")).toBeTruthy();
    expect(screen.getByText(/○ hashcat/)).toBeTruthy();
    expect(screen.getByText(/○ john/)).toBeTruthy();
    expect(screen.getByText("one alternative required")).toBeTruthy();

    // Privilege filtering and binary/capability search use real metadata only.
    fireEvent.change(screen.getByLabelText("Filter tools by availability"), { target: { value: "" } });
    fireEvent.change(screen.getByLabelText("Filter tools by privilege"), { target: { value: "elevated" } });
    expect(screen.getAllByText("Crack hashes with an external engine.").length).toBeGreaterThan(0);
    expect(screen.queryByText("Scan TCP ports on hosts.")).toBeNull();
    fireEvent.change(screen.getByLabelText("Filter tools by privilege"), { target: { value: "standard" } });
    expect(screen.getAllByText("Scan TCP ports on hosts.").length).toBeGreaterThan(0);
    expect(screen.queryByText("Crack hashes with an external engine.")).toBeNull();
    fireEvent.change(screen.getByLabelText("Filter tools by privilege"), { target: { value: "" } });
    fireEvent.change(screen.getByLabelText("Search tools"), { target: { value: "hashcat" } });
    expect(screen.getAllByText("Crack hashes with an external engine.").length).toBeGreaterThan(0);
    expect(screen.queryByText("Scan TCP ports on hosts.")).toBeNull();
    fireEvent.change(screen.getByLabelText("Search tools"), { target: { value: "" } });
    fireEvent.change(screen.getByLabelText("Filter tools by availability"), { target: { value: "unavailable" } });

    fireEvent.click(screen.getByRole("button", { name: "Inspect requirements" }));
    expect(document.getElementById("library-tool-requirements")).toBeTruthy();

    // Search narrows by capability/name.
    fireEvent.change(screen.getByLabelText("Filter tools by availability"), { target: { value: "" } });
    fireEvent.change(screen.getByLabelText("Search tools"), { target: { value: "TCP ports" } });
    expect(screen.getAllByText("Scan TCP ports on hosts.").length).toBeGreaterThan(0);
    expect(screen.queryByText("Crack hashes with an external engine.")).toBeNull();

    // Library never executes tools directly: actions only reference them.
    expect(devRun).not.toHaveBeenCalled();
  });

  it("shows meaningful empty state when no tool matches filters", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([portScan]);
    vi.spyOn(wails, "toolAvailabilityAll").mockResolvedValue([portAvail]);
    render(<ToolsLibrary onUseInConversation={vi.fn()} onAddToWorkflow={vi.fn()} />);
    await screen.findAllByText("Scan TCP ports on hosts.");
    fireEvent.change(screen.getByLabelText("Search tools"), { target: { value: "zzz-none" } });
    expect(screen.getByText("No matching tools")).toBeTruthy();
  });
});

describe("Phase 4 Playbook Library", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useChatStore.getState().reset();
    useChatStore.setState({
      conversations: [
        { id: "c1", title: "Acme recon", createdAt: 1, updatedAt: 2, workspaceId: "ws_1" },
        { id: "c2", title: "Other project chat", createdAt: 1, updatedAt: 2, workspaceId: "ws_2" },
      ],
    });
    vi.spyOn(wails, "toolList").mockResolvedValue([portScan, hashCrack]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([savedPlaybook]);
    vi.spyOn(wails, "playbookInspect").mockResolvedValue(inspectionFor(savedPlaybook, true));
    vi.spyOn(wails, "playbookValidate").mockImplementation(async (pb) => inspectionFor(pb, true));
    vi.spyOn(wails, "playbookSave").mockImplementation(async (pb) => ({ ...pb, id: pb.id || "pb_new", createdAt: 1 }));
    vi.spyOn(wails, "playbookRun").mockResolvedValue({
      playbookId: "pb_1",
      projectId: "ws_1",
      convId: "",
      runId: "run_pb_1",
      steps: 2,
    });
    vi.spyOn(wails, "playbookDelete").mockResolvedValue(undefined);
  });

  it("inspects workflow inputs, validates through the backend, and launches a project Run", async () => {
    const validate = vi.mocked(wails.playbookValidate);
    const run = vi.mocked(wails.playbookRun);
    const onOpenRun = vi.fn();
    const { container } = render(
      <PlaybookLibrary
        projects={[project, { id: "ws_2", name: "Other", path: "/w/other" }]}
        onOpenRun={onOpenRun}
      />,
    );

    expect(await screen.findByText("Host Recon")).toBeTruthy();
    expect(container.querySelector(".library-split.pp-library-playbooks")).toBeTruthy();
    expect(screen.getByText("Project required")).toBeTruthy();
    await waitFor(() => expect(screen.getByText("Valid")).toBeTruthy());
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Host Recon"));
    expect(container.querySelectorAll(".pb-workflow-step").length).toBe(2);
    const summary = container.querySelector(".pb-run-summary");
    expect(summary?.textContent).toContain("Acme");
    expect(summary?.textContent).toContain("None — project-scoped Run");
    expect(screen.getByText("Workflow (2 steps)")).toBeTruthy();
    expect(screen.getByText("Ready")).toBeTruthy();
    expect(screen.getByText(/resolved to task:<id> at run time/)).toBeTruthy();
    expect(screen.getByLabelText("Playbook project")).toHaveValue("ws_1");
    expect(screen.getByLabelText("Playbook conversation")).toHaveValue("");
    // Only conversations belonging to selected project are offered.
    expect(screen.queryByText("Other project chat")).toBeNull();

    // Configure a supported input; Save persists through PlaybookSave.
    const targets = screen.getByLabelText("targets") as HTMLInputElement;
    fireEvent.change(targets, { target: { value: "10.0.0.0/24" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(wails.playbookSave).toHaveBeenCalled());
    const savedArg = vi.mocked(wails.playbookSave).mock.calls[0][0];
    expect(savedArg.steps[0].params?.targets).toBe("10.0.0.0/24");

    // Missing required input fails backend validation and never starts a Run.
    fireEvent.change(screen.getByLabelText("targets"), { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "Validate inputs" }));
    await waitFor(() => expect(validate).toHaveBeenCalled());
    expect(await screen.findByText(/parameter wajib "targets" hilang/i)).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Run playbook" }));
    await waitFor(() => expect(screen.getByText(/Validation failed/i)).toBeTruthy());
    expect(run).not.toHaveBeenCalled();

    // Valid input + project-scoped Run with no conversation (no fake conv).
    fireEvent.change(screen.getByLabelText("targets"), { target: { value: "127.0.0.1/30" } });
    fireEvent.click(screen.getByRole("button", { name: "Run playbook" }));
    await waitFor(() => expect(run).toHaveBeenCalledWith("pb_1", "ws_1", ""));
    expect(onOpenRun).toHaveBeenCalledWith("run_pb_1");

    // Optional conversation must belong to the selected project.
    fireEvent.change(screen.getByLabelText("Playbook conversation"), { target: { value: "c1" } });
    fireEvent.click(screen.getByRole("button", { name: "Run playbook" }));
    await waitFor(() => expect(run).toHaveBeenCalledWith("pb_1", "ws_1", "c1"));
  });

  it("requires a registered project before Run and blocks unavailable dependencies", async () => {
    vi.mocked(wails.playbookValidate).mockResolvedValue({
      ...inspectionFor(savedPlaybook, true),
      available: false,
      ready: false,
      dependencies: [
        {
          name: "nuclei",
          kind: "binary",
          required: true,
          satisfied: false,
          alternatives: [{ name: "nuclei", found: false }],
          usedBySteps: [1],
        },
      ],
    });
    const run = vi.mocked(wails.playbookRun);
    const { rerender } = render(
      <PlaybookLibrary projects={[]} onOpenRun={vi.fn()} onOpenProjects={vi.fn()} />,
    );
    expect(await screen.findByText("Host Recon")).toBeTruthy();
    expect(await screen.findByRole("button", { name: "Run playbook" })).toBeDisabled();
    expect(screen.getByText(/Playbooks require a registered project/i)).toBeTruthy();

    rerender(<PlaybookLibrary projects={[project]} onOpenRun={vi.fn()} />);
    await waitFor(() => expect(screen.getByRole("button", { name: "Run playbook" })).not.toBeDisabled());
    fireEvent.click(screen.getByRole("button", { name: "Run playbook" }));
    await waitFor(() => expect(screen.getByText(/Unavailable dependencies: nuclei/i)).toBeTruthy());
    expect(run).not.toHaveBeenCalled();
  });

  it("starts a new workflow seeded from Tool Library without executing anything", async () => {
    vi.mocked(wails.playbookList).mockResolvedValue([]);
    vi.mocked(wails.playbookValidate).mockImplementation(async (pb) => ({
      ...inspectionFor(pb, true),
      valid: false,
      ready: false,
      errors: [],
    }));
    render(
      <PlaybookLibrary
        projects={[project]}
        onOpenRun={vi.fn()}
        seedTool={{ tool: "port_scan", nonce: 1 }}
      />,
    );
    await waitFor(() => expect(screen.getByLabelText("Playbook name")).toHaveValue("Port Scan workflow"));
    expect(screen.getByText("New playbook")).toBeTruthy();
    expect(vi.mocked(wails.playbookRun)).not.toHaveBeenCalled();
  });
});

describe("Library Skills", () => {
  it("loads skills and toggles them, surfacing toggle failures in the Skills tab", async () => {
    const skill = {
      name: "recon",
      description: "Recon playbook",
      source: "workspace",
      path: "/skills/recon/SKILL.md",
      enabled: true,
      loadCount: 2,
    };
    vi.spyOn(wails, "skillsList").mockResolvedValue([skill]);
    const toggle = vi.spyOn(wails, "skillsToggle").mockResolvedValue([{ ...skill, enabled: false }]);

    render(<SkillsLibrary />);
    const folders = vi.spyOn(wails, "skillsOpenFolder").mockResolvedValue(undefined);
    await screen.findByText("recon");
    expect(screen.getByText("Loaded 2 times")).toBeVisible();
    fireEvent.click(screen.getByRole("button", {name:"Open .skills folder"}));
    fireEvent.click(screen.getByRole("button", {name:"Reveal recon folder"}));
    expect(folders.mock.calls).toEqual([[""], [skill.path]]);
    const switchBtn = screen.getByRole("switch", { name: "Toggle skill recon" });
    fireEvent.click(switchBtn);
    await waitFor(() => expect(toggle).toHaveBeenCalledWith("recon", false));
    await waitFor(() => expect(switchBtn.getAttribute("aria-checked")).toBe("false"));

    toggle.mockRejectedValueOnce(new Error("cannot write"));
    fireEvent.click(switchBtn);
    await waitFor(() => expect(screen.getByRole("alert").textContent).toMatch(/Could not update this skill/));
    expect(switchBtn.getAttribute("aria-checked")).toBe("false");
  });

  it("surfaces skills loading failures in the Skills tab", async () => {
    vi.spyOn(wails, "skillsList").mockRejectedValue(new Error("skills directory unavailable"));
    render(<SkillsLibrary />);
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toMatch(/Could not load skills/),
    );
  });

});

describe("Phase 4 Integrations Library", () => {
  const provider: ProviderInfo = {
    baseUrl: "https://api.agent1337.example",
    model: "agent-1",
    hasKey: true,
    keyMask: "sk-…1234",
    fromEnv: false,
    models: ["agent-1", "agent-2"],
  };
  const mcpView: MCPSettingsView = {
    servers: [
      {
        name: "burp",
        transport: "http",
        command: "",
        args: [],
        url: "https://burp.local/mcp?token=super-secret-token",
        headers: { Authorization: "Bearer super-secret-token" },
        enabled: true,
      },
      {
        name: "semgrep",
        transport: "stdio",
        command: "semgrep",
        args: ["mcp"],
        env: { API_TOKEN: "env-secret-value" },
        enabled: true,
      },
      { name: "offline", transport: "stdio", command: "offline-mcp", args: [], enabled: false },
    ],
    status: [
      { name: "burp", enabled: true, tool_count: 2 },
      { name: "semgrep", enabled: true, tool_count: 0, error: "binary not found" },
    ],
  };

  beforeEach(() => {
    vi.restoreAllMocks();
    vi.spyOn(wails, "providerGet").mockResolvedValue(provider);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({
      list: [
        { id: "cp_1", name: "Local LLM", baseUrl: "http://localhost:11434/v1", apiKey: "sk-custom-secret", model: "local-model" },
      ],
      active: "",
    });
    vi.spyOn(wails, "providerTest").mockResolvedValue({ ok: false, latencyMs: 12, error: "401 unauthorized" });
    vi.spyOn(wails, "customProviderActivate").mockResolvedValue({
      outcome: "activated",
      provider: { id: "cp_1", name: "Local LLM", baseUrl: "http://localhost:11434/v1", apiKey: "sk-c…cret", model: "local-model" },
      model: "local-model",
      verified: true,
      verification: "endpoint_verified",
    });
    vi.spyOn(wails, "customProviderDeactivate").mockResolvedValue(undefined);
    vi.spyOn(wails, "mcpSettings").mockResolvedValue(mcpView);
    vi.spyOn(wails, "mcpSettingsSave").mockImplementation(async (servers) => ({
      servers,
      status: mcpView.status.map((s) => ({
        ...s,
        enabled: servers.find((x) => x.name === s.name)?.enabled ?? s.enabled,
        error: servers.find((x) => x.name === s.name)?.enabled === false ? undefined : s.error,
      })),
    }));
    vi.spyOn(wails, "mcpServerTest").mockResolvedValue({ tools: ["scan", "scan/foo"] });
    vi.spyOn(wails, "mcpServerTools").mockResolvedValue([
      { name: "blocked", fullName: "mcp_burp__blocked", risk: "high", origin: "annotations", allowed: false },
      { name: "scan", fullName: "mcp_burp__scan", risk: "medium", origin: "annotations", allowed: true },
    ]);
    vi.spyOn(wails, "mcpServerDiag").mockResolvedValue({
      name: "semgrep", transport: "stdio", target: "semgrep mcp", connected: false, toolCount: 0,
      lastError: "binary not found", stderr: "stderr tail line",
    });
    vi.spyOn(wails, "mcpServerRestart").mockResolvedValue(undefined);
  });

  it("shows real provider/MCP statuses, errors, and never renders stored secrets", async () => {
    const onOpenSettings = vi.fn();
    const onReference = vi.fn();
    const { container } = render(
      <IntegrationsLibrary onOpenSettingsTab={onOpenSettings} onReferenceInConversation={onReference} />,
    );

    expect(await screen.findByText("Agent1337 Developer API")).toBeTruthy();
    expect(container.querySelector(".integrations-library.pp-library-integrations")).toBeTruthy();
    expect(screen.getByText("https://api.agent1337.example")).toBeTruthy();
    expect(screen.getAllByText("agent-1").length).toBeGreaterThan(0);
    expect(screen.getByText(/Stored · sk-…1234/)).toBeTruthy();
    expect(await screen.findByText("Enabled")).toBeTruthy();
    expect(screen.queryByText("Connected")).toBeNull();
    expect(screen.getByText("Error")).toBeTruthy();
    expect(screen.getAllByText("Disabled").length).toBeGreaterThan(0);
    expect(screen.getByText("Connection failed")).toBeTruthy();
    expect(screen.getByText("Configured command or prerequisite could not be started.")).toBeTruthy();
    expect(screen.getByText(/Open Connections to retry/i)).toBeTruthy();
    // The full backend error stays behind Diagnostics, not in the default row.
    expect(screen.queryByText(/binary not found/i)).toBeNull();

    // Raw credentials returned in this mocked config must not be displayed.
    expect(screen.queryByText(/super-secret-token/)).toBeNull();
    expect(screen.queryByText(/env-secret-value/)).toBeNull();
    expect(screen.queryByText(/sk-custom-secret/)).toBeNull();
    expect(screen.getByText("API key stored")).toBeTruthy();

    expect(screen.queryByRole("button", {name:/Test endpoint|Use built-in|Activate|Restart|^Test$/i})).toBeNull();
    expect(screen.queryByRole("switch")).toBeNull();
    expect(screen.getByText("Available models")).toBeTruthy();
    expect(wails.providerTest).not.toHaveBeenCalled();

    // Provider and MCP management stay separated.
    fireEvent.click(screen.getByRole("button", { name: /Open AI Runtime/ }));
    expect(onOpenSettings).toHaveBeenCalledWith("runtime");
    fireEvent.click(screen.getByRole("button", { name: /Open Connections/ }));
    expect(onOpenSettings).toHaveBeenCalledWith("connections");
  });

  it("keeps MCP inspection and permitted references read-only", async () => {
    const onReference = vi.fn();
    render(<IntegrationsLibrary onReferenceInConversation={onReference} />);
    await screen.findByText("burp");
    await screen.findByText("semgrep", {selector:"strong"});

    const burpRow = screen.getByText("burp").closest("li") as HTMLElement;
    const semgrepRow = screen.getByText("semgrep", {selector:"strong"}).closest("li") as HTMLElement;

    // Tools list and chat reference action use the existing MCP discovery contract.
    fireEvent.click(within(burpRow).getByRole("button", { name: "Tools" }));
    await waitFor(() => expect(wails.mcpServerTools).toHaveBeenCalledWith("burp"));
    expect(await screen.findByText("mcp_burp__scan")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Reference in chat" }));
    expect(onReference).toHaveBeenCalledWith("Use mcp_burp__scan to ");

    // Diagnostics show real backend data.
    fireEvent.click(within(semgrepRow).getByRole("button", { name: "Diagnostics" }));
    await waitFor(() => expect(wails.mcpServerDiag).toHaveBeenCalledWith("semgrep"));
    const diag = await screen.findByRole("region", { name: "Diagnostics for semgrep" });
    expect(within(diag).getByText("stdio")).toBeTruthy();
    expect(within(diag).getByText("semgrep mcp")).toBeTruthy();
    expect(within(diag).getByText("Offline")).toBeTruthy();
    expect(within(diag).getByText("binary not found")).toBeTruthy();
    expect(within(diag).getByText("stderr tail line")).toBeTruthy();
    expect(within(diag).getByText(/Last sanitized error/i)).toBeTruthy();
    expect(screen.getByText("Local LLM")).toBeVisible();
    for (const mutate of [wails.mcpServerRestart, wails.mcpServerTest, wails.mcpSettingsSave,
      wails.customProviderActivate, wails.customProviderDeactivate]) {
      expect(mutate).not.toHaveBeenCalled();
    }
  });
});

describe("Phase 4 Contextual Workbench", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  type WorkbenchResultPage = { rows: ResultRow[]; total: number };

  async function renderOutputTaskResults() {
    vi.spyOn(wails, "workbenchTasks").mockResolvedValue([
      { id: "t1", tool: "port_scan", status: "completed", createdAt: 100 },
    ]);
    vi.spyOn(wails, "workbenchTask").mockResolvedValue({
      id: "t1",
      tool: "port_scan",
      status: "completed",
      createdAt: 100,
      projectId: "ws_1",
      params: { targets: "127.0.0.1" },
    });
    vi.spyOn(wails, "workbenchTaskLogs").mockResolvedValue([
      { seq: 1, ts: 10, level: "info", msg: "scan started" },
    ]);
    render(
      <WorkbenchPanel
        request={{
          projectId: "ws_1",
          projectName: "Acme",
          section: "output",
          origin: { kind: "task", label: "Task t1 · port_scan", taskId: "t1" },
        }}
        onClose={vi.fn()}
        onOpenTask={vi.fn()}
        onOpenRun={vi.fn()}
      />,
    );
    expect(await screen.findByText("scan started")).toBeTruthy();
    fireEvent.click(screen.getByRole("tab", { name: /Results/ }));
  }

  it("browses project files, previews bounded content, preserves origin, and defers Terminal", async () => {
    vi.spyOn(wails, "workbenchFiles").mockImplementation(async (_pid, path = "") => ({
      projectId: "ws_1",
      path,
      entries:
        path === ""
          ? [
              { name: "notes.txt", path: "notes.txt", isDir: false, sizeBytes: 12, modTime: 100 },
              { name: "docs", path: "docs", isDir: true, sizeBytes: 0, modTime: 100 },
            ]
          : [{ name: "readme.md", path: "docs/readme.md", isDir: false, sizeBytes: 8, modTime: 100 }],
    }));
    vi.spyOn(wails, "workbenchFilePreview").mockImplementation(async (_pid, path) => ({
      projectId: "ws_1",
      path,
      name: path.split("/").pop() || path,
      sizeBytes: 12,
      modTime: 100,
      kind: "text",
      content: `content of ${path}`,
    }));
    const onClose = vi.fn();
    const request: WorkbenchRequest = {
      projectId: "ws_1",
      projectName: "Acme",
      section: "files",
      origin: { kind: "project", label: "Project files · Acme" },
    };
    render(
      <WorkbenchPanel
        request={request}
        onClose={onClose}
        onOpenTask={vi.fn()}
        onOpenRun={vi.fn()}
      />,
    );

    expect(screen.getByRole("region", { name: "Contextual Workbench" })).toBeTruthy();
    expect(screen.getByText("Project files · Acme")).toBeTruthy();
    expect(await screen.findByText("notes.txt")).toBeTruthy();
    expect(screen.getByText(/paths are project-relative; symlinks, traversal, and internal metadata are rejected/i)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /notes\.txt/ }));
    expect(await screen.findByText("content of notes.txt")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /docs/ }));
    expect(await screen.findByText("readme.md")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: /readme\.md/ }));
    expect(await screen.findByText("content of docs/readme.md")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Acme" }));
    expect(await screen.findByText("notes.txt")).toBeTruthy();

    fireEvent.click(screen.getByRole("tab", { name: "Terminal" }));
    expect(screen.getByText("Interactive terminal deferred")).toBeTruthy();
    expect(screen.getByText(/does not expose an unrestricted OS shell/i)).toBeTruthy();
    expect(document.querySelector(".wb-terminal-deferred input, .wb-terminal-deferred textarea")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: /Return/ }));
    expect(onClose).toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Close Workbench" }));
    expect(onClose).toHaveBeenCalledTimes(2);
  });

  it("loads project task output with Run scoping, logs filtering, and bounded result queries", async () => {
    const tasks: wails.WorkbenchTaskSummary[] = [
      { id: "t1", tool: "port_scan", status: "completed", runId: "run_1", conversationId: "c1", createdAt: 100 },
      { id: "t2", tool: "discover_hosts", status: "failed", runId: "run_2", createdAt: 90 },
    ];
    vi.spyOn(wails, "workbenchTasks").mockResolvedValue(tasks);
    const taskCtx: WorkbenchTaskContext = {
      id: "t1",
      tool: "port_scan",
      status: "completed",
      runId: "run_1",
      conversationId: "c1",
      createdAt: 100,
      projectId: "ws_1",
      params: { targets: "127.0.0.1" },
      counters: { rows: 2 },
    };
    vi.spyOn(wails, "workbenchTask").mockImplementation(async (_pid, id) => ({
      ...taskCtx,
      id,
      tool: id === "t1" ? "port_scan" : "discover_hosts",
      runId: id === "t1" ? "run_1" : "run_2",
    }));
    vi.spyOn(wails, "workbenchTaskLogs").mockResolvedValue([
      { seq: 1, ts: 10, level: "info", msg: "scan started" },
      { seq: 2, ts: 11, level: "warn", msg: "slow host" },
      { seq: 3, ts: 12, level: "info", msg: "scan done" },
    ]);
    const results = vi.spyOn(wails, "workbenchTaskResults").mockImplementation(async () => ({
      rows: [{ seq: 1, target: "127.0.0.1", port: 80, state: "open", detail: "http" }],
      total: 1,
    }));
    const onOpenTask = vi.fn();
    const onOpenRun = vi.fn();
    render(
      <WorkbenchPanel
        request={{
          projectId: "ws_1",
          projectName: "Acme",
          section: "output",
          origin: { kind: "run", label: "Run run_1", runId: "run_1" },
        }}
        onClose={vi.fn()}
        onOpenTask={onOpenTask}
        onOpenRun={onOpenRun}
      />,
    );

    expect(await screen.findByText("scan started")).toBeTruthy();
    expect(screen.getByText(/Showing a bounded tail \(last 3 lines\)/)).toBeTruthy();
    expect(wails.workbenchTasks).toHaveBeenCalledWith("ws_1", 200);
    // Run origin scopes task list to this Run initially.
    expect(screen.queryByText(/discover_hosts/)).toBeNull();

    // Filter loaded logs.
    fireEvent.change(screen.getByLabelText("Filter task logs"), { target: { value: "slow" } });
    expect(screen.getByText("slow host")).toBeTruthy();
    expect(screen.queryByText("scan done")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Open task" }));
    expect(onOpenTask).toHaveBeenCalledWith("t1");
    fireEvent.click(screen.getByRole("button", { name: "Open run" }));
    expect(onOpenRun).toHaveBeenCalledWith("run_1");

    fireEvent.click(screen.getByRole("tab", { name: /Results/ }));
    await waitFor(() => expect(results).toHaveBeenCalled());
    expect(await screen.findByText("127.0.0.1")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Search task results"), { target: { value: "127" } });
    fireEvent.change(screen.getByLabelText("Filter task results by state"), { target: { value: "open" } });
    await waitFor(() =>
      expect(results).toHaveBeenCalledWith("ws_1", "t1", "open", "127", "seq", "asc", 0, 100),
    );

    // Switch to all project tasks and load another task's output.
    fireEvent.change(screen.getByLabelText("Filter project tasks by Run"), { target: { value: "all" } });
    await waitFor(() => expect(screen.getByText("Discover Hosts")).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: /Discover Hosts/ }));
    await waitFor(() => expect(wails.workbenchTask).toHaveBeenCalledWith("ws_1", "t2"));
  });

  it("ignores a stale result response when filters change during debounce", async () => {
    const first = deferred<WorkbenchResultPage>();
    const results = vi
      .spyOn(wails, "workbenchTaskResults")
      .mockImplementationOnce(() => first.promise)
      .mockResolvedValueOnce({
        rows: [
          { seq: 2, target: "current-host", port: 443, state: "open", detail: "fresh" },
        ],
        total: 1,
      });

    await renderOutputTaskResults();
    await waitFor(() => expect(results).toHaveBeenCalledTimes(1));
    expect(results).toHaveBeenLastCalledWith("ws_1", "t1", "", "", "seq", "asc", 0, 100);

    fireEvent.change(screen.getByLabelText("Search task results"), {
      target: { value: "current" },
    });
    fireEvent.change(screen.getByLabelText("Filter task results by state"), {
      target: { value: "open" },
    });

    // Resolve the old request before the replacement's 180 ms debounce fires.
    await act(async () => {
      first.resolve({
        rows: [
          { seq: 101, target: "stale-host", port: 22, state: "closed", detail: "stale" },
        ],
        total: 9,
      });
      await Promise.resolve();
    });

    expect(screen.queryByText("stale-host")).toBeNull();
    expect(results).toHaveBeenCalledTimes(1);

    await waitFor(() => expect(results).toHaveBeenCalledTimes(2));
    expect(results).toHaveBeenLastCalledWith("ws_1", "t1", "open", "current", "seq", "asc", 0, 100);
    expect(await screen.findByText("current-host")).toBeTruthy();
    expect(screen.queryByText("stale-host")).toBeNull();
    expect(screen.getByText(/1 of 1 row/)).toBeTruthy();
  });

  it("invalidates a pending result request when leaving Results for Logs", async () => {
    const first = deferred<WorkbenchResultPage>();
    const second = deferred<WorkbenchResultPage>();
    const results = vi
      .spyOn(wails, "workbenchTaskResults")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => second.promise);

    await renderOutputTaskResults();
    await waitFor(() => expect(results).toHaveBeenCalledTimes(1));

    fireEvent.click(screen.getByRole("tab", { name: /Logs/ }));
    expect(screen.getByText("scan started")).toBeTruthy();

    await act(async () => {
      first.resolve({
        rows: [
          { seq: 101, target: "stale-host", port: 22, state: "closed", detail: "stale" },
        ],
        total: 9,
      });
      await Promise.resolve();
    });
    expect(screen.queryByText("stale-host")).toBeNull();

    fireEvent.click(screen.getByRole("tab", { name: /Results/ }));
    await waitFor(() => expect(results).toHaveBeenCalledTimes(2));
    expect(screen.queryByText("stale-host")).toBeNull();

    await act(async () => {
      second.resolve({
        rows: [
          { seq: 2, target: "fresh-host", port: 443, state: "open", detail: "fresh" },
        ],
        total: 1,
      });
      await Promise.resolve();
    });

    expect(await screen.findByText("fresh-host")).toBeTruthy();
    expect(screen.queryByText("stale-host")).toBeNull();
    expect(screen.getByText(/1 of 1 row/)).toBeTruthy();
  });

  it("keeps rows, totals, errors, loading, and Load More pagination for current queries", async () => {
    const first = deferred<WorkbenchResultPage>();
    const more = deferred<WorkbenchResultPage>();
    const failed = deferred<WorkbenchResultPage>();
    const results = vi
      .spyOn(wails, "workbenchTaskResults")
      .mockImplementationOnce(() => first.promise)
      .mockImplementationOnce(() => more.promise)
      .mockImplementationOnce(() => failed.promise);

    await renderOutputTaskResults();
    await waitFor(() => expect(results).toHaveBeenCalledTimes(1));
    expect(screen.getByText("Loading results…")).toBeTruthy();

    await act(async () => {
      first.resolve({
        rows: [
          { seq: 1, target: "row-one-host", port: 80, state: "open", detail: "one" },
        ],
        total: 2,
      });
      await Promise.resolve();
    });
    expect(await screen.findByText("row-one-host")).toBeTruthy();
    expect(screen.getByText(/1 of 2 rows/)).toBeTruthy();
    expect(screen.queryByText("Loading results…")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Load more" }));
    await waitFor(() => expect(results).toHaveBeenCalledTimes(2));
    expect(results).toHaveBeenLastCalledWith("ws_1", "t1", "", "", "seq", "asc", 1, 100);
    expect(screen.getByRole("button", { name: "Loading…" })).toBeDisabled();

    await act(async () => {
      more.resolve({
        rows: [
          { seq: 2, target: "row-two-host", port: 443, state: "open", detail: "two" },
        ],
        total: 2,
      });
      await Promise.resolve();
    });
    expect(await screen.findByText("row-two-host")).toBeTruthy();
    expect(screen.getByText("row-one-host")).toBeTruthy();
    expect(screen.getByText(/2 of 2 rows/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();

    fireEvent.change(screen.getByLabelText("Filter task results by state"), {
      target: { value: "closed" },
    });
    await waitFor(() => expect(results).toHaveBeenCalledTimes(3));
    expect(results).toHaveBeenLastCalledWith("ws_1", "t1", "closed", "", "seq", "asc", 0, 100);

    await act(async () => {
      failed.reject(new Error("result query failed"));
      await Promise.resolve();
    });
    await waitFor(() =>
      expect(screen.getByRole("alert").textContent).toContain("result query failed"),
    );
    expect(screen.queryByText("row-one-host")).toBeNull();
    expect(screen.queryByText("row-two-host")).toBeNull();
    expect(screen.queryByText("Loading results…")).toBeNull();
    expect(screen.getByText(/0 of 0 rows/)).toBeTruthy();
  });

  it("shows artifact provenance, previews readable artifacts, and links related reports/findings", async () => {
    const artifacts: WorkbenchArtifact[] = [
      {
        id: "f_in", taskId: "t1", name: "output.txt", path: "Results/output.txt", kind: "text",
        sizeBytes: 20, createdAt: 100, projectId: "ws_1", tool: "port_scan",
        taskStatus: "completed", runId: "run_1", conversationId: "c1", readable: true,
      },
      {
        id: "f_out", taskId: "t1", name: "outside.txt", kind: "text", sizeBytes: 5, createdAt: 101,
        projectId: "ws_1", tool: "port_scan", taskStatus: "completed", readable: false,
        unavailable: "Artifact path is outside the project or not safe to read.",
      },
    ];
    vi.spyOn(wails, "workbenchArtifacts").mockResolvedValue(artifacts);
    const preview = vi.spyOn(wails, "workbenchArtifactPreview").mockResolvedValue({
      projectId: "ws_1",
      path: "Results/output.txt",
      name: "output.txt",
      sizeBytes: 20,
      modTime: 100,
      kind: "text",
      content: "artifact output\n",
    });
    vi.spyOn(wails, "projectReports").mockResolvedValue([
      { id: "r1", projectId: "ws_1", path: "/w/Reports/2026.html", file: "2026.html", createdAt: 100, taskCount: 2 },
    ]);
    const openReport = vi.spyOn(wails, "projectReportOpen").mockResolvedValue(undefined);
    vi.spyOn(wails, "findingsList").mockResolvedValue([
      {
        id: "fnd1", projectId: "ws_1", title: "Exposed admin", severity: "high", confidence: "high",
        asset: "127.0.0.1", bodyMd: "body", evidence: "[]", state: "draft", createdAt: 100, updatedAt: 100,
      },
    ]);
    const onOpenFinding = vi.fn();
    const onOpenProjectTab = vi.fn();
    render(
      <WorkbenchPanel
        request={{
          projectId: "ws_1",
          projectName: "Acme",
          section: "artifacts",
          origin: { kind: "artifact", label: "Artifact f_in · Task t1", taskId: "t1", artifactId: "f_in", runId: "run_1" },
        }}
        onClose={vi.fn()}
        onOpenTask={vi.fn()}
        onOpenRun={vi.fn()}
        onOpenFinding={onOpenFinding}
        onOpenProjectTab={onOpenProjectTab}
      />,
    );

    expect(await screen.findByText("artifact output")).toBeTruthy();
    expect(preview).toHaveBeenCalledWith("ws_1", "f_in");
    expect(screen.getByText("Artifact f_in · Task t1")).toBeTruthy();
    expect(screen.getByText("run_1")).toBeTruthy();
    expect(screen.getByText("c1")).toBeTruthy();
    expect(screen.getByText("this Run")).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /outside\.txt/ }));
    expect((await screen.findAllByText(/Artifact path is outside the project/i)).length).toBeGreaterThan(0);
    expect(preview).not.toHaveBeenCalledWith("ws_1", "f_out");

    fireEvent.click(screen.getByRole("button", { name: "Open report" }));
    await waitFor(() => expect(openReport).toHaveBeenCalledWith("ws_1", "r1"));
    fireEvent.click(screen.getByRole("button", { name: "Open finding" }));
    expect(onOpenFinding).toHaveBeenCalledWith("fnd1");
    fireEvent.click(screen.getByRole("button", { name: "Project reports" }));
    expect(onOpenProjectTab).toHaveBeenCalledWith("reports");
  });
});

describe("Phase 4 Artifact report notifications", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  function clickOpenReport(index: number) {
    fireEvent.click(screen.getAllByRole("button", { name: "Open report" })[index]);
  }

  it("keeps the newer success notice when an older success resolves later", async () => {
    const reportA = deferred<void>();
    const reportB = deferred<void>();
    const open = vi
      .spyOn(wails, "projectReportOpen")
      .mockImplementationOnce(() => reportA.promise)
      .mockImplementationOnce(() => reportB.promise);

    await renderArtifactReports();
    clickOpenReport(0);
    clickOpenReport(1);
    await waitFor(() => expect(open).toHaveBeenCalledTimes(2));

    await act(async () => {
      reportB.resolve(undefined);
      await Promise.resolve();
    });
    expect(await screen.findByText("Opened report b.html.")).toBeTruthy();

    await act(async () => {
      reportA.resolve(undefined);
      await Promise.resolve();
    });

    expect(screen.getByText("Opened report b.html.")).toBeTruthy();
    expect(screen.queryByText("Opened report a.html.")).toBeNull();
    expect(open).toHaveBeenNthCalledWith(1, "ws_1", "r_a");
    expect(open).toHaveBeenNthCalledWith(2, "ws_1", "r_b");
  });

  it("keeps the newer success notice when an older failure resolves later", async () => {
    const reportA = deferred<void>();
    const reportB = deferred<void>();
    const open = vi
      .spyOn(wails, "projectReportOpen")
      .mockImplementationOnce(() => reportA.promise)
      .mockImplementationOnce(() => reportB.promise);

    await renderArtifactReports();
    clickOpenReport(0);
    clickOpenReport(1);
    await waitFor(() => expect(open).toHaveBeenCalledTimes(2));

    await act(async () => {
      reportB.resolve(undefined);
      await Promise.resolve();
    });
    expect(await screen.findByText("Opened report b.html.")).toBeTruthy();

    await act(async () => {
      reportA.reject(new Error("disk full"));
      await Promise.resolve();
    });

    expect(screen.getByText("Opened report b.html.")).toBeTruthy();
    expect(screen.queryByText(/Could not open report a\.html/)).toBeNull();
  });

  it("keeps the latest failure notice and ignores an older success", async () => {
    const reportA = deferred<void>();
    const reportB = deferred<void>();
    const open = vi
      .spyOn(wails, "projectReportOpen")
      .mockImplementationOnce(() => reportA.promise)
      .mockImplementationOnce(() => reportB.promise);

    await renderArtifactReports();
    clickOpenReport(0);
    clickOpenReport(1);
    await waitFor(() => expect(open).toHaveBeenCalledTimes(2));

    await act(async () => {
      reportA.resolve(undefined);
      await Promise.resolve();
    });
    expect(screen.queryByText("Opened report a.html.")).toBeNull();
    expect(screen.queryByText(/Opened report/)).toBeNull();

    await act(async () => {
      reportB.reject(new Error("permission denied"));
      await Promise.resolve();
    });

    expect(screen.getByText("Could not open report b.html: permission denied")).toBeTruthy();
    expect(screen.queryByText("Opened report a.html.")).toBeNull();
    expect(screen.queryByText("Opened report b.html.")).toBeNull();
  });
});

describe("Phase 4 navigation integration", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
    useChatStore.getState().reset();
    useChatStore.setState({ conversations: [], providerConfigured: null, providerStatus: null });
    useTaskStore.setState({ tasks: {}, order: [], unread: {} });
    useRunStore.setState({ byId: {}, eventsByRun: {}, updateRevision: 0, agentRevision: 0 });
    localStorage.clear();
  });

  it("adds Library as a permanent rail destination and returns from Workbench with project state intact", async () => {
    vi.spyOn(wails, "workspaceList").mockResolvedValue([project]);
    vi.spyOn(wails, "authorizedScopeStatus").mockResolvedValue({
      projectId: project.id,
      definition: { configured: false, loaded: false, included: 0, excluded: 0 },
      enforcement: { modeEnabled: false, active: false, reason: "mode_off" },
    });
    vi.spyOn(wails, "projectReports").mockResolvedValue([]);
    vi.spyOn(wails, "toolList").mockResolvedValue([portScan]);
    vi.spyOn(wails, "toolAvailabilityAll").mockResolvedValue([portAvail]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([]);
    vi.spyOn(wails, "providerGet").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    vi.spyOn(wails, "mcpSettings").mockResolvedValue({ servers: [], status: [] });
    vi.spyOn(wails, "workbenchFiles").mockResolvedValue({ projectId: project.id, path: "", entries: [] });

    const { container } = render(<App />);
    await waitFor(() => expect(container.querySelector(".compositor-rail")).toBeTruthy());
    const root = container.querySelector(".compositor-root") as HTMLElement;
    const beforeTheme = root.getAttribute("data-theme");
    fireEvent.click(screen.getByRole("button", { name: "Toggle theme" }));
    expect(root.getAttribute("data-theme")).not.toBe(beforeTheme);
    fireEvent.click(screen.getByRole("button", { name: "Toggle theme" }));

    const libraryBtn = screen.getByRole("button", { name: "Library" });
    fireEvent.click(libraryBtn);
    expect(await screen.findByText("Capabilities, workflows & connections")).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Tools" })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Playbooks" })).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Integrations" })).toBeTruthy();
    expect((await screen.findAllByText("Scan TCP ports on hosts.")).length).toBeGreaterThan(0);

    // Navigate to the project workspace and switch to Reports (state to preserve).
    fireEvent.click(screen.getByRole("button", { name: "Projects workspace" }));
    await waitFor(() => expect(screen.getByRole("heading", { name: "Acme" })).toBeTruthy());
    fireEvent.click(screen.getByRole("tab", { name: /Reports/ }));
    expect(await screen.findByText("No reports yet")).toBeTruthy();

    // Open contextual Workbench from project header; rail has no Workbench item.
    expect(screen.queryByRole("button", { name: "Workbench" })).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Workbench" }));
    expect(await screen.findByRole("region", { name: "Contextual Workbench" })).toBeTruthy();
    expect(screen.getByText("Project files · Acme")).toBeTruthy();
    expect(container.querySelector(".compositor-canvas--workbench-open")).toBeTruthy();
    // Underlying project workspace remains mounted (hidden, not destroyed).
    expect(container.querySelector(".project-workspace")).toBeTruthy();
    expect(wails.workbenchFiles).toHaveBeenCalledWith(project.id, "");
    expect(screen.queryByRole("button", { name: "Library" })).toBeTruthy(); // rail persists
    expect(screen.getAllByRole("button", { name: /Workbench/ }).length).toBeGreaterThan(0);

    // Closing returns to the same project surface and preserved Reports tab.
    fireEvent.click(screen.getByRole("button", { name: /Return/ }));
    await waitFor(() => expect(screen.queryByRole("region", { name: "Contextual Workbench" })).toBeNull());
    expect(container.querySelector(".compositor-canvas--workbench-open")).toBeNull();
    expect(screen.getByRole("heading", { name: "Acme" })).toBeTruthy();
    expect(screen.getByText("No reports yet")).toBeTruthy();
  });

  it("links Task drawer and Run detail output into the same contextual Workbench", async () => {
    const task: TaskDTO = {
      id: "t_drawer", tool: "port_scan", toolVersion: "1.0", status: "completed",
      workdir: "/w", createdAt: 100, counters: {}, params: {}, runId: "run_1", conversationId: "c1",
    };
    vi.spyOn(wails, "taskGet").mockResolvedValue(task);
    vi.spyOn(wails, "taskList").mockResolvedValue([task]);
    vi.spyOn(wails, "taskArtifacts").mockResolvedValue([
      { id: "f_1", taskId: task.id, name: "out.txt", path: "/w/out.txt", kind: "text", sizeBytes: 3, createdAt: 100 },
    ]);
    const wb = vi.fn();
    const { unmount } = render(
      <TaskDetailDrawer taskId={task.id} onClose={vi.fn()} onOpenWorkbench={wb} />,
    );
    fireEvent.click(await screen.findByRole("button", { name: "Workbench" }));
    expect(wb).toHaveBeenCalledWith(task.id);
    fireEvent.click(screen.getByRole("tab", { name: /Files/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Open artifact out.txt in Workbench" }));
    expect(wb).toHaveBeenLastCalledWith(task.id, "f_1");
    unmount();

    const run: AgentRun = {
      id: "run_1", projectId: "ws_1", trigger: "playbook", status: "completed",
      pendingGateCount: 0, createdAt: 100, startedAt: 100, finishedAt: 110, outcomeJson: "{}",
    };
    const summary: RunSummary = {
      id: "run_1", projectId: "ws_1", trigger: "playbook", status: "completed",
      pendingGateCount: 0, createdAt: 100, startedAt: 100, finishedAt: 110,
      projectName: "Acme", taskCount: 1, activeTaskCount: 0, agentCount: 0, activeAgentCount: 0,
    };
    const detail: RunDetailView = {
      run, projectName: "Acme", events: [], tasks: [], agents: [], gates: [], children: [],
      taskCount: 1, activeTaskCount: 0, agentCount: 0, activeAgentCount: 0,
    };
    vi.spyOn(wails, "runSearch").mockResolvedValue([summary]);
    vi.spyOn(wails, "runDetail").mockResolvedValue(detail);
    const onOpenWorkbench = vi.fn();
    const { unmount: unmountRun } = render(
      <RunsPanel projectId="ws_1" onOpenWorkbench={onOpenWorkbench} />,
    );
    await waitFor(() => expect(screen.getByText("run_1")).toBeTruthy());
    await waitFor(() => expect(screen.getByRole("button", { name: "Workbench" })).toBeTruthy());
    fireEvent.click(screen.getByRole("button", { name: "Workbench" }));
    expect(onOpenWorkbench).toHaveBeenCalledWith("ws_1", "run_1");
    unmountRun();
  });

  it("LibraryWorkspace shares Tools/Playbooks/Integrations tabs and seeds workflows from Tools", async () => {
    vi.spyOn(wails, "toolList").mockResolvedValue([portScan]);
    vi.spyOn(wails, "toolAvailabilityAll").mockResolvedValue([portAvail]);
    vi.spyOn(wails, "playbookList").mockResolvedValue([]);
    vi.spyOn(wails, "playbookValidate").mockImplementation(async (pb) => inspectionFor(pb, true));
    vi.spyOn(wails, "providerGet").mockResolvedValue(null);
    vi.spyOn(wails, "customProvidersList").mockResolvedValue({ list: [], active: "" });
    vi.spyOn(wails, "mcpSettings").mockResolvedValue({ servers: [], status: [] });
    const onUse = vi.fn();
    const { container } = render(
      <LibraryWorkspace
        projects={[project]}
        onOpenRun={vi.fn()}
        onUseInConversation={onUse}
      />,
    );
    expect((await screen.findAllByText("Scan TCP ports on hosts.")).length).toBeGreaterThan(0);
    expect(container.querySelector(".library-workspace.pp-library")?.getAttribute("data-library-tab")).toBe("tools");
    fireEvent.click(screen.getByRole("button", { name: "Add to workflow" }));
    expect(await screen.findByRole("tab", { name: "Playbooks", selected: true })).toBeTruthy();
    expect(container.querySelector(".library-workspace")?.getAttribute("data-library-tab")).toBe("playbooks");
    expect(await screen.findByLabelText("Playbook name")).toHaveValue("Port Scan workflow");

    vi.spyOn(wails,"skillsList").mockResolvedValue([]);
    fireEvent.click(screen.getByRole("tab", { name: "Skills" }));
    expect(await screen.findByText(/No skills found/)).toBeVisible();
    fireEvent.click(screen.getByRole("tab", { name: "Playbooks" }));
    expect(screen.getByLabelText("Playbook name")).toHaveValue("Port Scan workflow");
    fireEvent.click(screen.getByRole("tab", { name: "Integrations" }));
    expect(await screen.findByText("No MCP servers configured")).toBeTruthy();
  });

  it("keeps Library/Workbench responsive and contained in narrow tiles", () => {
    // Narrow-tile responsive layout and overlay containment live in CSS;
    // assert the actual stylesheet includes both container and media rules.
    expect(shellCss).toContain(".compositor-canvas--workbench-open > .compositor-tile");
    expect(shellCss).toContain(".compositor-canvas--workbench-open > .compositor-split-group");
    expect(shellCss).toContain("@container (max-width: 900px)");
    expect(shellCss).toMatch(/@media \(max-width: 900px\)[\s\S]*\.workbench-overlay[\s\S]*inset: 0;/);
    expect(shellCss).toMatch(/@container \(max-width: 900px\)[\s\S]*\.wb-pane-grid[\s\S]*grid-template-columns: minmax\(0, 1fr\);/);
  });
});
