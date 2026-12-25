package tests

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"os/exec"
	"strings"
	"testing"

	"github.com/polestorm/gopdfgo/htmlpdf"
)

// Błędy znalezione w przeglądzie kodu z 2026-12-25.

// shortTRNS to obraz PNG 1x1 RGB z jednobajtowym blokiem tRNS (norma wymaga sześciu).
func shortTRNS() string {
	var b bytes.Buffer
	chunk := func(name string, data []byte) {
		_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(name)
		b.Write(data)
		_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(name), data...)))
	}
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk("IHDR", []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, 0})
	chunk("tRNS", []byte{0})
	chunk("IDAT", []byte{0x78, 0x01, 0x01, 0x04, 0x00, 0xfb, 0xff, 0x00, 0x00, 0x80, 0x00, 0x01, 0x84, 0x00, 0x81})
	chunk("IEND", nil)
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// Te dokumenty kończyły renderowanie paniką (ErrEngine), więc nie powstawał żaden PDF.
func TestReviewNoPanic(t *testing.T) {
	for name, body := range map[string]string{
		"font-slash":          `<p style="font: 12px/">a</p>`,
		"leader-below-1px":    `<style>p::after{content:leader('.') 'x';font-size:1px}</style><p>a</p>`,
		"leader-tiny":         `<style>p::after{content:leader('.') 'x';font-size:0.0001px}</style><p>a</p>`,
		"aspect-ratio-empty":  `<svg width="9" height="9" viewBox="0 0 1 1" preserveAspectRatio=""></svg>`,
		"aspect-ratio-broken": `<svg width="9" height="9" viewBox="0 0 1 1" preserveAspectRatio="xMid"></svg>`,
		"short-trns":          `<img src="data:image/png;base64,` + shortTRNS() + `">`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := htmlpdf.Render(context.Background(), []byte("<!DOCTYPE html>"+body), htmlpdf.Options{Fonts: testFonts(t)}); err != nil {
				t.Fatal(strings.SplitN(err.Error(), "\n", 2)[0])
			}
		})
	}
}

