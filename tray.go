package main

import (
	"embed"
	"fmt"
	"runtime"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"gooblink/internal/link"
)

// Tray icons: a template image on macOS (drawn black, the menu bar tints it), a coloured one elsewhere.
//
//go:embed build/tray/tray-template.png
var trayTemplateIcon []byte

//go:embed build/tray/tray.png
var trayIcon []byte

// The menu bar phone at each battery level (GoobKit's tools/icons/make.py): 000…100 in tens, each also
// "-charging" (a bolt inside), and "away" (dim, struck through) while the phone isn't linked. Template images, macOS only.
//
//go:embed build/tray/battery/*.png
var batteryIcons embed.FS

// batteryIcon is the name of the menu bar image for this state: "" for the plain mark (the switch is off, or the
// link is up and the phone hasn't said its battery yet).
func batteryIcon(on, ready bool, level int, charging bool) string {
	switch {
	case !on:
		return ""
	case !ready:
		return "away"
	case level < 0:
		return ""
	}
	name := fmt.Sprintf("%03d", min(100, (level+5)/10*10))
	if charging {
		name += "-charging"
	}
	return name
}

const (
	panelWidth  = 340
	panelHeight = 420
)

// Tray is the menu bar / tray icon. On macOS a click opens the menu bar panel (a web view in an NSPanel) and a
// right-click opens the menu; on Windows and Linux a click shows the main window and the menu has the rest.
type Tray struct {
	app        *application.App
	tray       *application.SystemTray
	panel      *application.WebviewWindow // macOS only
	mainWindow *application.WebviewWindow
	visible    bool
	icon       string // the battery image shown ("": the plain mark)
	label      string // the percentage beside it
}

// showBattery puts the phone's battery in the menu bar icon (the "trayBattery" switch; macOS).
func (t *Tray) showBattery(on bool, v View) {
	if runtime.GOOS != "darwin" {
		return
	}
	name := batteryIcon(on, v.Link.Phase == link.PhaseReady, v.Battery, v.Charging)
	if name == t.icon {
		return
	}
	t.icon = name
	img := trayTemplateIcon
	if name != "" {
		if b, err := batteryIcons.ReadFile("build/tray/battery/" + name + ".png"); err == nil {
			img = b
		}
	}
	application.InvokeAsync(func() { t.tray.SetTemplateIcon(img) })
}

// showPercent writes the phone's battery beside the icon ("86%"), or nothing when it isn't known or the switch is off.
func (t *Tray) showPercent(on bool, v View) {
	if runtime.GOOS != "darwin" {
		return
	}
	label := ""
	if on && v.Link.Phase == link.PhaseReady && v.Battery >= 0 {
		label = fmt.Sprintf("%d%%", v.Battery)
	}
	if label == t.label {
		return
	}
	t.label = label
	application.InvokeAsync(func() { t.tray.SetLabel(label) })
}

