// Package art draws the postcards. There are no image files: each design is a small
// program that turns a card's fingerprint into a picture. The same locked message always
// draws the same picture, and one different letter draws another.
package art

import (
	"encoding/hex"
	"fmt"
	"math"
)

type scene func(c *canvas, title func(depth float64))

var scenes = map[string]scene{
	"vault": vault, "cipher": cipher, "hash": hash, "firewall": firewall, "tunnel": tunnel, "mesh": mesh,
}

// Scene draws the front of a card from its fingerprint.
func Scene(design, print string) (string, bool) { return render(design, print, true) }

// Stamp draws the same picture without the design's name, for places too small to read it.
func Stamp(design, print string) (string, bool) { return render(design, print, false) }

func render(design, print string, named bool) (string, bool) {
	draw, ok := scenes[design]
	raw, err := hex.DecodeString(print)
	if !ok || err != nil || len(raw) != 32 {
		return "", false
	}
	c := newCanvas(design, [32]byte(raw))
	draw(c, func(depth float64) {
		if named {
			c.title(design, depth)
		}
	})
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" preserveAspectRatio="xMidYMid slice"><defs>%s</defs>%s</svg>`,
		Width, Height, c.defs.String(), c.String()), true
}

// titleInk is the colour of each design's name.
var titleInk = map[string]string{
	"vault": "#fff1d6", "cipher": "#fff3de", "hash": "#4a1033", "firewall": "#2a0b12", "tunnel": "#fff6e3", "mesh": "#ff7fa3",
}

func (c *canvas) title(design string, depth float64) {
	t := titles[design]
	scale := 1300 / t.width
	c.layer("title", depth, func() {
		c.add(`<path data-width="%.0f" d="%s" fill="%s" transform="translate(150 %.0f) scale(%.4f)"/>`,
			t.width, t.path, titleInk[design], 575-300*scale, scale)
	})
}

func (c *canvas) sky(fill string) { c.rect(-80, -80, Width+160, Height+160, fill) }

// vault is a safe door. Its dial has one tick for each byte.
func vault(c *canvas, title func(float64)) {
	const ink, petrol, brass, cream, red = "#0c2a30", "#17555c", "#f6b93b", "#fff1d6", "#e4572e"
	c.layer("sky", 0, func() {
		c.sky(petrol)
		c.rect(-80, -80, Width+160, 760, c.halftone(ink, -80, 760, 13, true))
	})
	c.layer("far", .18, func() {
		const x, y = 1235.0, 262.0
		c.disc(x, y, 262, ink)
		c.disc(x, y, 248, brass)
		c.disc(x, y, 248, c.halftone(red, 60, 460, 10, true))
		c.disc(x, y, 216, ink)
		for i := range 32 {
			angle := float64(i) / 32
			c.line(turn(x, y, 204, angle), turn(x, y, 204-c.at(i, 14, 92), angle), 13, []string{cream, brass}[i%2])
		}
		c.disc(x, y, 92, brass)
		c.disc(x, y, 74, ink)
		for i := range 3 {
			spoke := turn(x, y, 122, c.at(0, 0, 1)+float64(i)/3)
			c.line(point{x, y}, spoke, 19, cream)
			c.disc(spoke.x, spoke.y, 21, red)
		}
		c.disc(x, y, 38, cream)
		c.disc(x, y, 15, red)
	})
	title(.34)
	c.layer("near", .8, func() {
		c.rect(-140, 556, Width+280, 600, ink)
		for row := range 3 {
			for col := range 18 {
				i := row*16 + (col+15)%16
				x, y := float64(col)*100-100, 568+float64(row)*116
				if c.print[i%32]%3 == 0 { // left open, with something inside
					c.rect(x+6, y, 88, 106, cream)
					c.rect(x+6, y, 88, 106, c.halftone(petrol, y-30, 170, 9, true))
					c.shape(fmt.Sprintf("M%.0f %.0fl-30 16v86l30 4Z", x+94, y), brass)
					c.rect(x+22, y+100-c.at(i, 12, 58), 40, c.at(i, 12, 58), red)
					continue
				}
				c.rect(x+6, y, 88, 106, []string{brass, petrol, brass, "#23707a"}[c.digit(i)%4])
				c.disc(x+50, y+46, 13, ink)
				c.shape(fmt.Sprintf("M%.0f %.0fh10l6 34h-22Z", x+45, y+48), ink)
			}
		}
	})
	c.layer("front", 1, func() {
		c.rect(-140, 912, Width+280, 300, red)
		c.rect(-140, 912, Width+280, 300, c.halftone(ink, 890, 150, 11, true))
		for i := range 9 { // gold bars
			row := []int{0, 0, 0, 0, 1, 1, 1, 2, 2}[i]
			at := []int{0, 1, 2, 3, 0, 1, 2, 0, 1}[i]
			x, y := 130+float64(at)*132+float64(row)*66, 940-float64(row)*48
			c.shape(fmt.Sprintf("M%.0f %.0fl18-46h88l18 46Z", x, y), brass)
			c.shape(fmt.Sprintf("M%.0f %.0fl18-46h88l3 9h-88l-15 37Z", x, y), cream)
		}
	})
}

