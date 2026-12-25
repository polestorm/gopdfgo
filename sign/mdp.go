package sign

// Podpis certyfikujący i poszanowanie ograniczeń zmian zapisanych w pliku (ADR 0056, runda A):
// /DocMDP (ISO 32000-1 § 12.8.2.2, ISO 32000-2 § 12.8.2.2) i /FieldMDP (§ 12.8.2.4). Kod czyta tylko
// słowniki podpisów; samych podpisów nie sprawdza (weryfikacja cudzych podpisów jest poza zakresem
// pakietu). Aktualizacje z DSS i znaczniki czasu dokumentu nie podlegają ograniczeniom /DocMDP
// (ETSI EN 319 142-1 V1.2.1 § 5.4.2.3 i § 5.4.3), więc B-LT działa także po certyfikacji z P=1.

import (
	"fmt"
	"strconv"
	"strings"
)

// Permission is the level of changes a certification signature allows after it (the /P entry of the DocMDP
// transform parameters, ISO 32000-1 table 254).
type Permission int

const (
	// NotCertified (the default): an ordinary approval signature, no /DocMDP.
	NotCertified Permission = iota
	// NoChanges (P 1): no changes; later signatures are not allowed either. Validation data (DSS) and
	// document timestamps may still be added (ETSI EN 319 142-1 § 5.4.2.3, § 5.4.3).
	NoChanges
	// FormFilling (P 2): filling in forms, instantiating page templates and signing existing signature fields.
	FormFilling
	// Annotations (P 3): FormFilling plus creating, deleting and changing annotations.
	Annotations
)

// mdpState to ograniczenia zmian odczytane z pliku przed podpisem.
type mdpState struct {
	signed    int         // liczba podpisanych pól podpisu
	certified Permission  // poziom /P podpisu certyfikującego albo NotCertified
	locks     []fieldLock // blokady /FieldMDP podpisanych pól
}

// fieldLock to jedna blokada /FieldMDP (tabela 255): /Action /All, /Include albo /Exclude z pełnymi
// nazwami pól /Fields.
type fieldLock struct {
	action pdfName
	fields []string
}

