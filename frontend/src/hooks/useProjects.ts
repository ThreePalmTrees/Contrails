import { useState, useEffect, useCallback } from "react";
import { Project, LoggedError } from "../types";
import type { ProcessingProgress, AppError, Project as ProjectModel } from "../../bindings/contrails/models";
import {
  GetProjects,
  AddProject,
  UpdateProject,
  RemoveProject,
  ProcessAllSessions,
  ProcessFileIfNeeded,
  HandleDeletedFile,
} from "../../bindings/contrails/app";
import { VSCODE_AGENT } from "../agents";
import { onEvent } from "../platform";
import * as AppEvents from "../../bindings/events";

const SELECTED_PROJECT_KEY = "contrails:selectedProjectId";
const BADGE_COUNTS_KEY = "contrails:badgeCounts";
const ONBOARDING_KEY = "contrails:onboardingComplete";

function loadBadgeFiles(): Record<string, string[]> {
  try {
    const raw = localStorage.getItem(BADGE_COUNTS_KEY);
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    // Migrate from old format (number counts) to new format (file arrays)
    const result: Record<string, string[]> = {};
    for (const [key, value] of Object.entries(parsed)) {
      if (Array.isArray(value)) {
        result[key] = value;
      }
      // Discard old numeric counts — can't recover file names
    }
    return result;
  } catch {
    return {};
  }
}

function saveBadgeFiles(files: Record<string, string[]>) {
  localStorage.setItem(BADGE_COUNTS_KEY, JSON.stringify(files));
}

