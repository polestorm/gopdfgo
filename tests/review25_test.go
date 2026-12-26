package tests

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/polestorm/gopdfgo/htmlpdf"
)

// Błędy znalezione w przeglądzie kodu z 2026-12-25.

// shortTRNS to obraz PNG 1x1 RGB z jednobajtowym blokiem tRNS (norma wymaga sześciu).
func shortTRNS() string { return testPNG(0, []byte{0}) }

// testPNG to obraz PNG 1x1 RGB: z przeplotem (interlace 1, wtedy z pustym IDAT) i z blokiem tRNS.
func testPNG(interlace byte, trns []byte) string {
	var b bytes.Buffer
	chunk := func(name string, data []byte) {
		_ = binary.Write(&b, binary.BigEndian, uint32(len(data)))
		b.WriteString(name)
		b.Write(data)
		_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(name), data...)))
	}
	b.WriteString("\x89PNG\r\n\x1a\n")
	chunk("IHDR", []byte{0, 0, 0, 1, 0, 0, 0, 1, 8, 2, 0, 0, interlace})
	if trns != nil {
		chunk("tRNS", trns)
	}
	if interlace != 0 {
		chunk("IDAT", nil)
	} else {
		chunk("IDAT", []byte{0x78, 0x01, 0x01, 0x04, 0x00, 0xfb, 0xff, 0x00, 0x00, 0x80, 0x00, 0x01, 0x84, 0x00, 0x81})
	}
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
		// znalezione przez FuzzRender: kilka grup stron kończy się na jednej stronie
		"page-groups":      `<div style="page:a">a</div><div style="page:b"><div style="page:c">c<div style="page:d">d</div></div><div style="page:e">e</div></div><div style="page:f">f</div>`,
		"huge-flex":        `<div style="display:flex;height:20000000px"></div>`,
		"grid-padding":     `<style>@page{size:300px 200px}</style><div style="display:grid;padding-top:400px">a</div>`,
		"grid-no-height":   `<style>@page{size:300px 100px;margin:50px}</style><div style="display:grid"><p>a<p>b</div>c`,
		"var-root-missing": `<style>html{color:var(--x);font-size:var(--x)}</style>a`,
		"var-root-inherit": `<style>html{--x:inherit;color:var(--x)}</style>a`,
		"var-root-cycle":   `<style>html{--a:var(--b);--b:var(--a);color:var(--a);width:var(--b)}</style>a`,
		"bolder-root":      `<style>html{font-weight:bolder}</style>a`,
		"flex-table":       `<style>@page{size:200px 60px;margin:0}</style><div style="display:flex"><table style="align-self:start"><tr><td>a</table><p>a<br>b<br>c<br>d<br>e</p></div>`,
		"column-reverse":   `<style>@page{size:300px 200px}</style><div style="display:flex;flex-direction:column-reverse;border:400px solid"><p>a<p style="break-before:page">b<p>c</div>`,
		"clear-resumed":    `<style>@page{size:200px 12px;margin:0}body{margin:0;font:8px/16px a}</style><div style="float:left;min-height:80px"><div style="clear:both"><div style="float:right;width:90px">w18x w19x w20x w21x w22x w23x w24x w25x w26x </div>w27x </div></div>`,
		"blank-page-grid":  `<style>html{display:grid}p{page:a;break-before:right}</style><p>a<p>b<p>c`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := htmlpdf.Render(context.Background(), []byte("<!DOCTYPE html>"+body), htmlpdf.Options{Fonts: testFonts(t)}); err != nil {
				t.Fatal(strings.SplitN(err.Error(), "\n", 2)[0])
			}
		})
	}
}

// gridItems to siatka 40 elementów o podanym order; sorted zapisuje je od razu w kolejności order.
func gridItems(order func(int) int, sorted bool) string {
	var parts [2]strings.Builder
	for i := range 40 {
		o, part := order(i), 0
		if sorted {
			part = o
		}
		fmt.Fprintf(&parts[part], `<div style="order:%d;background:rgb(%d,%d,0)"></div>`, o, i*6, 255-i*6)
	}
	return `<div style="display:grid;grid-template-columns:repeat(5,40px);grid-auto-rows:20px">` + parts[0].String() + parts[1].String() + `</div>`
}

