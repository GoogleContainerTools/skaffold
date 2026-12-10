package minisign

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jedisct1/go-minisign/internal/slhdsa"
	"golang.org/x/crypto/blake2b"
	"golang.org/x/crypto/scrypt"
)

const (
	kdfAlgScrypt  = "Sc"
	chkAlgBlake2b = "B2"
	commentPrefix = "untrusted comment: "
	trustedPrefix = "trusted comment: "
	secretKeyLen  = 158
	streamLen     = 104

	// The longest comments minisign can read back, even with CRLF line endings.
	untrustedCommentMaxLen = 1024 - len(commentPrefix) - 3
	trustedCommentMaxLen   = 8192 - len(trustedPrefix) - 3
)

// PrivateKey is a minisign secret key, either Ed25519 or SLH-DSA.
// If it is stored encrypted, call Decrypt with the passphrase before signing.
type PrivateKey struct {
	UntrustedComment   string
	SignatureAlgorithm [2]byte
	KDFAlgorithm       [2]byte
	ChecksumAlgorithm  [2]byte
	KDFSalt            [32]byte
	KDFOpsLimit        uint64
	KDFMemLimit        uint64
	KeyId              [8]byte
	SecretKey          [64]byte
	Checksum           [32]byte
}

// IsEncrypted reports whether the key material is still encrypted under a
// passphrase. Calling Sign on an encrypted key returns an error.
func (sk *PrivateKey) IsEncrypted() bool {
	return sk.KDFAlgorithm != [2]byte{0, 0}
}

// NewPrivateKey parses a single base64-encoded private key payload.
func NewPrivateKey(in string) (PrivateKey, error) {
	var sk PrivateKey
	bin, err := base64.StdEncoding.DecodeString(strings.TrimRight(in, "\r"))
	if err != nil || len(bin) != secretKeyLen {
		return sk, errors.New("minisign: invalid encoded secret key")
	}
	copy(sk.SignatureAlgorithm[:], bin[0:2])
	copy(sk.KDFAlgorithm[:], bin[2:4])
	copy(sk.ChecksumAlgorithm[:], bin[4:6])
	copy(sk.KDFSalt[:], bin[6:38])
	sk.KDFOpsLimit = binary.LittleEndian.Uint64(bin[38:46])
	sk.KDFMemLimit = binary.LittleEndian.Uint64(bin[46:54])
	copy(sk.KeyId[:], bin[54:62])
	copy(sk.SecretKey[:], bin[62:126])
	copy(sk.Checksum[:], bin[126:158])
	if sk.SignatureAlgorithm != algEd25519 && sk.SignatureAlgorithm != algSLHDSA {
		return sk, errors.New("minisign: unsupported signature algorithm")
	}
	if string(sk.ChecksumAlgorithm[:]) != chkAlgBlake2b {
		return sk, errors.New("minisign: unsupported checksum algorithm")
	}
	// Old unencrypted Ed25519 keys have no checksum, but SLH-DSA keys always do.
	if sk.SignatureAlgorithm == algSLHDSA && !sk.IsEncrypted() &&
		subtle.ConstantTimeCompare(secretKeyChecksum(sk.SignatureAlgorithm[:], sk.KeyId[:], sk.SecretKey[:]), sk.Checksum[:]) != 1 {
		return sk, errors.New("minisign: the secret key is damaged, its checksum doesn't match")
	}
	return sk, nil
}

func secretKeyChecksum(signatureAlgorithm, keyID, secret []byte) []byte {
	h, _ := blake2b.New256(nil)
	h.Write(signatureAlgorithm)
	h.Write(keyID)
	h.Write(secret)
	return h.Sum(nil)
}

// DecodePrivateKey parses a full minisign secret key file (comment line +
// base64 payload).
func DecodePrivateKey(in string) (PrivateKey, error) {
	lines := strings.SplitN(in, "\n", 2)
	if len(lines) < 2 {
		return PrivateKey{}, errors.New("minisign: incomplete encoded secret key")
	}
	sk, err := NewPrivateKey(lines[1])
	if err != nil {
		return sk, err
	}
	sk.UntrustedComment = strings.TrimRight(lines[0], "\r")
	return sk, nil
}

// NewPrivateKeyFromFile reads and parses a minisign secret key file.
func NewPrivateKeyFromFile(file string) (PrivateKey, error) {
	bin, err := os.ReadFile(file)
	if err != nil {
		return PrivateKey{}, err
	}
	return DecodePrivateKey(string(bin))
}

