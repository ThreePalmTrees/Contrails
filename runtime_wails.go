package main

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// wailsEventEmitter forwards event emission to the Wails v3 event manager.
// Style: Verify Interface Compliance (go-style-guide.md)
var _ EventEmitter = (*wailsEventEmitter)(nil)

type wailsEventEmitter struct {
	events *application.EventManager
}

func (e *wailsEventEmitter) Emit(eventName string, data ...interface{}) {
	e.events.Emit(eventName, data...)
}

// wailsDialogOpener opens native dialogs, attached to the main window so that
// on macOS the picker is a sheet.
var _ DialogOpener = (*wailsDialogOpener)(nil)

type wailsDialogOpener struct {
	dialogs *application.DialogManager
	window  *application.WebviewWindow
}

func (d *wailsDialogOpener) OpenDirectoryDialog(options DirectoryDialogOptions) (string, error) {
	dialog := d.dialogs.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle(options.Title).
		AttachToWindow(d.window)
	if options.DefaultDirectory != "" {
		dialog.SetDirectory(options.DefaultDirectory)
	}
	return dialog.PromptForSingleSelection()
}

// appLifecycle forwards Wails v3 service lifecycle callbacks to the App.
var _ application.ServiceStartup = (*appLifecycle)(nil)
var _ application.ServiceShutdown = (*appLifecycle)(nil)

type appLifecycle struct {
	app *App
}

func (l *appLifecycle) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	l.app.start(ctx)
	return nil
}

// ServiceShutdown runs after v3 has cancelled the app context; stop() then
// waits for background work and releases the watchers.
func (l *appLifecycle) ServiceShutdown() error {
	l.app.stop()
	return nil
}
