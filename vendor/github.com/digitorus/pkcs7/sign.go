package pkcs7

import (
	"bytes"
	"crypto"
	"crypto/dsa"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"
)

// SignedData is an opaque data structure for creating signed data payloads
type SignedData struct {
	sd                  signedData
	certs               []*x509.Certificate
	data, messageDigest []byte
	digestOid           asn1.ObjectIdentifier
	encryptionOid       asn1.ObjectIdentifier
}

// NewSignedData takes data and initializes a PKCS7 SignedData struct that is
// ready to be signed via AddSigner. The digest algorithm is set to SHA1 by default
// and can be changed by calling SetDigestAlgorithm.
func NewSignedData(data []byte) (*SignedData, error) {
	content, err := asn1.Marshal(data)
	if err != nil {
		return nil, err
	}
	ci := contentInfo{
		ContentType: OIDData,
		Content:     asn1.RawValue{Class: 2, Tag: 0, Bytes: content, IsCompound: true},
	}
	sd := signedData{
		ContentInfo: ci,
		Version:     1,
	}
	return &SignedData{sd: sd, data: data, digestOid: OIDDigestAlgorithmSHA1}, nil
}

// SignerInfoConfig are optional values to include when adding a signer
type SignerInfoConfig struct {
	ExtraSignedAttributes   []Attribute
	ExtraUnsignedAttributes []Attribute
	SkipCertificates        bool
	// SkipSigningTime omits the signing-time signed attribute, dropping any
	// signing-time entry found in ExtraSignedAttributes, as required by
	// ETSI EN 319 142-1. Otherwise, the first explicit signing-time entry
	// replaces the default and any additional entries are ignored.
	SkipSigningTime bool
}

// SignatureAlgorithmSigner is a crypto.Signer that tells which signature
// algorithm it signs with. A signer whose X509SignatureAlgorithm is
// SHA256WithRSAPSS, SHA384WithRSAPSS or SHA512WithRSAPSS, such as an RSA key
// in an HSM that only signs RSASSA-PSS, signs and is declared as
// id-RSASSA-PSS: MGF1 over the digest algorithm and a salt as long as its
// hash (RFC 4056). Its hash must match the digest algorithm. Any other
// signer with an RSA key signs PKCS #1 v1.5.
type SignatureAlgorithmSigner interface {
	crypto.Signer
	X509SignatureAlgorithm() x509.SignatureAlgorithm
}

type signedData struct {
	Version                    int                        `asn1:"default:1"`
	DigestAlgorithmIdentifiers []pkix.AlgorithmIdentifier `asn1:"set"`
	ContentInfo                contentInfo
	Certificates               rawCertificates        `asn1:"optional,tag:0"`
	CRLs                       []pkix.CertificateList `asn1:"optional,tag:1"`
	SignerInfos                []signerInfo           `asn1:"set"`
}

type signerInfo struct {
	Version                   int `asn1:"default:1"`
	IssuerAndSerialNumber     issuerAndSerial
	DigestAlgorithm           pkix.AlgorithmIdentifier
	AuthenticatedAttributes   []attribute `asn1:"optional,omitempty,tag:0"`
	DigestEncryptionAlgorithm pkix.AlgorithmIdentifier
	EncryptedDigest           []byte
	UnauthenticatedAttributes []attribute `asn1:"optional,omitempty,tag:1"`
}

type cmsSigningMode uint8

const (
	cmsSigningModePreHashed cmsSigningMode = iota
	cmsSigningModeDSA
	cmsSigningModeEd25519
	cmsSigningModeMLDSA
	cmsSigningModeRSAPSS
)

type cmsSignerAlgorithm struct {
	digestOID           asn1.ObjectIdentifier
	signatureOID        asn1.ObjectIdentifier
	mode                cmsSigningMode
	signatureParameters asn1.RawValue
}

type attribute struct {
	Type  asn1.ObjectIdentifier
	Value asn1.RawValue `asn1:"set"`
}

func marshalAttributes(attrs []attribute) ([]byte, error) {
	encodedAttributes, err := asn1.Marshal(struct {
		A []attribute `asn1:"set"`
	}{A: attrs})
	if err != nil {
		return nil, err
	}

	// Remove the leading sequence octets
	var raw asn1.RawValue
	if _, err := asn1.Unmarshal(encodedAttributes, &raw); err != nil {
		return nil, err
	}
	return raw.Bytes, nil
}

