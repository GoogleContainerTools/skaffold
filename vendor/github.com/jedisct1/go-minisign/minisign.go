package minisign

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"hash"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/jedisct1/go-minisign/internal/slhdsa"
	"golang.org/x/crypto/blake2b"
)

var (
	algEd25519       = [2]byte{'E', 'd'}
	algEd25519Hashed = [2]byte{'E', 'D'}
	algSLHDSA        = [2]byte{'S', 'L'}
)

const slhdsaContext = "minisign"

// PublicKey is a minisign public key, either Ed25519 ("Ed") or SLH-DSA ("SL").
type PublicKey struct {
	SignatureAlgorithm [2]byte
	KeyId              [8]byte
	PublicKey          [32]byte
}

// Signature is a decoded minisign signature file.
type Signature struct {
	UntrustedComment string
	// SignatureAlgorithm is "Ed" for legacy Ed25519 signatures, "ED" when Ed25519 signs a BLAKE2b hash of the message, and "SL" for SLH-DSA.
	SignatureAlgorithm [2]byte
	KeyId              [8]byte
	// Signature is 64 bytes long for Ed25519, and 7856 bytes long for SLH-DSA.
	Signature      []byte
	TrustedComment string
	// GlobalSignature signs the trusted comment.
	// SLH-DSA signatures don't have one, since they already cover it.
	GlobalSignature [64]byte
}

// NewPublicKey decodes a base64-encoded public key, the second line of a public key file.
func NewPublicKey(publicKeyStr string) (PublicKey, error) {
	var publicKey PublicKey
	bin, err := base64.StdEncoding.DecodeString(publicKeyStr)
	if err != nil || len(bin) != 42 {
		return publicKey, errors.New("minisign: invalid encoded public key")
	}
	copy(publicKey.SignatureAlgorithm[:], bin[0:2])
	copy(publicKey.KeyId[:], bin[2:10])
	copy(publicKey.PublicKey[:], bin[10:42])
	if publicKey.SignatureAlgorithm != algEd25519 && publicKey.SignatureAlgorithm != algSLHDSA {
		return publicKey, errors.New("minisign: unsupported public key algorithm")
	}
	return publicKey, nil
}

func signatureDefaultExtension(signatureAlgorithm [2]byte) string {
	if signatureAlgorithm == algSLHDSA {
		return ".minisig2"
	}
	return ".minisig"
}

// SignatureDefaultExtension returns the usual extension of signatures made with this key, ".minisig2" or ".minisig".
func (publicKey *PublicKey) SignatureDefaultExtension() string {
	return signatureDefaultExtension(publicKey.SignatureAlgorithm)
}

// SignatureDefaultExtension returns the usual extension of a file holding this signature, ".minisig2" or ".minisig".
func (signature Signature) SignatureDefaultExtension() string {
	return signatureDefaultExtension(signature.SignatureAlgorithm)
}

// DecodePublicKey parses the content of a public key file.
func DecodePublicKey(in string) (PublicKey, error) {
	var publicKey PublicKey
	lines := strings.SplitN(in, "\n", 2)
	if len(lines) < 2 {
		return publicKey, errors.New("minisign: incomplete encoded public key")
	}
	return NewPublicKey(lines[1])
}

// DecodeSignature parses a .minisig or .minisig2 file.
// SLH-DSA signatures only have three lines.
func DecodeSignature(in string) (Signature, error) {
	var signature Signature
	lines := strings.SplitN(in, "\n", 4)
	if len(lines) < 3 {
		return signature, errors.New("minisign: incomplete encoded signature")
	}
	signature.UntrustedComment = strings.TrimRight(lines[0], "\r")
	bin1, err := base64.StdEncoding.DecodeString(lines[1])
	if err != nil || len(bin1) < 10 {
		return signature, errors.New("minisign: invalid encoded signature")
	}
	copy(signature.SignatureAlgorithm[:], bin1[0:2])
	copy(signature.KeyId[:], bin1[2:10])
	signature.Signature = bin1[10:]
	signatureLen := ed25519.SignatureSize
	if signature.SignatureAlgorithm == algSLHDSA {
		signatureLen = slhdsa.SignatureSize
	}
	if len(signature.Signature) != signatureLen {
		return signature, errors.New("minisign: invalid encoded signature")
	}
	signature.TrustedComment = strings.TrimRight(lines[2], "\r")
	if signature.SignatureAlgorithm == algSLHDSA {
		return signature, nil
	}
	if len(lines) < 4 {
		return signature, errors.New("minisign: incomplete encoded signature")
	}
	bin2, err := base64.StdEncoding.DecodeString(lines[3])
	if err != nil || len(bin2) != ed25519.SignatureSize {
		return signature, errors.New("minisign: invalid encoded signature")
	}
	copy(signature.GlobalSignature[:], bin2)
	return signature, nil
}