// cipher is a key over a floor of tiles. Its teeth are cut by the fingerprint.
func cipher(c *canvas, title func(float64)) {
	const ink, blue, sky, cream, orange = "#10194f", "#2f4fe0", "#7ea2ff", "#fff3de", "#ff7a3d"
	c.layer("sky", 0, func() {
		c.sky(blue)
		c.rect(-80, -80, Width+160, 800, c.halftone(sky, -100, 640, 13, false))
	})
	c.layer("far", .18, func() {
		key := func(dx, dy float64, ink, hole string) {
			c.add(`<g transform="translate(%.0f %.0f) rotate(-24)">`, 1372+dx, 190+dy)
			teeth := "M-120-30H-560L-588 0L-560 30"
			for i := range 8 {
				x := -548 + float64(i)*46
				teeth += fmt.Sprintf("H%.0fV%.0fH%.0fV30", x, 30+c.at(i*4, 10, 74), x+30)
			}
			c.shape(teeth+"H-120Z", ink)
			c.shape(polygon(0, 0, 158, 8, 1.0/16)+polygon(38, 0, 62, 8, 1.0/16), ink+`" fill-rule="evenodd`)
			if hole != "" {
				c.shape(polygon(0, 0, 158, 8, 1.0/16)+polygon(38, 0, 62, 8, 1.0/16), hole+`" fill-rule="evenodd`)
				c.rect(-556, -12, 430, 10, cream)
			}
			c.add(`</g>`)
		}
		key(16, 20, ink, "")
		key(0, 0, orange, c.halftone(cream, -170, 260, 10, false))
	})
	title(.34)
	c.layer("near", .8, func() {
		c.rect(-140, 562, Width+280, 600, ink)
		for row := range 5 {
			for col := range 18 {
				d := c.digit(row*16 + col + 15)
				x, y := float64(col)*100-100, 562+float64(row)*100
				ground := []string{cream, blue, orange, sky}[d/4]
				shape := []string{ink, cream, ink, cream}[d/4]
				c.rect(x, y, 100.5, 100.5, ground)
				c.add(`<g transform="translate(%.0f %.0f) rotate(%d)">`, x+50, y+50, d%4*90)
				switch (d + row) % 4 { // four shapes, four ways round
				case 0:
					c.shape("M-50-50H50A100 100 0 0 1-50 50Z", shape)
				case 1:
					c.shape("M-50-50H50L-50 50Z", shape)
				case 2:
					c.shape("M-50-50H0A50 50 0 0 1-50 0ZM50 50H0A50 50 0 0 1 50 0Z", shape)
				case 3:
					c.shape("M-50-50A50 50 0 0 1 50-50ZM-50 0A50 50 0 0 1 50 0Z", shape)
				}
				c.add(`</g>`)
			}
		}
	})
}

