package sign

// Znacznik czasu dokumentu i odnowienie archiwalne (PAdES B-LTA, ETSI EN 319 142-1 § 5.4.3 i § 6.3,
// ADR 0056 runda B). Przed każdym znacznikiem dokumentu DSS dostaje dane o ważności wszystkiego, co
// w pliku jest i jeszcze ich nie ma: certyfikatów podpisów, certyfikatów TSA znaczników podpisów
// i wcześniejszych znaczników dokumentu (§ 6.3 x). Istniejące podpisy i tokeny są tylko odczytywane
// strukturalnie (certyfikaty, identyfikator podpisującego, genTime); ich podpisów pakiet nie sprawdza.

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/asn1"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"time"
)

var (
	// ErrNoSignatures: the file has no signature or timestamp to add validation data for.
	ErrNoSignatures = errors.New("sign: no signatures in the file")
	// ErrNoTimestamp: the file has no timestamp (ArchiveDeadline).
	ErrNoTimestamp = errors.New("sign: no timestamp in the file")
	// ErrUnsupportedSignature: a signature of the file has no /SubFilter or one other than
	// ETSI.CAdES.detached, adbe.pkcs7.detached and ETSI.RFC3161, so its certificates cannot be read and the
	// validation data would be incomplete.
	ErrUnsupportedSignature = errors.New("sign: unsupported signature format")
)

// ArchiveOptions describes the validation data and the document timestamp added to an already signed file
// by AddDocumentTimestamp and AddValidationData.
type ArchiveOptions struct {
	// TSA is the timestamp provider of the document timestamp; required by AddDocumentTimestamp, unused by
	// AddValidationData.
	TSA TimestampAuthority
	// TimestampReserve is the number of bytes reserved for the document timestamp token; zero means
	// DefaultTimestampReserve.
	TimestampReserve int
	// Revocation fetches the validation data missing from the file (e.g. a RevocationClient); nil means no
	// connections: the data must then be in the file's DSS or in ValidationData.
	Revocation RevocationFetcher
	// ValidationData is certificates, OCSP responses and CRLs given directly.
	ValidationData ValidationData
	// Time is the time written to the new file identifier (/ID); zero means time.Now(). The time of the
	// document timestamp is the one in the token.
	Time time.Time
}

// AddDocumentTimestamp adds a document timestamp to a signed (or unsigned) PDF file, making its signatures
// PAdES B-LTA (ETSI EN 319 142-1 § 6.3), or renewing an earlier document timestamp before its TSA certificate
// expires or its algorithms weaken (ArchiveDeadline gives the date).
//
// First, when something is missing, an incremental update with the DSS dictionary gets the validation data
// (certificates, OCSP responses, CRLs) of every signing certificate, every TSA certificate of the
// signature timestamps and of the earlier document timestamps, and of their issuers. Data already in the
// file's DSS is reused, so certificates that have expired since need no new responses; only for the TSA
// certificates of earlier document timestamps is fresh data fetched first (with Revocation), since the
// data already in the file predates those timestamps. Then a second
// update adds an invisible signature field with a /DocTimeStamp dictionary (/SubFilter /ETSI.RFC3161)
// whose /Contents is an RFC 3161 token over all the bytes of the file except the token itself.
//
// Document timestamps are not restricted by a certification signature (/DocMDP, ETSI EN 319 142-1 § 5.4.3).
// The package does not verify the existing signatures; it only reads their certificates.
func AddDocumentTimestamp(ctx context.Context, pdf []byte, opts ArchiveOptions) ([]byte, error) {
	if opts.TSA == nil {
		return nil, ErrNoTSA
	}
	out, _, err := addValidation(ctx, pdf, opts)
	if err != nil {
		return nil, err
	}
	return appendDocumentTimestamp(ctx, out, opts)
}

// AddValidationData adds a DSS dictionary update with the validation data of the file's signatures and
// timestamps that is not yet in the file (e.g. extending PAdES B-T signatures to B-LT). It returns the
// input unchanged when nothing is missing, and ErrNoSignatures for a file without signatures.
func AddValidationData(ctx context.Context, pdf []byte, opts ArchiveOptions) ([]byte, error) {
	out, found, err := addValidation(ctx, pdf, opts)
	if err == nil && !found {
		return nil, ErrNoSignatures
	}
	return out, err
}

