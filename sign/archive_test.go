package sign

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Znacznik czasu dokumentu, B-LTA i odnowienie archiwalne (ADR 0056, runda B).

// docTimestamp to znacznik czasu dokumentu odczytany z pliku.
type docTimestamp struct {
	fieldName string
	byteRange [4]int
	token     []byte
	tsa       *x509.Certificate
}

// checkDocTimestamps odczytuje znaczniki dokumentu i sprawdza każdy w Go: słownik (ETSI EN 319 142-1
// § 5.4.3), /ByteRange wokół /Contents, imprint tokenu = SHA-256 bajtów /ByteRange, podpis tokenu.
func checkDocTimestamps(t *testing.T, pdf []byte, want int) []docTimestamp {
	t.Helper()
	f, err := readPDF(pdf)
	if err != nil {
		t.Fatal(err)
	}
	rootObj, _ := f.resolve(f.trailer.get("Root"))
	formObj, _ := f.resolve(rootObj.(*pdfDict).get("AcroForm"))
	var out []docTimestamp
	walkFields(f, formObj.(*pdfDict), func(full string, _ pdfRef, field *pdfDict, ft pdfObject) bool {
		if ft != pdfName("Sig") || !hasValue(field) {
			return true
		}
		sigObj, _ := f.resolve(field.get("V"))
		sig := sigObj.(*pdfDict)
		if sig.get("Type") != pdfName("DocTimeStamp") {
			return true
		}
		if sig.get("SubFilter") != pdfName("ETSI.RFC3161") || sig.get("Filter") != pdfName("Adobe.PPKLite") || sig.get("V") != pdfNumber("0") {
			t.Errorf("słownik znacznika: %v %v %v", sig.get("Filter"), sig.get("SubFilter"), sig.get("V"))
		}
		for _, key := range []pdfName{"M", "Name", "Reason", "Location", "ContactInfo", "Cert", "Reference", "Changes", "R", "Prop_AuthTime", "Prop_AuthType"} {
			if sig.get(key) != nil {
				t.Errorf("słownik znacznika ma /%s", key)
			}
		}
		ts := docTimestamp{fieldName: full}
		for i, v := range sig.get("ByteRange").(pdfArray) {
			ts.byteRange[i], _ = strconv.Atoi(string(v.(pdfNumber)))
		}
		br := ts.byteRange
		if br[0] != 0 || pdf[br[1]] != '<' || pdf[br[2]-1] != '>' {
			t.Errorf("/ByteRange %v nie wskazuje /Contents", br)
		}
		ts.token = trimPadding(sig.get("Contents").(pdfString))
		h := sha256.New()
		h.Write(pdf[br[0] : br[0]+br[1]])
		h.Write(pdf[br[2] : br[2]+br[3]])
		sd, signer, _, err := parseSignedToken(ts.token, oidTSTInfo, nil)
		if err != nil {
			t.Fatalf("token znacznika %q: %v", full, err)
		}
		info, err := parseTSTInfo(sd.EncapContentInfo.EContent)
		if err != nil || !bytes.Equal(info.imprint, h.Sum(nil)) {
			t.Errorf("imprint znacznika %q nie jest skrótem /ByteRange (%v)", full, err)
		}
		ts.tsa = signer
		out = append(out, ts)
		return true
	})
	if len(out) != want {
		t.Fatalf("znaczników dokumentu %d, oczekiwane %d", len(out), want)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].byteRange[1] < out[j].byteRange[1] })
	if br := out[len(out)-1].byteRange; br[2]+br[3] != len(pdf) {
		t.Errorf("ostatni znacznik dokumentu %v nie obejmuje całego pliku (%d B)", br, len(pdf))
	}
	return out
}

// checkDocTimestampTools: openssl ts -verify na każdym znaczniku dokumentu (dane: bajty /ByteRange)
// i pdfsig (znaczniki na liście pól podpisu).
func checkDocTimestampTools(t *testing.T, pdf []byte, stamps []docTimestamp, ca *x509.Certificate) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "lta.pdf")
	os.WriteFile(path, pdf, 0o644)
	if pdfsig, err := exec.LookPath("pdfsig"); err == nil {
		out, _ := exec.Command(pdfsig, "-nocert", path).CombinedOutput()
		// Poppler 26.10 nie zna ETSI.RFC3161: znacznik ma typ „unknown” i nie jest sprawdzany
		if n := strings.Count(string(out), "Signature Type: unknown"); n != len(stamps) {
			t.Errorf("pdfsig: wpisów typu unknown %d, znaczników %d\n%s", n, len(stamps), out)
		}
	}
	openssl, err := exec.LookPath("openssl")
	if err != nil {
		return
	}
	caPath := filepath.Join(dir, "ca.pem")
	os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Raw}), 0o644)
	for i, ts := range stamps {
		br := ts.byteRange
		data := append(append([]byte(nil), pdf[br[0]:br[0]+br[1]]...), pdf[br[2]:br[2]+br[3]]...)
		dataPath := filepath.Join(dir, "data"+strconv.Itoa(i))
		tokenPath := filepath.Join(dir, "token"+strconv.Itoa(i)+".der")
		os.WriteFile(dataPath, data, 0o644)
		os.WriteFile(tokenPath, ts.token, 0o644)
		out, err := exec.Command(openssl, "ts", "-verify", "-in", tokenPath, "-token_in", "-data", dataPath, "-CAfile", caPath).CombinedOutput()
		if err != nil || !strings.Contains(string(out), "Verification: OK") {
			t.Errorf("openssl ts -verify, znacznik dokumentu %d: %v\n%s", i+1, err, out)
		}
	}
}