// Krycie rosnące w gradiencie dawało jeden kolor na całym odcinku (wykładnik obcięty do zera).
func TestReviewGradientAlpha(t *testing.T) {
	pdf := string(renderUncompressed(t, `<div style="height:50px;background:linear-gradient(to right,rgba(255,0,0,.25),rgba(0,0,255,.75))"></div>`))
	if strings.Contains(pdf, "/N 0 ") || !strings.Contains(pdf, "/N 0.415") { // log2(1 + 1/3)
		t.Error("zły wykładnik gradientu")
	}
}

func renderUncompressed(t *testing.T, body string) []byte {
	t.Helper()
	result, err := htmlpdf.Render(context.Background(), []byte("<!DOCTYPE html>"+body), htmlpdf.Options{Fonts: testFonts(t), Uncompressed: true})
	if err != nil {
		t.Fatal(err)
	}
	return result.PDF
}

// Obraz, którego nie da się odczytać dopiero przy zapisie, znikał z PDF bez ostrzeżenia w Result.Warnings.
func TestReviewImageWarning(t *testing.T) {
	img := `<img src="data:image/png;base64,` + testPNG(1, nil) + `">` // z przeplotem i pustą treścią
	count := 0
	for _, w := range renderString(t, "<!DOCTYPE html>"+img+`<p style="break-before:page">`+img).Warnings {
		if strings.Contains(w.Message, "failed to process image") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("%d ostrzeżeń zamiast jednego", count)
	}
}