// ArchiveDeadline returns the earliest NotAfter in the certificate chain of the TSA of the last document
// timestamp, or, in a file without document timestamps, of the TSAs of all signature timestamps. A new
// document timestamp (AddDocumentTimestamp) should be added before that date. Certificates are looked up
// in the tokens and the file's DSS; ErrNoTimestamp means the file has no timestamp.
func ArchiveDeadline(pdf []byte) (time.Time, error) {
	f, err := readPDF(pdf)
	if err != nil {
		return time.Time{}, err
	}
	inv, err := readInventory(f)
	if err != nil {
		return time.Time{}, err
	}
	var tokens []*fileToken
	if n := len(inv.docTimestamps); n > 0 {
		tokens = inv.docTimestamps[n-1:]
	} else {
		for _, s := range inv.signatures {
			tokens = append(tokens, s.timestamps...)
		}
	}
	if len(tokens) == 0 {
		return time.Time{}, ErrNoTimestamp
	}
	c := &collector{pool: inv.pool}
	var deadline time.Time
	for _, tok := range tokens {
		cert := tok.signer
		for depth := 0; cert != nil && depth < 16; depth++ {
			if deadline.IsZero() || cert.NotAfter.Before(deadline) {
				deadline = cert.NotAfter
			}
			if selfSigned(cert) {
				break
			}
			cert = c.issuerOf(cert)
		}
	}
	return deadline, nil
}

// fileSignature to podpis CMS odczytany z pliku: certyfikat podpisującego, certyfikaty z podpisu
// i tokeny atrybutu signature-time-stamp-token.
type fileSignature struct {
	signer     *x509.Certificate
	timestamps []*fileToken
}

// fileToken to token RFC 3161 odczytany z pliku (znacznik podpisu albo dokumentu).
type fileToken struct {
	signer  *x509.Certificate
	genTime time.Time
}

// inventory to podpisy i znaczniki pliku w kolejności /ByteRange oraz wszystkie znalezione certyfikaty
// (z podpisów, tokenów i /Certs słownika DSS) i dane o ważności z DSS.
type inventory struct {
	signatures    []*fileSignature
	docTimestamps []*fileToken
	pool          []*x509.Certificate
	dss           ValidationData
}

// readInventory odczytuje podpisy (/SubFilter /ETSI.CAdES.detached i /adbe.pkcs7.detached) oraz znaczniki
// dokumentu (/ETSI.RFC3161) z pól podpisu i dane słownika DSS. Podpis bez /SubFilter (wpis opcjonalny,
// ISO 32000-1 tabela 252) albo z innym to błąd: pominięty po cichu dawałby niepełny DSS.
func readInventory(f *pdfFile) (*inventory, error) {
	inv := &inventory{}
	rootObj, err := f.resolve(f.trailer.get("Root"))
	if err != nil {
		return nil, err
	}
	root, ok := rootObj.(*pdfDict)
	if !ok {
		return nil, malformed("catalog is not a dictionary")
	}
	if err := inv.readDSS(f, root); err != nil {
		return nil, err
	}
	formObj, err := f.resolve(root.get("AcroForm"))
	if err != nil {
		return nil, err
	}
	form, _ := formObj.(*pdfDict)
	if form == nil {
		return inv, nil
	}
	type entry struct {
		at   int
		sig  *fileSignature
		tok  *fileToken
		name string
	}
	var entries []entry
	var walkErr error
	err = walkFields(f, form, func(full string, _ pdfRef, field *pdfDict, ft pdfObject) bool {
		if ft != pdfName("Sig") || !hasValue(field) {
			return true
		}
		sigObj, err := f.resolve(field.get("V"))
		if err != nil {
			walkErr = err
			return false
		}
		sig, ok := sigObj.(*pdfDict)
		if !ok {
			return true
		}
		contents, _ := sig.get("Contents").(pdfString)
		der := trimPadding(contents)
		at := 0
		if br, ok := sig.get("ByteRange").(pdfArray); ok && len(br) == 4 {
			at = f.intValue(br[1])
		}
		subFilter, err := f.resolve(sig.get("SubFilter"))
		if err != nil {
			walkErr = err
			return false
		}
		switch subFilter {
		case pdfName("ETSI.RFC3161"):
			tok, err := readToken(der, inv.pool)
			if err != nil {
				walkErr = fmt.Errorf("sign: document timestamp in field %q: %w", full, err)
				return false
			}
			inv.pool = append(inv.pool, tok.certs...)
			entries = append(entries, entry{at: at, tok: &tok.fileToken, name: full})
		case pdfName("ETSI.CAdES.detached"), pdfName("adbe.pkcs7.detached"):
			s, certs, err := readSignature(der, inv.pool)
			if err != nil {
				walkErr = fmt.Errorf("sign: signature in field %q: %w", full, err)
				return false
			}
			inv.pool = append(inv.pool, certs...)
			entries = append(entries, entry{at: at, sig: s, name: full})
		default:
			reason := "no /SubFilter"
			if name, ok := subFilter.(pdfName); ok {
				reason = "/SubFilter /" + string(name)
			}
			walkErr = fmt.Errorf("%w: field %q: %s", ErrUnsupportedSignature, full, reason)
			return false
		}
		return true
	})
	if err == nil {
		err = walkErr
	}
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return a.at - b.at })
	for _, e := range entries {
		if e.sig != nil {
			inv.signatures = append(inv.signatures, e.sig)
		} else {
			inv.docTimestamps = append(inv.docTimestamps, e.tok)
		}
	}
	return inv, nil
}

