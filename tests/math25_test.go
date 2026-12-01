package tests

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/polestorm/gomathgo/fonts/stixtwo"
	"github.com/polestorm/gomathgo/mathsvg"
	"github.com/polestorm/gopdfgo/htmlpdf"
)

// Wzory MathML (ADR 0057): htmlpdf.Options.Math dostaje każdy element <math> i zwraca SVG, które zastępuje
// treść elementu. Wzór w wierszu stoi na linii bazowej i nie powiększa odstępu wierszy bardziej niż samo
// SVG w wierszu; wzór wystawiony jest wyśrodkowanym blokiem o wysokości wzoru.

// fixedFormula: SVG o stałym rozmiarze z przesunięciem linii bazowej, jak wynik mathsvg.
const fixedFormula = `<svg xmlns="http://www.w3.org/2000/svg" width="3em" height="1.5em" viewBox="0 0 30 15" fill="currentColor" style="vertical-align:-0.5em"><rect width="30" height="15"/><rect x="5" y="9" width="20" height="2" fill="#fff"/></svg>`

func renderMath(t *testing.T, html string, fn htmlpdf.MathFunc) htmlpdf.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	result, err := htmlpdf.Render(ctx, []byte(html), htmlpdf.Options{Fonts: testFonts(t), Math: fn})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func fixedMath(calls *[]htmlpdf.Math) htmlpdf.MathFunc {
	return func(m htmlpdf.Math) ([]byte, error) {
		if calls != nil {
			*calls = append(*calls, m)
		}
		return []byte(fixedFormula), nil
	}
}

// Wzór złożony funkcją rysuje się tak jak to samo SVG wstawione w HTML: w wierszu bezpośrednio, wystawiony
// jako blok wyśrodkowany. Także przy line-height 1 (atrapa wysokości wiersza elementu math nie powiększa
// wiersza), w kolorze i w innym rozmiarze pisma.
func TestMathReplacedLikeInlineSVG(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("brak pdftoppm")
	}
	const head = `<!DOCTYPE html><style>body{font-family:'Noto Sans';margin:10px;width:300px}p{margin:0 0 8px}</style>`
	const math = `<math xmlns="http://www.w3.org/1998/Math/MathML"><mi>x</mi></math>`
	const block = `<math display="block"><mi>x</mi></math>`
	inline := strings.ReplaceAll(fixedFormula, `style="`, `style="display:inline;`)
	centred := strings.ReplaceAll(fixedFormula, `style="vertical-align:-0.5em"`, `style="display:block;margin:0 auto"`)
	cases := []struct{ name, test, reference string }{
		{"inline", `<p>Text MATH text,</p>`, `<p>Text SVG text,</p>`},
		{"tight", `<p style="line-height:1">Text MATH text and a long line that wraps around to the next line here.</p>`,
			`<p style="line-height:1">Text SVG text and a long line that wraps around to the next line here.</p>`},
		{"colour-size", `<p style="color:#1f4fbf;font-size:24px">A <span style="color:green">MATH</span> b</p>`,
			`<p style="color:#1f4fbf;font-size:24px">A <span style="color:green">SVG</span> b</p>`},
		{"display", `<p>Before BLOCK after</p>`, `<p>Before<span style="display:block">CENTRED</span>after</p>`},
		{"display-indent", `<div style="text-indent:40px;font-size:20px">BLOCK</div>`, `<div style="font-size:20px">CENTRED</div>`},
	}
	dir := t.TempDir()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			test := strings.NewReplacer("MATH", math, "BLOCK", block).Replace(c.test)
			reference := strings.NewReplacer("SVG", inline, "CENTRED", centred).Replace(c.reference)
			got := rasterize(t, renderMath(t, head+test, fixedMath(nil)).PDF, dir, c.name+"-t")
			want := rasterize(t, renderString(t, head+reference).PDF, dir, c.name+"-r")
			if len(got) != 1 || len(want) != 1 || !bytes.Equal(got[0], want[0]) {
				t.Errorf("%s: raster różni się od wzorca", c.name)
			}
		})
	}
}

