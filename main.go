// Command enrollsy-archive is the desktop app (Wails v3). With --headless it
// runs the same command line as cmd/enrollsy-sync, for scheduled runs.
package main

import (
	"context"
	"embed"
	"log"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"enrollsy-archive/internal/autostart"
	"enrollsy-archive/internal/cli"
	"enrollsy-archive/internal/telemetry"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed assets/tray.png
var trayIcon []byte

// waitFlag is passed by Restart: wait for the old copy to quit first.
const waitFlag = "--after"

// quietRestartFlag marks a hidden restart into an installed update, so the
// usage report doesn't count it as starting with the computer.
const quietRestartFlag = "--updated"

func init() {
	application.RegisterEvent[SyncProgress]("sync:progress")
	application.RegisterEvent[SyncState]("sync:state")
	application.RegisterEvent[UpdateState]("update:state")
}

func main() {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "--headless" {
		cli.Version = version
		os.Exit(cli.Run(args[1:], os.Stdout, os.Stderr))
	}
	if i := slices.Index(args, waitFlag); i >= 0 && i+1 < len(args) {
		if pid, err := strconv.Atoi(args[i+1]); err == nil {
			waitForExit(pid, 15*time.Second)
		}
	}
	if wantDemo(args) {
		if err := startDemo(); err != nil {
			log.Fatalf("demo mode: %v", err)
		}
	}
	background := slices.Contains(args, autostart.Flag)

	notifier := notifications.New()
	svc := NewArchiveService(notifier)
	switch {
	case slices.Contains(args, quietRestartFlag):
		svc.launched = "update"
	case background:
		svc.launched = "sign-in"
	}
	var window *application.WebviewWindow
	show := func() {
		if window != nil {
			window.Show()
			window.UnMinimise()
			window.Focus()
		}
	}

	app := application.New(application.Options{
		Name:        "Enrollsy Archive",
		Description: "Keeps a local archive of an Enrollsy parent timeline",
		Icon:        trayIcon,
		Services: []application.Service{
			application.NewService(notifier),
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler:    application.AssetFileServerFS(assets),
			Middleware: svc.mediaHandler, // archived photos and videos at /media/...
		},
		// One copy at a time; starting it again brings the window back.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               instanceID(),
			OnSecondInstanceLaunch: func(application.SecondInstanceData) { show() },
		},
		// Report a crash in Wails-run code, then quit as Wails would.
		PanicHandler: func(p *application.PanicDetails) {
			cfg, _, _ := loadConfig()
			svc.tele.CaptureError(context.Background(), cfg, svc.appInfo(), telemetry.Problem{
				Where: "panic", Err: p.Error, Frames: telemetry.ParseGoStack(p.FullStackTrace),
			})
			log.Fatalf("panic: %v\n%s", p.Error, p.StackTrace)
		},
		Windows: application.WindowsOptions{AdditionalBrowserArgs: demoBrowserArgs(), WebviewUserDataPath: demoWebviewDir()},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: false, // keeps running in the menu bar
		},
	})

	window = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Enrollsy Archive",
		Width:            1200,
		Height:           820,
		MinWidth:         720,
		MinHeight:        520,
		Hidden:           background,
		BackgroundColour: application.NewRGB(247, 245, 241),
		URL:              "/",
	})
	// Closing the window hides it; the app keeps syncing from the tray.
	svc.windowVisible = window.IsVisible
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !svc.quitting.Load() {
			window.Hide()
			e.Cancel()
		}
	})
	notifier.OnNotificationResponse(func(notifications.NotificationResult) { show() })

	menu := app.NewMenu()
	menu.Add("Open Enrollsy Archive").OnClick(func(*application.Context) { show() })
	menu.Add("Check for new posts").OnClick(func(*application.Context) {
		go func() {
			defer svc.crashGuard("sync")
			_, _ = svc.runSync(false, false)
		}()
	})
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) {
		svc.quitting.Store(true)
		app.Quit()
	})
	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon)
	tray.SetTooltip("Enrollsy Archive")
	tray.SetMenu(menu)
	tray.OnClick(show)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
