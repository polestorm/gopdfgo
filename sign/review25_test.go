package sign

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

// Błędy znalezione w przeglądzie kodu z 2026-12-25.

// Skrót podpisu RSASSA-PSS jest w parametrach algorytmu (RFC 4055 § 3.1); odpowiedź OCSP była odrzucana.
func TestOCSPSignedWithPSS(t *testing.T) {
	pki := newTestPKI(t)
	pki.pss = true
	signed, err := SignPDF(t.Context(), sourceDocuments(t)["plain"], pki.options("rsa", LevelBLT))
	if err != nil {
		t.Fatal(err)
	}
	if _, ocsps, _, _ := dssContents(t, signed); len(ocsps) == 0 {
		t.Error("DSS bez odpowiedzi OCSP")
	}
}

// editSignature zapisuje w aktualizacji przyrostowej słownik pierwszego podpisu zmieniony przez edit.
func editSignature(t *testing.T, pdf []byte, edit func(sig *pdfDict)) []byte {
	t.Helper()
	f, err := readPDF(pdf)
	if err != nil {
		t.Fatal(err)
	}
	rootRef := f.trailer.get("Root").(pdfRef)
	rootObj, _ := f.resolve(rootRef)
	formObj, _ := f.resolve(rootObj.(*pdfDict).get("AcroForm"))
	var ref pdfRef
	walkFields(f, formObj.(*pdfDict), func(_ string, _ pdfRef, d *pdfDict, _ pdfObject) bool {
		if v, ok := d.get("V").(pdfRef); ok {
			ref = v
			return false
		}
		return true
	})
	sigObj, _ := f.resolve(ref)
	sig, ok := sigObj.(*pdfDict)
	if !ok {
		t.Fatal("brak podpisu")
	}
	edit(sig)
	var b bytes.Buffer
	writeObject(&b, sig)
	out, _ := appendUpdate(f, []updateObject{{ref: ref, body: b.Bytes()}}, updateTrailer(f, rootRef, signingTime))
	return out
}

// Podpis nieznanego formatu był po cichu pomijany, więc plik dostawał niepełny DSS.
func TestArchiveUnsupportedSignature(t *testing.T) {
	pki := newTestPKI(t)
	signed, err := SignPDF(t.Context(), sourceDocuments(t)["plain"], pki.options("rsa", LevelBT))
	if err != nil {
		t.Fatal(err)
	}
	opts := ArchiveOptions{TSA: pki.tsaClient(), Revocation: pki.revocationClient(), Time: signingTime}
	for name, value := range map[string]pdfObject{"no /SubFilter": pdfNull{}, "/SubFilter /adbe.x509.rsa_sha1": pdfName("adbe.x509.rsa_sha1")} {
		pdf := editSignature(t, signed, func(sig *pdfDict) { sig.set("SubFilter", value) })
		_, err := AddDocumentTimestamp(t.Context(), pdf, opts)
		if !errors.Is(err, ErrUnsupportedSignature) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Nieczytelne ograniczenia zmian to błąd, a nie ich brak.
func TestUnreadableRestrictions(t *testing.T) {
	opts := signOptions(identity(t, "rsa"))
	signed, err := SignPDF(t.Context(), sourceDocuments(t)["plain"], opts)
	if err != nil {
		t.Fatal(err)
	}
	f, err := readPDF(signed)
	if err != nil {
		t.Fatal(err)
	}
	rootRef := f.trailer.get("Root").(pdfRef)
	rootObj, _ := f.resolve(rootRef)
	root := rootObj.(*pdfDict)
	formObj, _ := f.resolve(root.get("AcroForm"))
	form := formObj.(*pdfDict)
	const damaged = 100000
	f.xref[damaged] = xrefEntry{offset: 1} // pod tym adresem nie ma obiektu
	root.set("Perms", pdfRef{num: damaged})
	if _, err := readMDP(f, root, form); err == nil {
		t.Error("uszkodzone /Perms bez błędu")
	}
	root.set("Perms", pdfNull{})
	delete(f.cache, damaged)
	if _, err := readMDP(f, root, form); err != nil {
		t.Error(err)
	}
	walkFields(f, form, func(_ string, _ pdfRef, d *pdfDict, _ pdfObject) bool {
		sigObj, _ := f.resolve(d.get("V"))
		if sig, ok := sigObj.(*pdfDict); ok {
			sig.set("Reference", pdfRef{num: damaged})
		}
		return true
	})
	if _, err := readMDP(f, root, form); err == nil {
		t.Error("uszkodzone /Reference bez błędu")
	}
}

// /N większe od nagłówka strumienia obiektów rezerwowało dowolnie dużo pamięci.
func TestObjectStreamCount(t *testing.T) {
	stream := &pdfStream{dict: newDict(), data: []byte("1 0 null")}
	stream.dict.set("N", pdfNumber("99999999999"))
	stream.dict.set("First", pdfNumber("4"))
	f := &pdfFile{cache: map[int]pdfObject{5: stream}, objStreams: map[int][]pdfObject{}}
	if _, err := f.objectStream(5); !errors.Is(err, errMalformed) || !strings.Contains(err.Error(), "invalid object stream 5") {
		t.Errorf("%v", err)
	}
	stream.dict.set("N", pdfNumber("1"))
	if objects, err := f.objectStream(5); err != nil || len(objects) != 1 {
		t.Errorf("%v %v", objects, err)
	}
}
