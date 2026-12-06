// GoobLink on the computer: links an Android phone and this computer over Bluetooth (notifications, music,
// clipboard, files, the phone's status). A menu bar panel and a settings window, drawn with GoobKit; the work is
// done in internal/ (see README.md).
package main

import (
	"embed"
	"fmt"
	"log"
	"os"
	"runtime"
	"slices"
	"strings"

	"goobkit/theme"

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
	// `notify` is for a GoobLink that is already running (it reaches it as a second launch); started on its
	// own, there is nobody to pass it to.
	notifyOnly := len(os.Args) > 1 && isCommand(os.Args[1])

	settings, err := NewSettings(appSettings)
	if err != nil {
		log.Fatal(err)
	}

	// The suite theme (GoobKit's contracts/theme.md): light or dark and the colour, shared by every Goob app. Every
	// change to the shared file, from any app, reaches this app's windows as "goob:theme".
	var app *application.App
	suiteTheme := theme.NewService(theme.Options{OnChange: func(s theme.State) {
		if app != nil {
			app.Event.Emit("goob:theme", s)
		}
	}})
	defer theme.Shutdown(suiteTheme)

	ns := notifications.New()
	svc := &Link{}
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
			UniqueID: appID,
			// Opening the app again brings its window forward instead of starting a second copy.
			OnSecondInstanceLaunch: func(d application.SecondInstanceData) {
				// `GoobLink notify <title> [text]` (proposed): a notification on the phone, from a script.
				if handleCommand(d.Args[1:], svc, mainWindow) {
					return
				}
				showMain(mainWindow)
			},
		},
	})
	settings.app = app
	if notifyOnly {
		// Reaching here means no copy was running (a running one would have taken the arguments and this one ended).
		fmt.Fprintln(os.Stderr, "GoobLink isn't running")
		os.Exit(1)
	}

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

	// Closing the window hides it while the tray icon is shown (the app keeps running there); without the icon,
	// closing the window quits.
	mainWindow.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		if tray.Visible() {
			mainWindow.Hide()
		} else {
			app.Quit()
		}
	})

	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		go start(app, settings, ns, svc)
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
func showMain(w *application.WebviewWindow) {
	if w == nil {
		return
	}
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

// The commands a script can give a running GoobLink (they reach it as a second launch). As in the legacy app they
// only start actions or switch states; nothing returns content.
//
//	GoobLink --ring | --phone-dnd on|off | --settings <pane> | notify <title> [text]
func isCommand(a string) bool {
	return a == "notify" || a == "--ring" || a == "--phone-dnd" || a == "--settings"
}

func handleCommand(args []string, svc *Link, main *application.WebviewWindow) bool {
	if len(args) == 0 || !isCommand(args[0]) {
		return false
	}
	c := svc.core
	if c == nil {
		return true
	}
	switch args[0] {
	case "notify":
		if len(args) >= 2 {
			c.NotifyPhone("", args[1], strings.Join(args[2:], " "))
		}
	case "--ring":
		c.Ring(true)
	case "--phone-dnd":
		if len(args) >= 2 {
			c.SetPhoneDND(args[1] == "on")
		}
	case "--settings":
		showMain(main)
		if len(args) >= 2 {
			main.EmitEvent("navigate", args[1])
		}
	}
	return true
}