type rawCertificates struct {
	Raw asn1.RawContent
}

type issuerAndSerial struct {
	IssuerName   asn1.RawValue
	SerialNumber *big.Int
}

// SetDigestAlgorithm sets the digest algorithm to be used in the signing process.
//
// This should be called before adding signers
func (sd *SignedData) SetDigestAlgorithm(d asn1.ObjectIdentifier) {
	sd.digestOid = d
}

// SetEncryptionAlgorithm sets the encryption algorithm to be used in the signing process.
//
// This should be called before adding signers
func (sd *SignedData) SetEncryptionAlgorithm(d asn1.ObjectIdentifier) {
	sd.encryptionOid = d
}

// AddSigner is a wrapper around AddSignerChain() that adds a signer without any parent. The signer can
// either be a crypto.Signer or crypto.PrivateKey.
func (sd *SignedData) AddSigner(ee *x509.Certificate, keyOrSigner interface{}, config SignerInfoConfig) error {
	var parents []*x509.Certificate
	return sd.AddSignerChain(ee, keyOrSigner, parents, config)
}

// AddSignerChain signs attributes about the content and adds certificates
// and signers infos to the Signed Data. The certificate and private key
// of the end-entity signer are used to issue the signature, and any
// parent of that end-entity that need to be added to the list of
// certifications can be specified in the parents slice.
//
// The signature algorithm used to hash the data is the one of the end-entity
// certificate. The signer can be either a crypto.Signer or crypto.PrivateKey.
// When the end-entity certificate has an RSA key, a signature that does not
// verify against it under the scheme pkcs7 asked the signer for returns an
// error.
func (sd *SignedData) AddSignerChain(ee *x509.Certificate, keyOrSigner interface{}, parents []*x509.Certificate, config SignerInfoConfig) error {
	algorithm, err := getCMSSignerAlgorithm(keyOrSigner, sd.digestOid, nil)
	if err != nil {
		return err
	}
	// Following RFC 2315, 9.2 SignerInfo type, the distinguished name of
	// the issuer of the end-entity signer is stored in the issuerAndSerialNumber
	// section of the SignedData.SignerInfo, alongside the serial number of
	// the end-entity.
	var ias issuerAndSerial
	ias.SerialNumber = ee.SerialNumber
	if len(parents) == 0 {
		// no parent, the issuer is the end-entity cert itself
		ias.IssuerName = asn1.RawValue{FullBytes: ee.RawIssuer}
	} else {
		err := verifyPartialChain(ee, parents)
		if err != nil {
			return err
		}
		// the first parent is the issuer
		ias.IssuerName = asn1.RawValue{FullBytes: parents[0].RawSubject}
	}
	hash, err := getHashForOID(algorithm.digestOID)
	if err != nil {
		return err
	}
	h := hash.New()
	h.Write(sd.data)
	sd.messageDigest = h.Sum(nil)
	attrs := &attributes{}
	attrs.Add(OIDAttributeContentType, sd.sd.ContentInfo.ContentType)
	attrs.Add(OIDAttributeMessageDigest, sd.messageDigest)
	hasExplicitSigningTime := slices.ContainsFunc(
		config.ExtraSignedAttributes,
		func(attr Attribute) bool { return attr.Type.Equal(OIDAttributeSigningTime) },
	)
	if !config.SkipSigningTime && !hasExplicitSigningTime {
		attrs.Add(OIDAttributeSigningTime, time.Now().UTC())
	}
	addedExplicitSigningTime := false
	for _, attr := range config.ExtraSignedAttributes {
		if attr.Type.Equal(OIDAttributeSigningTime) {
			if config.SkipSigningTime || addedExplicitSigningTime {
				continue
			}
			addedExplicitSigningTime = true
		}
		attrs.Add(attr.Type, attr.Value)
	}
	finalAttrs, err := attrs.ForMarshalling()
	if err != nil {
		return err
	}
	unsignedAttrs := &attributes{}
	for _, attr := range config.ExtraUnsignedAttributes {
		unsignedAttrs.Add(attr.Type, attr.Value)
	}
	finalUnsignedAttrs, err := unsignedAttrs.ForMarshalling()
	if err != nil {
		return err
	}
	// create signature of signed attributes
	attrBytes, err := marshalAttributes(finalAttrs)
	if err != nil {
		return err
	}
	signature, err := algorithm.sign(keyOrSigner, attrBytes, hash)
	if err != nil {
		return err
	}
	if err := algorithm.checkRSASignature(ee, attrBytes, hash, signature); err != nil {
		return err
	}
	signerInfo := signerInfo{
		AuthenticatedAttributes:   finalAttrs,
		UnauthenticatedAttributes: finalUnsignedAttrs,
		DigestAlgorithm:           pkix.AlgorithmIdentifier{Algorithm: algorithm.digestOID},
		DigestEncryptionAlgorithm: pkix.AlgorithmIdentifier{Algorithm: algorithm.signatureOID, Parameters: algorithm.signatureParameters},
		IssuerAndSerialNumber:     ias,
		EncryptedDigest:           signature,
		Version:                   1,
	}
	if !config.SkipCertificates {
		sd.certs = append(sd.certs, ee)
		if len(parents) > 0 {
			sd.certs = append(sd.certs, parents...)
		}
	}
	sd.sd.DigestAlgorithmIdentifiers = append(sd.sd.DigestAlgorithmIdentifiers, pkix.AlgorithmIdentifier{Algorithm: algorithm.digestOID})
	sd.sd.SignerInfos = append(sd.sd.SignerInfos, signerInfo)
	return nil
}

