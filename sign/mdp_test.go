package sign

import (
	"bytes"
	"errors"
	"strconv"
	"testing"
)

// Podpis certyfikujący /DocMDP i poszanowanie ograniczeń zmian zapisanych w pliku (ADR 0056, runda A).

// certification zwraca poziom /P z /Perms /DocMDP katalogu i sprawdza, że /DocMDP wskazuje słownik
// podpisu pola fieldName z tym samym /Reference.
func certification(t *testing.T, pdf []byte, fieldName string) Permission {
	t.Helper()
	f, err := readPDF(pdf)
	if err != nil {
		t.Fatal(err)
	}
	rootObj, _ := f.resolve(f.trailer.get("Root"))
	root := rootObj.(*pdfDict)
	formObj, _ := f.resolve(root.get("AcroForm"))
	state, err := readMDP(f, root, formObj.(*pdfDict))
	if err != nil {
		t.Fatal(err)
	}
	permsObj, _ := f.resolve(root.get("Perms"))
	perms, ok := permsObj.(*pdfDict)
	if !ok {
		return NotCertified
	}
	var fieldSig pdfObject
	walkFields(f, formObj.(*pdfDict), func(full string, _ pdfRef, field *pdfDict, _ pdfObject) bool {
		if full == fieldName {
			fieldSig = field.get("V")
		}
		return true
	})
	if perms.get("DocMDP") != fieldSig {
		t.Errorf("/Perms /DocMDP %v, podpis pola %q %v", perms.get("DocMDP"), fieldName, fieldSig)
	}
	sigObj, _ := f.resolve(fieldSig)
	sig := sigObj.(*pdfDict)
	refs, err := references(f, sig, "DocMDP")
	if err != nil || len(refs) != 1 || refs[0].get("Type") != pdfName("SigRef") {
		t.Fatalf("/Reference podpisu certyfikującego: %v", sig.get("Reference"))
	}
	params := refs[0].get("TransformParams").(*pdfDict)
	if params.get("V") != pdfName("1.2") || params.get("Type") != pdfName("TransformParams") {
		t.Errorf("/TransformParams %v", params)
	}
	for _, key := range []pdfName{"DigestMethod", "DigestValue", "DigestLocation"} {
		if refs[0].get(key) != nil {
			t.Errorf("/Reference ma /%s", key)
		}
	}
	return state.certified
}

func TestCertify(t *testing.T) {
	docs := sourceDocuments(t)
	for _, name := range []string{"plain", "pdfua", "pdfa2b"} {
		for _, p := range []Permission{NoChanges, FormFilling, Annotations} {
			t.Run(name+"-P"+strconv.Itoa(int(p)), func(t *testing.T) {
				opts := signOptions(identity(t, "rsa"))
				opts.Certify = p
				signed, err := SignPDF(t.Context(), docs[name], opts)
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.HasPrefix(signed, docs[name]) {
					t.Fatal("podpis zmienił bajty pliku wejściowego")
				}
				sigs := checkSignatures(t, signed, 1)
				if got := certification(t, signed, "Signature1"); got != p {
					t.Errorf("/P %d, oczekiwane %d", got, p)
				}
				checkWithTools(t, signed, sigs, identity(t, "rsa").cert, true)
				saveForInspection(t, "certify-"+name+"-P"+strconv.Itoa(int(p)), signed)
			})
		}
	}
}

// P=1: kolejny podpis jest błędem, ale B-LT (DSS w osobnej aktualizacji) jest dozwolony
// (ETSI EN 319 142-1 § 5.4.2.3).
func TestCertifyNoChanges(t *testing.T) {
	pki := newTestPKI(t)
	pdf := sourceDocuments(t)["pdfa2b"]
	opts := pki.options("rsa", LevelBLT)
	opts.Certify = NoChanges
	signed, err := SignPDF(t.Context(), pdf, opts)
	if err != nil {
		t.Fatal(err)
	}
	sigs := checkSignatures(t, signed, 1)
	checkLongTerm(t, pki, signed, sigs[0], "rsa")
	checkWithTools(t, signed, sigs, pki.root.cert, false)
	if got := certification(t, signed, "Signature1"); got != NoChanges {
		t.Errorf("/P %d", got)
	}
	saveForInspection(t, "certify-P1-BLT", signed)
	if _, err := SignPDF(t.Context(), signed, signOptions(identity(t, "p256"))); !errors.Is(err, ErrCertified) {
		t.Errorf("podpis po certyfikacji P=1: %v", err)
	}
}

