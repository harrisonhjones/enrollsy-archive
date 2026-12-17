// Command enrollsy-archive is the desktop app (Wails v3). With --headless it
// runs the same command line as cmd/enrollsy-sync, for scheduled runs.
package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"

	"enrollsy-archive/internal/cli"
)

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	application.RegisterEvent[SyncProgress]("sync:progress")
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--headless" {
		os.Exit(cli.Run(os.Args[2:], os.Stdout, os.Stderr))
	}

	app := application.New(application.Options{
		Name:        "Enrollsy Archive",
		Description: "Keeps a local archive of an Enrollsy parent timeline",
		Services: []application.Service{
			application.NewService(NewArchiveService()),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Enrollsy Archive",
		Width:            1000,
		Height:           700,
		BackgroundColour: application.NewRGB(250, 248, 245),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