// Decrypt decrypts the secret key in place. It is a no-op on an unencrypted
// key. The passphrase is verified against the stored Blake2b-256 checksum.
func (sk *PrivateKey) Decrypt(password string) error {
	if !sk.IsEncrypted() {
		return nil
	}
	if string(sk.KDFAlgorithm[:]) != kdfAlgScrypt {
		return errors.New("minisign: unsupported KDF algorithm")
	}
	// Pick the scrypt parameters like libsodium does, since that's what minisign uses.
	opslimit, memlimit := max(sk.KDFOpsLimit, 32768), sk.KDFMemLimit
	r := 8
	pick := func(maxN uint64) int {
		ln := 1
		for ln < 63 && uint64(1)<<ln <= maxN/2 {
			ln++
		}
		return ln
	}
	var ln, p int
	if opslimit < memlimit/32 {
		ln = pick(opslimit / uint64(r*4))
		p = 1
	} else {
		ln = pick(memlimit / uint64(r*128))
		p = int(min(opslimit/4/(uint64(1)<<ln), 0x3fffffff) / uint64(r))
	}
	if ln >= 63 {
		return errors.New("minisign: invalid scrypt parameters")
	}
	stream, err := scrypt.Key([]byte(password), sk.KDFSalt[:], 1<<ln, r, p, streamLen)
	if err != nil {
		return err
	}
	defer clear(stream)

	var keyID [8]byte
	var secret [64]byte
	var chk [32]byte
	defer clear(secret[:])
	defer clear(chk[:])
	for i := range keyID {
		keyID[i] = sk.KeyId[i] ^ stream[i]
	}
	for i := range secret {
		secret[i] = sk.SecretKey[i] ^ stream[8+i]
	}
	for i := range chk {
		chk[i] = sk.Checksum[i] ^ stream[72+i]
	}

	expected := secretKeyChecksum(sk.SignatureAlgorithm[:], keyID[:], secret[:])
	if subtle.ConstantTimeCompare(expected, chk[:]) != 1 {
		return errors.New("minisign: wrong password")
	}
	sk.KeyId = keyID
	sk.SecretKey = secret
	sk.Checksum = chk
	sk.KDFAlgorithm = [2]byte{0, 0}
	return nil
}

// Wipe overwrites the in-memory secret key, checksum and key id with zeros.
// Call this when the key is no longer needed; the buffer will not be usable
// for signing afterwards.
func (sk *PrivateKey) Wipe() {
	clear(sk.SecretKey[:])
	clear(sk.Checksum[:])
	clear(sk.KeyId[:])
}

