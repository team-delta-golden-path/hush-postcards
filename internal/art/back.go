package art

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/team-delta-golden-path/hush/internal/card"
	"github.com/team-delta-golden-path/hush/web"
)

// A saved card has to look right on its own, so its fonts travel inside it.
var fontFaces = func() string {
	var css strings.Builder
	for _, font := range [][2]string{{"Mono", "mono.woff2"}, {"Familjen", "familjen.woff2"}} {
		raw, err := web.Files.ReadFile("fonts/" + font[1])
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(&css, `@font-face{font-family:%s;src:url(data:font/woff2;base64,%s);font-weight:400 700}`, font[0], base64.StdEncoding.EncodeToString(raw))
	}
	return css.String()
}()

// inks are the two colours each design's card is stamped with.
var inks = map[string][2]string{
	"vault": {"#0c2a30", "#e4572e"}, "cipher": {"#10194f", "#2f4fe0"}, "hash": {"#3b0d2c", "#e0355f"},
	"firewall": {"#2a0b12", "#e8411f"}, "tunnel": {"#0b2b3a", "#f26b3a"}, "mesh": {"#3a1a5e", "#e0477a"},
}

// Back draws the written side of a card. The words are locked, so this is the start of
// what is really stored: noise to anyone without the key.
func Back(c card.Card) string {
	ink, spot := inks[c.Design][0], inks[c.Design][1]
	posted := time.UnixMilli(c.Times[card.Posted]).UTC()
	const paper = "#fbf4e4"

	var b strings.Builder
	add := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	add(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d"><style>%s</style>`, Width, Height, fontFaces)
	add(`<defs><pattern id="edge" width="120" height="120" patternUnits="userSpaceOnUse" patternTransform="skewX(-28)"><rect width="120" height="120" fill="%s"/><rect width="36" height="120" fill="%s"/><rect x="60" width="36" height="120" fill="%s"/></pattern>`, paper, spot, ink)
	add(`<clipPath id="stamp"><rect x="1210" y="112" width="250" height="300"/></clipPath></defs>`)
	add(`<rect width="%d" height="%d" fill="url(#edge)"/><rect x="34" y="34" width="%d" height="%d" fill="%s"/>`, Width, Height, Width-68, Height-68, paper)

	noise := base64.StdEncoding.EncodeToString(c.Sealed)
	add(`<g font-family="Mono,monospace" font-size="33" fill="%s">`, ink)
	for i := 0; i < 15 && (i+1)*36 <= len(noise); i++ {
		add(`<text x="100" y="%d" textLength="820">%s</text>`, 142+i*52, noise[i*36:(i+1)*36])
	}
	add(`</g><path d="M985 110V890" stroke="%s" stroke-width="4"/>`, ink)

	// The stamp: a small print of the design, with bitten edges.
	add(`<rect x="1186" y="88" width="298" height="348" fill="#fff"/><g fill="%s">`, paper)
	for i := range 13 {
		add(`<circle cx="%.1f" cy="88" r="7.5"/><circle cx="%.1f" cy="436" r="7.5"/>`, 1186+float64(i)*24.83, 1186+float64(i)*24.83)
	}
	for i := range 15 {
		add(`<circle cx="1186" cy="%.1f" r="7.5"/><circle cx="1484" cy="%.1f" r="7.5"/>`, 88+float64(i)*24.86, 88+float64(i)*24.86)
	}
	scene, _ := Stamp(c.Design, c.Print)
	scene = strings.Replace(scene, "<svg ", `<svg x="1210" y="112" width="250" height="300" `, 1)
	add(`</g><g clip-path="url(#stamp)">%s</g>`, scene)

	// The postmark.
	add(`<g transform="rotate(-14 1150 330)" stroke="%s" fill="none" opacity=".86"><circle cx="1150" cy="330" r="106" stroke-width="7"/><circle cx="1150" cy="330" r="74" stroke-width="3"/>`, ink)
	for i := range 4 {
		add(`<path d="M1262 %dq28-18 56 0t56 0t56 0t56 0" stroke-width="6"/>`, 278+i*34)
	}
	add(`<path id="arc" d="M1062 330a88 88 0 0 1 176 0"/></g><g transform="rotate(-14 1150 330)" opacity=".9" font-family="Familjen,sans-serif" fill="%s" text-anchor="middle">`, ink)
	add(`<text font-weight="700" font-size="22" letter-spacing="3"><textPath href="#arc" startOffset="50%%">HUSH POST</textPath></text>`)
	add(`<text x="1150" y="328" font-weight="700" font-size="34">%s</text><text x="1150" y="360" font-size="26">%s</text></g>`, strings.ToUpper(posted.Format("2 Jan")), posted.Format("15:04"))

	// The fingerprint, where the address would be.
	add(`<g fill="%s"><text x="1050" y="548" font-family="Familjen,sans-serif" font-weight="700" font-size="32">Fingerprint</text><g font-family="Mono,monospace" font-size="33">`, ink)
	for i := 0; i < 4 && len(c.Print) == 64; i++ {
		row := c.Print[i*16 : i*16+16]
		add(`<text x="1050" y="%d" textLength="440">%s %s %s %s</text><path d="M1050 %dH1490" stroke="%s" stroke-width="3" opacity=".35"/>`, 608+i*68, row[:4], row[4:8], row[8:12], row[12:], 626+i*68, ink)
	}
	add(`</g><g font-family="Familjen,sans-serif" font-weight="600" font-size="28"><text x="1050" y="900">Locked with AES-256</text><text x="1490" y="900" text-anchor="end">No. %05d</text></g></g></svg>`, c.No)
	return b.String()
}
