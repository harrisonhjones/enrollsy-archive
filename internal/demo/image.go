package demo

import (
	"bytes"
	"encoding/base64"
	"hash/fnv"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"math/rand/v2"
	"sync"
)

// Picture draws the demo "photo" for a file key: a simple illustrated scene
// (outdoors, painting, blocks or bubbles), the same every time for the same key.
func Picture(key string) []byte {
	h := fnv.New64a()
	h.Write([]byte(key))
	seed := h.Sum64()
	r := rand.New(rand.NewPCG(seed, seed>>7|1))
	c := newCanvas(960, 720)
	switch seed % 4 {
	case 0:
		c.outdoors(r)
	case 1:
		c.painting(r)
	case 2:
		c.blocks(r)
	default:
		c.bubbles(r)
	}
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, c.img, &jpeg.Options{Quality: 85})
	return buf.Bytes()
}

var (
	logoOnce sync.Once
	logoURL  string
)

// LogoDataURL is the demo school's logo as a data: URL, so it works however
// the demo server's port changes between runs.
func LogoDataURL() string {
	logoOnce.Do(func() {
		c := newCanvas(160, 160)
		c.fill(color.RGBA{0xff, 0xff, 0xff, 0xff})
		c.roundRect(0, 0, 160, 160, 34, color.RGBA{0x2f, 0x8f, 0x83, 0xff}, 1)
		c.circle(80, 70, 30, color.RGBA{0xff, 0xd1, 0x4d, 0xff}, 1)
		for i := range 8 {
			a := float64(i) * math.Pi / 4
			c.circle(80+48*math.Cos(a), 70+48*math.Sin(a), 6, color.RGBA{0xff, 0xd1, 0x4d, 0xff}, 1)
		}
		c.hill(160, 122, 10, 0.05, 0, color.RGBA{0x8b, 0xd3, 0x6a, 0xff})
		var buf bytes.Buffer
		_ = png.Encode(&buf, c.img)
		logoURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
	})
	return logoURL
}

var palette = []color.RGBA{
	{0xef, 0x47, 0x6f, 0xff}, {0xff, 0xd1, 0x66, 0xff}, {0x06, 0xd6, 0xa0, 0xff}, {0x11, 0x8a, 0xb2, 0xff},
	{0xf7, 0x8c, 0x6b, 0xff}, {0x9b, 0x5d, 0xe5, 0xff}, {0x4c, 0xc9, 0xf0, 0xff}, {0xf1, 0x5b, 0xb5, 0xff},
}

func pal(r *rand.Rand) color.RGBA { return palette[r.IntN(len(palette))] }

type canvas struct {
	img  *image.RGBA
	w, h int
}

func newCanvas(w, h int) *canvas {
	return &canvas{img: image.NewRGBA(image.Rect(0, 0, w, h)), w: w, h: h}
}

// blend paints c over the pixel with coverage a (0..1).
func (cv *canvas) blend(x, y int, c color.RGBA, a float64) {
	if x < 0 || y < 0 || x >= cv.w || y >= cv.h || a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	i := cv.img.PixOffset(x, y)
	p := cv.img.Pix[i : i+4 : i+4]
	p[0] = uint8(float64(p[0])*(1-a) + float64(c.R)*a)
	p[1] = uint8(float64(p[1])*(1-a) + float64(c.G)*a)
	p[2] = uint8(float64(p[2])*(1-a) + float64(c.B)*a)
	p[3] = 0xff
}

func (cv *canvas) fill(c color.RGBA) {
	for y := range cv.h {
		for x := range cv.w {
			cv.blend(x, y, c, 1)
		}
	}
}

func mix(a, b color.RGBA, t float64) color.RGBA {
	l := func(x, y uint8) uint8 { return uint8(float64(x)*(1-t) + float64(y)*t) }
	return color.RGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), 0xff}
}

func lighten(c color.RGBA, t float64) color.RGBA {
	return mix(c, color.RGBA{0xff, 0xff, 0xff, 0xff}, t)
}

func (cv *canvas) vgradient(top, bottom color.RGBA, y0, y1 int) {
	for y := max(y0, 0); y < min(y1, cv.h); y++ {
		c := mix(top, bottom, float64(y-y0)/float64(max(y1-y0, 1)))
		for x := range cv.w {
			cv.blend(x, y, c, 1)
		}
	}
}

// circle is an anti-aliased disc with opacity a.
func (cv *canvas) circle(cx, cy, rad float64, c color.RGBA, a float64) {
	for y := int(cy - rad - 1); y <= int(cy+rad+1); y++ {
		for x := int(cx - rad - 1); x <= int(cx+rad+1); x++ {
			d := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			cv.blend(x, y, c, a*clamp(rad-d+0.5))
		}
	}
}

