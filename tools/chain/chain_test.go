package chain

import (
	"bytes"
	"context"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/polestorm/gopdfgo/htmlpdf"
)

var update = flag.Bool("update", false, "przepisz wsad formulas.docx i wzorce formulas.*.txt")

const inputDir = "../../testdata/math/chain"

// pdfOptions: PDF/A-3a z PDF/UA-1, czyli z tagami, tekstem wzoru i MathML w /AF.
func pdfOptions(t testing.TB) htmlpdf.Options {
	t.Helper()
	var fonts []htmlpdf.Font
	for _, name := range []string{"NotoSans-Regular.ttf", "NotoSans-Bold.ttf", "NotoSans-Italic.ttf", "NotoSans-BoldItalic.ttf"} {
		data, err := os.ReadFile(filepath.Join("../../testdata/fonts", name))
		if err != nil {
			t.Fatal(err)
		}
		fonts = append(fonts, htmlpdf.Font{Name: name, Data: data})
	}
	return htmlpdf.Options{Fonts: fonts, Conformance: htmlpdf.PDFA3a, Accessibility: htmlpdf.PDFUA1}
}

// TestInputUpToDate: wsad w repozytorium to dokładnie to, co buduje FormulasDOCX.
func TestInputUpToDate(t *testing.T) {
	path := filepath.Join(inputDir, "formulas.docx")
	if *update {
		if err := os.WriteFile(path, FormulasDOCX(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, FormulasDOCX()) {
		t.Fatal("formulas.docx różni się od FormulasDOCX(); go test -run TestInputUpToDate -update")
	}
}

// inputs: wsad własny i pliki 06-hard z korpusu godocxgo (Word dla Windows i Maca, LibreOffice; moduł godocxgo
// niesie je w testdata/corpus), a gdy GOPDFGO_CHAIN_DOCX wskazuje katalog, także każdy plik DOCX z niego,
// np. zestawy publiczne pobrane narzędziem godocxgo (tools/fetch).
// builtinInputs: wsad własny i trzy pliki 06-hard; pozostałe pochodzą z GOPDFGO_CHAIN_DOCX.
const builtinInputs = 4

func inputs(t *testing.T) []string {
	files := []string{filepath.Join(inputDir, "formulas.docx")}
	dir, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/polestorm/godocxgo").Output()
	if err != nil {
		t.Fatalf("go list godocxgo: %v", err)
	}
	for _, app := range []string{"word-win", "word-mac", "libreoffice"} {
		files = append(files, filepath.Join(strings.TrimSpace(string(dir)), "testdata", "corpus", app, "06-hard.docx"))
	}
	if extra := os.Getenv("GOPDFGO_CHAIN_DOCX"); extra != "" {
		filepath.WalkDir(extra, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".docx") {
				files = append(files, path)
			}
			return nil
		})
	}
	return files
}

