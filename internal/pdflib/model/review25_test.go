package model

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

func TestMatrixMultiply(t *testing.T) {
	translate, shear := Matrix{1, 0, 0, 1, 10, 20}, Matrix{1, 1, 0, 1, 0, 0}
	// punkt (0, 0): przesunięcie do (10, 20), potem pochylenie do (10, 30)
	if got := translate.Multiply(shear); got != (Matrix{1, 1, 0, 1, 10, 30}) {
		t.Error(got)
	}
	if got := shear.Multiply(translate); got != (Matrix{1, 1, 0, 1, 10, 20}) {
		t.Error(got)
	}
	// część liniowa nieprzemienna: obrót o 90°, potem odbicie
	if got := (Matrix{0, 1, -1, 0, 0, 0}).Multiply(Matrix{1, 0, 0, -1, 0, 0}); got != (Matrix{0, -1, -1, 0, 0, 0}) {
		t.Error(got)
	}
}

func TestCryptFilterArray(t *testing.T) {
	stream := ObjStream{Args: ObjDict{"Filter": ObjArray{ObjName("Crypt")}}}
	if !stream.bypassEncrypt() {
		t.Error("[/Crypt] powinno wyłączać szyfrowanie strumienia")
	}
}

func TestCloneUserProperties(t *testing.T) {
	props := AttributeUserProperties{{N: "a", V: ObjInt(1)}, {N: "b", V: ObjInt(2)}}
	if got := props.Clone(); !reflect.DeepEqual(got, props) {
		t.Errorf("%v zamiast %v", got, props)
	}
}

func TestCloneCatalog(t *testing.T) {
	page := &PageObject{}
	doc := Document{Catalog: Catalog{
		Pages:      PageTree{Kids: []PageNode{page}},
		PageLabels: &PageLabelsTree{Nums: []NumToPageLabel{{Num: 0}}},
		Dests:      map[Name]DestinationExplicit{"d": DestinationExplicitIntern{Page: page}},
		OpenAction: Action{ActionType: ActionRemoteGoTo{F: &FileSpec{UF: "a"}}}, // Launch
	}}
	got := doc.Clone().Catalog
	if got.PageLabels == nil || got.PageLabels == doc.Catalog.PageLabels || len(got.PageLabels.Nums) != 1 {
		t.Error("PageLabels nie są kopią")
	}
	if got.Dests["d"].(DestinationExplicitIntern).Page != got.Pages.Kids[0] {
		t.Error("cel wskazuje stronę oryginału")
	}
	target := EmbeddedTarget{R: "C", T: &EmbeddedTarget{R: "P"}}
	if c := target.clone(); c == &target || c.T == target.T {
		t.Error("EmbeddedTarget nie jest kopią")
	}
}

func TestWrittenSyntax(t *testing.T) {
	w := newWriter(io.Discard, nil)
	for name, c := range map[string][2]string{
		"SubFilter":  {SignatureDict{SubFilter: "a"}.pdfString(w, 1), "/SubFilter /a"},
		"Data":       {SignatureRefDict{TransformParams: TransformDocMDP{}}.pdfString(w, 1), " /Data "},
		"bit depth":  {MediaBitDepth{V: 1}.Write(), "<</V 1"},
		"screen":     {MediaScreenSize{}.Write(), "<</V "},
		"MH":         {MediaClipData{MH: "u"}.mediaClipFields(w, 1), "/MH <</BU (u)>>"},
		"BE":         {MediaClipData{BE: "u"}.mediaClipFields(w, 1), "/BE <</BU (u)>>"},
		"launch":     {ActionRemoteGoTo{}.actionParams(w, 1), "/S/Launch /NewWindow false"},
		"target":     {EmbeddedTarget{R: "C", T: &EmbeddedTarget{R: "P"}}.pdfString(w, 1), "/T <</R /P >>"},
		"exponent":   {FunctionExpInterpolation{N: 1.5}.pdfString(map[Name]string{}).Fields["N"], "1.5"},
		"CID widths": {CIDWidthRange{First: 1, Last: 2, Width: 500}.String(), "1 2 500"},
	} {
		if !strings.Contains(strings.ReplaceAll(c[0], "  ", " "), c[1]) {
			t.Errorf("%s: %q bez %q", name, c[0], c[1])
		}
	}
}

func TestFullCIDRange(t *testing.T) {
	widths, metrics := map[CID]Fl{}, map[CID]VerticalMetric{}
	CIDWidthRange{First: 65530, Last: 65535, Width: 1}.Widths(widths)
	CIDVerticalMetricRange{First: 65530, Last: 65535}.VerticalMetrics(metrics)
	if len(widths) != 6 || len(metrics) != 6 {
		t.Error(len(widths), len(metrics))
	}
}

func TestInheritMediaBox(t *testing.T) {
	box := &Rectangle{Urx: 10, Ury: 20}
	tree := PageTree{MediaBox: box, Kids: []PageNode{&PageObject{}, &PageTree{Kids: []PageNode{&PageObject{}}}}}
	for i, page := range tree.FlattenInherit() {
		if page.MediaBox != box {
			t.Errorf("strona %d: %v", i, page.MediaBox)
		}
	}
}

func TestTreeKidsLimit(t *testing.T) {
	for _, n := range []int{51, 100, 999, 5000} {
		ids, parents := map[string]*StructureElement{}, map[int]NumToParent{}
		for i := range n {
			ids[strconv.Itoa(i)], parents[i] = nil, NumToParent{}
		}
		a, b := NewIDTree(ids), NewParentTree(parents)
		if len(a.Kids) > 20 || len(b.Kids) > 20 || len(b.LookupTable()) != n {
			t.Errorf("%d kluczy: %d i %d dzieci, %d kluczy w drzewie", n, len(a.Kids), len(b.Kids), len(b.LookupTable()))
		}
	}
}

func TestEncryptedStream(t *testing.T) {
	const text = "secret page content"
	doc := Document{Trailer: Trailer{ID: [2]string{"id", "id"}}}
	doc.Catalog.Pages.Kids = []PageNode{&PageObject{Contents: []ContentStream{{Stream: Stream{Content: []byte(text)}}}}}
	enc := doc.UseStandardEncryptionHandler(Encrypt{V: EaRC4Ext, Length: 16}, "o", "u", true)
	var out bytes.Buffer
	if err := doc.Write(&out, &enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), text) {
		t.Error("strumień zaszyfrowanego pliku jest zapisany jawnie")
	}
	enc.V = EaAES
	if err := doc.Write(&out, &enc); !errors.Is(err, ErrAESNotSupported) {
		t.Errorf("AES: %v", err)
	}
}
