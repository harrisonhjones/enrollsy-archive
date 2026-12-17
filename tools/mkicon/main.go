// Command mkicon draws the app icon: "EA" (Enrollsy Archive) in white on a
// green rounded square. The letters are plain geometry, so no font is needed.
// Run from the repo root:
//
//	go run ./tools/mkicon
//	wails3 task common:generate:icons
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/vector"
)

type pt struct{ x, y float64 }
type poly []pt

const size = 1024.0

var (
	bg = color.RGBA{0x2f, 0x6f, 0x5e, 0xff}
	fg = color.RGBA{0xff, 0xff, 0xff, 0xff}
)

// background is a rounded square filling the canvas, with a small margin.
func background() poly {
	const m, r = 64.0, 200.0
	var p poly
	corner := func(cx, cy, a0 float64) {
		for i := 0; i <= 12; i++ {
			a := a0 + float64(i)/12*math.Pi/2
			p = append(p, pt{cx + r*math.Cos(a), cy + r*math.Sin(a)})
		}
	}
	corner(size-m-r, m+r, -math.Pi/2)
	corner(size-m-r, size-m-r, 0)
	corner(m+r, size-m-r, math.Pi/2)
	corner(m+r, m+r, math.Pi)
	return p
}

// letters returns E and A as polygons (each a closed outline).
func letters() []poly {
	const top, bot, w = 312.0, 712.0, 84.0 // cap height 400, stroke width w
	// E
	ex, ew := 214.0, 250.0
	mid := (top + bot) / 2
	e := []poly{
		{{ex, top}, {ex + ew, top}, {ex + ew, top + w}, {ex + w, top + w}, {ex + w, mid - w/2},
			{ex + ew - 30, mid - w/2}, {ex + ew - 30, mid + w/2}, {ex + w, mid + w/2}, {ex + w, bot - w},
			{ex + ew, bot - w}, {ex + ew, bot}, {ex, bot}},
	}
	// A: two legs meeting at a flat apex, and a crossbar.
	ax0, ax1 := 520.0, 830.0
	cx := (ax0 + ax1) / 2
	apex := 46.0 // half width of the flat top
	leg := func(xBot, xTop float64) poly {
		dx := w / 2 * 1.08
		return poly{{xBot - dx, bot}, {xTop - dx, top}, {xTop + dx, top}, {xBot + dx, bot}}
	}
	left := leg(ax0+w/2, cx-apex+w/2)
	right := leg(ax1-w/2, cx+apex-w/2)
	barY := bot - 128.0
	at := func(l poly, y float64) float64 { // x of a leg's centre line at height y
		t := (y - bot) / (top - bot)
		x0 := (l[0].x + l[3].x) / 2
		x1 := (l[1].x + l[2].x) / 2
		return x0 + t*(x1-x0)
	}
	bar := poly{{at(left, barY), barY - w*0.42}, {at(right, barY), barY - w*0.42},
		{at(right, barY+w*0.84), barY + w*0.42}, {at(left, barY+w*0.84), barY + w*0.42}}
	return append(e, left, right, bar)
}

func raster(n int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	s := float32(float64(n) / size)
	fill := func(p poly, c color.Color) {
		r := vector.NewRasterizer(n, n)
		r.MoveTo(float32(p[0].x)*s, float32(p[0].y)*s)
		for _, q := range p[1:] {
			r.LineTo(float32(q.x)*s, float32(q.y)*s)
		}
		r.ClosePath()
		r.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{})
	}
	fill(background(), bg)
	for _, l := range letters() {
		fill(l, fg)
	}
	return img
}

func svg() string {
	path := func(p poly) string {
		var b strings.Builder
		for i, q := range p {
			if i == 0 {
				fmt.Fprintf(&b, "M%.1f %.1f", q.x, q.y)
			} else {
				fmt.Fprintf(&b, "L%.1f %.1f", q.x, q.y)
			}
		}
		return b.String() + "Z"
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1024 1024">`)
	fmt.Fprintf(&b, `<path fill="#2f6f5e" d="%s"/>`, path(background()))
	var ls []string
	for _, l := range letters() {
		ls = append(ls, path(l))
	}
	fmt.Fprintf(&b, `<path fill="#fff" d="%s"/></svg>`+"\n", strings.Join(ls, ""))
	return b.String()
}

func writePNG(path string, n int) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	img := raster(n)
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Bounds(), img, image.Point{}, draw.Src)
	if err := png.Encode(f, out); err != nil {
		log.Fatal(err)
	}
}

func main() {
	writePNG("build/appicon.png", 1024)
	writePNG("assets/tray.png", 64)
	s := svg()
	for _, p := range []string{"frontend/public/favicon.svg", "build/appicon.icon/Assets/wails_icon_vector.svg"} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			log.Fatal(err)
		}
	}
	fmt.Println("wrote build/appicon.png, assets/tray.png and the SVGs")
}