// readDSS odczytuje certyfikaty, odpowiedzi OCSP i listy CRL słownika DSS katalogu.
func (inv *inventory) readDSS(f *pdfFile, root *pdfDict) error {
	dssObj, err := f.resolve(root.get("DSS"))
	if err != nil {
		return err
	}
	dss, ok := dssObj.(*pdfDict)
	if !ok {
		return nil
	}
	streams := func(key pdfName) [][]byte {
		obj, err := f.resolve(dss.get(key))
		if err != nil {
			return nil
		}
		list, _ := obj.(pdfArray)
		var out [][]byte
		for _, item := range list {
			s, err := f.resolve(item)
			if err != nil {
				continue
			}
			if stream, ok := s.(*pdfStream); ok {
				if data, err := f.decodeStream(stream); err == nil {
					out = append(out, data)
				}
			}
		}
		return out
	}
	for _, der := range streams("Certs") {
		if cert, err := x509.ParseCertificate(der); err == nil {
			inv.pool = append(inv.pool, cert)
			inv.dss.Certificates = append(inv.dss.Certificates, cert)
		}
	}
	inv.dss.OCSPResponses = streams("OCSPs")
	inv.dss.CRLs = streams("CRLs")
	return nil
}

// trimPadding odcina zera dopełnienia /Contents po strukturze DER.
func trimPadding(contents []byte) []byte {
	var v asn1.RawValue
	if _, err := asn1.Unmarshal(contents, &v); err != nil {
		return contents
	}
	return v.FullBytes
}

// parsedSignedData to SignedData odczytane bez sprawdzania podpisu: certyfikaty i podpisujący.
type parsedSignedData struct {
	sd     *signedDataASN
	signer *x509.Certificate
	certs  []*x509.Certificate
}

// readSignedData odczytuje ContentInfo z SignedData i jego jedyny (albo pierwszy) SignerInfo. Podpisujący
// jest szukany wśród certyfikatów SignedData i w pool.
func readSignedData(der []byte, pool []*x509.Certificate) (*parsedSignedData, error) {
	var ci contentInfoASN
	if _, err := asn1.Unmarshal(der, &ci); err != nil || !ci.ContentType.Equal(oidSignedData) {
		return nil, errors.New("not a ContentInfo with SignedData")
	}
	var sd signedDataASN
	if _, err := asn1.Unmarshal(ci.Content.Bytes, &sd); err != nil {
		return nil, fmt.Errorf("SignedData: %v", err)
	}
	if len(sd.SignerInfos) == 0 {
		return nil, errors.New("SignedData without SignerInfo")
	}
	var certs []*x509.Certificate
	if len(sd.Certificates.Bytes) > 0 {
		parsed, err := x509.ParseCertificates(sd.Certificates.Bytes)
		if err != nil {
			return nil, fmt.Errorf("certificates: %v", err)
		}
		certs = parsed
	}
	signer := findSigner(sd.SignerInfos[0].SID, append(append([]*x509.Certificate(nil), certs...), pool...))
	if signer == nil {
		return nil, errors.New("no certificate of the signer (neither in the signature nor in the file's DSS)")
	}
	return &parsedSignedData{sd: &sd, signer: signer, certs: certs}, nil
}

