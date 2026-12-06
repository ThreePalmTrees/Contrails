import type { CSSProperties } from "react";
import { Project } from "./types";
import { BrowseCodexProjects, BrowseCopilotCLIProjects, BrowseCursorProjects, BrowseOpenCodeProjects } from "../wailsjs/go/main/App";
import { codex as codexModel, copilotcli as copilotcliModel, cursor as cursorModel, opencode as opencodeModel } from "../wailsjs/go/models";
import copilotLogo from "./assets/images/gh-copilot.png";
import claudeLogo from "./assets/images/claude.png";
import codexLogo from "./assets/images/codex.svg";
import cursorLogo from "./assets/images/cursor.png";
import opencodeLogo from "./assets/images/opencode.png";

// ScannedDirectory is one project folder found by a scanner, in the shape the
// scanned-directory tab and the dialog use.
export interface ScannedDirectory {
  directory: string;
  displayName: string;
  sessionCount: number;
  lastActivityAt: number;
}

export type Scanner = () => Promise<ScannedDirectory[]>;

const browseCursor: Scanner = async () => {
  const projects = await BrowseCursorProjects();
  return (projects ?? []).map((p: cursorModel.ScannedProject) => ({
    directory: p.workspacePath,
    displayName: p.displayName,
    sessionCount: p.composerCount,
    lastActivityAt: p.lastActivityAt,
  }));
};

const browseOpenCode: Scanner = async () => {
  const projects = await BrowseOpenCodeProjects();
  return (projects ?? []).map((p: opencodeModel.ScannedProject) => ({
    directory: p.directory,
    displayName: p.displayName,
    sessionCount: p.sessionCount,
    lastActivityAt: p.lastActivityAt,
  }));
};

const browseCodex: Scanner = async () => {
  const projects = await BrowseCodexProjects();
  return (projects ?? []).map((p: codexModel.ScannedProject) => ({
    directory: p.directory,
    displayName: p.displayName,
    sessionCount: p.sessionCount,
    lastActivityAt: p.lastActivityAt,
  }));
};

const browseCopilotCLI: Scanner = async () => {
  const projects = await BrowseCopilotCLIProjects();
  return (projects ?? []).map((p: copilotcliModel.ScannedProject) => ({
    directory: p.directory,
    displayName: p.displayName,
    sessionCount: p.sessionCount,
    lastActivityAt: p.lastActivityAt,
  }));
};

// One entry per agent. Every per-agent spot in the UI renders from this list,
// so a new agent needs an entry here and nothing else in the frontend.
const vscode = {
  type: "vscode",
  label: "Copilot (VS Code)",
  logo: copilotLogo,
  logoClass: "icon-invert",
  // VS Code and Claude Code refresh through "watcher:event" and "file:processed".
  changeEvent: null,
  scanner: null,
  toggleAlt: "VSCode",
  toggleLogo: { height: "38px", width: "38px", objectFit: "contain" },
  summaryLogo: { height: "30px", width: "30px", objectFit: "contain" },
  cardLogo: { height: "22px", width: "22px", objectFit: "contain" },
  rowLogo: { height: "20px", width: "20px", objectFit: "contain" },
  badgeLogo: { height: "20px", width: "20px", objectFit: "contain" },
  note: null,
  logoTag: null,
  group: "copilot",
  switchLabel: "VS Code extension",
} as const;

const claudecode = {
  type: "claudecode",
  label: "Claude Code",
  logo: claudeLogo,
  logoClass: null,
  changeEvent: null,
  scanner: null,
  toggleAlt: null,
  toggleLogo: { height: "38px", width: "50px", objectFit: "contain" },
  summaryLogo: { height: "24px", width: "36px", objectFit: "contain" },
  cardLogo: { height: "18px", width: "32px", objectFit: "contain" },
  rowLogo: { height: "18px", width: "26px", objectFit: "contain" },
  badgeLogo: { height: "18px", width: "28px", objectFit: "contain" },
  note: null,
  logoTag: null,
  group: null,
  switchLabel: null,
} as const;