// Nieznana norma jest błędem przed renderowaniem, także gdy sam dokument by go nie dał.
func TestReviewStandardsChecked(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, opts := range []htmlpdf.Options{{Conformance: "PDFA-2b"}, {Accessibility: "UA"}} {
		opts.Fonts = testFonts(t)
		if _, err := htmlpdf.Render(ctx, []byte("<p>a"), opts); err == nil || !strings.Contains(err.Error(), "unknown") {
			t.Errorf("%v", err)
		}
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
	stops := func(s string) string {
		return svg(`<linearGradient id="s">` + s + `</linearGradient><rect width="200" height="90" fill="url(#s)"/>`)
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
		// CSS Grid 1 § 8.5: elementy o równym order zostają w kolejności dokumentu
		{"grid-equal-order", gridItems(func(i int) int { return i % 2 }, false), gridItems(func(i int) int { return i % 2 }, true), 0},
		// SVG 2 § 14.2.4: położenie stopnia nie jest mniejsze od największego poprzedniego; inne dzieci pomijamy
		{"svg-stop-order", stops(`<stop offset="0.5" stop-color="red"/><stop offset="0.3" stop-color="lime"/><stop offset="0.4" stop-color="blue"/><stop offset="1" stop-color="black"/>`),
			stops(`<stop offset="0.5" stop-color="red"/><stop offset="0.5" stop-color="lime"/><stop offset="0.5" stop-color="blue"/><stop offset="1" stop-color="black"/>`), 0},
		{"svg-stop-siblings", stops(`<desc>x</desc><stop offset="0" stop-color="red"/><title>y</title><stop offset="1" stop-color="blue"/>`),
			stops(`<stop offset="0" stop-color="red"/><stop offset="1" stop-color="blue"/>`), 0},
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

// Pudełko absolute zagnieżdżone w dalszym ciągu innego pudełka absolute gubiło początek treści (jego układ
// zaczynał się od miejsca wznowienia rodzica); przy krótszej treści kończyło się to paniką (FuzzRender).
func TestReviewNestedAbsolute(t *testing.T) {
	const page = `<!DOCTYPE html><style>@page{size:300px 300px;margin:0}p{margin:0;width:90px;height:20px;background:green}</style>
	  <div style="position:absolute;top:0"><p style="height:290px"></p><p style="height:100px"></p>`
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("brak pdftoppm")
	}
	dir := t.TempDir()
	test := rasterize(t, renderString(t, page+`<div style="position:absolute"><p style="background:red">a</p><p>b</p><p>c</p></div></div>`).PDF, dir, "test")
	reference := rasterize(t, renderString(t, page+`<p style="background:red">a</p><p>b</p><p>c</p></div>`).PDF, dir, "ref")
	if len(test) != 2 || len(reference) != 2 {
		t.Fatalf("%d i %d stron", len(test), len(reference))
	}
	if n := differentPixels(test[1], reference[1]); n != 0 {
		t.Errorf("%d pikseli różni się od wzorca", n)
	}
}

// Treść z clear za elementem pływającym dłuższym niż dwie strony czeka na stronę, na której ten element się
// kończy. Wcześniej trafiała na stronę pośrednią poza jej krawędź i ginęła, także w zwykłych blokach.
func TestReviewClearAfterLongFloat(t *testing.T) {
	const content = `<div style="float:left;width:50px;height:500px;background:green"></div><p style="clear:both">after</p>`
	for name, body := range map[string]string{
		"block":      `<div><div>` + content + `</div></div>`,
		"own-float":  `<div style="clear:both">` + content + `</div>`,
		"empty":      content + `<div style="clear:both"></div>`,
		"flow-root":  `<div style="display:flow-root">` + content + `</div>`,
		"flex":       `<div style="display:flex"><div>` + content + `</div></div>`,
		"flex-text":  `<div style="display:flex"><div>start` + content + `</div></div>`,
		"column":     `<div style="display:flex;flex-direction:column"><div>` + content + `</div></div>`,
		"grid":       `<div style="display:grid"><div>` + content + `</div></div>`,
		"table":      `<table><tr><td>` + content + `</table>`,
		"table-text": `start<table><tr><td>` + content + `<td>other</table>`,
		"rowspan":    `<table><tr><td rowspan=2>` + content + `<td>b<tr><td>c</table>`,
		"absolute":   `<p>x</p><div style="position:absolute">` + content + `</div>`,
		"float":      `<div style="float:left">` + content + `</div>`,
	} {
		t.Run(name, func(t *testing.T) {
			pdf := renderString(t, `<!DOCTYPE html><style>@page{size:300px 200px;margin:20px}body,p{margin:0}</style>`+body+`<p>end</p>`).PDF
			words := visibleWords(t, pdf, 150)
			if !words["after"] || !words["end"] {
				t.Errorf("widoczne słowa: %v", words)
			}
		})
	}
}

// Siatka dzielona między strony ma górne i dolne dopełnienie oraz obramowanie tylko na początku i na końcu, jak flex i
// blok (box-decoration-break: slice). Wcześniej powtarzała je na każdej stronie, a przy dopełnieniu wyższym od
// strony stron przybywało bez końca.
func TestReviewGridDecorationAcrossPages(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("brak pdftoppm")
	}
	for _, padding := range []int{30, 90, 400} {
		page := func(display string) string {
			return fmt.Sprintf(`<!DOCTYPE html><style>@page{size:300px 200px;margin:20px}body,p{margin:0}p{height:60px}</style>
			  <div style="display:%s;padding:%dpx 0 10px;border:4px solid green;background:yellow"><p>a<p>b<p>c<p>d<p>e</div>end`, display, padding)
		}
		dir := t.TempDir()
		test := rasterize(t, renderString(t, page("grid")).PDF, dir, "test")
		reference := rasterize(t, renderString(t, page("flex;flex-direction:column")).PDF, dir, "ref")
		if len(test) != len(reference) {
			t.Fatalf("dopełnienie %d: %d stron, we flex %d", padding, len(test), len(reference))
		}
		for i := range test {
			if n := differentPixels(test[i], reference[i]); n != 0 {
				t.Errorf("dopełnienie %d, strona %d: %d pikseli różni się od flex", padding, i+1, n)
			}
		}
	}
}

// Elementy wiersza flex wyższego niż strona zachowują na następnych stronach swoje miejsce, żaden nie ginie i żaden
// się nie powtarza. Wcześniej element przesuwany albo zaczęty wracał bez końca (układ się zawieszał), element
// wyrównany do środka albo końca linii ginął, a miejsce po elemencie skończonym znikało i sąsiad przeskakiwał w bok.
func TestReviewFlexRowAcrossPages(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("brak pdftotext")
	}
	const long = `<p>cc<br>dd<br>ee<br>ff<br>gg</p>`
	word := regexp.MustCompile(`xMin="([\d.]+)"[^>]*>(\w+)</word>`)
	for name, body := range map[string]string{
		"start":       `<p style="align-self:start">aa</p>` + long,
		"nested-flex": `<div style="display:flex;align-self:start"><p>aa</p></div>` + long,
		"empty-flex":  long + `<div style="display:flex"></div>`,
		"empty-grid":  `<div style="display:grid;height:500px;width:30px"></div>` + long,
		"grid-center": `<div style="display:grid;align-self:center"><p>aa<p>bb</div>` + long,
		"flex-end":    `<div style="display:flex;align-self:end;column-gap:5px"><p>aa</p><p>bb</p></div>` + long,
		"flex-end2":   `<div style="display:flex;align-self:end"><p>aa</p></div><p style="height:200px">cc</p>`,
		"auto-margin": `<div style="display:grid;margin-top:auto"><p>aa<p>bb</div>` + long,
	} {
		for _, size := range []string{"200px 60px", "200px 40px", "200px 25px", "0"} {
			t.Run(name+"/"+size, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				result, err := htmlpdf.Render(ctx, []byte(`<!DOCTYPE html><style>@page{size:`+size+`;margin:0}body,p{margin:0;font-size:12px}</style><div style="display:flex;column-gap:5px">`+body+`</div>end`),
					htmlpdf.Options{Fonts: testFonts(t)})
				if err != nil {
					t.Fatal(strings.SplitN(err.Error(), "\n", 2)[0])
				}
				if size == "0" {
					return // strona bez powierzchni: liczy się tylko to, że układ się kończy
				}
				file := filepath.Join(t.TempDir(), "a.pdf")
				if err := os.WriteFile(file, result.PDF, 0o600); err != nil {
					t.Fatal(err)
				}
				out, err := exec.Command("pdftotext", "-bbox", file, "-").Output()
				if err != nil {
					t.Fatal(err)
				}
				columns, count := map[string]bool{}, map[string]int{}
				for _, m := range word.FindAllStringSubmatch(string(out), -1) {
					count[m[2]]++
					if m[2] != "aa" && m[2] != "bb" && m[2] != "end" {
						columns[m[1]] = true
					}
				}
				for _, want := range regexp.MustCompile(`\b(aa|bb|cc|dd|ee|ff|gg)\b`).FindAllString(body+" ", -1) {
					if count[want] != 1 {
						t.Errorf("%s: %d razy", want, count[want])
					}
				}
				if count["end"] != 1 || len(columns) != 1 {
					t.Errorf("end: %d razy, położenia kolumny: %v", count["end"], columns)
				}
			})
		}
	}
}