func TestReviewRendering(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("brak pdftoppm")
	}
	const gradient = `<defs><linearGradient id="g"><stop offset="0" stop-color="red"/><stop offset="1" stop-color="blue"/></linearGradient>
	  <linearGradient id="h"><stop offset="0" stop-color="red" stop-opacity="0.2"/><stop offset="1" stop-color="blue" stop-opacity="0.2"/></linearGradient></defs>`
	svg := func(s string) string { return `<svg width="200" height="200" viewBox="0 0 200 200">` + s + `</svg>` }
	counter := func(value, symbol string) string {
		return `<style>@counter-style cyc{system:cyclic;symbols:A B C;suffix:""} p{counter-reset:c ` + value + `} p::before{content:` + symbol + `}</style><p>x</p>`
	}
	cases := []struct {
		name, test, reference string
		limit                 int
	}{
		// CSS Counter Styles 3 § 3.1.1
		{"cyclic-zero", counter("0", "counter(c,cyc)"), counter("0", "'C'"), 0},
		{"cyclic-negative", counter("-4", "counter(c,cyc)"), counter("-4", "'B'"), 0},
		// CSS Nesting 1: kolejność w dokumencie
		{"nesting-after", `<style>div{height:50px;background:red;& {background:green}}</style><div></div>`,
			`<style>div{height:50px;background:green}</style><div></div>`, 0},
		{"nesting-before", `<style>div{height:50px;& {background:red} background:green}</style><div></div>`,
			`<style>div{height:50px;background:green}</style><div></div>`, 0},
		// CSS Images 3 § 3.4.3: stopnie bez położenia są rozłożone równo
		{"gradient-missing-stops", `<div style="height:50px;background:linear-gradient(to right,red,blue 20%,lime,black,yellow 80%)"></div>`,
			`<div style="height:50px;background:linear-gradient(to right,red,blue 20%,lime 40%,black 60%,yellow 80%)"></div>`, 0},
		// SVG 2 § 13.4: krycie działa na serwer farby
		{"gradient-stroke-opacity", svg(gradient + `<rect x="20" y="20" width="150" height="90" fill="none" stroke="url(#g)" stroke-width="20" stroke-opacity="0.2"/>`),
			svg(gradient + `<rect x="20" y="20" width="150" height="90" fill="none" stroke="url(#h)" stroke-width="20"/>`), 0},
		// obrys gradientem w obróconym układzie: gradient obraca się razem z kształtem
		{"gradient-stroke-rotated", svg(gradient + `<g transform="translate(200 0) rotate(90)"><rect x="20" y="20" width="150" height="90" fill="none" stroke="url(#g)" stroke-width="20"/></g>`),
			svg(`<defs><linearGradient id="v" x2="0" y2="1"><stop offset="0" stop-color="red"/><stop offset="1" stop-color="blue"/></linearGradient></defs><rect x="90" y="20" width="90" height="150" fill="none" stroke="url(#v)" stroke-width="20"/>`), 3000},
		// CSS Masking 1 § 6.1: ramka ścieżki, a nie jej (nieobecne) atrybuty
		{"clip-bbox-path", svg(`<clipPath id="c" clipPathUnits="objectBoundingBox"><rect width="0.5" height="1"/></clipPath><path d="M20 20H180V100H20Z" fill="green" clip-path="url(#c)"/>`),
			svg(`<rect x="20" y="20" width="80" height="80" fill="green"/>`), 250},
		// SVG 2 § 9.3.9: E i znak plus w wykładniku
		{"path-exponent", svg(`<path d="M1E1,10L1.5e+2,10L150,100L10,100Z" fill="green"/>`), svg(`<path d="M10,10L150,10L150,100L10,100Z" fill="green"/>`), 0},
		// obsługa błędów SVG 2: błędny atrybut jest pomijany (dziedziczy się wartość rodzica), błędna
		// ścieżka jest rysowana do błędu
		{"invalid-attribute", svg(`<g stroke="blue" stroke-width="9"><rect x="20" y="20" width="90" height="90" stroke-width="zzz" opacity="q" transform="foo(1)" fill="green"/></g>`),
			svg(`<rect x="20" y="20" width="90" height="90" stroke="blue" stroke-width="9" fill="green"/>`), 0},
		{"invalid-path", svg(`<path d="M10,10H90V90H10L5" fill="green"/>`), svg(`<path d="M10,10H90V90H10" fill="green"/>`), 0},
	}
	dir := t.TempDir()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			test := rasterize(t, renderString(t, "<!DOCTYPE html>"+c.test).PDF, dir, c.name+"-test")
			reference := rasterize(t, renderString(t, "<!DOCTYPE html>"+c.reference).PDF, dir, c.name+"-ref")
			if len(test) != 1 || len(reference) != 1 {
				t.Fatalf("%d i %d stron", len(test), len(reference))
			}
			// limit: wygładzenie krawędzi i zaokrąglenie barw gradientu
			if n := differentPixels(test[0], reference[0]); n < 0 || n > c.limit {
				t.Errorf("%d pikseli różni się od wzorca", n)
			}
		})
	}
}

// Wynik calc() spoza zakresu jest przycinany do zera, a nie odrzucany (CSS Values 4 § 10.12).
func TestReviewNegativeCalc(t *testing.T) {
	for _, c := range [][2]string{
		{"padding: 20px; padding: calc(-5px)", "padding: 0px"},
		{"padding: 20px; padding: calc(1% - 50px)", "padding: 0px"},
		{"width: calc(10% - 900px)", "width: 0px"},
		{"margin-left: calc(-5px)", "margin-left: -5px"},
	} {
		got := renderString(t, string(calcDocument(c[0]))).PDF
		if !bytes.Equal(got, renderString(t, string(calcDocument(c[1]))).PDF) {
			t.Errorf("%q daje inny wynik niż %q", c[0], c[1])
		}
	}
}

func TestReviewInvalidDeclarations(t *testing.T) {
	for _, declaration := range []string{
		"max-lines: -3", "max-lines: 0", "border-image-slice: fill", "text-shadow: 1px 1px 1px 0 red",
		`font-feature-settings: "liga" foo`, `font-feature-settings: "liga" -2`, `font-feature-settings: "liga" 1.5`,
	} {
		found := false
		for _, w := range renderString(t, string(calcDocument(declaration))).Warnings {
			found = found || strings.Contains(w.Message, strings.SplitN(declaration, ":", 2)[0])
		}
		if !found {
			t.Errorf("%q przyjęte bez ostrzeżenia", declaration)
		}
	}
	for _, declaration := range []string{`font-feature-settings: "liga" OFF, "kern" 2`, "border-image-slice: 3 fill", "text-shadow: 1px 1px 1px red", "max-lines: 2"} {
		for _, w := range renderString(t, string(calcDocument(declaration))).Warnings {
			t.Errorf("%q: %s", declaration, w.Message)
		}
	}
}
