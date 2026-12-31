// Command gif turns screenshots into the slideshow at the top of the README.
package main

import (
	"cmp"
	"flag"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/png"
	"log"
	"maps"
	"os"
	"slices"
)

func main() {
	out := flag.String("o", "tour.gif", "output file")
	width := flag.Int("width", 960, "width of the slideshow")
	delay := flag.Int("delay", 300, "time per screenshot, in hundredths of a second")
	flag.Parse()
	anim := &gif.GIF{}
	for _, name := range flag.Args() {
		f, err := os.Open(name)
		if err != nil {
			log.Fatal(err)
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			log.Fatal(err)
		}
		small := shrink(img, *width)
		frame := image.NewPaletted(small.Bounds(), palette(small))
		draw.Draw(frame, frame.Bounds(), small, image.Point{}, draw.Src)
		anim.Image = append(anim.Image, frame)
		anim.Delay = append(anim.Delay, *delay)
	}
	f, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	if err := cmp.Or(gif.EncodeAll(f, anim), f.Close()); err != nil {
		log.Fatal(err)
	}
}

// shrink scales an image down to width, averaging the pixels each one covers.
func shrink(src image.Image, width int) *image.RGBA {
	b := src.Bounds()
	height := b.Dy() * width / b.Dx()
	dst := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			var r, g, bl, n uint32
			for sy := y * b.Dy() / height; sy < (y+1)*b.Dy()/height; sy++ {
				for sx := x * b.Dx() / width; sx < (x+1)*b.Dx()/width; sx++ {
					cr, cg, cb, _ := src.At(b.Min.X+sx, b.Min.Y+sy).RGBA()
					r, g, bl, n = r+cr>>8, g+cg>>8, bl+cb>>8, n+1
				}
			}
			dst.Set(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
		}
	}
	return dst
}

// palette picks the 256 most used colors, merging near ones: enough for the
// flat areas and text of a user interface.
func palette(img *image.RGBA) color.Palette {
	count := map[color.RGBA]int{}
	for i := 0; i < len(img.Pix); i += 4 {
		count[color.RGBA{img.Pix[i] &^ 3, img.Pix[i+1] &^ 3, img.Pix[i+2] &^ 3, 255}]++
	}
	colors := slices.Collect(maps.Keys(count))
	slices.SortFunc(colors, func(a, b color.RGBA) int {
		return cmp.Or(count[b]-count[a], int(a.R)-int(b.R), int(a.G)-int(b.G), int(a.B)-int(b.B))
	})
	var p color.Palette
	for _, c := range colors {
		// Skip shades too close to one already taken, to leave room for others.
		if len(p) > 0 {
			n := p.Convert(c).(color.RGBA)
			d := func(a, b uint8) int { return (int(a) - int(b)) * (int(a) - int(b)) }
			if d(n.R, c.R)+d(n.G, c.G)+d(n.B, c.B) < 100 {
				continue
			}
		}
		if p = append(p, c); len(p) == 256 {
			break
		}
	}
	return p
}