func TestLevelBLTA(t *testing.T) {
	pki := newTestPKI(t)
	docs := sourceDocuments(t)
	for _, name := range []string{"plain", "pdfa2b", "pdfua"} {
		for _, kind := range []string{"rsa", "p256"} {
			t.Run(name+"-"+kind, func(t *testing.T) {
				signed, err := SignPDF(t.Context(), docs[name], pki.options(kind, LevelBLTA))
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.HasPrefix(signed, docs[name]) {
					t.Fatal("podpis zmienił bajty pliku wejściowego")
				}
				sigs := checkSignatures(t, signed, 1)
				checkLongTerm(t, pki, signed, sigs[0], kind)
				stamps := checkDocTimestamps(t, signed, 1)
				// kolejność: podpis, DSS, znacznik; znacznik obejmuje DSS, a DSS nie ma nowej aktualizacji
				dssAt := bytes.LastIndex(signed, []byte("/DSS"))
				if dssAt < sigs[0].byteRange[2]+sigs[0].byteRange[3] || dssAt > stamps[0].byteRange[1] {
					t.Errorf("DSS (%d) nie leży między podpisem a znacznikiem dokumentu (%d)", dssAt, stamps[0].byteRange[1])
				}
				if strings.Count(string(signed), "%%EOF") != strings.Count(string(docs[name]), "%%EOF")+3 {
					t.Error("oczekiwane trzy aktualizacje: podpis, DSS, znacznik dokumentu")
				}
				checkWithTools(t, signed, sigs, pki.root.cert, false)
				checkDocTimestampTools(t, signed, stamps, pki.root.cert)
				saveForInspection(t, "blta-"+name+"-"+kind, signed)
			})
		}
	}
}

// Odnowienie: drugi znacznik dokumentu od innego TSA. Przed nim DSS dostaje dane o ważności TSA
// pierwszego znacznika (ETSI EN 319 142-1 § 6.3 x); dane podpisu z DSS nie są pobierane ponownie.
func TestArchiveRenewal(t *testing.T) {
	pki := newTestPKI(t)
	lt, err := SignPDF(t.Context(), sourceDocuments(t)["pdfa2b"], pki.options("rsa", LevelBLT))
	if err != nil {
		t.Fatal(err)
	}
	pki.setTSA2(true)
	lta, err := AddDocumentTimestamp(t.Context(), lt, ArchiveOptions{TSA: pki.tsaClient(), Time: signingTime})
	if err != nil {
		t.Fatal(err)
	}
	// znacznik dokumentu od tsa2: jego certyfikat nie ma jeszcze danych o ważności
	if stamps := checkDocTimestamps(t, lta, 1); !stamps[0].tsa.Equal(pki.tsa2.cert) {
		t.Fatalf("znacznik od %q", stamps[0].tsa.Subject)
	}
	deadline, err := ArchiveDeadline(lta)
	if err != nil || !deadline.Equal(tsa2NotAfter) {
		t.Errorf("ArchiveDeadline %v %v, oczekiwane %v", deadline, err, tsa2NotAfter)
	}
	pki.setTSA2(false)
	ocspBefore, crlBefore := pki.count("ocsp"), pki.count("crl")
	renewed, err := AddDocumentTimestamp(t.Context(), lta, ArchiveOptions{TSA: pki.tsaClient(), Revocation: pki.revocationClient(), Time: signingTime})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(renewed, lta) {
		t.Fatal("odnowienie zmieniło bajty pliku")
	}
	if n := pki.count("ocsp") - ocspBefore; n != 1 {
		t.Errorf("żądań OCSP przy odnowieniu %d, oczekiwane 1 (tylko certyfikat tsa2)", n)
	}
	if n := pki.count("crl") - crlBefore; n != 0 {
		t.Errorf("żądań CRL przy odnowieniu %d, oczekiwane 0 (dane podpisu są w DSS)", n)
	}
	sigs := checkSignatures(t, renewed, 1)
	stamps := checkDocTimestamps(t, renewed, 2)
	if !stamps[1].tsa.Equal(pki.tsa.cert) {
		t.Errorf("drugi znacznik od %q", stamps[1].tsa.Subject)
	}
	certs, ocsps, _, vri := dssContents(t, renewed)
	if !containsDER(certs, pki.tsa2.cert.Raw) {
		t.Error("DSS bez certyfikatu tsa2")
	}
	covered := false
	for _, der := range ocsps {
		if status, _, err := checkOCSP(der, pki.tsa2.cert, pki.root.cert); err == nil && status == ocspGood {
			covered = true
		}
	}
	if !covered {
		t.Error("DSS bez odpowiedzi OCSP dla tsa2")
	}
	if len(vri) != 1 {
		t.Errorf("/VRI ma %d wpisów, oczekiwany 1 (odnowienie nie dodaje /VRI)", len(vri))
	}
	// DSS z danymi tsa2 leży między znacznikami
	if at := bytes.LastIndex(renewed, []byte("/DSS")); at < stamps[0].byteRange[2]+stamps[0].byteRange[3] || at > stamps[1].byteRange[1] {
		t.Error("DSS odnowienia nie leży między znacznikami")
	}
	checkWithTools(t, renewed, sigs, pki.root.cert, false)
	checkDocTimestampTools(t, renewed, stamps, pki.root.cert)
	if deadline, err := ArchiveDeadline(renewed); err != nil || !deadline.Equal(pki.tsa.cert.NotAfter) {
		t.Errorf("ArchiveDeadline po odnowieniu %v %v", deadline, err)
	}
	saveForInspection(t, "blta-renewed", renewed)
}