// parsedToken to token RFC 3161 z certyfikatami.
type parsedToken struct {
	fileToken
	certs []*x509.Certificate
}

func readToken(der []byte, pool []*x509.Certificate) (*parsedToken, error) {
	p, err := readSignedData(der, pool)
	if err != nil {
		return nil, err
	}
	if !p.sd.EncapContentInfo.EContentType.Equal(oidTSTInfo) {
		return nil, errors.New("token content is not TSTInfo")
	}
	info, err := parseTSTInfo(p.sd.EncapContentInfo.EContent)
	if err != nil {
		return nil, err
	}
	return &parsedToken{fileToken: fileToken{signer: p.signer, genTime: info.genTime}, certs: p.certs}, nil
}

// readSignature odczytuje podpis CMS i tokeny jego atrybutu signature-time-stamp-token (RFC 3161
// dodatek A; atrybut może mieć kilka wartości i występować kilka razy). Zwraca też wszystkie certyfikaty.
func readSignature(der []byte, pool []*x509.Certificate) (*fileSignature, []*x509.Certificate, error) {
	p, err := readSignedData(der, pool)
	if err != nil {
		return nil, nil, err
	}
	s := &fileSignature{signer: p.signer}
	all := append([]*x509.Certificate(nil), p.certs...)
	for rest := p.sd.SignerInfos[0].UnsignedAttrs.Bytes; len(rest) > 0; {
		var a attributeASN
		if rest, err = asn1.Unmarshal(rest, &a); err != nil {
			return nil, nil, fmt.Errorf("unsigned attributes: %v", err)
		}
		if !a.Type.Equal(oidSignatureTimeStampToken) {
			continue
		}
		for values := a.Values.Bytes; len(values) > 0; {
			var v asn1.RawValue
			if values, err = asn1.Unmarshal(values, &v); err != nil {
				return nil, nil, fmt.Errorf("signature-time-stamp-token: %v", err)
			}
			tok, err := readToken(v.FullBytes, append(all, pool...))
			if err != nil {
				return nil, nil, fmt.Errorf("signature timestamp: %w", err)
			}
			s.timestamps = append(s.timestamps, &tok.fileToken)
			all = append(all, tok.certs...)
		}
	}
	return s, all, nil
}

// addValidation dopisuje DSS z brakującymi danymi o ważności podpisów i znaczników pliku. Zwraca
// wejście bez zmian, gdy niczego nie brakuje; found mówi, czy plik ma jakikolwiek podpis albo znacznik.
func addValidation(ctx context.Context, pdf []byte, opts ArchiveOptions) (out []byte, found bool, err error) {
	f, err := readPDF(pdf)
	if err != nil {
		return nil, false, err
	}
	if f.trailer.get("Encrypt") != nil {
		return nil, false, ErrEncrypted
	}
	inv, err := readInventory(f)
	if err != nil {
		return nil, false, err
	}
	var targets []*x509.Certificate
	for _, s := range inv.signatures {
		targets = append(targets, s.signer)
		for _, tok := range s.timestamps {
			targets = append(targets, tok.signer)
		}
	}
	fresh := map[string]bool{}
	for _, tok := range inv.docTimestamps {
		targets = append(targets, tok.signer)
		fresh[string(tok.signer.Raw)] = true
	}
	if len(targets) == 0 {
		return pdf, false, nil
	}
	// dane z DSS pliku mają pierwszeństwo: certyfikat, który od tego czasu wygasł, nie potrzebuje
	// nowej odpowiedzi OCSP ani listy CRL
	given := ValidationData{
		Certificates:  append(append([]*x509.Certificate(nil), inv.dss.Certificates...), opts.ValidationData.Certificates...),
		OCSPResponses: append(append([][]byte(nil), inv.dss.OCSPResponses...), opts.ValidationData.OCSPResponses...),
		CRLs:          append(append([][]byte(nil), inv.dss.CRLs...), opts.ValidationData.CRLs...),
	}
	c := &collector{ctx: ctx, given: given, fetcher: opts.Revocation, done: map[string]bool{}, fresh: fresh}
	c.pool = append(append(c.pool, inv.pool...), opts.ValidationData.Certificates...)
	for _, cert := range targets {
		if err := c.cover(cert); err != nil {
			return nil, true, err
		}
	}
	if !missing(c.out.certs, certsDER(inv.dss.Certificates)) && !missing(c.out.ocsps, inv.dss.OCSPResponses) &&
		!missing(c.out.crls, inv.dss.CRLs) {
		return pdf, true, nil
	}
	when := opts.Time
	if when.IsZero() {
		when = time.Now()
	}
	out, err = appendDSS(pdf, nil, &c.out, when)
	return out, true, err
}

