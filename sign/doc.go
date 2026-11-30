// Package sign signs finished PDF files with a PAdES digital signature (ETSI EN 319 142-1).
//
// The package is optional (ADR 0049, 0050): the gopdfgo core does not import it, so a program that
// does not import it has no signing code in its binary. The CMS signature (RFC 5652) is detached, SHA-256,
// with the signed attributes content-type, message-digest and signing-certificate-v2, in an invisible
// signature field on the first page or in an existing empty field named by Options.FieldName.
// The signature is appended as an incremental update, so it works on any valid, unencrypted PDF
// (also tagged, PDF/A-2, PDF/A-3, Factur-X and already signed) and does not break earlier signatures.
// The package does not read keys from files: the caller supplies the key and the certificate; reading PKCS#12
// and PEM files is provided by the separate package sign/keyfile (used by the gopdfgo-sign command, ADR 0051).
//
// Visible field: an HTML element with the attribute data-pdf-signature="Name" gets, at rendering time, an empty
// signature field on the rectangle of its box (the gopdfgo core, without any code of this package; in a tagged
// PDF the widget has a Form structure element). Signing in that field:
//
//	opts.FieldName = "Name"
//	signed, err := sign.SignPDF(ctx, result.PDF, opts)
//
// The field gets /V; the widget, the page and the field's appearance stay unchanged: what shows at the signature's
// place is the element's HTML content. An unknown name gives ErrUnknownField, a signed field ErrFieldNotEmpty.
//
// Levels (Options.Level):
//
//   - LevelBB (the default): the signature alone; no network connections.
//   - LevelBT: the signature and an RFC 3161 timestamp of the signature value (the unsigned attribute
//     signature-time-stamp-token) from Options.TSA.
//   - LevelBLT: like LevelBT, plus a second incremental update with the DSS dictionary
//     (ISO 32000-2 § 12.8.4.3): certificates, OCSP responses and CRLs for the signing
//     certificate, the TSA certificate and their issuers, with the signature's /VRI entry.
//   - LevelBLTA: like LevelBLT, plus a third update with a document timestamp (/Type /DocTimeStamp,
//     /SubFilter /ETSI.RFC3161) from Options.TSA over the whole file, the DSS included.
//
// Long-term archiving (PAdES B-LTA, ETSI EN 319 142-1 § 6.3). AddDocumentTimestamp adds a document timestamp
// to an already signed file. It first adds, in a DSS update, the validation data of every signature,
// signature timestamp and earlier document timestamp that the file does not have yet. It turns B-LT
// signatures into B-LTA, and renews the archive timestamp. ArchiveDeadline gives the date before which
// the next one should be added: the earliest expiry in the certificate chain of the last timestamp's TSA.
// The library has no clock or scheduler; the application keeps the date and calls AddDocumentTimestamp in time:
//
//	deadline, err := sign.ArchiveDeadline(archived)
//	// … some time before deadline:
//	renewed, err := sign.AddDocumentTimestamp(ctx, archived, sign.ArchiveOptions{
//		TSA:        sign.TSAClient{URL: "https://tsa.example/rfc3161", HTTPClient: client},
//		Revocation: sign.RevocationClient{HTTPClient: client},
//	})
//
// AddValidationData adds only the DSS update, e.g. to extend existing B-T signatures to B-LT. Both read
// the certificates of the existing signatures and tokens but do not verify those signatures.
//
// The package connects to the network only through clients passed explicitly: Options.TSA (TimestampAuthority,
// e.g. a TSAClient with an address and an *http.Client) and Options.Revocation (RevocationFetcher, e.g.
// a RevocationClient, which takes the OCSP and CRL addresses from the certificates). The responses are checked
// by the package itself (status, digest, nonce, TSA and responder signatures, certificate status), so a custom
// implementation of these interfaces handles transport only. ctx aborts connections and signing (ContextSigner).
//
// PAdES B-B signature:
//
//	result, err := htmlpdf.Render(ctx, html, htmlpdf.Options{Fonts: fonts, Conformance: htmlpdf.PDFA2b})
//	if err != nil {
//		return err
//	}
//	// key: *rsa.PrivateKey or *ecdsa.PrivateKey (or any crypto.Signer, e.g. an HSM)
//	// cert: the *x509.Certificate matching the key; chain: intermediate certificates
//	signed, err := sign.SignPDF(ctx, result.PDF, sign.Options{
//		Signer:      key,
//		Certificate: cert,
//		Chain:       chain,
//		Reason:      "Document approval",
//		Location:    "Warsaw",
//	})
//
// PAdES B-T (timestamp):
//
//	client := &http.Client{Timeout: 30 * time.Second}
//	signed, err := sign.SignPDF(ctx, result.PDF, sign.Options{
//		Signer:      key,
//		Certificate: cert,
//		Chain:       chain,
//		Level:       sign.LevelBT,
//		TSA:         sign.TSAClient{URL: "https://tsa.example/rfc3161", HTTPClient: client},
//	})
//
// PAdES B-LT with validation data fetched from the network (OCSP from authorityInfoAccess, CRL
// from cRLDistributionPoints). Chain should reach the root, and the issuer certificates of the TSA
// certificate are supplied in ValidationData.Certificates:
//
//	signed, err := sign.SignPDF(ctx, result.PDF, sign.Options{
//		Signer:         key,
//		Certificate:    cert,
//		Chain:          []*x509.Certificate{intermediate, root},
//		Level:          sign.LevelBLT,
//		TSA:            sign.TSAClient{URL: "https://tsa.example/rfc3161", HTTPClient: client},
//		Revocation:     sign.RevocationClient{HTTPClient: client},
//		ValidationData: sign.ValidationData{Certificates: []*x509.Certificate{tsaCA}},
//	})
//
// PAdES B-LT offline: OCSP responses and CRLs fetched earlier (DER) instead of Revocation;
// missing data for any of the certificates gives ErrNoValidationData:
//
//	opts.Revocation = nil
//	opts.ValidationData = sign.ValidationData{
//		Certificates:  []*x509.Certificate{tsaCA},
//		OCSPResponses: [][]byte{signerOCSP},
//		CRLs:          [][]byte{caCRL},
//	}
//
// Certification signature (ISO 32000-1 § 12.8.2.2): Options.Certify makes the signature a certification
// signature with a /DocMDP reference and the catalog's /Perms entry. It must be the first signature of the file
// (ErrCertifyNotFirst). NoChanges allows no later changes, FormFilling allows filling in forms and signing existing
// signature fields, Annotations also allows annotations:
//
//	opts.Certify = sign.NoChanges
//	certified, err := sign.SignPDF(ctx, result.PDF, opts)
//
// SignPDF respects the restrictions already in a file. After NoChanges any further signature gives ErrCertified.
// After FormFilling or Annotations only an existing empty field (Options.FieldName) can be signed, because a new
// invisible field is a new annotation. A field locked by an earlier signature's /FieldMDP gives ErrFieldLocked.
// Validation data (B-LT) and document timestamps are not restricted by /DocMDP (ETSI EN 319 142-1
// § 5.4.2.3, § 5.4.3), so every level works with every certification level. The package only reads these
// entries; it does not verify earlier signatures.
//
// An external signer (HSM, smart card, remote qualified signature) implements crypto.Signer:
// Public returns the public key from the certificate, and Sign(rand, digest, crypto.SHA256) receives the
// SHA-256 digest of the signed attributes and returns an RSA PKCS#1 v1.5 signature or an ECDSA one in DER.
// A signer that also implements ContextSigner receives ctx in SignContext. SignPDF verifies the signature
// with the key from the certificate before writing it.
//
// At level B-LT the last update of the file (DSS) lies outside the signature's /ByteRange, as
// ISO 32000-2 § 12.8.4.3 provides; PAdES validators treat it as permitted, while pdfsig (Poppler)
// shows "Not total document signed" next to the signature.
// pdfsig 26.10 does not know /SubFilter /ETSI.RFC3161 and lists document timestamps as "Signature Type:
// unknown"; the EU DSS validator recognises them (PAdES-BASELINE-LTA).
package sign
