import { useMemo } from "react";
import { Search, ChevronRight, CheckCircle2, Layers } from "lucide-react";
import type { ScannedAgent, ScannedDirectory } from "../agents";

/** Show only the last 2 directory segments of a path (e.g. "/workspaceStorage/abc123") */
export function shortenPath(fullPath: string): string {
  const parts = fullPath.replace(/\/+$/, "").split("/");
  if (parts.length <= 2) return fullPath;
  return "…/" + parts.slice(-2).join("/");
}

interface Props {
  agent: ScannedAgent;
  projects: ScannedDirectory[];
  loading: boolean;
  search: string;
  selected: ScannedDirectory | null;
  existingWatchDirs: string[];
  currentWatchDir?: string;
  onSearch: (value: string) => void;
  onSelect: (project: ScannedDirectory) => void;
}

export function ScannedDirectoryTab({ agent, projects, loading, search, selected, existingWatchDirs, currentWatchDir, onSearch, onSelect }: Props) {
  const { available, configured } = useMemo(() => {
    const existingSet = new Set(existingWatchDirs);
    const filtered = projects.filter((p) =>
      p.displayName.toLowerCase().includes(search.toLowerCase())
    );
    const avail: ScannedDirectory[] = [];
    const conf: ScannedDirectory[] = [];
    for (const p of filtered) {
      if (existingSet.has(p.directory)) {
        conf.push(p);
      } else {
        avail.push(p);
      }
    }
    return { available: avail, configured: conf };
  }, [projects, search, existingWatchDirs]);

  const noResults = !loading && available.length === 0 && configured.length === 0;

  return (
    <>
      <div className="search-box">
        <Search size={14} />
        <input
          placeholder="Search projects…"
          value={search}
          onChange={(e) => onSearch(e.target.value)}
          autoFocus
        />
      </div>

      <div className="workspace-list">
        {loading && (
          <div className="workspace-loading">Scanning {agent.label} projects…</div>
        )}

        {noResults && (
          <div className="workspace-empty">
            <p>No {agent.label} projects found</p>
            <p className="workspace-empty-hint">
              Make sure {agent.label} has been used with at least one project.
            </p>
          </div>
        )}

        {available.map((project) => (
          <button
            key={project.directory}
            className={`workspace-item ${selected?.directory === project.directory ? "workspace-item-active" : ""}`}
            onClick={() => onSelect(project)}
          >
            <div className="workspace-item-info">
              <span className="workspace-name">
                {project.displayName}
                {project.displayName.endsWith(".code-workspace") && (
                  <span className="badge badge-workspace badge-inline">
                    <Layers size={10} /> Workspace
                  </span>
                )}
              </span>
              <span className="workspace-path" title={project.directory}>
                {project.sessionCount} session{project.sessionCount !== 1 ? "s" : ""}
                {" · "}
                {shortenPath(project.directory)}
              </span>
            </div>
            {selected?.directory === project.directory ? (
              <CheckCircle2 size={14} className="configured-check" />
            ) : (
              <ChevronRight size={16} />
            )}
          </button>
        ))}

        {configured.length > 0 && (
          <>
            <div className="workspace-section-label">
              <CheckCircle2 size={12} />
              Already Configured
            </div>
            {configured.map((project) => {
              const isCurrentConfigured = currentWatchDir !== undefined && project.directory === currentWatchDir;
              const isSelected = selected?.directory === project.directory;

              return (
                <div
                  key={project.directory}
                  className={`workspace-item ${isCurrentConfigured ? (isSelected ? "workspace-item-active" : "") : "workspace-item-disabled"}`}
                  style={isCurrentConfigured ? { cursor: "pointer", opacity: 1 } : {}}
                  onClick={() => isCurrentConfigured && onSelect(project)}
                >
                  <div className="workspace-item-info">
                    <span className="workspace-name">
                      {project.displayName}
                      {project.displayName.endsWith(".code-workspace") && (
                        <span className="badge badge-workspace badge-inline">
                          <Layers size={10} /> Workspace
                        </span>
                      )}
                      {isCurrentConfigured && <span className="badge badge-inline" style={{ marginLeft: 6 }}>Current</span>}
                    </span>
                    <span className="workspace-path" title={project.directory}>
                      {project.sessionCount} session{project.sessionCount !== 1 ? "s" : ""}
                      {" · "}
                      {shortenPath(project.directory)}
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
              );
            })}
          </>
        )}
      </div>
    </>
  );
}
