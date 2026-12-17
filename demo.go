package main

import (
	"os"
	"slices"

	"enrollsy-archive/internal/autostart"
	"enrollsy-archive/internal/config"
	"enrollsy-archive/internal/creds"
	"enrollsy-archive/internal/demo"
	"enrollsy-archive/internal/enrollsy"
	"enrollsy-archive/internal/telemetry"
)

// demoFlag (or ENROLLSY_ARCHIVE_DEMO=1) runs the app against a made-up
// school served from inside the app (internal/demo), for demos and
// screenshots. Any school link or name finds it; any email and password sign
// in.
const demoFlag = "--demo"

// demoMode is set for this run when demoFlag or the variable is given.
var demoMode bool

// wantDemo reports whether this run is a demo.
func wantDemo(args []string) bool {
	return slices.Contains(args, demoFlag) || os.Getenv("ENROLLSY_ARCHIVE_DEMO") == "1"
}

// instanceID lets a demo run next to the real app.
func instanceID() string {
	if demoMode {
		return "io.github.enrollsy-archive.demo"
	}
	return "io.github.enrollsy-archive"
}

// startDemo keeps the demo apart from a real install: its own settings
// folder and keychain entry, no start at sign-in, no usage reports, error
// reports, feedback or updates, and Enrollsy replaced by the demo server.
func startDemo() error {
	srv, err := demo.Start()
	if err != nil {
		return err
	}
	demoMode = true
	config.AppDir = "enrollsy-archive-demo"
	creds.Service = "enrollsy-archive-demo"
	autostart.Disabled = true
	telemetry.Key = ""
	updateRepo = ""
	enrollsy.GraphQLURL = srv.URL + "/"
	enrollsy.FileURL = srv.URL + "/file/"
	enrollsy.Pause = 0
	return nil
}