// Funkcja dostaje element w XML z rozwiniętymi encjami, z display i bez wzorów zagnieżdżonych osobno.
func TestMathFunctionInput(t *testing.T) {
	var calls []htmlpdf.Math
	html := `<!DOCTYPE html><p><math display="BLOCK"><mi>x</mi><mo>&lt;</mo><mtext>it's &amp; &quot;q&quot;&nbsp;</mtext><mspace width="1em"/></math>
<math><semantics><mi>y</mi><annotation encoding="application/x-tex">y</annotation></semantics></math></p>`
	result := renderMath(t, html, fixedMath(&calls))
	if len(result.Warnings) != 0 {
		t.Errorf("ostrzeżenia: %v", result.Warnings)
	}
	if len(calls) != 2 {
		t.Fatalf("wywołań %d, oczekiwane 2", len(calls))
	}
	want := `<math display="BLOCK"><mi>x</mi><mo>&lt;</mo><mtext>it&#39;s &amp; &#34;q&#34;` + "\u00a0" + `</mtext><mspace width="1em"></mspace></math>`
	if string(calls[0].MathML) != want || !calls[0].Display {
		t.Errorf("pierwszy wzór: %q display=%v", calls[0].MathML, calls[0].Display)
	}
	if calls[1].Display || !strings.Contains(string(calls[1].MathML), `<annotation encoding="application/x-tex">y</annotation>`) {
		t.Errorf("drugi wzór: %q display=%v", calls[1].MathML, calls[1].Display)
	}
}

// Wzór odrzucony przez funkcję albo z wynikiem, który nie jest jednym <svg>, zostaje tekstem jak bez
// funkcji, z ostrzeżeniem z numerem i tekstem wzoru.
func TestMathFallback(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("brak pdftotext")
	}
	html := `<!DOCTYPE html><body style="font-family:'Noto Sans'"><p>One <math><mi>a</mi></math> two <math><mi>b</mi><mo>+</mo><mi>c</mi></math> end</p>`
	plain := renderMath(t, html, nil)
	for _, c := range []struct {
		name   string
		fn     htmlpdf.MathFunc
		reason string
	}{
		{"error", func(htmlpdf.Math) ([]byte, error) { return nil, errors.New("menclose is not supported") }, "menclose is not supported"},
		{"not-svg", func(htmlpdf.Math) ([]byte, error) { return []byte(`<b>x</b>`), nil }, "single <svg>"},
		{"two-svg", func(htmlpdf.Math) ([]byte, error) { return []byte(fixedFormula + fixedFormula), nil }, "single <svg>"},
	} {
		result := renderMath(t, html, c.fn)
		if !bytes.Equal(extractText(t, result.PDF), extractText(t, plain.PDF)) {
			t.Errorf("%s: tekst %q, bez funkcji %q", c.name, extractText(t, result.PDF), extractText(t, plain.PDF))
		}
		if len(result.Warnings) != 2 || !strings.Contains(result.Warnings[1].Message, `MathML formula 2 ("b + c") shown as text`) ||
			!strings.Contains(result.Warnings[1].Message, c.reason) {
			t.Errorf("%s: ostrzeżenia %v", c.name, result.Warnings)
		}
	}
	if text := string(extractText(t, renderMath(t, html, fixedMath(nil)).PDF)); strings.Contains(text, "a") && strings.Contains(text, "c") && !strings.Contains(text, "One") {
		t.Errorf("tekst po złożeniu: %q", text)
	}
}

// PDF/UA: wzór to Formula z tekstem alternatywnym (ISO 14289-1 § 7.7): aria-label, alttext albo tekst wzoru
// bez adnotacji; SVG wzoru nie jest osobnym Figure i nie daje ostrzeżenia o obrazie bez alt.
func TestMathTagged(t *testing.T) {
	html := taggedPage + `<h1>Wzory</h1><p>Okrag <math><msup><mi>x</mi><mn>2</mn></msup><mo>=</mo><mn>1</mn></math>,
<math alttext="a over b"><mfrac><mi>a</mi><mi>b</mi></mfrac></math> i
<math><semantics><mi>y</mi><annotation encoding="application/x-tex">y</annotation></semantics></math>.</p></body></html>`
	for _, c := range []struct {
		name string
		fn   htmlpdf.MathFunc
	}{{"svg", fixedMath(nil)}, {"text", nil}} {
		result := renderUA(t, html, func(o *htmlpdf.Options) { o.Math = c.fn })
		// sekwencje treści (#) pomijamy: pudełka zastępowane rysują się po tekście wiersza
		got := strings.NewReplacer("#", "", " ", "").Replace(structureDump(t, result.PDF))
		if !regexp.MustCompile(`^Document\(H1(\(\))?P\(\(?\)?Formula\{x2=1\}\(\)Formula\{aoverb\}\(\)Formula\{y\}\(\)\)\)$`).MatchString(got) {
			t.Errorf("%s: drzewo struktury %s", c.name, structureDump(t, result.PDF))
		}
		for _, w := range result.Warnings {
			if strings.Contains(w.Message, "Tagged PDF") {
				t.Errorf("%s: nieoczekiwane ostrzeżenie: %s", c.name, w.Message)
			}
		}
	}
}