// missing mówi, czy items ma element spoza have.
func missing(items, have [][]byte) bool {
	for _, item := range items {
		if !slices.ContainsFunc(have, func(h []byte) bool { return bytes.Equal(h, item) }) {
			return true
		}
	}
	return false
}

func certsDER(certs []*x509.Certificate) [][]byte {
	out := make([][]byte, len(certs))
	for i, c := range certs {
		out[i] = c.Raw
	}
	return out
}

// appendDocumentTimestamp dopisuje aktualizację z niewidocznym polem i słownikiem znacznika dokumentu
// (ETSI EN 319 142-1 § 5.4.3) i wpisuje token RFC 3161 skrótu bajtów /ByteRange.
func appendDocumentTimestamp(ctx context.Context, pdf []byte, opts ArchiveOptions) ([]byte, error) {
	when := opts.Time
	if when.IsZero() {
		when = time.Now()
	}
	reserve := opts.TimestampReserve
	if reserve <= 0 {
		reserve = DefaultTimestampReserve
	}
	f, err := readPDF(pdf)
	if err != nil {
		return nil, err
	}
	if f.trailer.get("Encrypt") != nil {
		return nil, ErrEncrypted
	}
	update, err := prepareUpdate(f, Options{}, docTimestampDict(reserve), when, false)
	if err != nil {
		return nil, err
	}
	out, slot, err := writeUpdate(f, update, reserve)
	if err != nil {
		return nil, err
	}
	ts, err := requestTimestamp(ctx, opts.TSA, slot.digest, opts.ValidationData.Certificates)
	if err != nil {
		return nil, err
	}
	if len(ts.token) > reserve {
		return nil, fmt.Errorf("%w: document timestamp token has %d B, %d B reserved; increase TimestampReserve",
			ErrReserveTooSmall, len(ts.token), reserve)
	}
	hex.Encode(out[slot.contentsAt+1:], ts.token)
	return out, nil
}

// docTimestampDict zapisuje słownik znacznika dokumentu: /Type /DocTimeStamp, /SubFilter /ETSI.RFC3161,
// /V 0, bez /M, /Name, /Reason, /Location i /ContactInfo (§ 5.4.3: nie powinny występować) oraz bez /Cert,
// /Reference, /Changes, /R, /Prop_AuthTime i /Prop_AuthType (nie mogą występować).
func docTimestampDict(reserve int) []byte {
	var sig bytes.Buffer
	sig.WriteString("<< /Type /DocTimeStamp /Filter /Adobe.PPKLite /SubFilter /ETSI.RFC3161 ")
	sig.WriteString(byteRangeKey + "0 0 0 0" + string(bytes.Repeat([]byte(" "), byteRangeWidth-7)) + "] ")
	sig.WriteString(contentsKey[:len(contentsKey)-1])
	sig.WriteByte('<')
	sig.Write(bytes.Repeat([]byte("0"), 2*reserve))
	sig.WriteString("> /V 0 >>")
	return sig.Bytes()
}
