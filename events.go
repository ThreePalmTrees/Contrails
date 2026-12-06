package main

import "fmt"

// Event names sent to the frontend. Keep these strings stable: the frontend
// listens for them by name.
const (
	_eventAppError           = "app:error"
	_eventUpdateAvailable    = "update:available"
	_eventWatcher            = "watcher:event"
	_eventFileProcessed      = "file:processed"
	_eventProcessingProgress = "processing:progress"
	_eventOpenCodeChanged    = "opencode:changed"
	_eventCodexChanged       = "codex:changed"
	_eventCopilotCLIChanged  = "copilotcli:changed"
)

// SourceChangedEvent is the payload of a source-changed event.
type SourceChangedEvent struct {
	ProjectID string `json:"projectId"`
}

// emitAppError reports an error to show in the UI.
func emitAppError(emitter EventEmitter, payload AppError) {
	emitter.Emit(_eventAppError, payload)
}

// emitUpdateAvailable reports that a new version is available.
func emitUpdateAvailable(emitter EventEmitter, info *UpdateInfo) {
	emitter.Emit(_eventUpdateAvailable, info)
}

// emitWatcherEvent reports a contrail file created, modified or removed.
func emitWatcherEvent(emitter EventEmitter, payload WatcherEvent) {
	emitter.Emit(_eventWatcher, payload)
}

// emitFileProcessed reports that a source file was processed.
func emitFileProcessed(emitter EventEmitter, payload FileProcessedEvent) {
	emitter.Emit(_eventFileProcessed, payload)
}

// emitProcessingProgress reports batch processing progress.
func emitProcessingProgress(emitter EventEmitter, payload ProcessingProgress) {
	emitter.Emit(_eventProcessingProgress, payload)
}

// emitSourceChanged reports a change in a store-backed source so the
// frontend can refresh its chat file list. It returns an error and emits
// nothing for a source type without a change event.
func emitSourceChanged(emitter EventEmitter, sourceType AgentSourceType, payload SourceChangedEvent) error {
	var eventName string
	switch sourceType {
	case AgentSourceOpenCode:
		eventName = _eventOpenCodeChanged
	case AgentSourceCodex:
		eventName = _eventCodexChanged
	case AgentSourceCopilotCLI:
		eventName = _eventCopilotCLIChanged
	default:
		return fmt.Errorf("no change event for source type %q", sourceType)
	}
	emitter.Emit(eventName, payload)
	return nil
}