// Strona testowa z prawdziwymi wzorami z gomathgo: wszystkie się składają, tekstu wzorów nie ma w PDF,
// a PDF/UA-1 z PDF/A-2a przechodzi przez veraPDF, gdy jest. Porównanie z Chrome: ADR 0057.
func TestMathPageWithGomathgo(t *testing.T) {
	font, err := mathsvg.ParseFont(stixtwo.Data())
	if err != nil {
		t.Fatal(err)
	}
	gomathgo := func(m htmlpdf.Math) ([]byte, error) {
		img, err := mathsvg.FromMathML(m.MathML, font)
		if err != nil {
			return nil, err
		}
		if img.Display != m.Display {
			t.Errorf("Display %v, gomathgo %v: %s", m.Display, img.Display, m.MathML)
		}
		return img.SVG, nil
	}
	page, err := os.ReadFile("../testdata/math/formulas.html")
	if err != nil {
		t.Fatal(err)
	}
	opts := htmlpdf.Options{Fonts: testFonts(t), Math: gomathgo, BaseURL: "file:///testdata/math/formulas.html",
		Resolver: func(url string) (htmlpdf.Resource, error) {
			data, err := os.ReadFile(filepath.Join("..", strings.TrimPrefix(url, "file:///")))
			return htmlpdf.Resource{Data: data}, err
		}}
	// bez tagów, PDF/UA-1 z PDF/A-2a (bez plików powiązanych) i z PDF/A-3a (z MathML wzorów jako /AF, ADR 0059)
	for _, conformance := range []htmlpdf.Conformance{"", htmlpdf.PDFA2a, htmlpdf.PDFA3a} {
		ua := conformance != ""
		if ua {
			opts.Accessibility, opts.Conformance = htmlpdf.PDFUA1, conformance
		}
		result, err := htmlpdf.Render(context.Background(), page, opts)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range result.Warnings {
			t.Errorf("ostrzeżenie: %s", w.Message)
		}
		if !ua {
			if _, err := exec.LookPath("pdftotext"); err == nil {
				text := string(extractText(t, result.PDF))
				// wzory są w tekście zapisem liniowym (/ActualText, ADR 0059), nie znakami elementów MathML
				for _, want := range []string{"the circle x^2+y^2=r^2, the index α_i and the fraction (a+b)/c stand on the baseline",
					"E=mc^2", "∑_(k=1)^n k=(n(n+1))/2", "(■(a&b@c&d))^(−1)=1/(ad−bc)(■(d&−b@−c&a))"} {
					if !strings.Contains(text, want) {
						t.Errorf("w tekście strony brak %q:\n%s", want, text)
					}
				}
				if strings.Contains(text, "mc2") {
					t.Errorf("tekst elementów MathML w tekście strony: %q", text)
				}
			}
			continue
		}
		verapdf, err := exec.LookPath("verapdf")
		if err != nil {
			continue
		}
		file := filepath.Join(t.TempDir(), "formulas.pdf")
		if err := os.WriteFile(file, result.PDF, 0o644); err != nil {
			t.Fatal(err)
		}
		profiles := []string{"ua1", "2a"} // z niewidoczną warstwą tekstu wzorów (ADR 0059)
		if conformance == htmlpdf.PDFA3a {
			profiles = []string{"ua1", "3a"}
		}
		for _, profile := range profiles {
			report, _ := exec.Command(verapdf, "-f", profile, "--format", "text", file).CombinedOutput()
			if !strings.HasPrefix(string(report), "PASS ") {
				t.Errorf("veraPDF odrzuca stronę ze wzorami w profilu %s:\n%s", profile, report)
			}
		}
	}
}
