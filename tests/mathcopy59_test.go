package tests

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/polestorm/gopdfgo/htmlpdf"
)

// Wzór do kopiowania i wyszukiwania (ADR 0059): złożony wzór leży w treści oznaczonej /Span z /ActualText
// równym zapisowi liniowemu UnicodeMath, a pod rysunkiem stoją niewidoczne znaki (tryb 3) z tym samym
// tekstem w ToUnicode, na linii bazowej wiersza.

const copyPage = `<!DOCTYPE html><body style="font-family:'Noto Sans'"><p>One <math><mi>E</mi><mo>=</mo><mi>m</mi><msup><mi>c</mi><mn>2</mn></msup></math> two <math><mfrac><mrow><mi>a</mi><mo>+</mo><mi>b</mi></mrow><mi>γ</mi></mfrac></math> end</p>`

func TestMathCopyText(t *testing.T) {
	for _, tagged := range []bool{false, true} {
		ctx := context.Background()
		result, err := htmlpdf.Render(ctx, []byte(copyPage), htmlpdf.Options{Fonts: testFonts(t), Math: fixedMath(nil), Tagged: tagged})
		if err != nil {
			t.Fatal(err)
		}
		if text := strings.TrimSpace(string(extractText(t, result.PDF))); text != "One E=mc^2 two (a+b)/γ end" {
			t.Errorf("tagged=%v: tekst %q", tagged, text)
		}
		again, err := htmlpdf.Render(ctx, []byte(copyPage), htmlpdf.Options{Fonts: testFonts(t), Math: fixedMath(nil), Tagged: tagged})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(result.PDF, again.PDF) {
			t.Errorf("tagged=%v: dwa renderowania dają różne bajty", tagged)
		}
	}
}

// Strumień treści: /ActualText w napisie tekstowym PDF (ASCII albo UTF-16BE), niewidoczne znaki w trybie 3,
// po jednym na znak zapisu.
func TestMathCopyContentStream(t *testing.T) {
	result, err := htmlpdf.Render(context.Background(), []byte(copyPage), htmlpdf.Options{Fonts: testFonts(t), Math: fixedMath(nil), Uncompressed: true})
	if err != nil {
		t.Fatal(err)
	}
	pdf := string(result.PDF)
	for _, want := range []string{"/ActualText\n(E=mc^2)\n>> BDC", "/ActualText\n(\xfe\xff\x00\\(\x00a\x00+\x00b\x00\\)\x00/\x03\xb3)\n>> BDC", "/Subtype/Type3"} {
		if !strings.Contains(pdf, want) {
			t.Errorf("brak %q", want)
		}
	}
	if n := len(regexp.MustCompile(`3 Tr`).FindAllString(pdf, -1)); n != 2 {
		t.Errorf("tryb 3 (niewidoczny tekst) %d razy, oczekiwane 2", n)
	}
	if !regexp.MustCompile(`\(\x01\x02\x03\x04\x05\x06\)Tj`).MatchString(pdf) {
		t.Error("brak sześciu niewidocznych znaków dla E=mc^2")
	}
}

// Bez funkcji wzór jest tekstem elementów i nie dostaje ani /ActualText, ani warstwy niewidocznej.
func TestMathCopyWithoutFunction(t *testing.T) {
	result, err := htmlpdf.Render(context.Background(), []byte(copyPage), htmlpdf.Options{Fonts: testFonts(t), Uncompressed: true})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(result.PDF, []byte("/ActualText")) || bytes.Contains(result.PDF, []byte("/Type3")) {
		t.Error("wzór bez funkcji ma /ActualText albo czcionkę Type 3")
	}
}

// MathML wzoru jako plik powiązany znacznika Formula (ADR 0059 pkt 2): /AF przy elemencie struktury,
// relacja Supplement, typ application/mathml+xml, przestrzeń nazw MathML w pliku. Bez tagów i w PDF/A-2
// (który dopuszcza tylko osadzone pliki PDF/A) pliku nie ma; powtórzony wzór dzieli jeden plik.
func TestMathSourceAssociatedFile(t *testing.T) {
	const page = `<!DOCTYPE html><html lang="en"><title>t</title><body style="font-family:'Noto Sans'"><p>One <math><mi>x</mi></math>, again <math><mi>x</mi></math>, and <math xmlns="http://www.w3.org/1998/Math/MathML" display="block"><mn>2</mn></math></p>`
	render := func(opts htmlpdf.Options) string {
		t.Helper()
		opts.Fonts, opts.Math, opts.Uncompressed = testFonts(t), fixedMath(nil), true
		result, err := htmlpdf.Render(context.Background(), []byte(page), opts)
		if err != nil {
			t.Fatal(err)
		}
		return string(result.PDF)
	}
	mathFiles := regexp.MustCompile(`/Subtype /application#2Fmathml\+xml`)
	for _, c := range []struct {
		name string
		opts htmlpdf.Options
		af   int
	}{
		{"tagged", htmlpdf.Options{Tagged: true}, 3},
		{"PDF/UA-1 + PDF/A-3a", htmlpdf.Options{Accessibility: htmlpdf.PDFUA1, Conformance: htmlpdf.PDFA3a}, 3},
		{"untagged", htmlpdf.Options{}, 0},
		{"PDF/UA-1 + PDF/A-2a", htmlpdf.Options{Accessibility: htmlpdf.PDFUA1, Conformance: htmlpdf.PDFA2a}, 0},
	} {
		pdf := render(c.opts)
		if n := strings.Count(pdf, "/AF ["); n != c.af {
			t.Errorf("%s: /AF %d razy, oczekiwane %d", c.name, n, c.af)
		}
		if c.af == 0 {
			if mathFiles.MatchString(pdf) {
				t.Errorf("%s: osadzony MathML", c.name)
			}
			continue
		}
		if n := len(mathFiles.FindAllString(pdf, -1)); n != 2 {
			t.Errorf("%s: plików MathML %d, oczekiwane 2 (powtórzony wzór dzieli plik)", c.name, n)
		}
		for _, want := range []string{
			`<math xmlns="http://www.w3.org/1998/Math/MathML"><mi>x</mi></math>`,
			`<math xmlns="http://www.w3.org/1998/Math/MathML" display="block"><mn>2</mn></math>`,
			"/UF (formula-1.mml)", "/UF (formula-3.mml)", "/AFRelationship /Supplement",
		} {
			if !strings.Contains(pdf, want) {
				t.Errorf("%s: brak %q", c.name, want)
			}
		}
		if strings.Contains(pdf, "formula-2.mml") || strings.Contains(pdf, "/EmbeddedFiles") {
			t.Errorf("%s: osobny plik dla powtórzonego wzoru albo pliki wzorów w drzewie /EmbeddedFiles", c.name)
		}
	}
}