// Jednostki względem elementu głównego użyte na nim samym odnoszą się do jego własnego fontu i wiersza, a w jego
// font-size (rlh także w line-height) do wartości początkowych (CSS Values 4 § 6.1.2). Wcześniej rem brało zawsze
// 16px, a rlh, rex, rch, rcap i ric kończyły układ paniką.
func TestReviewRootUnitsOnRoot(t *testing.T) {
	render := func(css string) []byte {
		return renderString(t, `<!DOCTYPE html><style>`+css+`</style><p>a<p>b`).PDF
	}
	for css, want := range map[string]string{
		`html{font-size:20px;margin:1rem}`:                  `html{font-size:20px;margin:20px}`,
		`html{font-size:2rem}`:                              `html{font-size:32px}`,
		`html{font-size:20px;line-height:1.5rem}`:           `html{font-size:20px;line-height:30px}`,
		`html{font-size:20px;line-height:30px;margin:1rlh}`: `html{font-size:20px;line-height:30px;margin:30px}`,
		`html{font-size:20px;margin:2rex 3rch 4rcap 1ric}`:  `html{font-size:20px;margin:2ex 3ch 4cap 1ic}`,
		`html{line-height:2em;font-size:2rem}`:              `html{line-height:64px;font-size:32px}`,
		`html{line-height:2rlh}`:                            `html{line-height:2lh}`,
		`html{font-size:calc(1rlh + 1rex + 1rch);margin:0}`: `html{font-size:calc(1lh + 1ex + 1ch);margin:0}`,
	} {
		if !bytes.Equal(render(css), render(want)) {
			t.Errorf("%s: inny wynik niż %s", css, want)
		}
	}
}