const cursor = {
  type: "cursor",
  label: "Cursor",
  logo: cursorLogo,
  logoClass: null,
  changeEvent: "cursor:changed",
  scanner: browseCursor,
  toggleAlt: null,
  toggleLogo: { height: "34px", width: "34px", objectFit: "contain", borderRadius: "4px" },
  summaryLogo: { height: "24px", width: "24px", objectFit: "contain", borderRadius: "4px" },
  cardLogo: { height: "20px", width: "20px", objectFit: "contain", borderRadius: "4px" },
  rowLogo: { height: "18px", width: "18px", objectFit: "contain", borderRadius: "4px" },
  badgeLogo: { height: "18px", width: "18px", objectFit: "contain", borderRadius: "4px" },
  note: "Cursor contrails might take up to 1 minute to appear",
  logoTag: null,
  group: null,
  switchLabel: null,
} as const;

const opencode = {
  type: "opencode",
  label: "OpenCode",
  logo: opencodeLogo,
  logoClass: null,
  changeEvent: "opencode:changed",
  scanner: browseOpenCode,
  toggleAlt: null,
  toggleLogo: { height: "34px", width: "34px", objectFit: "contain", borderRadius: "4px" },
  summaryLogo: { height: "24px", width: "24px", objectFit: "contain", borderRadius: "4px" },
  cardLogo: { height: "20px", width: "20px", objectFit: "contain", borderRadius: "4px" },
  rowLogo: { height: "18px", width: "18px", objectFit: "contain", borderRadius: "4px" },
  badgeLogo: { height: "18px", width: "18px", objectFit: "contain", borderRadius: "4px" },
  note: null,
  logoTag: null,
  group: null,
  switchLabel: null,
} as const;

const codex = {
  type: "codex",
  label: "Codex",
  logo: codexLogo,
  logoClass: "icon-invert",
  changeEvent: "codex:changed",
  scanner: browseCodex,
  toggleAlt: null,
  toggleLogo: { height: "34px", width: "34px", objectFit: "contain", borderRadius: "4px" },
  summaryLogo: { height: "24px", width: "24px", objectFit: "contain", borderRadius: "4px" },
  cardLogo: { height: "20px", width: "20px", objectFit: "contain", borderRadius: "4px" },
  rowLogo: { height: "18px", width: "18px", objectFit: "contain", borderRadius: "4px" },
  badgeLogo: { height: "18px", width: "18px", objectFit: "contain", borderRadius: "4px" },
  note: null,
  logoTag: null,
  group: null,
  switchLabel: null,
} as const;

const copilotcli = {
  type: "copilotcli",
  label: "Copilot CLI",
  logo: copilotLogo,
  logoClass: "icon-invert",
  changeEvent: "copilotcli:changed",
  scanner: browseCopilotCLI,
  toggleAlt: null,
  toggleLogo: { height: "34px", width: "34px", objectFit: "contain" },
  summaryLogo: { height: "24px", width: "24px", objectFit: "contain" },
  cardLogo: { height: "20px", width: "20px", objectFit: "contain" },
  rowLogo: { height: "18px", width: "18px", objectFit: "contain" },
  badgeLogo: { height: "18px", width: "18px", objectFit: "contain" },
  note: null,
  logoTag: "CLI",
  group: "copilot",
  switchLabel: "Copilot CLI",
} as const;

export const AGENTS = [vscode, claudecode, cursor, opencode, codex, copilotcli] as const;

export type AgentType = (typeof AGENTS)[number]["type"];

// ScannedAgent is an agent whose backend scans for project folders.
export type ScannedAgent = Extract<(typeof AGENTS)[number], { scanner: Scanner }>;

export const SCANNED_AGENTS: ScannedAgent[] = AGENTS.filter(
  (agent): agent is ScannedAgent => agent.scanner !== null
);

// Single-agent spots that have no list counterpart: the VS Code watcher and
// the two agents with their own batch-processing binding.
export const VSCODE_AGENT = vscode;
export const CLAUDECODE_AGENT = claudecode;