// TestChain: każdy wzór z DOCX dochodzi do PDF jako element Formula z tekstem do kopiowania i z MathML, bez
// ostrzeżeń, za każdym razem w tych samych bajtach; plik przechodzi veraPDF (PDF/UA-1, PDF/A-3a), gdy
// veraPDF jest w PATH.
func TestChain(t *testing.T) {
	opts := pdfOptions(t)
	verapdf, _ := exec.LookPath("verapdf")
	total, rejected := 0, 0
	for i, path := range inputs(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(filepath.Dir(path)) + "/" + filepath.Base(path)
		out, err := Run(context.Background(), data, opts)
		if err != nil && i >= builtinInputs && strings.HasPrefix(err.Error(), "godocxgo: ") {
			// zestawy dodatkowe mają pliki uszkodzone i wrogie: odrzucić je to zadanie godocxgo
			rejected++
			t.Logf("%s: pominięty, %v", name, err)
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if out.Formulas == 0 {
			continue // plik bez wzorów (zestaw z GOPDFGO_CHAIN_DOCX)
		}
		total += out.Formulas
		if n := bytes.Count(out.HTML, []byte("<math")); n != out.Formulas {
			t.Errorf("%s: %d wzorów, %d elementów <math> w HTML", name, out.Formulas, n)
		}
		inv := Count(out.PDF)
		if inv.Formulas != out.Formulas || inv.ActualText != out.Formulas || inv.MathMLFiles == 0 || inv.MathMLFiles > out.Formulas {
			t.Errorf("%s: %d wzorów, w PDF %+v", name, out.Formulas, inv)
		}
		if w := formulaWarnings(out.Warnings); len(w) > 0 {
			t.Errorf("%s: ostrzeżenia o wzorach %q", name, w)
		}
		again, err := Run(context.Background(), data, opts)
		if err != nil || !bytes.Equal(again.PDF, out.PDF) {
			t.Errorf("%s: drugi przebieg daje inny PDF (%v)", name, err)
		}
		if verapdf != "" {
			checkVeraPDF(t, verapdf, name, out.PDF)
		}
		t.Logf("%s: %d wzorów, %d plików MathML, %d B PDF", name, out.Formulas, inv.MathMLFiles, len(out.PDF))
	}
	if verapdf == "" {
		t.Log("veraPDF nie ma w PATH: zgodność PDF/UA-1 i PDF/A-3a nie sprawdzona")
	}
	t.Logf("razem %d wzorów; plików odrzuconych przez godocxgo: %d", total, rejected)
}

// formulaWarnings: ostrzeżenia o wzorach. Inne (obraz bez adresu bazowego, układ strony) nie dotyczą łańcucha:
// test nie podaje obrazów z DOCX, a układ sprawdzają korpusy gopdfgo.
func formulaWarnings(all []string) []string {
	var out []string
	for _, w := range all {
		if strings.Contains(w, "MathML") || strings.Contains(w, "formula") {
			out = append(out, w)
		}
	}
	return out
}

func checkVeraPDF(t *testing.T, verapdf, name string, pdf []byte) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "out.pdf")
	if err := os.WriteFile(file, pdf, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"ua1", "3a"} {
		report, _ := exec.Command(verapdf, "-f", profile, file).Output()
		if !bytes.Contains(report, []byte(`isCompliant="true"`)) {
			t.Errorf("%s: veraPDF %s: plik niezgodny", name, profile)
		}
	}
}

// TestFormulasExpected: wsad własny daje zapamiętany LaTeX każdego wzoru (godocxgo) i, gdy pdftotext jest
// w PATH, zapamiętany tekst wzorów skopiowany z PDF (zapis liniowy UnicodeMath, ADR 0059).
func TestFormulasExpected(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(inputDir, "formulas.docx"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := Run(context.Background(), data, pdfOptions(t))
	if err != nil {
		t.Fatal(err)
	}
	if out.Formulas != FormulaCount {
		t.Errorf("%d wzorów, we wsadzie %d", out.Formulas, FormulaCount)
	}
	compare(t, "formulas.latex.txt", strings.Join(out.LaTeX, "\n")+"\n")

	pdftotext, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Skip("pdftotext nie ma w PATH: tekst do kopiowania nie sprawdzony")
	}
	file := filepath.Join(t.TempDir(), "out.pdf")
	if err := os.WriteFile(file, out.PDF, 0o644); err != nil {
		t.Fatal(err)
	}
	text, err := exec.Command(pdftotext, "-enc", "UTF-8", file, "-").Output()
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(string(text), "\n") {
		if line = strings.TrimSpace(strings.Trim(line, "\f")); line != "" {
			lines = append(lines, line)
		}
	}
	compare(t, "formulas.text.txt", strings.Join(lines, "\n")+"\n")
}

func compare(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join(inputDir, name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s różni się od wzorca:\n--- otrzymane\n%s--- wzorzec\n%s", name, got, want)
	}
}
