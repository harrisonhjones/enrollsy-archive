package main

import "testing"

func TestParseJSStack(t *testing.T) {
	stack := "TypeError: x is undefined\n" +
		"    at paint (http://wails.localhost/assets/index-abc.js:12:34)\n" +
		"    at http://wails.localhost/assets/index-abc.js:56:7\n" +
		"render@http://wails.localhost/assets/index-abc.js:90:1"
	f := parseJSStack(stack)
	if len(f) != 3 {
		t.Fatalf("got %d frames: %+v", len(f), f)
	}
	if f[0].Function != "render" || f[0].Lineno != 90 || f[2].Function != "paint" || f[2].Filename != "/assets/index-abc.js" {
		t.Errorf("frames (oldest first): %+v", f)
	}
}
