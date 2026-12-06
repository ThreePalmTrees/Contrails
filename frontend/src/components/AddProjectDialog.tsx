import { useState, useEffect, useMemo } from "react";
import { FolderOpen, Search, ChevronRight, AlertCircle, Info, CheckCircle2, Layers, Check } from "lucide-react";
import { WorkspaceInfo, Project, AgentSource } from "../types";
import {
  BrowseWorkspaceStorages,
  BrowseClaudeCodeProjects,
  SelectOutputDir,
  GetDefaultOutputDir,
  ValidateOutputDir,
  GetWorkspaceStoragePath,
} from "../../wailsjs/go/main/App";
import { claudecode } from "../../wailsjs/go/models";
import { AGENT_GROUPS, AGENTS, AgentType, CLAUDECODE_AGENT, SCANNED_AGENTS, ScannedAgent, ScannedDirectory, TOGGLES, VSCODE_AGENT, defaultEditTab, getAgentWatchDir, tabFor } from "../agents";
import { AgentLogo } from "./AgentLogo";
import { ScannedDirectoryTab, shortenPath } from "./ScannedDirectoryTab";

interface Props {
  onAdd: (project: Project) => void;
  onCancel: () => void;
  existingWatchDirsByType: Record<AgentType, string[]>;
  existingProject?: Project;
  editTargetTab?: AgentType | "output";
}

interface ScannedAgentState {
  projects: ScannedDirectory[];
  loading: boolean;
  search: string;
  selected: ScannedDirectory | null;
}

const EMPTY_SCANNED_STATE: ScannedAgentState = { projects: [], loading: false, search: "", selected: null };