// SignWithoutAttr issues a signature on the content of the pkcs7 SignedData.
// Unlike AddSigner/AddSignerChain, it calculates the digest on the data alone
// and does not include any signed attributes like timestamp and so on.
//
// This function is needed to sign old Android APKs, something you probably
// shouldn't do unless you're maintaining backward compatibility for old
// applications. The signer can be either a crypto.Signer or crypto.PrivateKey.
// When the end-entity certificate has an RSA key, a signature that does not
// verify against it under the scheme pkcs7 asked the signer for returns an
// error.
func (sd *SignedData) SignWithoutAttr(ee *x509.Certificate, keyOrSigner interface{}, config SignerInfoConfig) error {
	algorithm, err := getCMSSignerAlgorithm(keyOrSigner, sd.digestOid, sd.encryptionOid)
	if err != nil {
		return err
	}
	hash, err := getHashForOID(algorithm.digestOID)
	if err != nil {
		return err
	}
	h := hash.New()
	h.Write(sd.data)
	sd.messageDigest = h.Sum(nil)

	signature, err := algorithm.sign(keyOrSigner, sd.data, hash)
	if err != nil {
		return err
	}
	if err := algorithm.checkRSASignature(ee, sd.data, hash, signature); err != nil {
		return err
	}

	var ias issuerAndSerial
	ias.SerialNumber = ee.SerialNumber
	// no parent, the issue is the end-entity cert itself
	ias.IssuerName = asn1.RawValue{FullBytes: ee.RawIssuer}
	signerInfo := signerInfo{
		DigestAlgorithm:           pkix.AlgorithmIdentifier{Algorithm: algorithm.digestOID},
		DigestEncryptionAlgorithm: pkix.AlgorithmIdentifier{Algorithm: algorithm.signatureOID, Parameters: algorithm.signatureParameters},
		IssuerAndSerialNumber:     ias,
		EncryptedDigest:           signature,
		Version:                   1,
	}
	// create signature of signed attributes
	sd.certs = append(sd.certs, ee)
	sd.sd.DigestAlgorithmIdentifiers = append(sd.sd.DigestAlgorithmIdentifiers, pkix.AlgorithmIdentifier{Algorithm: algorithm.digestOID})
	sd.sd.SignerInfos = append(sd.sd.SignerInfos, signerInfo)
	return nil
}

func (si *signerInfo) SetUnauthenticatedAttributes(extraUnsignedAttrs []Attribute) error {
	unsignedAttrs := &attributes{}
	for _, attr := range extraUnsignedAttrs {
		unsignedAttrs.Add(attr.Type, attr.Value)
	}
	finalUnsignedAttrs, err := unsignedAttrs.ForMarshalling()
	if err != nil {
		return err
	}

	si.UnauthenticatedAttributes = finalUnsignedAttrs

	return nil
}