// hash is a fingerprint above a chart of its own bytes.
func hash(c *canvas, title func(float64)) {
	const ink, coral, cream, rose, plum = "#3b0d2c", "#ff9d7e", "#fff0dc", "#e0355f", "#7a1f4e"
	c.layer("sky", 0, func() {
		c.sky(coral)
		c.rect(-80, -80, Width+160, 800, c.halftone(cream, -160, 700, 14, false))
	})
	c.layer("far", .18, func() {
		const x, y = 1240.0, 250.0
		whole := fmt.Sprintf("M%.0f %.0fa224 262 0 1 0 448 0a224 262 0 1 0-448 0Z", x-224, y+40)
		c.shape(whole, rose)
		c.add(`<g %s fill="none" stroke="%s" stroke-width="10.5" stroke-linecap="round">`, c.clip(whole), cream)
		for i := range 16 {
			r := 7 + float64(i)*17.5
			lean := c.at(i, -22, 22)
			// Two bytes a ridge: one says where it breaks, the other how it leans.
			c.add(`<path d="M%.0f %.0fC%.0f %.0f %.0f %.0f %.0f %.0f" stroke-dasharray="%.0f 23 %.0f 23 %.0f 23"/>`,
				x-r*.96+lean*.5, y+330, x-r*1.32, y-r*1.52+lean, x+r*1.32, y-r*1.52-lean, x+r*.96+lean*.5, y+330,
				c.at(i+16, 40, 330), c.at(i+7, 60, 260), c.at(i+21, 90, 420))
		}
		c.add(`</g>`)
	})
	title(.34)
	bars := func(shift int, floor, tall float64, fill, shade string) {
		for col := range 36 {
			x := float64(col)*50 - 100
			top := floor - c.at(col+30+shift, .06, 1)*tall
			c.rect(x, top, 50.5, Height+90-top, fill)
			if shade != "" {
				c.rect(x, top, 50.5, Height+90-top, shade)
			}
		}
	}
	c.layer("mid", .5, func() {
		bars(16, 634, 84, rose, c.halftone(plum, 560, 300, 10, true))
	})
	c.layer("near", .8, func() { bars(0, 940, 270, ink, "") })
	c.layer("front", 1, func() {
		for col := range 36 { // a light on top of each bar
			x, top := float64(col)*50-100, 940-c.at(col+30, .06, 1)*270
			c.rect(x+7, top+9, 36, 9, coral)
		}
	})
}