export function AddProjectDialog({ onAdd, onCancel, existingWatchDirsByType, existingProject, editTargetTab }: Props) {
  const [step, setStep] = useState<"sources" | "configure">(editTargetTab === "output" ? "configure" : "sources");

  // Agent source selection
  const [activeTab, setActiveTab] = useState<string | null>(null);
  // The source a group toggle is showing, per group id.
  const [groupMember, setGroupMember] = useState<Record<string, AgentType>>({});

  // VS Code state
  const [workspaces, setWorkspaces] = useState<WorkspaceInfo[]>([]);
  const [vscodeLoading, setVscodeLoading] = useState(false);
  const [vscodeSearch, setVscodeSearch] = useState("");
  const [storagePath, setStoragePath] = useState("");
  const [selectedVSCode, setSelectedVSCode] = useState<WorkspaceInfo | null>(null);

  // Claude Code state
  const [claudeProjects, setClaudeProjects] = useState<claudecode.ScannedProject[]>([]);
  const [claudeLoading, setClaudeLoading] = useState(false);
  const [claudeSearch, setClaudeSearch] = useState("");
  const [selectedClaude, setSelectedClaude] = useState<claudecode.ScannedProject | null>(null);

  // Scanned-directory state, one entry per agent type (Cursor, OpenCode, later Codex)
  const [scanned, setScanned] = useState<Record<string, ScannedAgentState>>({});

  // Configure step
  const [name, setName] = useState("");
  const [defaultName, setDefaultName] = useState("");
  const [outputDir, setOutputDir] = useState("");
  const [workspacePath, setWorkspacePath] = useState("");
  const [outputDirError, setOutputDirError] = useState("");
  const [validatingDir, setValidatingDir] = useState(false);

  const scannedState = (type: AgentType): ScannedAgentState => scanned[type] ?? EMPTY_SCANNED_STATE;

  const updateScanned = (type: AgentType, patch: Partial<ScannedAgentState>) => {
    setScanned((prev) => ({
      ...prev,
      [type]: { ...EMPTY_SCANNED_STATE, ...prev[type], ...patch },
    }));
  };

  useEffect(() => {
    GetWorkspaceStoragePath().then(setStoragePath).catch(() => {});
  }, []);

  useEffect(() => {
    if (existingProject) {
      const vscodeSource = existingProject.sources?.find(s => s.type === VSCODE_AGENT.type)?.watchDir || (!existingProject.sources ? existingProject.watchDir : undefined);
      const claudeSource = existingProject.sources?.find(s => s.type === CLAUDECODE_AGENT.type)?.watchDir;

      if (vscodeSource) {
        setSelectedVSCode({
          id: 'existing-vscode',
          name: existingProject.name,
          chatSessionsDir: vscodeSource,
          workspacePath: existingProject.workspacePath
        } as WorkspaceInfo);
      }
      if (claudeSource) {
        setSelectedClaude({
          encodedName: 'existing-claude',
          displayName: existingProject.name,
          transcriptDirectory: claudeSource,
          projectPath: existingProject.workspacePath,
          sessionCount: 0
        } as claudecode.ScannedProject);
      }

      const existingScanned: Record<string, ScannedAgentState> = {};
      for (const agent of SCANNED_AGENTS) {
        const watchDir = getAgentWatchDir(existingProject, agent.type);
        if (watchDir) {
          existingScanned[agent.type] = {
            ...EMPTY_SCANNED_STATE,
            selected: {
              directory: watchDir,
              displayName: existingProject.name,
              sessionCount: 0,
              lastActivityAt: 0,
            },
          };
        }
      }
      if (Object.keys(existingScanned).length > 0) {
        setScanned((prev) => ({ ...prev, ...existingScanned }));
      }

      setName(existingProject.name);
      setDefaultName(existingProject.name);
      setWorkspacePath(existingProject.workspacePath || "");
      setOutputDir(existingProject.outputDir);

      if (editTargetTab === "output") {
        // Just configure step
      } else if (editTargetTab) {
        openTabFor(editTargetTab);
      } else {
        const defaultTab = defaultEditTab(
          AGENTS.filter((agent) => getAgentWatchDir(existingProject, agent.type)).map((agent) => agent.type)
        );
        if (defaultTab) openTabFor(defaultTab);
      }
    }
  }, [existingProject, editTargetTab]);

  const loadVSCodeWorkspaces = async () => {
    if (workspaces.length > 0) return; // already loaded
    setVscodeLoading(true);
    try {
      const results = await BrowseWorkspaceStorages();
      setWorkspaces((results as Record<string, string>[]).map(r => ({
        ...r,
        sessionCount: parseInt(r.sessionCount || "0", 10),
      })) as WorkspaceInfo[]);
    } catch (err) {
      console.error("Failed to browse workspaces:", err);
    } finally {
      setVscodeLoading(false);
    }
  };

  const loadClaudeProjects = async () => {
    if (claudeProjects.length > 0) return; // already loaded
    setClaudeLoading(true);
    try {
      const results = await BrowseClaudeCodeProjects();
      setClaudeProjects(results || []);
    } catch (err) {
      console.error("Failed to browse Claude Code projects:", err);
    } finally {
      setClaudeLoading(false);
    }
  };

  const loadScannedProjects = async (agent: ScannedAgent) => {
    if (scannedState(agent.type).projects.length > 0) return; // already loaded
    updateScanned(agent.type, { loading: true });
    try {
      const results = await agent.scanner();
      updateScanned(agent.type, { projects: results, loading: false });
    } catch (err) {
      console.error(`Failed to browse ${agent.label} projects:`, err);
      updateScanned(agent.type, { loading: false });
    }
  };

  const loadAgent = (type: AgentType) => {
    if (type === VSCODE_AGENT.type) {
      loadVSCodeWorkspaces();
    } else if (type === CLAUDECODE_AGENT.type) {
      loadClaudeProjects();
    } else {
      const agent = SCANNED_AGENTS.find((a) => a.type === type);
      if (agent) loadScannedProjects(agent);
    }
  };

  // handleToggleClick opens one toggle row entry and loads what it shows.
  const handleToggleClick = (toggleId: string) => {
    setActiveTab(toggleId);
    loadAgent(activeMember(toggleId));
  };

  // switchMember moves a group toggle to another member and loads its list.
  const switchMember = (toggleId: string, member: AgentType) => {
    setGroupMember((prev) => ({ ...prev, [toggleId]: member }));
    loadAgent(member);
  };

  // openTabFor opens the toggle a source lives under, on that source's side
  // of a group switch.
  const openTabFor = (sourceType: AgentType) => {
    const target = tabFor(sourceType);
    const member = target.member;
    if (member) {
      setGroupMember((prev) => ({ ...prev, [target.toggleId]: member }));
    }
    setActiveTab(target.toggleId);
    loadAgent(sourceType);
  };

  // Filtered VS Code workspaces
  const { available: vscodeAvailable, configured: vscodeConfigured } = useMemo(() => {
    const existingSet = new Set(existingWatchDirsByType[VSCODE_AGENT.type] ?? []);
    const filtered = workspaces.filter((ws) =>
      ws.name.toLowerCase().includes(vscodeSearch.toLowerCase())
    );
    const avail: WorkspaceInfo[] = [];
    const conf: WorkspaceInfo[] = [];
    for (const ws of filtered) {
      if (existingSet.has(ws.chatSessionsDir)) {
        conf.push(ws);
      } else {
        avail.push(ws);
      }
    }
    return { available: avail, configured: conf };
  }, [workspaces, vscodeSearch, existingWatchDirsByType]);

  // Filtered Claude Code projects
  const { available: claudeAvailable, configured: claudeConfigured } = useMemo(() => {
    const existingSet = new Set(existingWatchDirsByType[CLAUDECODE_AGENT.type] ?? []);
    const filtered = claudeProjects.filter((p) =>
      p.displayName.toLowerCase().includes(claudeSearch.toLowerCase())
    );
    const avail: claudecode.ScannedProject[] = [];
    const conf: claudecode.ScannedProject[] = [];
    for (const p of filtered) {
      if (existingSet.has(p.transcriptDirectory)) {
        conf.push(p);
      } else {
        avail.push(p);
      }
    }
    return { available: avail, configured: conf };
  }, [claudeProjects, claudeSearch, existingWatchDirsByType]);

  // The picker selection for an agent, in the shape the dialog saves.
  const selectionFor = (type: AgentType): { displayName: string; watchDir: string; workspacePath: string } | null => {
    if (type === VSCODE_AGENT.type) {
      if (!selectedVSCode) return null;
      return {
        displayName: selectedVSCode.name,
        watchDir: selectedVSCode.chatSessionsDir,
        workspacePath: selectedVSCode.workspacePath || "",
      };
    }
    if (type === CLAUDECODE_AGENT.type) {
      if (!selectedClaude) return null;
      return {
        displayName: selectedClaude.displayName,
        watchDir: selectedClaude.transcriptDirectory,
        workspacePath: selectedClaude.projectPath || "",
      };
    }
    const selected = scanned[type]?.selected;
    if (!selected) return null;
    return { displayName: selected.displayName, watchDir: selected.directory, workspacePath: selected.directory };
  };

  // Pre-fill the name from a selection only while no other agent is selected.
  const prefillName = (type: AgentType, displayName: string, workspacePath: string) => {
    if (AGENTS.some((agent) => agent.type !== type && selectionFor(agent.type) !== null)) return;
    setDefaultName(displayName);
    setWorkspacePath(workspacePath);
  };

  const selectVSCodeWorkspace = (ws: WorkspaceInfo) => {
    setSelectedVSCode(ws);
    prefillName(VSCODE_AGENT.type, ws.name, ws.workspacePath || "");
  };

  const selectClaudeProject = (project: claudecode.ScannedProject) => {
    setSelectedClaude(project);
    prefillName(CLAUDECODE_AGENT.type, project.displayName, project.projectPath || "");
  };

  const selectScannedProject = (agent: ScannedAgent, project: ScannedDirectory) => {
    updateScanned(agent.type, { selected: project });
    prefillName(agent.type, project.displayName, project.directory);
  };

  // activeMember is the source a toggle is showing: the member the user
  // switched to, else a member with a selection, else the group's first.
  const activeMember = (toggleId: string): AgentType => {
    const group = AGENT_GROUPS.find((candidate) => candidate.id === toggleId);
    if (!group) return toggleId as AgentType;
    const members = AGENTS.filter((agent) => agent.group === group.id).map((agent) => agent.type);
    const stored = groupMember[toggleId];
    if (stored && members.includes(stored)) return stored;
    return members.find((member) => selectionFor(member) !== null) ?? members[0];
  };

  const toggleSelected = (members: AgentType[]) => members.some((member) => selectionFor(member) !== null);

  const activeToggle = activeTab === null ? undefined : TOGGLES.find((toggle) => toggle.id === activeTab);
  const visibleMember = activeToggle ? activeMember(activeToggle.id) : null;

  const hasAnySelection = AGENTS.some((agent) => selectionFor(agent.type) !== null);

  const hasNewSelection = useMemo(() => {
    if (!existingProject) return false;

    const sourcesChanged = AGENTS.some((agent) => {
      const current = selectionFor(agent.type);
      if (!current || !current.watchDir) return false;
      return current.watchDir !== getAgentWatchDir(existingProject, agent.type);
    });
    const currName = name.trim() || defaultName;
    const configChanged = currName !== existingProject.name || outputDir !== existingProject.outputDir;
    return sourcesChanged || configChanged;
  }, [existingProject, name, defaultName, outputDir, selectedVSCode, selectedClaude, scanned]);

  const goToConfigure = async () => {
    if (!hasAnySelection) return;

    // Derive name and workspace path: the first non-empty value in list order
    const selections = AGENTS.map((agent) => selectionFor(agent.type));
    const derivedName = selections.find((s) => s?.displayName)?.displayName || "";
    const derivedWorkspace = selections.find((s) => s?.workspacePath)?.workspacePath || "";

    setName("");
    setDefaultName(derivedName);
    setWorkspacePath(derivedWorkspace);
    setOutputDirError("");

    if (derivedWorkspace) {
      const defaultOut = await GetDefaultOutputDir(derivedWorkspace);
      setOutputDir(defaultOut);
    }

    setStep("configure");
  };

  const pickOutputDir = async () => {
    const dir = await SelectOutputDir();
    if (dir) {
      setOutputDir(dir);
      setOutputDirError("");
    }
  };

  const submit = async () => {
    const finalName = name.trim() || defaultName;
    if (!finalName || !outputDir || !hasAnySelection) return;

    // Validate output dir
    setValidatingDir(true);
    try {
      const error = await ValidateOutputDir(outputDir);
      if (error) {
        setOutputDirError(error);
        setValidatingDir(false);
        return;
      }
    } catch {
      setOutputDirError("Failed to validate directory");
      setValidatingDir(false);
      return;
    }
    setValidatingDir(false);

    // Build sources array in list order
    const sources: AgentSource[] = [];
    for (const agent of AGENTS) {
      const selection = selectionFor(agent.type);
      if (selection) {
        sources.push({ type: agent.type, watchDir: selection.watchDir });
      }
    }

    onAdd({
      id: existingProject ? existingProject.id : crypto.randomUUID(),
      name: finalName,
      watchDir: selectedVSCode?.chatSessionsDir || "",
      outputDir,
      active: existingProject ? existingProject.active : true,
      workspacePath: workspacePath || undefined,
      sources,
      lastProcessed: existingProject?.lastProcessed,
      pausedAt: existingProject?.pausedAt,
    });
  };

  const vscodeNoResults = !vscodeLoading && vscodeAvailable.length === 0 && vscodeConfigured.length === 0;
  const claudeNoResults = !claudeLoading && claudeAvailable.length === 0 && claudeConfigured.length === 0;

  return (
    <div className="dialog-overlay">
      <div className="dialog">
        <div className="dialog-header">
          <h2>
            {existingProject
              ? "Configure Project"
              : step === "configure"
              ? "Add Project (Step 2 / 2)"
              : "Add Project (Step 1 / 2)"}
          </h2>
        </div>

        {step === "sources" && (
          <div className="dialog-body">
            <p className="dialog-description">
              Select your agent source(s):
            </p>

            {/* Agent source toggle buttons */}
            <div className="source-toggles">
              {TOGGLES.map((toggle) => {
                const isSelected = toggleSelected(toggle.members);
                return (
                  <button
                    key={toggle.id}
                    className={`source-toggle ${activeTab === toggle.id ? "source-toggle-active" : ""} ${isSelected ? "source-toggle-selected" : ""}`}
                    onClick={() => handleToggleClick(toggle.id)}
                  >
                    {isSelected && <Check size={14} className="source-toggle-check" />}
                    <img src={toggle.logo} alt={toggle.toggleAlt ?? toggle.label} style={toggle.toggleLogo} className={`source-toggle-icon${toggle.logoClass ? ` ${toggle.logoClass}` : ""}`} />
                    <span className="source-toggle-label">{toggle.label}</span>
                  </button>
                );
              })}
            </div>

            {/* Selection summary */}
            {hasAnySelection && (
              <div className="source-selections">
                {AGENTS.map((agent) => {
                  const selection = selectionFor(agent.type);
                  if (!selection) return null;
                  return (
                    <div key={agent.type} className="source-selection-item">
                      <CheckCircle2 size={12} className="configured-check" />
                      <span>{agent.label}: {selection.displayName}</span>
                    </div>
                  );
                })}
              </div>
            )}

            {/* Switch between the members of a grouped source */}
            {activeToggle && activeToggle.members.length > 1 && (
              <div className="source-switch" role="group" aria-label={activeToggle.label}>
                {activeToggle.members.map((member) => {
                  const agent = AGENTS.find((candidate) => candidate.type === member);
                  const isActive = visibleMember === member;
                  return (
                    <button
                      key={member}
                      className={`source-switch-option ${isActive ? "source-switch-option-active" : ""}`}
                      aria-pressed={isActive}
                      onClick={() => switchMember(activeToggle.id, member)}
                    >
                      {agent?.switchLabel ?? agent?.label ?? member}
                    </button>
                  );
                })}
              </div>
            )}

            {/* VSCode workspace list */}
            {visibleMember === VSCODE_AGENT.type && (
              <>
                <div className="search-box">
                  <Search size={14} />
                  <input
                    placeholder="Search workspaces…"
                    value={vscodeSearch}
                    onChange={(e) => setVscodeSearch(e.target.value)}
                    autoFocus
                  />
                </div>

                <div className="workspace-list">
                  {vscodeLoading && (
                    <div className="workspace-loading">Scanning workspaces…</div>
                  )}

                  {vscodeNoResults && (
                    <div className="workspace-empty">
                      <p>No workspaces found</p>
                      {storagePath && (
                        <p className="workspace-empty-hint">
                          Looking in <span className="mono">{shortenPath(storagePath)}</span>.
                          Make sure VS Code has been used with GitHub Copilot.
                        </p>
                      )}
                    </div>
                  )}

                  {vscodeAvailable.map((ws) => (
                    <button
                      key={ws.id}
                      className={`workspace-item ${selectedVSCode?.id === ws.id ? "workspace-item-active" : ""}`}
                      onClick={() => selectVSCodeWorkspace(ws)}
                    >
                      <div className="workspace-item-info">
                        <span className="workspace-name">
                          {ws.name}
                          {ws.name.endsWith(".code-workspace") && (
                            <span className="badge badge-workspace badge-inline">
                              <Layers size={10} /> Workspace
                            </span>
                          )}
                        </span>
                        <span className="workspace-path" title={ws.chatSessionsDir}>
                          {ws.sessionCount != null && <>{ws.sessionCount} session{ws.sessionCount !== 1 ? "s" : ""}{" · "}</>}
                          {shortenPath(ws.chatSessionsDir)}
                        </span>
                      </div>
                      {selectedVSCode?.id === ws.id ? (
                        <CheckCircle2 size={14} className="configured-check" />
                      ) : (
                        <ChevronRight size={16} />
                      )}
                    </button>
                  ))}

                  {vscodeConfigured.length > 0 && (
                    <>
                      <div className="workspace-section-label">
                        <CheckCircle2 size={12} />
                        Already Configured
                      </div>
                      {vscodeConfigured.map((ws) => {
                        const isCurrentConfigured = existingProject?.sources?.some(s => s.type === "vscode" && s.watchDir === ws.chatSessionsDir) || existingProject?.watchDir === ws.chatSessionsDir;
                        const isSelected = selectedVSCode?.chatSessionsDir === ws.chatSessionsDir;
                        
                        return (
                        <div
                          key={ws.id}
                          className={`workspace-item ${isCurrentConfigured ? (isSelected ? "workspace-item-active" : "") : "workspace-item-disabled"}`}
                          style={isCurrentConfigured ? { cursor: "pointer", opacity: 1 } : {}}
                          onClick={() => isCurrentConfigured && selectVSCodeWorkspace(ws)}
                        >
                          <div className="workspace-item-info">
                            <span className="workspace-name">
                              {ws.name}
                              {ws.name.endsWith(".code-workspace") && (
                                <span className="badge badge-workspace badge-inline">
                                  <Layers size={10} /> Workspace
                                </span>
                              )}
                              {isCurrentConfigured && <span className="badge badge-inline" style={{ marginLeft: 6 }}>Current</span>}
                            </span>
                            <span className="workspace-path" title={ws.chatSessionsDir}>
                              {ws.sessionCount != null && <>{ws.sessionCount} session{ws.sessionCount !== 1 ? "s" : ""}{" · "}</>}
                              {shortenPath(ws.chatSessionsDir)}
                            </span>
                          </div>
                          {isSelected ? (
                            <CheckCircle2 size={14} className="configured-check" />
                          ) : isCurrentConfigured ? (
                            <ChevronRight size={16} />
                          ) : (
                            <CheckCircle2 size={14} className="configured-check" />
                          )}
                        </div>
                      )})}
                    </>
                  )}
                </div>
              </>
            )}

            {/* Claude Code project list */}
            {visibleMember === CLAUDECODE_AGENT.type && (
              <>
                <div className="search-box">
                  <Search size={14} />
                  <input
                    placeholder="Search projects…"
                    value={claudeSearch}
                    onChange={(e) => setClaudeSearch(e.target.value)}
                    autoFocus
                  />
                </div>

                <div className="workspace-list">
                  {claudeLoading && (
                    <div className="workspace-loading">Scanning Claude Code projects…</div>
                  )}

                  {claudeNoResults && !claudeLoading && (
                    <div className="workspace-empty">
                      <p>No Claude Code projects found</p>
                      <p className="workspace-empty-hint">
                        Looking in <span className="mono">~/.claude/projects/</span>.
                        Make sure Claude Code has been used in at least one project.
                      </p>
                    </div>
                  )}

                  {claudeAvailable.map((project) => (
                    <button
                      key={project.encodedName}
                      className={`workspace-item ${selectedClaude?.encodedName === project.encodedName ? "workspace-item-active" : ""}`}
                      onClick={() => selectClaudeProject(project)}
                    >
                      <div className="workspace-item-info">
                        <span className="workspace-name">{project.displayName}</span>
                        <span className="workspace-path" title={project.projectPath}>
                          {project.sessionCount} session{project.sessionCount !== 1 ? "s" : ""}
                          {" · "}
                          {shortenPath(project.transcriptDirectory)}
                        </span>
                      </div>
                      {selectedClaude?.encodedName === project.encodedName ? (
                        <CheckCircle2 size={14} className="configured-check" />
                      ) : (
                        <ChevronRight size={16} />
                      )}
                    </button>
                  ))}

                  {claudeConfigured.length > 0 && (
                    <>
                      <div className="workspace-section-label">
                        <CheckCircle2 size={12} />
                        Already Configured
                      </div>
                      {claudeConfigured.map((project) => {
                        const isCurrentConfigured = existingProject?.sources?.some(s => s.type === "claudecode" && s.watchDir === project.transcriptDirectory);
                        const isSelected = selectedClaude?.transcriptDirectory === project.transcriptDirectory;

                        return (
                        <div
                          key={project.encodedName}
                          className={`workspace-item ${isCurrentConfigured ? (isSelected ? "workspace-item-active" : "") : "workspace-item-disabled"}`}
                          style={isCurrentConfigured ? { cursor: "pointer", opacity: 1 } : {}}
                          onClick={() => isCurrentConfigured && selectClaudeProject(project)}
                        >
                          <div className="workspace-item-info">
                            <span className="workspace-name">
                              {project.displayName}
                              {isCurrentConfigured && <span className="badge badge-inline" style={{ marginLeft: 6 }}>Current</span>}
                            </span>
                            <span className="workspace-path" title={project.projectPath}>
                              {project.sessionCount} session{project.sessionCount !== 1 ? "s" : ""}
                              {" · "}
                              {shortenPath(project.transcriptDirectory)}
                            </span>
                          </div>
                          {isSelected ? (
                            <CheckCircle2 size={14} className="configured-check" />
                          ) : isCurrentConfigured ? (
                            <ChevronRight size={16} />
                          ) : (
                            <CheckCircle2 size={14} className="configured-check" />
                          )}
                        </div>
                      )})}
                    </>
                  )}
                </div>
              </>
            )}

            {/* Scanned-directory agent lists */}
            {SCANNED_AGENTS.map((agent) => {
              if (visibleMember !== agent.type) return null;
              const state = scannedState(agent.type);
              return (
                <ScannedDirectoryTab
                  key={agent.type}
                  agent={agent}
                  projects={state.projects}
                  loading={state.loading}
                  search={state.search}
                  selected={state.selected}
                  existingWatchDirs={existingWatchDirsByType[agent.type] ?? []}
                  currentWatchDir={existingProject?.sources?.find(s => s.type === agent.type)?.watchDir}
                  onSearch={(value) => updateScanned(agent.type, { search: value })}
                  onSelect={(project) => selectScannedProject(agent, project)}
                />
              );
            })}

            {/* Prompt to select a source if none active */}
            {activeTab === null && (
              <div className="workspace-empty">
                <p>Click an agent source above to browse available projects.</p>
              </div>
            )}
          </div>
        )}

        {step === "configure" && (
          <div className="dialog-body">
            <div className="form-field">
              <label>Project Name</label>
              <input
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder={defaultName || "My Project"}
                autoFocus
              />
            </div>

            <div className="form-field">
              <label>Output Directory</label>
              <div className="input-with-btn">
                <input
                  value={outputDir}
                  onChange={(e) => {
                    setOutputDir(e.target.value);
                    setOutputDirError("");
                  }}
                  className={`mono ${outputDirError ? "input-error" : ""}`}
                  placeholder="contrails"
                />
                <button className="btn btn-sm" onClick={pickOutputDir}>
                  <FolderOpen size={13} />
                </button>
              </div>
              {outputDirError ? (
                <span className="form-error">
                  <AlertCircle size={11} /> {outputDirError}
                </span>
              ) : (
                <span className="form-hint">
                  Where parsed chat history will be saved
                </span>
              )}
            </div>

            {/* Source summary */}
            <div className="source-summary">
              {AGENTS.map((agent) => {
                const selection = selectionFor(agent.type);
                if (!selection) return null;
                return (
                  <div key={agent.type} className="source-summary-item">
                    <AgentLogo agent={agent} style={agent.summaryLogo} />
                    <span className="mono source-summary-path">{shortenPath(selection.watchDir)}</span>
                  </div>
                );
              })}
            </div>

            <div className="configure-info">
              <Info size={13} />
              <p>
                Only <strong>new</strong> chats will be automatically processed.
                To process existing sessions, use the &ldquo;Process All Now&rdquo; button after adding.
              </p>
            </div>
          </div>
        )}

        <div className="dialog-footer">
          {!existingProject && step === "configure" && (
            <button
              className="btn btn-ghost"
              onClick={() => {
                setStep("sources");
                setOutputDirError("");
              }}
            >
              Back
            </button>
          )}
          <div className="spacer" />
          <button className="btn btn-ghost" onClick={onCancel}>
            Cancel
          </button>
          {!existingProject && step === "sources" && (
            <button
              className="btn btn-primary"
              onClick={goToConfigure}
              disabled={!hasAnySelection}
            >
              Next &rarr;
            </button>
          )}
          {!existingProject && step === "configure" && (
            <button
              className="btn btn-primary"
              onClick={submit}
              disabled={(!name.trim() && !defaultName) || !outputDir || validatingDir}
            >
              {validatingDir ? "Validating…" : "Add Project"}
            </button>
          )}
          {existingProject && (
            <button
              className="btn btn-primary"
              onClick={submit}
              disabled={!hasNewSelection || validatingDir}
            >
              {validatingDir ? "Validating…" : "Save"}
            </button>
          )}
        </div>
      </div>
    </div>
  );
}
