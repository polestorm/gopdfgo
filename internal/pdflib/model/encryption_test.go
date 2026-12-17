package model_test

import (
	"bytes"
	"crypto/rc4"
	"os"
	"os/exec"
	"strings"
	"testing"

	mo "github.com/polestorm/gopdfgo/internal/pdflib/model"
)

func TestOverlap(t *testing.T) {
	rc, _ := rc4.NewCipher([]byte("medlùl"))
	in := []byte("ldsqdlqsùdl")
	out := make([]byte, len(in))
	rc.XORKeyStream(out, in)

	rc, _ = rc4.NewCipher([]byte("medlùl"))
	rc.XORKeyStream(in, in)
	if !bytes.Equal(out, in) {
		t.Errorf("expected same output, got %v and %v", out, in)
	}
}

func TestRC4Basic(t *testing.T) {
	var doc mo.Document
	doc.Catalog.Pages.Kids = []mo.PageNode{&mo.PageObject{Contents: []mo.ContentStream{
		{Stream: mo.Stream{Content: []byte(strings.Repeat("dlmskd", 10))}},
	}}}
	if _, err := exec.LookPath("pdfinfo"); err != nil {
		t.Skip("pdfinfo (poppler) not installed")
	}
	// pdfinfo z popplera jako czarna skrzynka (ROADIE „I”, pytanie 31): otwiera plik danym hasłem
	open := func(flag, password string) error {
		return exec.Command("pdfinfo", flag, password, "test/rc4.pdf").Run()
	}
	up, op := "dlà&#mks", "elmzk89.ek"
	for _, v := range [...]mo.EncryptionAlgorithm{mo.EaRC440, mo.EaRC4Ext} {
		for _, p := range [...]mo.UserPermissions{
			mo.PermissionPrint,
			mo.PermissionModify,
			mo.PermissionCopy,
			mo.PermissionAdd,
			mo.PermissionFill,
			mo.PermissionExtract,
			mo.PermissionAssemble,
			mo.PermissionPrintDigital,
		} {
			enc := mo.Encrypt{V: v, P: p}
			enc = doc.UseStandardEncryptionHandler(enc, op, up, true)
			f, err := os.Create("test/rc4.pdf")
			if err != nil {
				t.Fatal(err)
			}
			err = doc.Write(f, &enc)
			if err != nil {
				t.Error(err)
			}
			f.Close()

			err = open("-upw", up)
			if err != nil {
				t.Error(err)
			}
			// Hasła właściciela nie sprawdzamy: poppler i Ghostscript go odrzucają (2026-12-17), a dawny
			// czytnik benoitkugler/pdf je przyjmował. Błąd odziedziczony, szyfrowanie nie jest w API;
			// docs/adr/open-questions.md, pytanie 31.
			err = open("-opw", op+"4")
			if err == nil {
				t.Errorf("expected error")
			}
			err = open("-upw", up+"4")
			if err == nil {
				t.Errorf("expected error")
			}
		}
	}
}