// Kontener flex w każdym kierunku dzieli się między strony bez paniki, a każdy element jest na nich dokładnie raz.
// Wcześniej row-reverse i column-reverse kończyły renderowanie paniką, a kolumna z górnym dopełnieniem powtarzała ten
// sam fragment na kilku stronach i reszta dokumentu ginęła.
func TestReviewFlexDirectionsAcrossPages(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("brak pdftotext")
	}
	const items = `<p>aa</p><p%s>bb<br>ee<br>ff<br>gg<br>hh</p><i style="position:absolute;right:0">zz</i><p>cc</p><p>dd</p>`
	for _, direction := range []string{"row", "row-reverse", "column", "column-reverse", "column;justify-content:flex-end"} {
		for _, wrap := range []string{"nowrap", "wrap", "wrap-reverse"} {
			for _, item := range []string{"", ` style="break-before:page"`, ` style="width:100%%"`} {
				for _, extra := range []string{"", "padding-top:40px"} {
					style := "flex-direction:" + direction + ";flex-wrap:" + wrap + ";" + extra
					t.Run(style+item, func(t *testing.T) {
						body := `<!DOCTYPE html><style>@page{size:200px 60px;margin:0}body,p{margin:0;font-size:12px}</style><div style="display:flex;column-gap:5px;` +
							style + `">` + fmt.Sprintf(items, strings.ReplaceAll(item, "%%", "%")) + `</div>end`
						file := filepath.Join(t.TempDir(), "a.pdf")
						if err := os.WriteFile(file, renderString(t, body).PDF, 0o600); err != nil {
							t.Fatal(err)
						}
						out, err := exec.Command("pdftotext", "-raw", file, "-").Output()
						if err != nil {
							t.Fatal(err)
						}
						for _, word := range []string{"aa", "bb", "cc", "dd", "ee", "ff", "gg", "hh", "zz", "end"} {
							if n := strings.Count(string(out), word); n != 1 {
								t.Errorf("%s: %d razy", word, n)
							}
						}
					})
				}
			}
		}
	}
}

// var() w funkcjach, nawiasach, wartościach zastępczych i skrótach daje to samo co wartości wpisane wprost
// (CSS Variables 1 § 3). Wcześniej m.in. drugie użycie zmiennej w jednej funkcji unieważniało deklarację.
func TestReviewVariables(t *testing.T) {
	const style = `<!DOCTYPE html><style>:root{--a:50px;--b:calc(var(--a) + var(--a));--n:90;--c:red;--m:var(--a) var(--a);--two:2}
	  div{background:green;height:20px;width:20px}`
	for name, css := range map[string][2]string{
		"twice":          {`width:calc(var(--a) + var(--a))`, `width:calc(50px + 50px)`},
		"nested":         {`width:calc(var(--a) + min(20px, 30px))`, `width:70px`},
		"parentheses":    {`width:calc((var(--a) + 10px) * 2)`, `width:120px`},
		"chain":          {`width:calc(var(--b) + var(--a))`, `width:150px`},
		"color":          {`background:rgb(var(--n), var(--n), 0)`, `background:rgb(90, 90, 0)`},
		"gradient":       {`background:linear-gradient(var(--c), rgb(1,2,3))`, `background:linear-gradient(red, rgb(1,2,3))`},
		"fallback":       {`width:var(--zz, calc(var(--a) + min(20px,30px)))`, `width:70px`},
		"fallback-comma": {`font-family:var(--zz, Nope, monospace)`, `font-family:Nope, monospace`},
		"list":           {`margin:var(--m)`, `margin:50px 50px`},
		"shorthand":      {`border:var(--a) solid var(--c)`, `border:50px solid red`},
		"grid":           {`display:grid;grid-template-columns:repeat(var(--two), minmax(0, 1fr))`, `display:grid;grid-template-columns:repeat(2, minmax(0, 1fr))`},
		"declared-above": {`--a:10px;width:var(--b)`, `width:100px`},
		"inherit":        {`--a:inherit;width:var(--a)`, `width:50px`},
		"initial":        {`--a:initial;width:var(--a, 30px)`, `width:30px`},
		"cycle":          {`--p:var(--q);--q:var(--p);width:var(--p, 40px)`, `width:40px`},
	} {
		t.Run(name, func(t *testing.T) {
			body := "}</style><div>a<i>b</i></div>"
			got, want := renderString(t, style+"div{"+css[0]+body).PDF, renderString(t, style+"div{"+css[1]+body).PDF
			if !bytes.Equal(got, want) {
				t.Errorf("%s daje inny PDF niż %s", css[0], css[1])
			}
		})
	}

	// zmienne podwajające się nawzajem: 2^60 tokenów, deklaracja jest nieważna
	bomb := "--v0:1px;"
	for i := range 60 {
		bomb += fmt.Sprintf("--v%d:f(var(--v%d)) var(--v%d);", i+1, i, i)
	}
	start := time.Now()
	renderString(t, "<style>html{"+bomb+"width:var(--v60)}</style>a")
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("podwajanie zmiennych: %v", d)
	}
}

