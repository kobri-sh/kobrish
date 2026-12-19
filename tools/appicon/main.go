// Command appicon renders the KobriSH app icon (a teal folder with a
// terminal prompt) to a PNG. gogio picks up cmd/kobrish/appicon.png.
//
//	go run ./tools/appicon -o cmd/kobrish/appicon.png
package main

import (
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log"
	"math"
	"os"

	"golang.org/x/image/vector"
)

func main() {
	out := flag.String("o", "cmd/kobrish/appicon.png", "output PNG")
	size := flag.Int("size", 1024, "icon size in pixels")
	flag.Parse()

	s := float32(*size)
	img := image.NewRGBA(image.Rect(0, 0, *size, *size))

	// Background: rounded square with a vertical teal gradient.
	bg := path(s, func(z *vector.Rasterizer) { roundRect(z, 0, 0, s, s, s*0.225) })
	grad := image.NewRGBA(img.Bounds())
	top, bot := color.NRGBA{0x2D, 0xC2, 0xAE, 0xFF}, color.NRGBA{0x0E, 0x7C, 0x70, 0xFF}
	for y := 0; y < *size; y++ {
		t := float64(y) / float64(*size-1)
		c := color.NRGBA{lerp(top.R, bot.R, t), lerp(top.G, bot.G, t), lerp(top.B, bot.B, t), 0xFF}
		draw.Draw(grad, image.Rect(0, y, *size, y+1), image.NewUniform(c), image.Point{}, draw.Src)
	}
	bg.Draw(img, img.Bounds(), grad, image.Point{})

	// Folder: tab and body in warm yellow, like the file manager folders.
	tab := color.NRGBA{0xF2, 0xB5, 0x2A, 0xFF}
	body := color.NRGBA{0xFF, 0xD2, 0x4D, 0xFF}
	fill(img, path(s, func(z *vector.Rasterizer) { roundRect(z, s*0.17, s*0.25, s*0.44, s*0.22, s*0.05) }), tab)
	fill(img, path(s, func(z *vector.Rasterizer) { roundRect(z, s*0.17, s*0.33, s*0.66, s*0.45, s*0.06) }), body)

	// Terminal prompt ">_" in dark teal on the folder.
	ink := color.NRGBA{0x0B, 0x3D, 0x37, 0xFF}
	w := s * 0.055
	pts := [][2]float32{{s * 0.31, s * 0.45}, {s * 0.41, s * 0.545}, {s * 0.31, s * 0.64}}
	for i := 0; i+1 < len(pts); i++ { // each piece on its own so overlaps don't cancel
		a, b := pts[i], pts[i+1]
		fill(img, path(s, func(z *vector.Rasterizer) { segment(z, w, a, b) }), ink)
	}
	for _, p := range pts {
		fill(img, path(s, func(z *vector.Rasterizer) { circle(z, p[0], p[1], w/2) }), ink)
	}
	fill(img, path(s, func(z *vector.Rasterizer) { roundRect(z, s*0.47, s*0.615, s*0.22, w, w/2) }), ink)

	f, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}

func lerp(a, b uint8, t float64) uint8 { return uint8(float64(a)*(1-t) + float64(b)*t + 0.5) }

func path(s float32, build func(*vector.Rasterizer)) *vector.Rasterizer {
	z := vector.NewRasterizer(int(s), int(s))
	build(z)
	return z
}

func fill(img *image.RGBA, z *vector.Rasterizer, c color.NRGBA) {
	z.Draw(img, img.Bounds(), image.NewUniform(c), image.Point{})
}

// roundRect adds a rounded rectangle approximated with quadratic corners.
func roundRect(z *vector.Rasterizer, x, y, w, h, r float32) {
	z.MoveTo(x+r, y)
	z.LineTo(x+w-r, y)
	z.QuadTo(x+w, y, x+w, y+r)
	z.LineTo(x+w, y+h-r)
	z.QuadTo(x+w, y+h, x+w-r, y+h)
	z.LineTo(x+r, y+h)
	z.QuadTo(x, y+h, x, y+h-r)
	z.LineTo(x, y+r)
	z.QuadTo(x, y, x+r, y)
	z.ClosePath()
}

// segment adds a straight stroke of width w from a to b.
func segment(z *vector.Rasterizer, w float32, a, b [2]float32) {
	dx, dy := b[0]-a[0], b[1]-a[1]
	l := float32(math.Hypot(float64(dx), float64(dy)))
	nx, ny := -dy/l*w/2, dx/l*w/2
	z.MoveTo(a[0]+nx, a[1]+ny)
	z.LineTo(b[0]+nx, b[1]+ny)
	z.LineTo(b[0]-nx, b[1]-ny)
	z.LineTo(a[0]-nx, a[1]-ny)
	z.ClosePath()
}

func circle(z *vector.Rasterizer, cx, cy, r float32) {
	const n = 24
	for i := 0; i <= n; i++ {
		a := float64(i) / n * 2 * math.Pi
		x, y := cx+r*float32(math.Cos(a)), cy+r*float32(math.Sin(a))
		if i == 0 {
			z.MoveTo(x, y)
		} else {
			z.LineTo(x, y)
		}
	}
	z.ClosePath()
}