export function useProjects() {
  const [projects, setProjects] = useState<Project[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(
    () => localStorage.getItem(SELECTED_PROJECT_KEY)
  );
  const [loading, setLoading] = useState(true);
  const [processing, setProcessing] = useState<string | null>(null);
  const [processingProgress, setProcessingProgress] = useState<ProcessingProgress | null>(null);
  const [badgeFiles, setBadgeFiles] = useState<Record<string, string[]>>(loadBadgeFiles);
  const [errors, setErrors] = useState<LoggedError[]>([]);
  const [onboardingComplete, setOnboardingComplete] = useState(
    () => localStorage.getItem(ONBOARDING_KEY) === "true"
  );

  // Errors stay in memory for this app run; newest first.
  const recordError = useCallback((error: AppError) => {
    const logged: LoggedError = {
      ...error,
      id: crypto.randomUUID(),
      timestamp: Date.now(),
    };
    setErrors((prev) => [logged, ...prev]);
  }, []);

  const clearErrors = useCallback(() => {
    setErrors([]);
  }, []);

  const loadProjects = useCallback(async () => {
    try {
      const result = await GetProjects();
      // The UI's Project mirrors the generated model; they differ only in the
      // optional map/null shapes, which the UI already handles.
      setProjects((result ?? []) as unknown as Project[]);
    } catch (err) {
      console.error("Failed to load projects:", err);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    loadProjects();
  }, [loadProjects]);

  // Persist selected project
  useEffect(() => {
    if (selectedId) {
      localStorage.setItem(SELECTED_PROJECT_KEY, selectedId);
    } else {
      localStorage.removeItem(SELECTED_PROJECT_KEY);
    }
  }, [selectedId]);

  // Clear badge when a project is selected
  useEffect(() => {
    if (selectedId && badgeFiles[selectedId]?.length) {
      setBadgeFiles((prev) => {
        const next = { ...prev };
        delete next[selectedId];
        saveBadgeFiles(next);
        return next;
      });
    }
  }, [selectedId]); // eslint-disable-line react-hooks/exhaustive-deps

  // Listen for watcher events and process incrementally
  useEffect(() => {
    const cleanup = onEvent(AppEvents.WatcherEvent, (event: { projectId: string; fileName: string; eventType: string }) => {
      const project = projects.find((p) => p.id === event.projectId);
      if (!project) return;

      // Only process VS Code watcher events via ProcessFileIfNeeded.
      // Claude Code events are handled internally by the signal watcher.
      const hasVSCodeSource = project.sources?.some((s) => s.type === VSCODE_AGENT.type);
      if (!hasVSCodeSource) return;

      if (event.eventType === "created" || event.eventType === "modified") {
        const watchDir = project.sources?.find((s) => s.type === VSCODE_AGENT.type)?.watchDir || project.watchDir;
        const filePath = `${watchDir}/${event.fileName}`;
        ProcessFileIfNeeded(project.id, filePath, project.outputDir).catch(
          (err) => {
            console.error("Processing failed:", err);
            recordError({
              projectId: project.id,
              projectName: project.name,
              message: `Failed to process ${event.fileName}: ${err}`,
            });
          }
        );
      } else if (event.eventType === "removed") {
        HandleDeletedFile(event.fileName, project.outputDir).catch(
          console.error
        );
      }
    });
    return cleanup;
  }, [projects, recordError]);

  // Listen for file-processed events (for badge tracking)
  useEffect(() => {
    const cleanup = onEvent(AppEvents.FileProcessed, (event: { projectId: string; fileName: string }) => {
      // Only track badge if project is not currently selected
      if (event.projectId !== selectedId) {
        setBadgeFiles((prev) => {
          const existing = prev[event.projectId] || [];
          // Only add if this file isn't already tracked
          if (existing.includes(event.fileName)) {
            return prev;
          }
          const next = { ...prev, [event.projectId]: [...existing, event.fileName] };
          saveBadgeFiles(next);
          return next;
        });
      }
    });
    return cleanup;
  }, [selectedId]);

  // Listen for processing progress events
  useEffect(() => {
    const cleanup = onEvent(AppEvents.ProcessingProgress, (progress: ProcessingProgress) => {
      setProcessingProgress(progress);
    });
    return cleanup;
  }, []);

  // Listen for app errors
  useEffect(() => {
    const cleanup = onEvent(AppEvents.AppError, (error: AppError) => {
      recordError(error);
    });
    return cleanup;
  }, [recordError]);

  const addProject = useCallback(async (project: Project) => {
    await AddProject(project as unknown as ProjectModel);
    await loadProjects();
    setSelectedId(project.id);
  }, [loadProjects]);

  const updateProject = useCallback(async (project: Project) => {
    await UpdateProject(project as unknown as ProjectModel);
    await loadProjects();
  }, [loadProjects]);

  const removeProject = useCallback(async (id: string) => {
    await RemoveProject(id);
    if (selectedId === id) {
      setSelectedId(null);
    }
    // Clear badge for removed project
    setBadgeFiles((prev) => {
      const next = { ...prev };
      delete next[id];
      saveBadgeFiles(next);
      return next;
    });
    await loadProjects();
  }, [selectedId, loadProjects]);

  const processNow = useCallback(async (project: Project) => {
    setProcessing(project.id);
    setProcessingProgress(null);
    try {
      return await ProcessAllSessions(project.id);
    } catch (err) {
      recordError({
        projectId: project.id,
        projectName: project.name,
        message: `Processing failed: ${err}`,
      });
      throw err;
    } finally {
      setProcessing(null);
      setProcessingProgress(null);
    }
  }, [recordError]);

  const completeOnboarding = useCallback(() => {
    localStorage.setItem(ONBOARDING_KEY, "true");
    setOnboardingComplete(true);
  }, []);

  const selectedProject = projects.find((p) => p.id === selectedId) || null;

  // Derive badge counts (number of unique files) for the UI
  const badgeCounts: Record<string, number> = {};
  for (const [key, files] of Object.entries(badgeFiles)) {
    if (files.length > 0) {
      badgeCounts[key] = files.length;
    }
  }

  return {
    projects,
    selectedProject,
    selectedId,
    setSelectedId,
    addProject,
    updateProject,
    removeProject,
    processNow,
    loading,
    processing,
    processingProgress,
    badgeCounts,
    errors,
    clearErrors,
    onboardingComplete,
    completeOnboarding,
    loadProjects,
  };
}