// getAgentWatchDir reports whether the project has this agent and which
// directory it watches. Projects saved before sources existed keep their
// single VS Code watchDir.
export function getAgentWatchDir(project: Project, type: AgentType): string | undefined {
  if (!project.sources) {
    return type === VSCODE_AGENT.type ? project.watchDir || undefined : undefined;
  }
  const source = project.sources.find((s) => s.type === type);
  if (!source) return undefined;
  return source.watchDir || (type === VSCODE_AGENT.type ? project.watchDir || undefined : undefined);
}

// AgentGroup is a toggle that stands for more than one source; its tab holds
// a switch between the members.
export interface AgentGroup {
  id: string;
  label: string;
  logo: string;
  logoClass: string | null;
  toggleLogo: CSSProperties;
  toggleAlt: string | null;
  // members is the switch order. It is independent of AGENTS order, which
  // still decides the toggle row and the saved source order.
  members: AgentType[];
}

// groupMembers returns a group's sources in the order its switch shows them.
export function groupMembers(groupId: string): AgentType[] {
  return AGENT_GROUPS.find((group) => group.id === groupId)?.members ?? [];
}

// AGENT_GROUPS lists the toggles that group several sources. An agent joins a
// group by naming its id in the group field.
export const AGENT_GROUPS: AgentGroup[] = [
  {
    id: "copilot",
    label: "GitHub Copilot",
    logo: copilotLogo,
    logoClass: "icon-invert",
    toggleLogo: { height: "38px", width: "38px", objectFit: "contain" },
    toggleAlt: "GitHub Copilot",
    members: [copilotcli.type, vscode.type],
  },
];

// AgentToggle is one toggle button in the dialog: a group or a single agent.
export interface AgentToggle {
  id: string;
  label: string;
  logo: string;
  logoClass: string | null;
  toggleLogo: CSSProperties;
  toggleAlt: string | null;
  members: AgentType[];
}

// TOGGLES has one entry per group or ungrouped agent, in AGENTS order.
export const TOGGLES: AgentToggle[] = (() => {
  const toggles: AgentToggle[] = [];
  const groups = new Set<string>();
  for (const agent of AGENTS) {
    if (agent.group !== null) {
      if (groups.has(agent.group)) continue;
      groups.add(agent.group);
      const group = AGENT_GROUPS.find((candidate) => candidate.id === agent.group);
      if (!group) continue;
      toggles.push({
        id: group.id,
        label: group.label,
        logo: group.logo,
        logoClass: group.logoClass,
        toggleLogo: group.toggleLogo,
        toggleAlt: group.toggleAlt,
        members: groupMembers(group.id),
      });
      continue;
    }
    toggles.push({
      id: agent.type,
      label: agent.label,
      logo: agent.logo,
      logoClass: agent.logoClass,
      toggleLogo: agent.toggleLogo,
      toggleAlt: agent.toggleAlt,
      members: [agent.type],
    });
  }
  return toggles;
})();

// AgentTabTarget is the toggle a source lives under and, for a grouped source,
// the switch member that shows that source.
export interface AgentTabTarget {
  toggleId: string;
  member?: AgentType;
}

// tabFor maps a source to its toggle and switch member.
export function tabFor(sourceType: AgentType): AgentTabTarget {
  const agent = AGENTS.find((candidate) => candidate.type === sourceType);
  if (agent && agent.group !== null) {
    return { toggleId: agent.group, member: sourceType };
  }
  return { toggleId: sourceType };
}

// defaultEditTab is the tab the edit dialog opens on: a VS Code-only project
// opens Claude Code, and any other single source opens VS Code or its group.
// For a group, it prefers the first member in switch order that the project
// does not have yet.
export function defaultEditTab(configured: AgentType[]): AgentType | null {
  if (configured.length !== 1) return null;
  const chosen = configured[0] === VSCODE_AGENT.type ? CLAUDECODE_AGENT.type : VSCODE_AGENT.type;
  const agent = AGENTS.find((candidate) => candidate.type === chosen);
  if (agent && agent.group !== null) {
    const missing = groupMembers(agent.group).filter((member) => !configured.includes(member));
    if (missing.length > 0) return missing[0];
  }
  return chosen;
}
