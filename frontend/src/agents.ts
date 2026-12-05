import { Project } from "./types";
import { BrowseCodexProjects, BrowseCursorProjects, BrowseOpenCodeProjects } from "../wailsjs/go/main/App";
import { codex as codexModel, cursor as cursorModel, opencode as opencodeModel } from "../wailsjs/go/models";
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

// One entry per agent. Every per-agent spot in the UI renders from this list,
// so a new agent needs an entry here and nothing else in the frontend.
const vscode = {
  type: "vscode",
  label: "GitHub Copilot",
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
} as const;

export const AGENTS = [vscode, claudecode, cursor, opencode, codex] as const;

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

// defaultEditTab is the tab the edit dialog opens on: a VS Code-only project
// opens Claude Code, and any other single source opens VS Code.
export function defaultEditTab(configured: AgentType[]): AgentType | null {
  if (configured.length !== 1) return null;
  return configured[0] === VSCODE_AGENT.type ? CLAUDECODE_AGENT.type : VSCODE_AGENT.type;
}