// isPrintable matches minisign's own check, so that trusted comments we write can be read back.
func isPrintable(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r != '\t' && unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// PublicKey derives the public key from the (decrypted) secret key.
func (sk *PrivateKey) PublicKey() PublicKey {
	var pk PublicKey
	pk.SignatureAlgorithm = sk.SignatureAlgorithm
	pk.KeyId = sk.KeyId
	copy(pk.PublicKey[:], sk.SecretKey[32:64])
	return pk
}

// SignatureDefaultExtension returns the usual extension of signatures made with this key, ".minisig2" or ".minisig".
// It also works on a key that is still encrypted.
func (sk *PrivateKey) SignatureDefaultExtension() string {
	return signatureDefaultExtension(sk.SignatureAlgorithm)
}

// SignOptions configures a signing operation.
type SignOptions struct {
	// UntrustedComment is written as the first line of the signature file.
	// Empty defaults to "signature from minisign secret key", or "signature from minisign2 secret key" for SLH-DSA keys.
	UntrustedComment string

	// TrustedComment is signed along with the message.
	// Empty defaults to "timestamp:<unix>".
	// SignFile also adds the file name, and "hashed" unless the signature is a legacy one, like the minisign CLI does.
	TrustedComment string

	// Hashed makes Ed25519 keys sign a BLAKE2b hash of the message instead of the message itself.
	// This is the recommended mode, and the only one that doesn't need the whole message in memory.
	//
	// SLH-DSA keys always sign a hash, so they ignore this.
	Hashed bool
}

func defaultUntrustedComment(signatureAlgorithm [2]byte) string {
	if signatureAlgorithm == algSLHDSA {
		return "signature from minisign2 secret key"
	}
	return "signature from minisign secret key"
}

// Sign produces a minisign signature over data. The returned Signature can be
// serialized with Encode.
func (sk *PrivateKey) Sign(data []byte, opts SignOptions) (Signature, error) {
	return sk.sign(messageInMemory(data), "", opts)
}

// SignFile is like Sign, for the content of a file.
// The file is streamed, unless a legacy signature is requested.
func (sk *PrivateKey) SignFile(file string, opts SignOptions) (Signature, error) {
	return sk.sign(messageFromFile(file), filepath.Base(file), opts)
}

func (sk *PrivateKey) sign(msg message, fileName string, opts SignOptions) (Signature, error) {
	if sk.IsEncrypted() {
		return Signature{}, errors.New("minisign: the secret key is encrypted, call Decrypt first")
	}
	var signatureAlgorithm [2]byte
	switch {
	case sk.SignatureAlgorithm == algSLHDSA:
		signatureAlgorithm = algSLHDSA
	case sk.SignatureAlgorithm != algEd25519:
		return Signature{}, errors.New("minisign: unsupported signature algorithm")
	case opts.Hashed:
		signatureAlgorithm = algEd25519Hashed
	default:
		signatureAlgorithm = algEd25519
	}

	untrusted := opts.UntrustedComment
	if untrusted == "" {
		untrusted = defaultUntrustedComment(signatureAlgorithm)
	}
	if strings.ContainsAny(untrusted, "\r\n") {
		return Signature{}, errors.New("minisign: the untrusted comment must fit on a single line")
	}
	if len(untrusted) > untrustedCommentMaxLen {
		return Signature{}, fmt.Errorf("minisign: the untrusted comment is longer than %d bytes", untrustedCommentMaxLen)
	}
	trusted := opts.TrustedComment
	if trusted == "" {
		trusted = fmt.Sprintf("timestamp:%d", time.Now().Unix())
		if fileName != "" {
			trusted += "\tfile:" + fileName
			if signatureAlgorithm != algEd25519 {
				trusted += "\thashed"
			}
		}
	}
	if strings.ContainsAny(trusted, "\r\n") {
		return Signature{}, errors.New("minisign: the trusted comment must fit on a single line")
	}
	if !isPrintable(trusted) {
		return Signature{}, errors.New("minisign: the trusted comment contains unprintable characters")
	}
	if len(trusted) > trustedCommentMaxLen {
		return Signature{}, fmt.Errorf("minisign: the trusted comment is longer than %d bytes", trustedCommentMaxLen)
	}

	signed, err := msg(signatureAlgorithm)
	if err != nil {
		return Signature{}, err
	}

	var sig Signature
	sig.KeyId = sk.KeyId
	sig.UntrustedComment = commentPrefix + untrusted
	sig.TrustedComment = trustedPrefix + trusted
	sig.SignatureAlgorithm = signatureAlgorithm

	if signatureAlgorithm == algSLHDSA {
		var optRand [slhdsa.RandomnessSize]byte
		rand.Read(optRand[:])
		defer clear(optRand[:])
		sig.Signature, err = slhdsa.Sign(sk.SecretKey[:], slices.Concat(signed, []byte(trusted)), []byte(slhdsaContext), optRand[:])
		if err != nil {
			return Signature{}, err
		}
		return sig, nil
	}

	edSK := ed25519.PrivateKey(sk.SecretKey[:])
	sig.Signature = ed25519.Sign(edSK, signed)
	copy(sig.GlobalSignature[:], ed25519.Sign(edSK, slices.Concat(sig.Signature, []byte(trusted))))
	return sig, nil
}

// Encode serializes the signature into the textual minisign format (.minisig, or .minisig2 for SLH-DSA).
func (sig Signature) Encode() []byte {
	bin1 := slices.Concat(sig.SignatureAlgorithm[:], sig.KeyId[:], sig.Signature)

	untrusted := sig.UntrustedComment
	if untrusted == "" {
		untrusted = commentPrefix + defaultUntrustedComment(sig.SignatureAlgorithm)
	} else if !strings.HasPrefix(untrusted, commentPrefix) {
		untrusted = commentPrefix + untrusted
	}
	trusted := sig.TrustedComment
	if !strings.HasPrefix(trusted, trustedPrefix) {
		trusted = trustedPrefix + trusted
	}

	var buf bytes.Buffer
	buf.WriteString(untrusted)
	buf.WriteByte('\n')
	buf.WriteString(base64.StdEncoding.EncodeToString(bin1))
	buf.WriteByte('\n')
	buf.WriteString(trusted)
	buf.WriteByte('\n')
	if sig.SignatureAlgorithm != algSLHDSA {
		buf.WriteString(base64.StdEncoding.EncodeToString(sig.GlobalSignature[:]))
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

// MarshalText implements encoding.TextMarshaler.
func (sig Signature) MarshalText() ([]byte, error) {
	return sig.Encode(), nil
}
