import { useState, useEffect, useRef } from "react";
import { AlertCircle, Check, Copy } from "lucide-react";
import { ClipboardSetText } from "../../wailsjs/runtime/runtime";
import { LoggedError } from "../types";

interface ErrorsPanelProps {
  errors: LoggedError[];
  onClear: () => void;
}

function formatError(error: LoggedError): string {
  const time = new Date(error.timestamp).toLocaleString();
  const project = error.projectName ? ` [${error.projectName}]` : "";
  return `${time}${project} ${error.message}`;
}

export function ErrorsPanel({ errors, onClear }: ErrorsPanelProps) {
  const [open, setOpen] = useState(false);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [copiedAll, setCopiedAll] = useState(false);
  const panelRef = useRef<HTMLDivElement>(null);

  // Close on outside click
  useEffect(() => {
    function handleClickOutside(e: MouseEvent) {
      if (panelRef.current && !panelRef.current.contains(e.target as Node)) {
        setOpen(false);
      }
    }
    if (open) {
      document.addEventListener("mousedown", handleClickOutside);
      return () => document.removeEventListener("mousedown", handleClickOutside);
    }
  }, [open]);

  // Close on Escape
  useEffect(() => {
    function handleKeyDown(e: KeyboardEvent) {
      if (e.key === "Escape") {
        setOpen(false);
      }
    }
    if (open) {
      document.addEventListener("keydown", handleKeyDown);
      return () => document.removeEventListener("keydown", handleKeyDown);
    }
  }, [open]);

  useEffect(() => {
    if (!copiedId) return;
    const timer = setTimeout(() => setCopiedId(null), 1500);
    return () => clearTimeout(timer);
  }, [copiedId]);

  useEffect(() => {
    if (!copiedAll) return;
    const timer = setTimeout(() => setCopiedAll(false), 1500);
    return () => clearTimeout(timer);
  }, [copiedAll]);

  const copyError = (error: LoggedError) => {
    ClipboardSetText(formatError(error)).then((ok) => {
      if (ok) setCopiedId(error.id);
    }).catch(() => {});
  };

  const copyAll = () => {
    const text = errors.map(formatError).join("\n\n");
    ClipboardSetText(text).then((ok) => {
      if (ok) setCopiedAll(true);
    }).catch(() => {});
  };

  if (errors.length === 0) {
    return null;
  }

  return (
    <div className="errors-panel" ref={panelRef}>
      <button
        className="footer-link errors-panel-trigger"
        onClick={() => setOpen((prev) => !prev)}
        title="Errors"
      >
        <AlertCircle size={14} />
        <span>Errors</span>
        <span className="errors-panel-count">{errors.length > 99 ? "99+" : errors.length}</span>
      </button>
      {open && (
        <div className="errors-panel-popover">
          <div className="errors-panel-list">
            {errors.map((error) => (
              <button
                key={error.id}
                className="errors-panel-item"
                onClick={() => copyError(error)}
                title="Copy this error"
              >
                <span className="errors-panel-item-top">
                  {error.projectName && (
                    <span className="errors-panel-project">{error.projectName}</span>
                  )}
                  <span className="errors-panel-time">
                    {new Date(error.timestamp).toLocaleString()}
                  </span>
                </span>
                <span className="errors-panel-message">{error.message}</span>
                <span className="errors-panel-copy">
                  {copiedId === error.id ? <><Check size={11} /> Copied</> : <><Copy size={11} /> Copy</>}
                </span>
              </button>
            ))}
          </div>
          <div className="errors-panel-footer">
            <button className="btn btn-ghost btn-xs" onClick={copyAll}>
              {copiedAll ? "Copied" : "Copy all"}
            </button>
            <button
              className="btn btn-ghost btn-xs"
              onClick={() => {
                onClear();
                setOpen(false);
              }}
            >
              Clear all
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
