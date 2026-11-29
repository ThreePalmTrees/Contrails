export interface AgentSource {
  type: string;
  watchDir?: string;
}

export interface Category {
  id: string;
  name: string;
}

export interface Project {
  id: string;
  name: string;
  watchDir: string;
  outputDir: string;
  active: boolean;
  workspacePath?: string;
  sources?: AgentSource[];
  lastProcessed?: number;
  pausedAt?: number;
  ignoredChats?: Record<string, string>;
  categories?: Category[];
  chatCategories?: Record<string, string>;
}

export interface WorkspaceInfo {
  id: string;
  chatSessionsDir: string;
  name: string;
  workspacePath?: string;
  sessionCount?: number;
}

export interface WatcherEvent {
  projectId: string;
  fileName: string;
  eventType: "created" | "modified" | "removed";
}

export interface ProcessingProgress {
  projectId: string;
  current: number;
  total: number;
}

export interface FileProcessedEvent {
  projectId: string;
  fileName: string;
}

export interface ChatFileInfo {
  fileName: string;
  filePath: string;
  sourceType: string;
  parsed: boolean;
  partiallyParsed: boolean;
  title: string;
  lastMessageAt: string;
  processedAt: number;
  createdAt: number;
  ignored: boolean;
  categoryId?: string;
}

export interface AppError {
  projectId: string;
  projectName: string;
  message: string;
}

// An app error kept in memory for the Errors panel.
export interface LoggedError extends AppError {
  id: string;
  timestamp: number;
}
