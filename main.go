package main

import (
	"embed"
	"log"
	"log/slog"
	"net/http"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Style: Prefix Unexported Globals with _ (go-style-guide.md)

const (
	_defaultWindowWidth  = 960
	_defaultWindowHeight = 640
	_minimumWindowWidth  = 680
	_minimumWindowHeight = 480
)

//go:embed all:frontend/dist
var _assets embed.FS

// Version is set at build time via -ldflags "-X main.Version=x.y.z".
// Defaults to "dev" for local development builds.
var Version = "dev"

// PostHog API key, injected at build time via -ldflags "-X main.PostHogAPIKey=phc_xxxx".
// Empty = analytics disabled (dev builds).
var PostHogAPIKey = ""

func main() {
	app := NewApp()
	logger := newLogger()

	wailsApp := application.New(newApplicationOptions(app, logger))

	window := wailsApp.Window.NewWithOptions(newMainWindowOptions())

	if runtime.GOOS == "darwin" {
		wailsApp.Menu.SetApplicationMenu(newMacMenu())
	}

	app.useRuntime(
		&slogLogger{logger: logger},
		&wailsEventEmitter{events: wailsApp.Event},
		&wailsDialogOpener{dialogs: wailsApp.Dialog, window: window},
	)
	registerEvents()

	// Style: Exit in Main (go-style-guide.md)
	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}

// newApplicationOptions builds the Wails application options.
func newApplicationOptions(app *App, logger *slog.Logger) application.Options {
	return application.Options{
		Name:        "Contrails",
		Description: "Chat history preserver for coding agents\nVersion: " + Version,
		Services: []application.Service{
			application.NewService(app),
			application.NewService(&appLifecycle{app: app}),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(_assets),
			Middleware: logAssetRequest,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			ProgramName: "contrails",
		},
		Logger:   logger,
		LogLevel: logLevel(),
	}
}

// newLogger builds the application logger at the level set by logLevel.
func newLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: logLevel()}))
}

// logLevel keeps v2's behaviour: Info and up when Version == "dev", Error and
// up otherwise.
func logLevel() slog.Level {
	if Version == "dev" {
		return slog.LevelInfo
	}
	return slog.LevelError
}

// newMainWindowOptions builds the main window's cross-platform and
// platform-specific options.
// Style: Use Field Names to Initialize Structs (go-style-guide.md)
func newMainWindowOptions() application.WebviewWindowOptions {
	options := application.WebviewWindowOptions{
		Title:            "Contrails",
		Width:            _defaultWindowWidth,
		Height:           _defaultWindowHeight,
		MinWidth:         _minimumWindowWidth,
		MinHeight:        _minimumWindowHeight,
		BackgroundColour: application.NewRGBA(15, 15, 20, 1),
		Linux: application.LinuxWindow{
			WebviewGpuPolicy: application.WebviewGpuPolicyAlways,
		},
	}

	if runtime.GOOS == "darwin" {
		options.Mac = application.MacWindow{
			Backdrop: application.MacBackdropTranslucent,
			TitleBar: application.MacTitleBar{
				AppearsTransparent:   true,
				HideTitle:            true,
				FullSizeContent:      true,
				HideToolbarSeparator: true,
			},
		}
	}

	if runtime.GOOS == "windows" {
		options.BackgroundType = application.BackgroundTypeTransparent
	}

	return options
}

// newMacMenu builds the macOS application menu.
func newMacMenu() *application.Menu {
	menu := application.NewMenu()
	menu.AddRole(application.AppMenu)
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.WindowMenu)
	return menu
}

// logAssetRequest logs asset server requests to trace what preceding requests
// cause random Vite/HTTP connection crashes, e.g. "Unsolicited response received
// on idle HTTP channel".
func logAssetRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("[Wails-Proxy] %s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// registerEvents registers each event name with the payload type its helper in
// events.go emits.
func registerEvents() {
	application.RegisterEvent[AppError](_eventAppError)
	application.RegisterEvent[*UpdateInfo](_eventUpdateAvailable)
	application.RegisterEvent[WatcherEvent](_eventWatcher)
	application.RegisterEvent[FileProcessedEvent](_eventFileProcessed)
	application.RegisterEvent[ProcessingProgress](_eventProcessingProgress)
	application.RegisterEvent[SourceChangedEvent](_eventOpenCodeChanged)
	application.RegisterEvent[SourceChangedEvent](_eventCodexChanged)
	application.RegisterEvent[SourceChangedEvent](_eventCopilotCLIChanged)
}
