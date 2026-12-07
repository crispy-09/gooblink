// GoobLink on the computer: links an Android phone and this computer over Bluetooth (notifications, music,
// clipboard, files, the phone's status). A menu bar panel and a settings window, drawn with GoobKit; the work is
// done in internal/ (see README.md).
package main

import (
	"embed"
	"log"
	"os"
	"runtime"
	"slices"

	"goobkit/theme"

	"gooblink/internal/control"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// Names a new app changes when it copies the template.
const (
	appName = "GoobLink"
	// appID is the bundle id, single-instance key and keychain service: deliberately not the legacy app's
	// (dev.gooblink.mac), so the two can run side by side without meeting. Match productIdentifier in build/config.yml.
	appID       = "dev.goob.link"
	appSettings = "dev.goob.link" // the settings folder's name in the user's config folder
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	startHidden := slices.Contains(os.Args[1:], "--hidden") // used by autostart: start in the tray
	// A command (--status, notify, …) goes to the running GoobLink over the control channel; it never starts the app.
	if len(os.Args) > 1 && isCommand(os.Args[1]) {
		os.Exit(runCommand(os.Args[1:], os.Stdout, os.Stderr))
	}

	settings, err := NewSettings(appSettings)
	if err != nil {
		log.Fatal(err)
	}

	// The suite theme (GoobKit's contracts/theme.md): light or dark and the colour, shared by every Goob app. Every
	// change to the shared file, from any app, reaches this app's windows as "goob:theme".
	var app *application.App
	svc := &Link{}
	suiteTheme := theme.NewService(theme.Options{OnChange: func(s theme.State) {
		if app != nil {
			app.Event.Emit("goob:theme", s)
		}
		svc.themeChanged() // the phone app follows this computer's colours (Appearance)
	}})
	defer theme.Shutdown(suiteTheme)

	ns := notifications.New()
	svc.suiteTheme = suiteTheme
	services := []application.Service{application.NewService(settings), application.NewService(suiteTheme), application.NewService(svc)}
	// The system's notifications need a bundled app; the simulator (development builds) never uses them.
	if os.Getenv("GOOBLINK_SIM") != "1" {
		services = append(services, application.NewService(ns))
	}
	var mainWindow *application.WebviewWindow
	app = application.New(application.Options{
		Name:        appName,
		Description: "Links an Android phone and this computer",
		Services:    services,
		Assets:      application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Mac: application.MacOptions{
			// The app keeps running in the menu bar / tray when its window is closed.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: instanceID(),
			// Opening the app again brings its window forward instead of starting a second copy.
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { showMain(mainWindow) },
		},
	})
	settings.app = app

	mainWindow = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "main",
		Title:     appName,
		Width:     900,
		Height:    620,
		MinWidth:  640,
		MinHeight: 420,
		Hidden:    startHidden,
		URL:       "/",
		// Files dropped on the window go to the phone.
		EnableFileDrop: true,
		// Transparent, so the page's own background shows from the first frame (no white flash in dark mode).
		BackgroundType: application.BackgroundTypeTransparent,
		Mac: application.MacWindow{
			TitleBar:                application.MacTitleBarHiddenInset,
			InvisibleTitleBarHeight: 52,
		},
	})
	tray := setupTray(app, mainWindow, settings)

	// The Dock icon (macOS; General > "Show in the Dock", on by default). Off: the app lives in the menu bar and is
	// in the Dock only while its window is open. Without the menu bar icon the Dock icon stays, or there would be
	// no way back to the app.
	dockIcon = func(windowOpen bool) {
		setDockIcon(windowOpen || settings.Bool("dock", true) || !tray.Visible())
	}
	app.Event.On("settings:changed", func(e *application.CustomEvent) {
		if ch, ok := e.Data.(map[string]any); ok && (ch["key"] == "dock" || ch["key"] == "tray") {
			dockIcon(mainWindow.IsVisible())
		}
	})

	// Closing the window hides it while the tray icon is shown (the app keeps running there); without the icon,
	// closing the window quits.
	mainWindow.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		if tray.Visible() {
			mainWindow.Hide()
			dockIcon(false)
		} else {
			app.Quit()
		}
	})

	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		dockIcon(!startHidden)
		// The command line (this app's own id) and, on macOS only, GoobLink's GoobBar plugin (see barFeedOn).
		ids := []string{appID}
		if barFeedHere {
			svc.bar = newBarFeed(svc, settings)
			ids = append(ids, barPluginID)
		}
		go start(app, settings, ns, svc)
		h := &controlHandler{svc: svc, settings: settings, main: mainWindow, bar: svc.bar}
		if srv, err := control.Listen(control.Folder(appID), controlChecker(), ids, h.handle, func(s string) { log.Print(s) }); err != nil {
			log.Printf("control channel: %v", err)
		} else {
			if h.bar != nil {
				h.bar.srv = srv
			}
			app.OnShutdown(srv.Close)
		}
	})
	mainWindow.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		if files := e.Context().DroppedFiles(); len(files) > 0 && svc.core != nil {
			svc.core.SendFiles(files)
		}
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// showMain brings the main window forward from wherever it is (hidden, minimised, behind other windows).
// dockIcon sets the Dock icon for the main window being open or not (set in main once the tray exists).
var dockIcon = func(windowOpen bool) {}

func showMain(w *application.WebviewWindow) {
	if w == nil {
		return
	}
	dockIcon(true)
	application.InvokeAsync(func() {
		if w.IsMinimised() {
			w.UnMinimise()
		}
		w.Show().Focus()
		if runtime.GOOS == "darwin" {
			application.Get().Show() // also activates the app, so the window comes to the front
		}
	})
}
