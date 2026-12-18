package main

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"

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

// demoBrowserArgs opens the WebView2 debugging port given in
// ENROLLSY_ARCHIVE_DEMO_DEBUG_PORT, so screenshots of the demo can be scripted
// (scripts/screenshots.mjs). Only in demo mode, where there is no real account.
func demoBrowserArgs() []string {
	port, err := strconv.Atoi(os.Getenv("ENROLLSY_ARCHIVE_DEMO_DEBUG_PORT"))
	if !demoMode || err != nil || port <= 1024 || port > 65535 {
		return nil
	}
	return []string{"--remote-debugging-port=" + strconv.Itoa(port), "--remote-allow-origins=http://127.0.0.1:" + strconv.Itoa(port)}
}

// demoWebviewDir gives the demo its own WebView2 data folder, so it doesn't
// share the real app's browser process or stored page data. "" otherwise.
func demoWebviewDir() string {
	if !demoMode {
		return ""
	}
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "enrollsy-archive-demo", "webview")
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
