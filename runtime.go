package main

import (
	"log/slog"

	"contrails/agent"
)

// Logger is an alias to agent.Logger so the root package uses the same
// interface defined in the agent package (Dependency Inversion).
type Logger = agent.Logger

// EventEmitter abstracts event emission so that App methods can be
// unit-tested without a live Wails context.
type EventEmitter interface {
	Emit(eventName string, data ...interface{})
}

// DirectoryDialogOptions describes a directory picker dialog.
type DirectoryDialogOptions struct {
	Title            string
	DefaultDirectory string
}

// DialogOpener abstracts native OS dialogs (directory pickers, etc.)
// so that dialog-dependent methods can be tested or stubbed.
type DialogOpener interface {
	OpenDirectoryDialog(options DirectoryDialogOptions) (string, error)
}

// --- Production implementation ---

// slogLogger adapts a *slog.Logger to the Logger port.
// Style: Verify Interface Compliance (go-style-guide.md)
var _ Logger = (*slogLogger)(nil)

type slogLogger struct {
	logger *slog.Logger
}

func (l *slogLogger) Info(msg string)    { l.logger.Info(msg) }
func (l *slogLogger) Warning(msg string) { l.logger.Warn(msg) }
func (l *slogLogger) Error(msg string)   { l.logger.Error(msg) }

// --- No-op implementations (for tests and headless usage) ---

// NoopLogger discards all log messages. Useful in unit tests.
var _ Logger = (*NoopLogger)(nil)

type NoopLogger struct{}

func (l *NoopLogger) Info(string)    {}
func (l *NoopLogger) Warning(string) {}
func (l *NoopLogger) Error(string)   {}

// RecordingLogger captures log messages for test assertions.
var _ Logger = (*RecordingLogger)(nil)

type RecordingLogger struct {
	InfoMessages    []string
	WarningMessages []string
	ErrorMessages   []string
}

func (l *RecordingLogger) Info(msg string)    { l.InfoMessages = append(l.InfoMessages, msg) }
func (l *RecordingLogger) Warning(msg string) { l.WarningMessages = append(l.WarningMessages, msg) }
func (l *RecordingLogger) Error(msg string)   { l.ErrorMessages = append(l.ErrorMessages, msg) }

// RecordingEmitter captures emitted events for test assertions.
var _ EventEmitter = (*RecordingEmitter)(nil)

type RecordingEmitter struct {
	Events []EmittedEvent
}

// EmittedEvent records a single event emission.
type EmittedEvent struct {
	Name string
	Data []interface{}
}

func (e *RecordingEmitter) Emit(eventName string, data ...interface{}) {
	e.Events = append(e.Events, EmittedEvent{Name: eventName, Data: data})
}

// NoopEmitter discards all events. Useful in unit tests that don't inspect events.
var _ EventEmitter = (*NoopEmitter)(nil)

type NoopEmitter struct{}

func (e *NoopEmitter) Emit(string, ...interface{}) {}

// Sprintf helpers — keep call sites concise after the refactor.
// Delegate to the canonical implementations in the agent package.
func logInfof(l Logger, format string, args ...interface{}) {
	agent.LogInfof(l, format, args...)
}

func logWarningf(l Logger, format string, args ...interface{}) {
	agent.LogWarningf(l, format, args...)
}

func logErrorf(l Logger, format string, args ...interface{}) {
	agent.LogErrorf(l, format, args...)
}