// AddCertificate adds the certificate to the payload. Useful for parent certificates
func (sd *SignedData) AddCertificate(cert *x509.Certificate) {
	sd.certs = append(sd.certs, cert)
}

// SetContentType sets the content type of the SignedData. For example to specify the
// content type of a time-stamp token according to RFC 3161 section 2.4.2.
func (sd *SignedData) SetContentType(contentType asn1.ObjectIdentifier) {
	sd.sd.ContentInfo.ContentType = contentType
}

// Detach removes content from the signed data struct to make it a detached signature.
// This must be called right before Finish()
func (sd *SignedData) Detach() {
	sd.sd.ContentInfo = contentInfo{ContentType: OIDData}
}

// GetSignedData returns the private Signed Data
func (sd *SignedData) GetSignedData() *signedData {
	return &sd.sd
}

// Finish marshals the content and its signers
func (sd *SignedData) Finish() ([]byte, error) {
	sd.sd.Certificates = marshalCertificates(sd.certs)
	inner, err := asn1.Marshal(sd.sd)
	if err != nil {
		return nil, err
	}
	outer := contentInfo{
		ContentType: OIDSignedData,
		Content:     asn1.RawValue{Class: 2, Tag: 0, Bytes: inner, IsCompound: true},
	}
	return asn1.Marshal(outer)
}

// RemoveAuthenticatedAttributes removes authenticated attributes from signedData
// similar to OpenSSL's PKCS7_NOATTR or -noattr flags
func (sd *SignedData) RemoveAuthenticatedAttributes() {
	for i := range sd.sd.SignerInfos {
		sd.sd.SignerInfos[i].AuthenticatedAttributes = nil
	}
}

// RemoveUnauthenticatedAttributes removes unauthenticated attributes from signedData
func (sd *SignedData) RemoveUnauthenticatedAttributes() {
	for i := range sd.sd.SignerInfos {
		sd.sd.SignerInfos[i].UnauthenticatedAttributes = nil
	}
}

// verifyPartialChain checks that a given cert is issued by the first parent in the list,
// then continue down the path. It doesn't require the last parent to be a root CA,
// or to be trusted in any truststore. It simply verifies that the chain provided, albeit
// partial, makes sense.
func verifyPartialChain(cert *x509.Certificate, parents []*x509.Certificate) error {
	if len(parents) == 0 {
		return fmt.Errorf("pkcs7: zero parents provided to verify the signature of certificate %q", cert.Subject.CommonName)
	}
	err := cert.CheckSignatureFrom(parents[0])
	if err != nil {
		return fmt.Errorf("pkcs7: certificate signature from parent is invalid: %v", err)
	}
	if len(parents) == 1 {
		// there is no more parent to check, return
		return nil
	}
	return verifyPartialChain(parents[0], parents[1:])
}

func cert2issuerAndSerial(cert *x509.Certificate) issuerAndSerial {
	var ias issuerAndSerial
	// The issuer RDNSequence has to match exactly the sequence in the certificate
	// We cannot use cert.Issuer.ToRDNSequence() here since it mangles the sequence
	ias.IssuerName = asn1.RawValue{FullBytes: cert.RawIssuer}
	ias.SerialNumber = cert.SerialNumber

	return ias
}