// B-T przedłużony do B-LT (AddValidationData) i do B-LTA (AddDocumentTimestamp); plik z certyfikacją
// P=1 przyjmuje znacznik dokumentu (§ 5.4.3).
func TestExtendExistingSignature(t *testing.T) {
	pki := newTestPKI(t)
	opts := pki.options("p256", LevelBT)
	opts.Certify = NoChanges
	bt, err := SignPDF(t.Context(), sourceDocuments(t)["pdfua"], opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveDeadline(bt); err != nil {
		t.Errorf("ArchiveDeadline B-T: %v", err)
	}
	lt, err := AddValidationData(t.Context(), bt, ArchiveOptions{Revocation: pki.revocationClient(), Time: signingTime})
	if err != nil {
		t.Fatal(err)
	}
	certs, ocsps, crls, _ := dssContents(t, lt)
	for _, c := range []*x509.Certificate{pki.signers["p256"].cert, pki.root.cert, pki.tsa.cert} {
		if !containsDER(certs, c.Raw) {
			t.Errorf("/Certs bez %q", c.Subject.CommonName)
		}
	}
	if len(ocsps) != 1 || len(crls) != 1 {
		t.Errorf("/OCSPs %d, /CRLs %d", len(ocsps), len(crls))
	}
	again, err := AddValidationData(t.Context(), lt, ArchiveOptions{Time: signingTime})
	if err != nil || !bytes.Equal(again, lt) {
		t.Errorf("drugie AddValidationData bez braków zmieniło plik (%v)", err)
	}
	lta, err := AddDocumentTimestamp(t.Context(), lt, ArchiveOptions{TSA: pki.tsaClient(), Time: signingTime})
	if err != nil {
		t.Fatal(err)
	}
	sigs := checkSignatures(t, lta, 1)
	stamps := checkDocTimestamps(t, lta, 1)
	checkWithTools(t, lta, sigs, pki.root.cert, false)
	checkDocTimestampTools(t, lta, stamps, pki.root.cert)
	if got := certification(t, lta, "Signature1"); got != NoChanges {
		t.Errorf("/P %d", got)
	}
	saveForInspection(t, "certify-P1-BLTA", lta)
}

func TestArchiveErrors(t *testing.T) {
	pki := newTestPKI(t)
	pdf := sourceDocuments(t)["plain"]
	if _, err := AddDocumentTimestamp(t.Context(), pdf, ArchiveOptions{}); !errors.Is(err, ErrNoTSA) {
		t.Errorf("bez TSA: %v", err)
	}
	if _, err := AddValidationData(t.Context(), pdf, ArchiveOptions{}); !errors.Is(err, ErrNoSignatures) {
		t.Errorf("bez podpisów: %v", err)
	}
	if _, err := ArchiveDeadline(pdf); !errors.Is(err, ErrNoTimestamp) {
		t.Errorf("ArchiveDeadline bez znaczników: %v", err)
	}
	bb, err := SignPDF(t.Context(), pdf, signOptions(identity(t, "rsa")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveDeadline(bb); !errors.Is(err, ErrNoTimestamp) {
		t.Errorf("ArchiveDeadline B-B: %v", err)
	}
	// B-B z urzędu testowego bez klienta odwołań i bez danych: brak danych o ważności dla DSS
	bbPKI, err := SignPDF(t.Context(), pdf, pki.options("rsa", LevelBB))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AddDocumentTimestamp(t.Context(), bbPKI, ArchiveOptions{TSA: pki.tsaClient()}); !errors.Is(err, ErrNoValidationData) {
		t.Errorf("B-B bez danych o ważności: %v", err)
	}
	// sam znacznik dokumentu na pliku bez podpisów jest dozwolony
	stamped, err := AddDocumentTimestamp(t.Context(), pdf, ArchiveOptions{TSA: pki.tsaClient(), Time: signingTime})
	if err != nil {
		t.Fatal(err)
	}
	checkDocTimestamps(t, stamped, 1)
	if deadline, err := ArchiveDeadline(stamped); err != nil || deadline.Before(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("ArchiveDeadline samego znacznika: %v %v", deadline, err)
	}
	pki.setTSAMode(tsaBadImprint)
	if _, err := AddDocumentTimestamp(t.Context(), pdf, ArchiveOptions{TSA: pki.tsaClient()}); !errors.Is(err, ErrTimestamp) {
		t.Errorf("zły imprint: %v", err)
	}
	pki.setTSAMode(tsaHuge)
	if _, err := AddDocumentTimestamp(t.Context(), pdf, ArchiveOptions{TSA: pki.tsaClient(), TimestampReserve: 2000}); !errors.Is(err, ErrReserveTooSmall) {
		t.Errorf("za mała rezerwa: %v", err)
	}
}

// archiveSeeds to pliki B-T, B-LTA i B-LTA po odnowieniu: wejście testu uszkodzeń i ziarna fuzzera.
func archiveSeeds(t testing.TB) [][]byte {
	t.Helper()
	pki := newTestPKI(t)
	ctx := context.Background()
	// mały plik i mała rezerwa na tokeny: duże wejścia (dziesiątki kB zer w /Contents) zatrzymują
	// mutator fuzzera Go
	pdf := handWrittenPDF()
	small := func(o Options) Options { o.TimestampReserve = 2048; return o }
	bt, err := SignPDF(ctx, pdf, small(pki.options("p256", LevelBT)))
	if err != nil {
		t.Fatal(err)
	}
	lta, err := SignPDF(ctx, pdf, small(pki.options("rsa", LevelBLTA)))
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := AddDocumentTimestamp(ctx, lta, ArchiveOptions{TSA: pki.tsaClient(), Revocation: pki.revocationClient(), TimestampReserve: 2048})
	if err != nil {
		t.Fatal(err)
	}
	return [][]byte{bt, lta, renewed}
}

// Uszkodzone pliki z podpisami i znacznikami: odczyt istniejących podpisów daje błąd albo wynik, nigdy
// panikę.
func TestArchiveDamagedInputDoesNotPanic(t *testing.T) {
	for _, pdf := range archiveSeeds(t) {
		for cut := 0; cut < len(pdf); cut += 97 {
			damaged := append([]byte(nil), pdf...)
			for k := cut; k < len(damaged) && k < cut+8; k++ {
				damaged[k] ^= 0x5a
			}
			for _, in := range [][]byte{pdf[:cut], damaged} {
				ArchiveDeadline(in)
				AddValidationData(t.Context(), in, ArchiveOptions{})
			}
		}
	}
}

// FuzzArchiveInventory: odczyt podpisów, tokenów i DSS z dowolnych bajtów (bez sieci: bez Revocation
// i bez TSA) nie panikuje. Ziarna leżą w testdata/fuzz/FuzzArchiveInventory (pliki z archiveSeeds,
// zapisane przez TestWriteArchiveSeeds), bo generowanie kluczy testowego urzędu w każdym procesie
// fuzzera z instrumentacją trwa minuty.
func FuzzArchiveInventory(f *testing.F) {
	f.Fuzz(func(t *testing.T, pdf []byte) {
		ArchiveDeadline(pdf)
		AddValidationData(context.Background(), pdf, ArchiveOptions{})
	})
}

// TestWriteArchiveSeeds zapisuje ziarna FuzzArchiveInventory, gdy GOPDFGO_WRITE_FUZZ_SEEDS=1.
func TestWriteArchiveSeeds(t *testing.T) {
	if os.Getenv("GOPDFGO_WRITE_FUZZ_SEEDS") != "1" {
		t.Skip("GOPDFGO_WRITE_FUZZ_SEEDS nie ustawione")
	}
	dir := filepath.Join("testdata", "fuzz", "FuzzArchiveInventory")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, pdf := range archiveSeeds(t) {
		body := "go test fuzz v1\n[]byte(" + strconv.Quote(string(pdf)) + ")\n"
		if err := os.WriteFile(filepath.Join(dir, "seed-"+strconv.Itoa(i)), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