// Tabela, której wiersze mieszczą się na stronie, a podana wysokość na żadnej, sięga najwyżej do końca strony. Wcześniej
// rozciągnięte wiersze wychodziły poza stronę i ich treść ginęła bez ostrzeżenia.
func TestReviewTableTallerThanPage(t *testing.T) {
	const rows = `<tr><td>one</td></tr><tr><td>two</td></tr><tr><td>three</td></tr>`
	for name, body := range map[string]string{
		"height":     `<table style="height:500px">` + rows + `</table>`,
		"min-height": `<table style="min-height:500px">` + rows + `</table>`,
		"offset":     `<div style="height:60px"></div><table style="height:500px">` + rows + `</table>`,
		"padded":     `<table style="height:200px;border:5px solid;padding:10px">` + rows + `</table>`,
		"bottom":     `<table style="height:500px"><tr><td style="vertical-align:bottom">one two three</td></tr></table>`,
		"flex":       `<div style="display:flex"><table style="height:500px">` + rows + `</table></div>`,
		"grid":       `<div style="display:grid"><table style="height:500px">` + rows + `</table></div>`,
		"cell":       `<table><tr><td><table style="height:500px">` + rows + `</table></td></tr></table>`,
		"columns":    `<div style="columns:2"><table style="height:500px">` + rows + `</table></div>`,
		"float":      `<table style="float:left;height:500px">` + rows + `</table><p style="clear:both"></p>`,
		"absolute":   `<table style="position:absolute;height:500px">` + rows + `</table>`,
	} {
		t.Run(name, func(t *testing.T) {
			pdf := renderString(t, `<!DOCTYPE html><style>@page{size:300px 200px;margin:20px}body,p{margin:0}</style>`+body+`<p>end</p>`).PDF
			words := visibleWords(t, pdf, 150)
			for _, word := range []string{"one", "two", "three", "end"} {
				if !words[word] {
					t.Errorf("brak słowa %q, widoczne: %v", word, words)
				}
			}
		})
	}
}