func getCMSSignerAlgorithm(keyOrSigner interface{}, digestOID, configuredSignatureOID asn1.ObjectIdentifier) (cmsSignerAlgorithm, error) {
	if _, ok := keyOrSigner.(*dsa.PrivateKey); ok {
		signatureOID, err := getOIDForEncryptionAlgorithm(keyOrSigner, digestOID)
		return cmsSignerAlgorithm{digestOID: digestOID, signatureOID: signatureOID, mode: cmsSigningModeDSA}, err
	}

	signer, ok := keyOrSigner.(crypto.Signer)
	if !ok {
		return cmsSignerAlgorithm{}, errors.New("pkcs7: private key does not implement crypto.Signer")
	}
	if algorithm, ok := mlDSAAlgorithmForPublicKey(signer.Public()); ok {
		return cmsSignerAlgorithm{digestOID: OIDDigestAlgorithmSHA512, signatureOID: algorithm.oid, mode: cmsSigningModeMLDSA}, nil
	}

	if pssHash, pssDigestOID, ok := rsaPSSHash(signer); ok {
		// Verify needs the digest algorithm to be the plain SHA-2 OID of the
		// RSASSA-PSS hash, so an ECDSA alias such as
		// OIDDigestAlgorithmECDSASHA256 does not do.
		if !digestOID.Equal(pssDigestOID) {
			return cmsSignerAlgorithm{}, fmt.Errorf("pkcs7: signer signs RSASSA-PSS with %s, which needs digest algorithm %q, not %q", pssHash, pssDigestOID.String(), digestOID.String())
		}
		if _, ok := signer.Public().(*rsa.PublicKey); !ok {
			return cmsSignerAlgorithm{}, fmt.Errorf("pkcs7: RSASSA-PSS needs an RSA key, got %T", signer.Public())
		}
		parameters, err := marshalRSAPSSParameters(digestOID, pssHash)
		if err != nil {
			return cmsSignerAlgorithm{}, err
		}
		return cmsSignerAlgorithm{digestOID: digestOID, signatureOID: OIDEncryptionAlgorithmRSAPSS, mode: cmsSigningModeRSAPSS, signatureParameters: parameters}, nil
	}

	signatureOID := configuredSignatureOID
	if signatureOID == nil {
		var err error
		signatureOID, err = getOIDForEncryptionAlgorithm(keyOrSigner, digestOID)
		if err != nil {
			return cmsSignerAlgorithm{}, err
		}
	}
	mode := cmsSigningModePreHashed
	if _, ok := signer.Public().(ed25519.PublicKey); ok {
		mode = cmsSigningModeEd25519
	}
	return cmsSignerAlgorithm{digestOID: digestOID, signatureOID: signatureOID, mode: mode}, nil
}

// rsaPSSHash returns the hash of a SignatureAlgorithmSigner that signs
// RSASSA-PSS and the digest algorithm OID of that hash, and false for any
// other signer.
func rsaPSSHash(signer crypto.Signer) (crypto.Hash, asn1.ObjectIdentifier, bool) {
	algorithmSigner, ok := signer.(SignatureAlgorithmSigner)
	if !ok {
		return 0, nil, false
	}
	switch algorithmSigner.X509SignatureAlgorithm() {
	case x509.SHA256WithRSAPSS:
		return crypto.SHA256, OIDDigestAlgorithmSHA256, true
	case x509.SHA384WithRSAPSS:
		return crypto.SHA384, OIDDigestAlgorithmSHA384, true
	case x509.SHA512WithRSAPSS:
		return crypto.SHA512, OIDDigestAlgorithmSHA512, true
	default:
		return 0, nil, false
	}
}

// marshalRSAPSSParameters encodes the RSASSA-PSS-params for the digest
// algorithm and its hash: MGF1 over the same hash and a salt as long as its
// output.
func marshalRSAPSSParameters(digestOID asn1.ObjectIdentifier, hash crypto.Hash) (asn1.RawValue, error) {
	hashAlgorithm := pkix.AlgorithmIdentifier{Algorithm: digestOID, Parameters: asn1.NullRawValue}
	mgfParameters, err := asn1.Marshal(hashAlgorithm)
	if err != nil {
		return asn1.RawValue{}, err
	}
	parameters, err := asn1.Marshal(pssParameters{
		Hash:         hashAlgorithm,
		MGF:          pkix.AlgorithmIdentifier{Algorithm: OIDMaskGenerationFunctionMGF1, Parameters: asn1.RawValue{FullBytes: mgfParameters}},
		SaltLength:   hash.Size(),
		TrailerField: 1,
	})
	if err != nil {
		return asn1.RawValue{}, err
	}
	return asn1.RawValue{FullBytes: parameters}, nil
}