// readMDP odczytuje z pliku podpisy, /Perms /DocMDP katalogu i /FieldMDP podpisanych pól.
func readMDP(f *pdfFile, root, form *pdfDict) (*mdpState, error) {
	s := &mdpState{}
	perms, err := f.resolve(root.get("Perms"))
	if err != nil {
		return nil, err
	}
	if d, ok := perms.(*pdfDict); ok && d.get("DocMDP") != nil {
		sigObj, err := f.resolve(d.get("DocMDP"))
		if err != nil {
			return nil, err
		}
		s.certified = FormFilling // /P domyślnie 2 (tabela 254)
		if sig, ok := sigObj.(*pdfDict); ok {
			if p, found, err := s.transformP(f, sig, "DocMDP"); err != nil {
				return nil, err
			} else if found {
				s.certified = p
			}
		}
	}
	if form == nil {
		return s, nil
	}
	var sigErr error
	err = walkFields(f, form, func(_ string, _ pdfRef, field *pdfDict, ft pdfObject) bool {
		if ft != pdfName("Sig") || !hasValue(field) {
			return true
		}
		s.signed++
		sigErr = s.readSignature(f, field)
		return sigErr == nil
	})
	if err == nil {
		err = sigErr
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

// readSignature odczytuje ograniczenia zapisane w podpisie pola field.
func (s *mdpState) readSignature(f *pdfFile, field *pdfDict) error {
	sigObj, err := f.resolve(field.get("V"))
	if err != nil {
		return err
	}
	sig, ok := sigObj.(*pdfDict)
	if !ok {
		return nil
	}
	// starszy zapis certyfikacji: /Reference z /DocMDP bez /Perms w katalogu
	p, found, err := s.transformP(f, sig, "DocMDP")
	if err != nil {
		return err
	}
	if found && s.certified == NotCertified {
		s.certified = p
	}
	return s.readFieldMDP(f, sig)
}

// references zwraca słowniki /Reference podpisu o metodzie przekształcenia method. Nieczytelny obiekt to
// błąd, a nie brak ograniczeń: inaczej uszkodzony plik zdejmowałby zakaz zmian.
func references(f *pdfFile, sig *pdfDict, method pdfName) ([]*pdfDict, error) {
	refsObj, err := f.resolve(sig.get("Reference"))
	if err != nil {
		return nil, err
	}
	refs, _ := refsObj.(pdfArray)
	var out []*pdfDict
	for _, r := range refs {
		obj, err := f.resolve(r)
		if err != nil {
			return nil, err
		}
		if d, ok := obj.(*pdfDict); ok && d.get("TransformMethod") == method {
			out = append(out, d)
		}
	}
	return out, nil
}

// transformP odczytuje /P parametrów przekształcenia /DocMDP podpisu: 1–3, brak albo inna wartość to 2.
func (s *mdpState) transformP(f *pdfFile, sig *pdfDict, method pdfName) (Permission, bool, error) {
	refs, err := references(f, sig, method)
	if err != nil || len(refs) == 0 {
		return 0, false, err
	}
	params, err := f.resolve(refs[0].get("TransformParams"))
	if err != nil {
		return 0, false, err
	}
	p := FormFilling
	if d, ok := params.(*pdfDict); ok {
		if v := f.intValue(d.get("P")); v >= 1 && v <= 3 {
			p = Permission(v)
		}
	}
	return p, true, nil
}

// readFieldMDP dopisuje do stanu pola zablokowane przez /FieldMDP podpisu (tabela 255: /Action /All,
// /Include, /Exclude z tablicą /Fields pełnych nazw).
func (s *mdpState) readFieldMDP(f *pdfFile, sig *pdfDict) error {
	refs, err := references(f, sig, "FieldMDP")
	if err != nil {
		return err
	}
	for _, ref := range refs {
		paramsObj, err := f.resolve(ref.get("TransformParams"))
		if err != nil {
			return err
		}
		params, ok := paramsObj.(*pdfDict)
		if !ok {
			continue
		}
		var names []string
		obj, err := f.resolve(params.get("Fields"))
		if err != nil {
			return err
		}
		list, _ := obj.(pdfArray)
		for _, item := range list {
			v, err := f.resolve(item)
			if err != nil {
				return err
			}
			if str, ok := v.(pdfString); ok {
				names = append(names, decodeText(str))
			}
		}
		if action, ok := params.get("Action").(pdfName); ok {
			s.locks = append(s.locks, fieldLock{action: action, fields: names})
		}
	}
	return nil
}

// isLocked mówi, czy pole o pełnej nazwie name jest zablokowane przez którąś blokadę /FieldMDP. Nazwa
// w /Fields obejmuje też pola potomne („a” obejmuje „a.b”).
func (s *mdpState) isLocked(name string) bool {
	for _, lock := range s.locks {
		listed := false
		for _, n := range lock.fields {
			if name == n || strings.HasPrefix(name, n+".") {
				listed = true
				break
			}
		}
		switch lock.action {
		case "All":
			return true
		case "Include":
			if listed {
				return true
			}
		case "Exclude":
			if !listed {
				return true
			}
		}
	}
	return false
}

// check sprawdza, czy podpis z opts jest dozwolony w pliku o stanie s.
func (s *mdpState) check(opts Options) error {
	if opts.Certify != NotCertified && (s.signed > 0 || s.certified != NotCertified) {
		return fmt.Errorf("%w: the file already has %d signature(s)", ErrCertifyNotFirst, s.signed)
	}
	switch s.certified {
	case NoChanges:
		return fmt.Errorf("%w: certification level 1 (no changes) does not allow further signatures", ErrCertified)
	case FormFilling, Annotations:
		if opts.FieldName == "" {
			return fmt.Errorf("%w: certification level %d allows signing only existing signature fields; set Options.FieldName",
				ErrCertified, s.certified)
		}
	}
	if opts.FieldName != "" && s.isLocked(opts.FieldName) {
		return fmt.Errorf("%w: %q", ErrFieldLocked, opts.FieldName)
	}
	return nil
}

// docMDPReference zapisuje wpis /Reference słownika podpisu certyfikującego (ISO 32000-1 tabele 253
// i 254): przekształcenie /DocMDP z poziomem /P i wersją /1.2, bez /DigestMethod, /DigestValue
// i /DigestLocation (opcjonalne, PAdES ich nie wymaga).
func docMDPReference(p Permission) string {
	return "/Reference [<< /Type /SigRef /TransformMethod /DocMDP /TransformParams << /Type /TransformParams /P " +
		strconv.Itoa(int(p)) + " /V /1.2 >> >>]"
}