// NewPublicKeyFromFile reads and parses a public key file.
func NewPublicKeyFromFile(file string) (PublicKey, error) {
	var publicKey PublicKey
	bin, err := os.ReadFile(file)
	if err != nil {
		return publicKey, err
	}
	return DecodePublicKey(string(bin))
}

// NewSignatureFromFile reads and parses a signature file.
func NewSignatureFromFile(file string) (Signature, error) {
	var signature Signature
	bin, err := os.ReadFile(file)
	if err != nil {
		return signature, err
	}
	return DecodeSignature(string(bin))
}

// A message returns what gets signed: a hash of the message, or the message itself for legacy signatures.
// It's only called once everything else checks out, so mistakes show up before reading a large file.
type message func(signatureAlgorithm [2]byte) ([]byte, error)

func newMessageHash(signatureAlgorithm [2]byte) hash.Hash {
	switch signatureAlgorithm {
	case algSLHDSA:
		return sha256.New()
	case algEd25519Hashed:
		h, _ := blake2b.New512(nil)
		return h
	}
	return nil
}

func messageInMemory(data []byte) message {
	return func(signatureAlgorithm [2]byte) ([]byte, error) {
		h := newMessageHash(signatureAlgorithm)
		if h == nil {
			return data, nil
		}
		h.Write(data)
		return h.Sum(nil), nil
	}
}

func messageFromFile(file string) message {
	return func(signatureAlgorithm [2]byte) ([]byte, error) {
		h := newMessageHash(signatureAlgorithm)
		if h == nil {
			return os.ReadFile(file)
		}
		f, err := os.Open(file)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		if _, err := io.Copy(h, f); err != nil {
			return nil, err
		}
		return h.Sum(nil), nil
	}
}

func (publicKey *PublicKey) verify(msg message, signature Signature) error {
	switch signature.SignatureAlgorithm {
	case algEd25519, algEd25519Hashed:
		if publicKey.SignatureAlgorithm != algEd25519 {
			return errors.New("minisign: this is an Ed25519 signature, but the public key isn't an Ed25519 key")
		}
	case algSLHDSA:
		if publicKey.SignatureAlgorithm != algSLHDSA {
			return errors.New("minisign: this is an SLH-DSA signature, but the public key isn't an SLH-DSA key")
		}
	default:
		return errors.New("minisign: unsupported signature algorithm")
	}
	if publicKey.KeyId != signature.KeyId {
		return errors.New("minisign: the signature was made with a different key")
	}
	if !strings.HasPrefix(signature.TrustedComment, trustedPrefix) {
		return errors.New("minisign: unexpected format for the trusted comment")
	}
	signed, err := msg(signature.SignatureAlgorithm)
	if err != nil {
		return err
	}
	trustedComment := []byte(signature.TrustedComment[len(trustedPrefix):])
	if signature.SignatureAlgorithm == algSLHDSA {
		if !slhdsa.Verify(publicKey.PublicKey[:], slices.Concat(signed, trustedComment), []byte(slhdsaContext), signature.Signature) {
			return errors.New("minisign: invalid signature")
		}
		return nil
	}
	if !ed25519.Verify(publicKey.PublicKey[:], signed, signature.Signature) {
		return errors.New("minisign: invalid signature")
	}
	if !ed25519.Verify(publicKey.PublicKey[:], slices.Concat(signature.Signature, trustedComment), signature.GlobalSignature[:]) {
		return errors.New("minisign: invalid global signature")
	}
	return nil
}

// Verify reports whether signature is a valid signature of bin, and if not, returns an error saying why.
func (publicKey *PublicKey) Verify(bin []byte, signature Signature) (bool, error) {
	err := publicKey.verify(messageInMemory(bin), signature)
	return err == nil, err
}

// VerifyFromFile is like Verify, for the content of a file.
// The file is streamed, unless the signature is a legacy one.
func (publicKey *PublicKey) VerifyFromFile(file string, signature Signature) (bool, error) {
	err := publicKey.verify(messageFromFile(file), signature)
	return err == nil, err
}
