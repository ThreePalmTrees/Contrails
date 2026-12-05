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
import { AGENTS, AgentType, CLAUDECODE_AGENT, SCANNED_AGENTS, ScannedAgent, ScannedDirectory, VSCODE_AGENT, defaultEditTab, getAgentWatchDir } from "../agents";
import { ScannedDirectoryTab, shortenPath } from "./ScannedDirectoryTab";

type AgentTab = AgentType;

interface Props {
  onAdd: (project: Project) => void;
  onCancel: () => void;
  existingWatchDirs: string[];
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

export function AddProjectDialog({ onAdd, onCancel, existingWatchDirs, existingProject, editTargetTab }: Props) {
  const [step, setStep] = useState<"sources" | "configure">(editTargetTab === "output" ? "configure" : "sources");

  // Agent source selection
  const [activeTab, setActiveTab] = useState<AgentTab | null>(null);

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
        handleTabClick(editTargetTab);
      } else {
        const defaultTab = defaultEditTab(
          AGENTS.filter((agent) => getAgentWatchDir(existingProject, agent.type)).map((agent) => agent.type)
        );
        if (defaultTab) handleTabClick(defaultTab);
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

  const handleTabClick = (tab: AgentTab) => {
    setActiveTab(tab);
    if (tab === VSCODE_AGENT.type) {
      loadVSCodeWorkspaces();
    } else if (tab === CLAUDECODE_AGENT.type) {
      loadClaudeProjects();
    } else {
      const agent = SCANNED_AGENTS.find((a) => a.type === tab);
      if (agent) loadScannedProjects(agent);
    }
  };

  // Filtered VS Code workspaces
  const { available: vscodeAvailable, configured: vscodeConfigured } = useMemo(() => {
    const existingSet = new Set(existingWatchDirs);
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
  }, [workspaces, vscodeSearch, existingWatchDirs]);

  // Filtered Claude Code projects
  const { available: claudeAvailable, configured: claudeConfigured } = useMemo(() => {
    const existingSet = new Set(existingWatchDirs);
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
  }, [claudeProjects, claudeSearch, existingWatchDirs]);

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

    // Derive name and workspace path from the first selection in list order
    const firstSelected = AGENTS.find((agent) => selectionFor(agent.type) !== null);
    const selection = firstSelected ? selectionFor(firstSelected.type) : null;
    const derivedName = selection?.displayName || "";
    const derivedWorkspace = selection?.workspacePath || "";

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
              {AGENTS.map((agent) => {
                const isSelected = selectionFor(agent.type) !== null;
                return (
                  <button
                    key={agent.type}
                    className={`source-toggle ${activeTab === agent.type ? "source-toggle-active" : ""} ${isSelected ? "source-toggle-selected" : ""}`}
                    onClick={() => handleTabClick(agent.type)}
                  >
                    {isSelected && <Check size={14} className="source-toggle-check" />}
                    <img src={agent.logo} alt={agent.toggleAlt ?? agent.label} style={agent.toggleLogo} className={`source-toggle-icon${agent.logoClass ? ` ${agent.logoClass}` : ""}`} />
                    <span className="source-toggle-label">{agent.label}</span>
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

            {/* VSCode workspace list */}
            {activeTab === "vscode" && (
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
            {activeTab === "claudecode" && (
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
              if (activeTab !== agent.type) return null;
              const state = scannedState(agent.type);
              return (
                <ScannedDirectoryTab
                  key={agent.type}
                  agent={agent}
                  projects={state.projects}
                  loading={state.loading}
                  search={state.search}
                  selected={state.selected}
                  existingWatchDirs={existingWatchDirs}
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
                    <img src={agent.logo} alt={agent.label} title={agent.label} className={agent.logoClass ?? undefined} style={agent.summaryLogo} />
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