// ring is a circle outline of width wd.
func (cv *canvas) ring(cx, cy, rad, wd float64, c color.RGBA, a float64) {
	for y := int(cy - rad - wd); y <= int(cy+rad+wd); y++ {
		for x := int(cx - rad - wd); x <= int(cx+rad+wd); x++ {
			d := math.Abs(math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy) - rad)
			cv.blend(x, y, c, a*clamp(wd/2-d+0.5))
		}
	}
}

// roundRect fills a rectangle with rounded corners.
func (cv *canvas) roundRect(x0, y0, x1, y1, rad float64, c color.RGBA, a float64) {
	for y := int(y0); y < int(y1); y++ {
		for x := int(x0); x < int(x1); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			qx := math.Max(math.Max(x0+rad-px, px-(x1-rad)), 0)
			qy := math.Max(math.Max(y0+rad-py, py-(y1-rad)), 0)
			cv.blend(x, y, c, a*clamp(rad-math.Hypot(qx, qy)+0.5))
		}
	}
}

// hill fills below a sine wave around baseline y.
func (cv *canvas) hill(w int, y, amp, freq, phase float64, c color.RGBA) {
	for x := range w {
		top := y + amp*math.Sin(float64(x)*freq+phase)
		for yy := int(top); yy < cv.h; yy++ {
			cv.blend(x, yy, c, clamp(float64(yy)+1-top))
		}
	}
}

