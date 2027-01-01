package art

import (
	"fmt"
	"math"
	"strings"
)

// The canvas every scene is drawn on. A postcard has the same shape.
const (
	Width  = 1600
	Height = 1000
)

type point struct{ x, y float64 }

// canvas collects SVG. Nothing in it is random: every mark that differs between two
// cards comes from the bytes of the card's fingerprint.
type canvas struct {
	strings.Builder
	print  [32]byte
	prefix string // keeps IDs unique when several scenes share a page
	defs   strings.Builder
	dots   int
}

func newCanvas(prefix string, print [32]byte) *canvas {
	return &canvas{print: print, prefix: prefix}
}

// at returns one byte of the fingerprint as a number from low to high.
func (c *canvas) at(i int, low, high float64) float64 {
	return low + float64(c.print[(i%32+32)%32])/255*(high-low)
}

// one reports whether a bit of the fingerprint is set.
func (c *canvas) one(bit int) bool {
	bit = (bit%256 + 256) % 256
	return c.print[bit/8]>>(7-bit%8)&1 == 1
}

// digit returns one of the fingerprint's 64 characters, as a number from 0 to 15.
func (c *canvas) digit(i int) int {
	i = (i%64 + 64) % 64
	return int(c.print[i/2]>>(4*(1-i%2))) & 15
}

func (c *canvas) add(format string, args ...any) { fmt.Fprintf(c, format, args...) }

// layer groups shapes that move together. A bigger depth moves further, so it looks closer.
func (c *canvas) layer(name string, depth float64, draw func()) {
	c.add(`<g data-layer="%s" data-depth="%.2f">`, name, depth)
	draw()
	c.add(`</g>`)
}

func (c *canvas) disc(x, y, r float64, fill string) {
	c.add(`<circle cx="%.0f" cy="%.0f" r="%.1f" fill="%s"/>`, x, y, r, fill)
}

func (c *canvas) shape(d, fill string) { c.add(`<path d="%s" fill="%s"/>`, d, fill) }

// halftone returns a fill of dots that shrink from one side to the other, like the
// screens that mid-century posters were printed with. If grow is true they grow
// downwards: no ink above the band, solid ink below it. Otherwise it is the reverse.
func (c *canvas) halftone(ink string, top, height, size float64, grow bool) string {
	const margin = 1200 // the pattern repeats, so keep the next copy off the canvas
	id := fmt.Sprintf("%s-dots%d", c.prefix, c.dots)
	c.dots++
	rows := int(height / size)
	fmt.Fprintf(&c.defs, `<pattern id="%s" patternUnits="userSpaceOnUse" x="0" y="%.0f" width="%.1f" height="%.0f"><g fill="%s">`,
		id, top-margin, size*2, height+2*margin, ink)
	for row := range rows {
		share := float64(row) / float64(rows)
		if !grow {
			share = 1 - share
		}
		radius := size * 0.74 * math.Pow(share, 0.8)
		if radius < 0.6 {
			continue
		}
		y := margin + (float64(row)+0.5)*size
		if row%2 == 0 {
			fmt.Fprintf(&c.defs, `<circle cx="%.1f" cy="%.1f" r="%.1f"/>`, size, y, radius)
		} else {
			fmt.Fprintf(&c.defs, `<circle cy="%.1f" r="%.1f"/><circle cx="%.1f" cy="%.1f" r="%.1f"/>`, y, radius, size*2, y, radius)
		}
	}
	solid := 0.0
	if grow {
		solid = margin + float64(rows)*size
	}
	fmt.Fprintf(&c.defs, `<rect y="%.1f" width="%.1f" height="%d"/></g></pattern>`, solid, size*2, margin)
	return "url(#" + id + ")"
}

// clip returns an attribute that hides everything outside a path.
func (c *canvas) clip(d string) string {
	id := fmt.Sprintf("%s-clip%d", c.prefix, c.dots)
	c.dots++
	fmt.Fprintf(&c.defs, `<clipPath id="%s"><path d="%s"/></clipPath>`, id, d)
	return `clip-path="url(#` + id + `)"`
}

func circlePath(x, y, r float64) string {
	return fmt.Sprintf("M%.1f %.1fa%.1f %.1f 0 1 0 %.1f 0a%.1f %.1f 0 1 0 %.1f 0Z", x-r, y, r, r, 2*r, r, r, -2*r)
}

// turn is a point on a circle. Angles are in turns, clockwise from the top.
func turn(x, y, r, angle float64) point {
	sin, cos := math.Sincos(angle * 2 * math.Pi)
	return point{x + r*sin, y - r*cos}
}

// polygon is a path with equal sides around a circle.
func polygon(x, y, r float64, sides int, angle float64) string {
	var d strings.Builder
	for i := range sides {
		p := turn(x, y, r, angle+float64(i)/float64(sides))
		fmt.Fprintf(&d, "%s%.1f %.1f", map[bool]string{true: "M", false: "L"}[i == 0], p.x, p.y)
	}
	return d.String() + "Z"
}

func (c *canvas) rect(x, y, w, h float64, fill string) {
	c.add(`<rect x="%.1f" y="%.1f" width="%.1f" height="%.1f" fill="%s"/>`, x, y, w, h, fill)
}

func (c *canvas) line(a, b point, width float64, ink string) {
	c.add(`<path d="M%.1f %.1fL%.1f %.1f" stroke="%s" stroke-width="%.1f"/>`, a.x, a.y, b.x, b.y, ink, width)
}