// Treść, która nie mieści się na stronie obok ani pod elementem pływającym z poprzedniej strony, przechodzi na następną.
// Wcześniej jej pierwszy wiersz był rysowany pod dolną krawędzią strony i ginął.
func TestReviewContentAfterPushedFloat(t *testing.T) {
	const page = `<!DOCTYPE html><style>@page{size:300px 200px;margin:0}body,p{margin:0;font:12px/20px sans-serif}</style>`
	const float = `<div style="height:100px"></div><div style="float:left;width:100%;height:190px"></div>`
	const long = `<div style="float:left;width:100%;height:590px"></div>`
	const lines = `<p>one</p><p>two</p><p>three</p>`
	for name, body := range map[string]string{
		"block":        float + lines,
		"clear":        float + `<div style="clear:both">` + lines + `</div>`,
		"lines":        float + `<p style="clear:both">one<br>two<br>three</p>`,
		"table":        float + `<table style="clear:both"><tr><td>one</td></tr><tr><td>two</td></tr><tr><td>three</td></tr></table>`,
		"flex":         float + `<div style="display:flex;flex-direction:column">` + lines + `</div>`,
		"grid":         float + `<div style="display:grid">` + lines + `</div>`,
		"list":         float + `<ul><li>one<li>two<li>three</ul>`,
		"nested":       `<div><div>` + float + `<div style="break-inside:avoid">` + lines + `</div></div></div>`,
		"long":         long + lines,
		"long-nested":  `<div><div>` + long + `<div style="clear:both;break-inside:avoid">` + lines + `</div></div></div>`,
		"long-inside":  `<div style="clear:both">` + long + lines + `</div>`,
		"long-in-list": `<ul style="clear:both"><li>` + long + lines + `</ul>`,
		"long-in-cell": `<table style="width:100%"><tr><td>` + long + lines + `</table>`,
	} {
		t.Run(name, func(t *testing.T) {
			pdf := renderString(t, page+body+`<p>end</p>`).PDF
			words := visibleWords(t, pdf, 150)
			for _, word := range []string{"one", "two", "three", "end"} {
				if !words[word] {
					t.Errorf("brak słowa %q, widoczne: %v", word, words)
				}
				if n := strings.Count(strings.Join(pdfPageTexts(t, pdf), " "), word); n > 1 {
					t.Errorf("słowo %q występuje %d razy", word, n)
				}
			}
		})
	}
}

// Odwołania w kółko w SVG przepełniały stos, a tego nie łapie recover: ginął cały proces. Takie odwołanie nie ma
// skutku, a reszta rysunku zostaje: dokument jest taki sam jak bez niego (SVG 2 § 14.2.2 i § 14.3.2: wzorem
// gradientu jest gradient, a wzorca wzorzec).
func TestReviewCircularReferences(t *testing.T) {
	for name, c := range map[string]struct{ circular, plain string }{
		"pattern-svg-root": {
			`<svg id="m"><defs><pattern id="e" href="#m"/></defs><rect width="50" height="50" fill="url(#e) red"/></svg>`,
			`<svg id="m"><defs><pattern id="e"/></defs><rect width="50" height="50" fill="url(#e) red"/></svg>`,
		},
		"pattern-in-its-template": {
			`<svg><pattern id="o" width="1" height="1"><g><pattern id="e" href="#o"/><rect width="9" height="9" fill="red"/></g></pattern><rect width="50" height="50" fill="url(#e)"/></svg>`,
			`<svg><pattern id="e" width="1" height="1"><g><rect width="9" height="9" fill="red"/></g></pattern><rect width="50" height="50" fill="url(#e)"/></svg>`,
		},
		"gradient-in-its-template": {
			`<svg><linearGradient id="o"><stop stop-color="red"><linearGradient id="e" href="#o"/></stop><stop offset="1" stop-color="blue"/></linearGradient><rect width="50" height="50" fill="url(#e)"/></svg>`,
			`<svg><linearGradient id="e"><stop stop-color="red"/><stop offset="1" stop-color="blue"/></linearGradient><rect width="50" height="50" fill="url(#e)"/></svg>`,
		},
		"mask": {
			`<svg><mask id="k"><rect width="9" height="9" fill="white" mask="url(#k)"/></mask><rect width="50" height="50" mask="url(#k)"/></svg>`,
			`<svg><mask id="k"><rect width="9" height="9" fill="white"/></mask><rect width="50" height="50" mask="url(#k)"/></svg>`,
		},
		"clip-path": {
			`<svg><clipPath id="k"><rect width="9" height="9" clip-path="url(#k)"/></clipPath><rect width="50" height="50" clip-path="url(#k)"/></svg>`,
			`<svg><clipPath id="k"><rect width="9" height="9"/></clipPath><rect width="50" height="50" clip-path="url(#k)"/></svg>`,
		},
		"two-clip-paths": {
			`<svg><clipPath id="k"><rect width="9" height="9" clip-path="url(#l)"/></clipPath><clipPath id="l"><rect width="5" height="5" clip-path="url(#k)"/></clipPath><rect width="50" height="50" clip-path="url(#k)"/></svg>`,
			`<svg><clipPath id="k"><rect width="9" height="9" clip-path="url(#l)"/></clipPath><clipPath id="l"><rect width="5" height="5"/></clipPath><rect width="50" height="50" clip-path="url(#k)"/></svg>`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			if !bytes.Equal(renderUncompressed(t, c.circular+"<p>a"), renderUncompressed(t, c.plain+"<p>a")) {
				t.Error("odwołanie w kółko zmienia rysunek")
			}
		})
	}
	// znacznik zostawia pustą grupę stanu graficznego, więc bajty się różnią; liczy się, że powstaje PDF
	renderUncompressed(t, `<svg><marker id="k" markerWidth="5" markerHeight="5"><path d="M0 0L5 5" marker-start="url(#k)"/></marker><path d="M0 0L50 50" marker-start="url(#k)"/></svg>`)
	// wzorce dziedziczące po sobie dawały drzewo rosnące wykładniczo (tu 2^24 kopii)
	chain := `<pattern id="p0"><rect/></pattern>`
	for i := 1; i <= 24; i++ {
		chain += fmt.Sprintf(`<pattern id="p%d"><pattern id="a%d" href="#p%d"/><pattern id="b%d" href="#p%d"/></pattern>`, i, i, i-1, i, i-1)
	}
	renderUncompressed(t, "<svg>"+chain+"</svg>")
}