func clamp(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func (cv *canvas) outdoors(r *rand.Rand) {
	skies := [][2]color.RGBA{
		{{0x6e, 0xc6, 0xff, 0xff}, {0xd8, 0xf1, 0xff, 0xff}},
		{{0x8e, 0xa9, 0xf5, 0xff}, {0xff, 0xe0, 0xc2, 0xff}},
		{{0x58, 0xb4, 0xe8, 0xff}, {0xe9, 0xf9, 0xf2, 0xff}},
	}
	sky := skies[r.IntN(len(skies))]
	cv.vgradient(sky[0], sky[1], 0, cv.h)
	sx, sy := 140+r.Float64()*680, 90+r.Float64()*90
	cv.circle(sx, sy, 110, color.RGBA{0xff, 0xf3, 0xb0, 0xff}, 0.35)
	cv.circle(sx, sy, 62, color.RGBA{0xff, 0xd8, 0x4d, 0xff}, 1)
	for range 2 + r.IntN(3) { // clouds
		cx, cy := r.Float64()*cv.w2(), 60+r.Float64()*160
		for i := range 4 {
			cv.circle(cx+float64(i)*38, cy+float64(i%2)*-14, 34+float64(i%2)*10, color.RGBA{0xff, 0xff, 0xff, 0xff}, 0.92)
		}
	}
	greens := []color.RGBA{{0x9b, 0xd7, 0x70, 0xff}, {0x6e, 0xbf, 0x58, 0xff}, {0x4f, 0xa2, 0x47, 0xff}}
	for i, g := range greens {
		cv.hill(cv.w, 400+float64(i)*90, 30+r.Float64()*25, 0.004+r.Float64()*0.006, r.Float64()*6, g)
	}
	for range 3 + r.IntN(4) { // trees
		x, y := r.Float64()*float64(cv.w), 430+r.Float64()*120
		cv.roundRect(x-9, y, x+9, y+70, 4, color.RGBA{0x8d, 0x5a, 0x3b, 0xff}, 1)
		cv.circle(x, y-10, 44+r.Float64()*16, color.RGBA{0x3f, 0x8f, 0x4a, 0xff}, 1)
		cv.circle(x-14, y-24, 22, color.RGBA{0x5c, 0xae, 0x5a, 0xff}, 0.8)
	}
	for range 40 + r.IntN(40) { // flowers
		x, y := r.Float64()*float64(cv.w), 560+r.Float64()*160
		cv.circle(x, y, 5+r.Float64()*4, pal(r), 1)
		cv.circle(x, y, 2.5, color.RGBA{0xff, 0xf5, 0xc0, 0xff}, 1)
	}
}

func (cv *canvas) w2() float64 { return float64(cv.w) - 120 }

func (cv *canvas) painting(r *rand.Rand) {
	cv.fill(color.RGBA{0xfb, 0xf7, 0xee, 0xff})
	for range 1800 { // paper grain
		cv.blend(r.IntN(cv.w), r.IntN(cv.h), color.RGBA{0xd9, 0xcf, 0xbd, 0xff}, 0.35)
	}
	for range 4 + r.IntN(4) { // brush strokes
		c := pal(r)
		y0, amp, f, ph := 80+r.Float64()*560, 20+r.Float64()*60, 0.008+r.Float64()*0.012, r.Float64()*6
		wd := 14 + r.Float64()*16
		for x := -20.0; x < float64(cv.w)+20; x += 3 {
			cv.circle(x, y0+amp*math.Sin(x*f+ph), wd, c, 0.22)
		}
	}
	for range 8 + r.IntN(8) { // paint blobs
		c := pal(r)
		cx, cy, rad := r.Float64()*float64(cv.w), r.Float64()*float64(cv.h), 30+r.Float64()*70
		for range 6 {
			cv.circle(cx+r.NormFloat64()*rad*0.35, cy+r.NormFloat64()*rad*0.35, rad*(0.5+r.Float64()*0.5), c, 0.55)
		}
	}
	for range 5 { // handprints, sort of
		c := pal(r)
		x, y := 100+r.Float64()*760, 100+r.Float64()*520
		cv.circle(x, y, 34, c, 0.85)
		for i := range 5 {
			a := -math.Pi/2 + (float64(i)-2)*0.42
			cv.roundRect(x+52*math.Cos(a)-9, y+52*math.Sin(a)-22, x+52*math.Cos(a)+9, y+52*math.Sin(a)+16, 9, c, 0.85)
		}
	}
}

func (cv *canvas) blocks(r *rand.Rand) {
	wall := []color.RGBA{{0xf6, 0xe7, 0xd7, 0xff}, {0xe3, 0xf0, 0xf6, 0xff}, {0xf1, 0xe9, 0xf7, 0xff}}[r.IntN(3)]
	cv.vgradient(lighten(wall, 0.4), wall, 0, 470)
	cv.vgradient(color.RGBA{0xd9, 0xa8, 0x73, 0xff}, color.RGBA{0xb9, 0x83, 0x52, 0xff}, 470, cv.h)
	for x := 0; x < cv.w; x += 120 { // floorboards
		cv.roundRect(float64(x), 470, float64(x)+3, float64(cv.h), 1, color.RGBA{0x9c, 0x6b, 0x40, 0xff}, 0.4)
	}
	cv.roundRect(-40, 600, 1000, 760, 60, color.RGBA{0x4c, 0xc9, 0xf0, 0xff}, 0.35) // rug
	x := 90 + r.Float64()*60
	for x < float64(cv.w)-120 {
		n := 2 + r.IntN(5)
		y := 600.0
		for i := range n {
			bw := 90 + r.Float64()*40 - float64(i)*6
			bh := 60 + r.Float64()*20
			c := pal(r)
			cv.roundRect(x-bw/2+3, y-bh+5, x+bw/2+3, y+5, 10, color.RGBA{0, 0, 0, 0xff}, 0.12)
			cv.roundRect(x-bw/2, y-bh, x+bw/2, y, 10, c, 1)
			cv.roundRect(x-bw/2+8, y-bh+8, x+bw/2-8, y-bh+18, 5, lighten(c, 0.45), 0.7)
			y -= bh
			x += r.NormFloat64() * 6
		}
		x += 170 + r.Float64()*80
	}
	bx := 120 + r.Float64()*700
	cv.circle(bx+4, 652, 46, color.RGBA{0, 0, 0, 0xff}, 0.12)
	cv.circle(bx, 645, 46, pal(r), 1)
	cv.circle(bx-14, 630, 14, color.RGBA{0xff, 0xff, 0xff, 0xff}, 0.5)
}

func (cv *canvas) bubbles(r *rand.Rand) {
	tops := []color.RGBA{{0x7f, 0xb8, 0xff, 0xff}, {0xb3, 0x9d, 0xf2, 0xff}, {0x6c, 0xd4, 0xc6, 0xff}}
	top := tops[r.IntN(len(tops))]
	cv.vgradient(top, lighten(top, 0.7), 0, cv.h)
	cv.hill(cv.w, 610, 14, 0.01, r.Float64()*6, color.RGBA{0x7c, 0xc7, 0x5f, 0xff})
	for range 22 + r.IntN(18) {
		x, y, rad := r.Float64()*float64(cv.w), r.Float64()*560, 14+r.Float64()*70
		c := pal(r)
		cv.circle(x, y, rad, lighten(c, 0.75), 0.25)
		cv.ring(x, y, rad, 3, lighten(c, 0.3), 0.8)
		cv.circle(x-rad*0.38, y-rad*0.38, rad*0.16, color.RGBA{0xff, 0xff, 0xff, 0xff}, 0.85)
	}
}