// P=2 w polu z HTML: drugie pole z HTML wolno podpisać, nowego pola niewidocznego nie.
func TestCertifyFormFilling(t *testing.T) {
	for _, p := range []Permission{FormFilling, Annotations} {
		t.Run("P"+strconv.Itoa(int(p)), func(t *testing.T) {
			pdf := visibleDocuments(t)["pdfua"]
			opts := signOptions(identity(t, "rsa"))
			opts.FieldName, opts.Certify = "Wykonawca", p
			certified, err := SignPDF(t.Context(), pdf, opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := certification(t, certified, "Wykonawca"); got != p {
				t.Errorf("/P %d", got)
			}
			if _, err := SignPDF(t.Context(), certified, signOptions(identity(t, "p256"))); !errors.Is(err, ErrCertified) {
				t.Errorf("nowe pole po certyfikacji P=%d: %v", p, err)
			}
			opts = signOptions(identity(t, "p256"))
			opts.FieldName = "Zamawiający"
			twice, err := SignPDF(t.Context(), certified, opts)
			if err != nil {
				t.Fatal(err)
			}
			sigs := checkSignatures(t, twice, 2)
			checkWithTools(t, twice, sigs, identity(t, "rsa").cert, true)
			saveForInspection(t, "certify-P"+strconv.Itoa(int(p))+"-two", twice)
		})
	}
}

func TestCertifyErrors(t *testing.T) {
	pdf := visibleDocuments(t)["plain"]
	first, err := SignPDF(t.Context(), pdf, signOptions(identity(t, "rsa")))
	if err != nil {
		t.Fatal(err)
	}
	opts := signOptions(identity(t, "p256"))
	opts.Certify = FormFilling
	if _, err := SignPDF(t.Context(), first, opts); !errors.Is(err, ErrCertifyNotFirst) {
		t.Errorf("certyfikacja po podpisie: %v", err)
	}
	opts.Certify = 4
	if _, err := SignPDF(t.Context(), pdf, opts); err == nil {
		t.Error("nieznany poziom certyfikacji bez błędu")
	}
	// puste pola z HTML nie są podpisami: certyfikacja dozwolona
	opts.Certify = NoChanges
	if _, err := SignPDF(t.Context(), pdf, opts); err != nil {
		t.Errorf("certyfikacja pliku z pustymi polami: %v", err)
	}
}

// withFieldMDP dopisuje do pierwszego podpisu w polu field blokadę /FieldMDP w aktualizacji przyrostowej
// (bajty podpisu przestają się zgadzać, ale readMDP podpisów nie sprawdza).
func withFieldMDP(t *testing.T, pdf []byte, field, lock string) []byte {
	t.Helper()
	f, err := readPDF(pdf)
	if err != nil {
		t.Fatal(err)
	}
	rootRef := f.trailer.get("Root").(pdfRef)
	rootObj, _ := f.resolve(rootRef)
	formObj, _ := f.resolve(rootObj.(*pdfDict).get("AcroForm"))
	var sigRef pdfRef
	walkFields(f, formObj.(*pdfDict), func(full string, _ pdfRef, d *pdfDict, _ pdfObject) bool {
		if full == field {
			sigRef = d.get("V").(pdfRef)
		}
		return true
	})
	sigObj, _ := f.resolve(sigRef)
	sig := sigObj.(*pdfDict)
	sig.set("Reference", pdfRaw("[<< /Type /SigRef /TransformMethod /FieldMDP /TransformParams << /Type /TransformParams "+lock+" /V /1.2 >> >>]"))
	var b bytes.Buffer
	writeObject(&b, sig)
	out, _ := appendUpdate(f, []updateObject{{ref: sigRef, body: b.Bytes()}}, updateTrailer(f, rootRef, signingTime))
	return out
}

func TestFieldMDP(t *testing.T) {
	pdf := visibleDocuments(t)["plain"]
	opts := signOptions(identity(t, "rsa"))
	opts.FieldName = "Wykonawca"
	signed, err := SignPDF(t.Context(), pdf, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		lock   string
		locked bool
	}{
		{"/Action /All", true},
		{"/Action /Include /Fields [(Zamawiaj\\261cy)]", false}, // inna nazwa (Latin-1), nie blokuje
		{"/Action /Include /Fields [<FEFF005A0061006D0061007700690061006A010500630079>]", true},
		{"/Action /Exclude /Fields [<FEFF005A0061006D0061007700690061006A010500630079>]", false},
		{"/Action /Exclude /Fields [(Inne)]", true},
	} {
		locked := withFieldMDP(t, signed, "Wykonawca", c.lock)
		opts := signOptions(identity(t, "p256"))
		opts.FieldName = "Zamawiający"
		_, err := SignPDF(t.Context(), locked, opts)
		if got := errors.Is(err, ErrFieldLocked); got != c.locked {
			t.Errorf("%s: zablokowane %v, oczekiwane %v (%v)", c.lock, got, c.locked, err)
		}
	}
}

func TestIsLockedDescendants(t *testing.T) {
	s := &mdpState{locks: []fieldLock{{action: "Include", fields: []string{"a"}}}}
	if !s.isLocked("a.b") || s.isLocked("ab") || s.isLocked("b") {
		t.Error("Include: blokada potomków")
	}
	s = &mdpState{locks: []fieldLock{{action: "Exclude", fields: []string{"a"}}}}
	if s.isLocked("a.b") || !s.isLocked("b") {
		t.Error("Exclude: wyłączenie potomków")
	}
}