func setupTray(app *application.App, mainWindow *application.WebviewWindow, settings *Settings) *Tray {
	t := &Tray{app: app, mainWindow: mainWindow}
	t.tray = app.SystemTray.New()
	t.tray.SetTooltip(appName)

	menu := app.NewMenu()
	menu.Add("Open " + appName).OnClick(func(*application.Context) { showMain(mainWindow) })
	menu.AddSeparator()
	menu.Add("Quit " + appName).OnClick(func(*application.Context) { app.Quit() })
	t.tray.SetMenu(menu)

	if runtime.GOOS == "darwin" {
		t.tray.SetTemplateIcon(trayTemplateIcon)
		t.panel = newPanel(app)
		t.tray.AttachWindow(t.panel).WindowOffset(4)
		t.tray.OnRightClick(func() { t.tray.OpenMenu() })
	} else {
		t.tray.SetIcon(trayIcon)
		t.tray.OnClick(func() { showMain(mainWindow) })
	}

	// The panel asks for the main window (optionally at a pane) with this event.
	app.Event.On("panel:open-main", func(e *application.CustomEvent) {
		if t.panel != nil {
			t.panel.Hide()
		}
		showMain(mainWindow)
		if pane, ok := e.Data.(string); ok && pane != "" {
			mainWindow.EmitEvent("navigate", pane)
		}
	})
	app.Event.On("app:quit", func(*application.CustomEvent) { app.Quit() })

	w, h := devSize()
	if pane, show := devView(); pane != "" || show || w > 0 {
		go func() {
			time.Sleep(2500 * time.Millisecond)
			if w > 0 && h > 0 {
				application.InvokeAsync(func() { mainWindow.SetSize(w, h) })
			}
			if pane != "" {
				mainWindow.EmitEvent("navigate", pane)
			}
			if show && t.panel != nil {
				application.InvokeAsync(func() { t.panel.SetPosition(900, 40); t.panel.Show() })
			}
		}()
	}

	// The "Show in menu bar" switch (key "tray", on by default), and the battery in the icon ("trayBattery").
	t.setVisible(settings.Bool("tray", true))
	var last View
	app.Event.On("link:changed", func(e *application.CustomEvent) {
		if v, ok := e.Data.(View); ok {
			last = v
			t.showBattery(settings.Bool("trayBattery", true), v)
			t.showPercent(settings.Bool("trayBattery", true), v)
		}
	})
	app.Event.On("settings:changed", func(e *application.CustomEvent) {
		ch, ok := e.Data.(map[string]any)
		if !ok {
			return
		}
		on, _ := ch["value"].(bool)
		switch ch["key"] {
		case "tray":
			t.setVisible(on)
		case "trayBattery":
			t.showBattery(on, last)
			t.showPercent(on, last)
		}
	})
	return t
}

func (t *Tray) setVisible(on bool) {
	t.visible = on
	application.InvokeAsync(func() {
		if on {
			t.tray.Show()
		} else {
			if t.panel != nil {
				t.panel.Hide()
			}
			t.tray.Hide()
		}
	})
}

// Visible reports whether the icon is shown. Closing the main window keeps the app running only when it is: with no
// icon there would be no way back to the app.
func (t *Tray) Visible() bool { return t.visible }

// newPanel creates the menu bar panel once, hidden, so its page is already loaded when the icon is clicked: showing
// it is then only a window move and an order-front, with no page load in between.
func newPanel(app *application.App) *application.WebviewWindow {
	panel := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:            "panel",
		Width:           panelWidth,
		Height:          panelHeight,
		URL:             "/#panel",
		Frameless:       true,
		Hidden:          true,
		DisableResize:   true,
		AlwaysOnTop:     true,
		HideOnFocusLost: true, // click-away closes it
		// Escape is handled by the page (lib/layers.js): it closes an open menu first and hides the panel only when
		// nothing else is open. Wails' HideOnEscape would hide the panel before the page saw the key.
		BackgroundType: application.BackgroundTypeTransparent,
		Mac: application.MacWindow{
			// An NSPanel that doesn't activate the app: it takes keyboard focus without pulling the main window
			// (or the Dock icon) forward, the way the system's own menu bar extras behave.
			WindowClass:      application.MacWindowClassPanel,
			PanelPreferences: application.MacPanelPreferences{NonActivating: true},
			WindowLevel:      application.MacWindowLevelPopUpMenu,
			CollectionBehavior: application.MacWindowCollectionBehaviorCanJoinAllSpaces |
				application.MacWindowCollectionBehaviorFullScreenAuxiliary |
				application.MacWindowCollectionBehaviorTransient |
				application.MacWindowCollectionBehaviorIgnoresCycle,
			CornerRadius: 12,
		},
	})
	// Tell the page each time it is shown, so it can put focus in its first field.
	panel.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		panel.EmitEvent("panel:shown")
	})
	return panel
}