// firewall is a wall of bits with a fire behind it.
func firewall(c *canvas, title func(float64)) {
	const ink, yellow, orange, red, cream, brick = "#2a0b12", "#ffc22e", "#ff8a1f", "#e8411f", "#fff0c9", "#a3202a"
	flame := func(x, foot, w, h, lean float64, fill string) {
		c.shape(fmt.Sprintf("M%.0f %.0fC%.0f %.0f %.0f %.0f %.0f %.0fC%.0f %.0f %.0f %.0f %.0f %.0fC%.0f %.0f %.0f %.0f %.0f %.0fZ",
			x-w, foot, x-w*1.25, foot-h*.42, x-w*.1+lean, foot-h*.5, x+lean, foot-h,
			x+w*.32+lean*.6, foot-h*.74, x+w*.3, foot-h*.6, x+w*.52, foot-h*.66,
			x+w*.72, foot-h*.44, x+w*1.3, foot-h*.36, x+w, foot), fill)
	}
	c.layer("sky", 0, func() {
		c.sky(yellow)
		c.rect(-80, -80, Width+160, 760, c.halftone(orange, -60, 700, 13, true))
	})
	c.layer("far", .18, func() {
		for i := range 9 {
			x := float64(i)*205 - 40
			if i != 6 {
				flame(x, 640, 118, c.at(i, 210, 400), c.at(i+9, -50, 50), orange)
			}
		}
		lean := c.at(20, -46, 46)
		flame(1235, 660, 235, 640, lean, red)
		flame(1235, 660, 172, 470, lean*.7, orange)
		flame(1235, 660, 112, 320, lean*.5, yellow)
		flame(1235, 660, 58, 190, lean*.3, cream)
	})
	title(.34)
	c.layer("mid", .5, func() {
		for i := range 13 {
			flame(float64(i)*136-30, 700, 84, c.at(i+18, 130, 235), c.at(i+3, -34, 34), red)
		}
	})
	c.layer("near", .8, func() {
		c.rect(-140, 612, Width+280, 600, ink)
		for col := range 10 { // battlements
			c.rect(float64(col)*200-130, 566, 104, 60, ink)
			c.rect(float64(col)*200-125, 571, 94, 40, map[bool]string{true: orange, false: brick}[c.one(col+128)])
		}
		for row := range 8 {
			for col := range 19 {
				x := float64(col)*100 - 125 + float64(row%2)*50
				c.rect(x+2.5, 617+float64(row)*41, 95, 36, map[bool]string{true: orange, false: brick}[c.one(row*16+col+15)])
			}
		}
		c.rect(-140, 612, Width+280, 360, c.halftone(ink, 600, 460, 11, true))
	})
	c.layer("front", 1, func() {
		c.rect(-140, 936, Width+280, 200, ink)
		for i := range 6 { // bugs that did not get in
			x, size := 90+float64(i)*112+c.at(i+11, -18, 18), c.at(i+5, .75, 1.15)
			c.add(`<g transform="translate(%.0f 918) rotate(%.0f) scale(%.2f)" stroke="%s" stroke-width="6" stroke-linecap="round">`, x, c.at(i+25, -30, 30), size, ink)
			c.add(`<path fill="none" d="M-24-16L-44-28M-26 0H-48M-24 14L-42 28M24-16L44-28M26 0H48M24 14L42 28M-8-34L-18-50M8-34L18-50"/>`)
			c.add(`<ellipse rx="24" ry="29" fill="%s"/><path d="M0-26V28"/><circle cy="-30" r="13" fill="%s" stroke="none"/></g>`, red, ink)
		}
	})
}

// tunnel twists: every ring is turned by one byte.
func tunnel(c *canvas, title func(float64)) {
	const ink, mint, teal, cream, orange = "#0b2b3a", "#7fe0c3", "#1d7c86", "#fff6e3", "#f26b3a"
	const x, y = 1235.0, 270.0
	c.layer("sky", 0, func() {
		c.sky(teal)
		c.rect(-80, -80, Width+160, 800, c.halftone(ink, -80, 760, 13, false))
	})
	c.layer("far", .18, func() {
		inks := []string{mint, ink, orange, ink, cream, ink, teal, ink}
		shade := c.halftone(ink, 0, 640, 10, true)
		for i := range 16 {
			r := 318 * math.Pow(.835, float64(i))
			// Each ring turns a little from the one around it.
			ring := polygon(x, y, r, 6, c.at(i, -1, 1)/14)
			c.shape(ring, inks[i%8])
			if i%2 == 0 {
				c.shape(ring, shade)
			}
		}
		c.disc(x, y, 11, cream)
	})
	title(.34)
	c.layer("near", .8, func() {
		c.rect(-140, 572, Width+280, 600, ink)
		for i := range 32 { // light trails, coming out of the tunnel
			angle := (float64(i) - 15.5) / 15.5
			far, near := point{x + angle*150, 572}, point{x + angle*3600, 1100}
			from := c.at(i, .04, .55)
			to := from + c.at(i+13, .12, .42)
			along := func(t float64) point { return point{far.x + (near.x-far.x)*t, far.y + (near.y-far.y)*t} }
			a, b := along(from*from), along(to*to)
			wa, wb := 2+from*from*26, 2+to*to*30
			c.shape(fmt.Sprintf("M%.1f %.1fL%.1f %.1fL%.1f %.1fL%.1f %.1fZ", a.x-wa, a.y, a.x+wa, a.y, b.x+wb, b.y, b.x-wb, b.y),
				[]string{mint, orange, cream, teal}[c.digit(i*2)%4])
		}
		c.rect(-140, 566, Width+280, 10, mint)
	})
	c.layer("front", 1, func() {
		for i := range 3 { // parcels on the road
			px, py, s := []float64{250, 520, 860}[i]+c.at(i+3, -50, 50), []float64{850, 730, 650}[i], []float64{1, .62, .36}[i]
			c.add(`<g transform="translate(%.0f %.0f) scale(%.2f)">`, px, py, s)
			c.shape("M-92-62H92V62H-92Z", cream)
			c.shape("M-92-62H92L0 16Z", orange)
			c.disc(0, 14, 25, ink)
			c.shape("M-10 10a10 10 0 0 1 20 0v3h5v18h-30V13h5Zm5 3h10v-3a5 5 0 0 0-10 0Z", mint+`" fill-rule="evenodd`)
			c.add(`</g>`)
		}
	})
}