// Element pływający, który po próbnym układzie przechodził na następną stronę, zostawiał zgłoszone dalsze ciągi
// elementów w nim zagnieżdżonych: ich tekst był drukowany kilka razy albo ginął, a dokument mógł układać się przez
// setki pustych stron. Fragmenty dokumentu z FuzzRender i z sondowania podziału.
func TestReviewNestedFloatsAcrossPages(t *testing.T) {
	arimo, err := os.ReadFile("../testdata/fonts/arimo/Arimo-Regular.ttf") // miejsca łamania zależą od czcionki
	if err != nil {
		t.Fatal(err)
	}
	const f = `<div style="float:left;width:50px;height:80px"></div>`
	for name, c := range map[string]struct{ size, body string }{
		"block":       {"200px 160px;margin:75px", `<div style="display:flow-root"><divv><div></div>` + f + `<div style="float:left;width:50px;height:80px">` + f + f + ` w1x</div> w2x</divv></div>`},
		"in-line":     {"200px 40px", `w10x <div style="min-height:50px"></div><div style="float:left">w12x <div style="float:right;width:50px">w13x w14x w15x </div></div>`},
		"after-float": {"200px 100px", `<div style="float:right">w10x </div><div style="float:left">w56x w57x w58x w59x w60x w61x w63x <span style="float:left;width:50px">w64x w66x w67x w68x w69x w70x w71x w72x w73x w74x w75x w76x w77x </span></div>`},
		"first-line":  {"300px 200px", `<div style="height:186px"></div><div style="float:left;width:60px;padding:4px;border:1px solid;line-height:14px">w10x w11x w12x</div><p>w14x w15x</p>`},
		"first-line-in-paragraph": {"200px 40px",
			`<div style="width:50px">w13x w14x w15x <span style="float:left">w17x w18x w19x </span></div>`},
	} {
		t.Run(name, func(t *testing.T) {
			start := time.Now()
			result, err := htmlpdf.Render(context.Background(), []byte(`<style>@page{margin:0;size:`+c.size+`}body{margin:0;font:8px/16px Arimo}p{margin:0}</style>`+c.body),
				htmlpdf.Options{Fonts: []htmlpdf.Font{{Name: "Arimo-Regular.ttf", Data: arimo}}})
			if err != nil {
				t.Fatal(strings.SplitN(err.Error(), "\n", 2)[0])
			}
			pdf := result.PDF
			if d := time.Since(start); d > 2*time.Second {
				t.Errorf("renderowanie trwało %v", d)
			}
			text := strings.Join(pdfPageTexts(t, pdf), " ")
			for _, word := range regexp.MustCompile(`w\d+x`).FindAllString(c.body, -1) {
				if n := strings.Count(text, word); n != 1 {
					t.Errorf("słowo %s występuje %d razy: %q", word, n, text)
				}
			}
		})
	}
}