func (algorithm cmsSignerAlgorithm) sign(keyOrSigner interface{}, data []byte, digestAlg crypto.Hash) ([]byte, error) {
	if algorithm.mode == cmsSigningModeDSA {
		pkey := keyOrSigner.(*dsa.PrivateKey)
		h := digestAlg.New()
		h.Write(data)
		r, s, err := dsa.Sign(rand.Reader, pkey, h.Sum(nil))
		if err != nil {
			return nil, err
		}
		return asn1.Marshal(dsaSignature{r, s})
	}

	signer := keyOrSigner.(crypto.Signer)
	switch algorithm.mode {
	case cmsSigningModeEd25519:
		return signer.Sign(rand.Reader, data, crypto.Hash(0))
	case cmsSigningModeMLDSA:
		return signer.Sign(rand.Reader, data, &mldsa.Options{})
	case cmsSigningModeRSAPSS:
		return crypto.SignMessage(signer, rand.Reader, data, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash, Hash: digestAlg})
	default:
		// crypto.SignMessage hands a crypto.MessageSigner the data itself and
		// hashes it for any other signer, so a signer that hashes on its own
		// (an HSM or remote signing service) does not sign a hash of the hash.
		return crypto.SignMessage(signer, rand.Reader, data, digestAlg)
	}
}

// checkRSASignature verifies a signature against the certificate's RSA key,
// as RSASSA-PSS in RSASSA-PSS mode and as PKCS #1 v1.5 otherwise. A signer
// that signs with the other scheme, such as an HSM that only signs RSASSA-PSS
// behind a signer that does not implement SignatureAlgorithmSigner, then fails
// here instead of producing a SignerInfo that does not verify. It skips
// certificates without an RSA key, and it does not compare the mode with the
// signature algorithm the SignerInfo declares.
//
// Only a signature that does not verify fails. A key that crypto/rsa refuses
// to verify with, such as one below 1024 bits or one FIPS 140-only mode does
// not allow, passes, since an external signer may still sign with it.
func (algorithm cmsSignerAlgorithm) checkRSASignature(ee *x509.Certificate, data []byte, hash crypto.Hash, signature []byte) error {
	publicKey, ok := ee.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil
	}
	h := hash.New()
	h.Write(data)
	digest := h.Sum(nil)
	switch algorithm.mode {
	case cmsSigningModeRSAPSS:
		if err := rsa.VerifyPSS(publicKey, hash, digest, signature, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash}); errors.Is(err, rsa.ErrVerification) {
			return fmt.Errorf("pkcs7: signature does not verify as RSASSA-PSS with %s and a salt as long as its hash: %w", hash, err)
		}
	case cmsSigningModePreHashed:
		if err := rsa.VerifyPKCS1v15(publicKey, hash, digest, signature); errors.Is(err, rsa.ErrVerification) {
			return fmt.Errorf("pkcs7: signature does not verify as PKCS #1 v1.5 with %s: %w", hash, err)
		}
	}
	return nil
}

type dsaSignature struct {
	R, S *big.Int
}

// concats and wraps the certificates in the RawValue structure
func marshalCertificates(certs []*x509.Certificate) rawCertificates {
	var buf bytes.Buffer
	for _, cert := range certs {
		buf.Write(cert.Raw)
	}
	rawCerts, _ := marshalCertificateBytes(buf.Bytes())
	return rawCerts
}

// Even though, the tag & length are stripped out during marshalling the
// RawContent, we have to encode it into the RawContent. If its missing,
// then `asn1.Marshal()` will strip out the certificate wrapper instead.
func marshalCertificateBytes(certs []byte) (rawCertificates, error) {
	val := asn1.RawValue{Bytes: certs, Class: 2, Tag: 0, IsCompound: true}
	b, err := asn1.Marshal(val)
	if err != nil {
		return rawCertificates{}, err
	}
	return rawCertificates{Raw: b}, nil
}

// DegenerateCertificate creates a signed data structure containing only the
// provided certificate or certificate chain.
func DegenerateCertificate(cert []byte) ([]byte, error) {
	rawCert, err := marshalCertificateBytes(cert)
	if err != nil {
		return nil, err
	}
	emptyContent := contentInfo{ContentType: OIDData}
	sd := signedData{
		Version:      1,
		ContentInfo:  emptyContent,
		Certificates: rawCert,
		CRLs:         []pkix.CertificateList{},
	}
	content, err := asn1.Marshal(sd)
	if err != nil {
		return nil, err
	}
	signedContent := contentInfo{
		ContentType: OIDSignedData,
		Content:     asn1.RawValue{Class: 2, Tag: 0, Bytes: content, IsCompound: true},
	}
	return asn1.Marshal(signedContent)
}