// mesh is a network of machines above the racks that run it.
func mesh(c *canvas, title func(float64)) {
	const ink, night, violet, lilac, pink, cream = "#1c0b33", "#3a1a5e", "#7040a8", "#c6a5ff", "#ff7fa3", "#ffeef4"
	nodes := make([]point, 32)
	for i := range nodes {
		nodes[i] = point{float64(i%8)*205 + 70 + c.at(i, -84, 84), float64(i/8)*140 + 62 + c.at(i+11, -52, 52)}
	}
	c.layer("sky", 0, func() {
		c.sky(night)
		c.rect(-80, -80, Width+160, 800, c.halftone(violet, -60, 740, 13, true))
	})
	c.layer("far", .18, func() {
		const x, y = 1240.0, 262.0
		c.disc(x, y, 206, violet)
		c.disc(x, y, 206, c.halftone(ink, 60, 480, 11, true))
		c.shape(polygon(x, y, 206, 32, 0)+polygon(x, y, 190, 32, 0), lilac+`" fill-rule="evenodd`)
		for i, a := range nodes {
			for _, b := range nodes[i+1:] {
				if apart := math.Hypot(a.x-b.x, a.y-b.y); apart < 218 {
					c.line(a, b, 5-apart/70, lilac)
				}
			}
		}
		for i, n := range nodes {
			r := c.at(i+5, 9, 25)
			c.disc(n.x, n.y, r+5, ink)
			c.disc(n.x, n.y, r, []string{pink, lilac, cream}[c.digit(i*2+1)%3])
			c.disc(n.x, n.y, r*.38, ink)
		}
	})
	title(.34)
	c.layer("near", .8, func() {
		shade := c.halftone(ink, 540, 520, 11, true)
		for col := range 15 {
			i := col + 15
			x, top := float64(col)*122-120, 575-c.at(i, -46, 46)
			c.rect(x, top, 118, 700, violet)
			c.rect(x, top, 118, 700, shade)
			c.rect(x, top, 118, 12, lilac)
			for row := range 7 {
				y := top + 34 + float64(row)*52
				c.rect(x+12, y, 94, 36, ink)
				for light := range 4 {
					if c.one(i*8 + row*4 + light) {
						c.disc(x+28+float64(light)*21, y+18, 6.5, []string{pink, lilac, cream, pink}[light])
					}
				}
			}
		}
	})
	c.layer("front", 1, func() { c.rect(-140, 940, Width+280, 200, ink) })
}
