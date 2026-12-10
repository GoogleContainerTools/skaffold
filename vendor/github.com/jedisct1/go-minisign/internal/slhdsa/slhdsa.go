// SLH-DSA, adapted from github.com/jedisct1/slh-dsa.h
package slhdsa

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding"
	"encoding/binary"
	"errors"
	"hash"
)

const (
	n          = 16
	layers     = 7
	xmssHeight = 9
	forsTrees  = 14
	forsHeight = 12
	wotsChains = 35
	wotsMax    = 15

	forsSigSize  = (1 + forsHeight) * n
	xmssSigSize  = (wotsChains + xmssHeight) * n
	xmssLeafMask = 1<<xmssHeight - 1
	treeMask     = 1<<(layers*xmssHeight-xmssHeight) - 1
)

// Sizes, in bytes, of what this package takes and returns.
const (
	PublicKeySize  = 2 * n
	PrivateKeySize = 4 * n
	SeedSize       = 3 * n
	RandomnessSize = n
	SignatureSize  = n + forsTrees*forsSigSize + layers*xmssSigSize
	MaxContextSize = 255
)

const (
	adrsWOTSHash = iota
	adrsWOTSPK
	adrsTree
	adrsFORSTree
	adrsFORSRoots
	adrsWOTSPRF
	adrsFORSPRF
)

type address [22]byte

func (a *address) setLayerTree(layer int, tree uint64) {
	*a = address{}
	a[0] = byte(layer)
	binary.BigEndian.PutUint64(a[1:9], tree)
}

func (a *address) setType(base *address, typ byte, keyPair uint32) {
	*a = address{}
	copy(a[:9], base[:9])
	a[9] = typ
	binary.BigEndian.PutUint32(a[10:14], keyPair)
}

func (a *address) setWords(word1, word2 uint32) {
	binary.BigEndian.PutUint32(a[14:18], word1)
	binary.BigEndian.PutUint32(a[18:22], word2)
}

// Every hash starts with the same PK.seed block, so we hash it once and restore that state each time.
// The buffers live here because anything passed to hash.Hash escapes to the heap.
type state struct {
	h        sha256State
	oneBlock bool
	seeded   []byte
	skSeed   []byte
	digest   [marshaledSize]byte
	input    [len(address{}) + wotsChains*n]byte
	chains   [wotsChains * n]byte
	stack    [(forsHeight + 1) * n]byte
	roots    [forsTrees * n]byte
}

type sha256State interface {
	hash.Hash
	encoding.BinaryMarshaler
	encoding.BinaryAppender
	encoding.BinaryUnmarshaler
}

// What MarshalBinary returns: a 4-byte magic, then the state words, which are the hash once the last block is in.
const (
	magicSize     = 4
	marshaledSize = magicSize + sha256.Size + sha256.BlockSize + 8
)

func newState(pkSeed, skSeed []byte) *state {
	var block [sha256.BlockSize]byte
	copy(block[:], pkSeed)
	h := sha256.New().(sha256State)
	h.Write(block[:])
	seeded, err := h.MarshalBinary()
	if err != nil {
		panic(err)
	}
	s := &state{h: h, seeded: seeded, skSeed: skSeed}

	// That format isn't documented, so only use the shortcut if it matches Sum.
	if len(seeded) == marshaledSize {
		var adrs address
		s.oneBlock = s.oneBlockAgrees(&adrs, pkSeed)
	}
	return s
}

// oneBlockAgrees checks the shortcut against Sum, and leaves it on.
func (s *state) oneBlockAgrees(adrs *address, in []byte) bool {
	var slow, fast [n]byte
	s.oneBlock = false
	s.thash(slow[:], adrs, in)
	s.oneBlock = true
	s.thash(fast[:], adrs, in)
	return slow == fast
}

// wipe restores the PK.seed state instead of calling Reset, which would leave the last block behind.
func (s *state) wipe() {
	clear(s.input[:])
	clear(s.chains[:])
	clear(s.stack[:])
	clear(s.roots[:])
	clear(s.digest[:])
	if err := s.h.UnmarshalBinary(s.seeded); err != nil {
		panic(err)
	}
}

// thash is the hash behind F, H, T and PRF. out may overlap the inputs.
func (s *state) thash(out []byte, adrs *address, in ...[]byte) {
	input := append(s.input[:0], adrs[:]...)
	for _, b := range in {
		// A fixed-size copy beats append here: signing gets 10% faster.
		if len(b) == n {
			input = input[:len(input)+n]
			*(*[n]byte)(input[len(input)-n:]) = [n]byte(b)
			continue
		}
		input = append(input, b...)
	}
	if err := s.h.UnmarshalBinary(s.seeded); err != nil {
		panic(err)
	}
	// F, H and PRF fit in a single block, and padding it ourselves is a lot faster than Sum.
	if s.oneBlock && len(input) < sha256.BlockSize-8 {
		block := s.input[:sha256.BlockSize]
		block[len(input)] = 0x80
		clear(block[len(input)+1 : sha256.BlockSize-8])
		binary.BigEndian.PutUint64(block[sha256.BlockSize-8:], uint64(sha256.BlockSize+len(input))*8)
		s.h.Write(block)
		st, _ := s.h.AppendBinary(s.digest[:0])
		copy(out, st[magicSize:][:n])
		return
	}
	s.h.Write(input)
	s.h.Sum(s.digest[:0])
	copy(out, s.digest[:n])
}

func (s *state) prf(out []byte, base *address, typ byte, keyPair, word1, word2 uint32) {
	var adrs address
	adrs.setType(base, typ, keyPair)
	adrs.setWords(word1, word2)
	s.thash(out, &adrs, s.skSeed)
}

func (s *state) chain(node []byte, base *address, keyPair, chain, start, end uint32) {
	var adrs address
	adrs.setType(base, adrsWOTSHash, keyPair)
	for step := start; step < end; step++ {
		adrs.setWords(chain, step)
		s.thash(node, &adrs, node)
	}
}

// wotsPublicKey finishes the chains already in s.chains, starting from the given steps.
func (s *state) wotsPublicKey(out []byte, base *address, keyPair uint32, positions *[wotsChains]uint32) {
	for i := range uint32(wotsChains) {
		s.chain(s.chains[i*n:][:n], base, keyPair, i, positions[i], wotsMax)
	}
	var adrs address
	adrs.setType(base, adrsWOTSPK, keyPair)
	s.thash(out, &adrs, s.chains[:])
}

// treeRoot computes the root of the FORS or XMSS tree that contains signedLeaf, and its authentication path if auth isn't nil.
// FORS leaf indices include the tree number, so two FORS trees never share an address.
func (s *state) treeRoot(root, auth []byte, base *address, keyPair, signedLeaf uint32, fors bool) {
	var adrs address
	height := uint32(xmssHeight)
	if fors {
		height = forsHeight
		adrs.setType(base, adrsFORSTree, keyPair)
	} else {
		adrs.setType(base, adrsTree, 0)
	}
	firstLeaf := (signedLeaf >> height) << height
	top := uint32(0)
	for i := range uint32(1) << height {
		index := firstLeaf + i
		node := s.stack[top*n:][:n]
		if fors {
			s.prf(node, base, adrsFORSPRF, keyPair, 0, index)
			adrs.setWords(0, index)
			s.thash(node, &adrs, node)
		} else {
			for j := range uint32(wotsChains) {
				s.prf(s.chains[j*n:][:n], base, adrsWOTSPRF, index, j, 0)
			}
			var start [wotsChains]uint32
			s.wotsPublicKey(node, base, index, &start)
		}
		// As long as this node is a right child, merge it with its sibling on the stack.
		for z := uint32(0); ; z++ {
			if auth != nil && z < height && index == (signedLeaf>>z)^1 {
				copy(auth[z*n:][:n], node)
			}
			if (i>>z)&1 == 0 {
				break
			}
			index >>= 1
			top--
			node = s.stack[top*n:][:n]
			adrs.setWords(z+1, index)
			s.thash(node, &adrs, s.stack[top*n:][:2*n])
		}
		top++
	}
	copy(root, s.stack[:n])
}

func (s *state) rootFromPath(node []byte, adrs *address, index uint32, auth []byte) {
	for z := range uint32(len(auth) / n) {
		left, right := node, auth[z*n:][:n]
		if index&1 == 1 {
			left, right = right, left
		}
		index >>= 1
		adrs.setWords(z+1, index)
		s.thash(node, adrs, left, right)
	}
}

func wotsDigits(node []byte) (digits [wotsChains]uint32) {
	var checksum uint32
	for i, b := range node[:n] {
		digits[2*i] = uint32(b >> 4)
		digits[2*i+1] = uint32(b & 0x0f)
		checksum += 2*wotsMax - digits[2*i] - digits[2*i+1]
	}
	digits[32] = (checksum >> 8) & 0x0f
	digits[33] = (checksum >> 4) & 0x0f
	digits[34] = checksum & 0x0f
	return digits
}

// writeMessage frames the message as the pure interface does, with the context in front.
func writeMessage(h hash.Hash, ctx, msg []byte) {
	h.Write([]byte{0, byte(len(ctx))})
	h.Write(ctx)
	h.Write(msg)
}

func selectKeys(r, pk, ctx, msg []byte) (forsLeaves [forsTrees]uint32, tree uint64, keyPair uint32) {
	h := sha256.New()
	h.Write(r)
	h.Write(pk)
	writeMessage(h, ctx, msg)
	inner := h.Sum(nil)

	h.Reset()
	h.Write(r)
	h.Write(pk[:n])
	h.Write(inner)
	h.Write([]byte{0, 0, 0, 0})
	digest := h.Sum(nil)

	for i := uint32(0); i < forsTrees; i += 2 {
		b := digest[i/2*3:]
		forsLeaves[i] = i<<forsHeight | uint32(b[0])<<4 | uint32(b[1])>>4
		forsLeaves[i+1] = (i+1)<<forsHeight | uint32(b[1]&0x0f)<<8 | uint32(b[2])
	}
	tree = binary.BigEndian.Uint64(digest[20:28]) & treeMask
	keyPair = uint32(binary.BigEndian.Uint16(digest[28:30])) & xmssLeafMask
	return forsLeaves, tree, keyPair
}

// NewPrivateKey derives a private key from a seed made of SK.seed, SK.prf and PK.seed.
// The public key is the last 32 bytes of the private key.
func NewPrivateKey(seed []byte) ([]byte, error) {
	if len(seed) != SeedSize {
		return nil, errors.New("slhdsa: the seed must be 48 bytes long")
	}
	sk := make([]byte, PrivateKeySize)
	copy(sk, seed)
	s := newState(seed[2*n:], seed[:n])
	defer s.wipe()
	var adrs address
	adrs.setLayerTree(layers-1, 0)
	s.treeRoot(sk[3*n:], nil, &adrs, 0, 0, false)
	return sk, nil
}

// Sign signs msg for the context ctx, which can be up to 255 bytes long.
//
// optRand should be 16 fresh random bytes. With nil, signatures are deterministic.
//
// A hardware glitch while signing can leak enough to forge signatures, so we sign twice and check the result before returning it.
func Sign(privateKey, msg, ctx, optRand []byte) ([]byte, error) {
	if len(privateKey) != PrivateKeySize {
		return nil, errors.New("slhdsa: the private key must be 64 bytes long")
	}
	if len(ctx) > MaxContextSize {
		return nil, errors.New("slhdsa: the context can't be longer than 255 bytes")
	}
	if optRand == nil {
		optRand = privateKey[2*n : 3*n]
	} else if len(optRand) != RandomnessSize {
		return nil, errors.New("slhdsa: the randomness must be 16 bytes long")
	}
	sig := make([]byte, SignatureSize)
	check := make([]byte, SignatureSize)
	defer clear(check)
	signOnce(sig, privateKey, msg, ctx, optRand)
	signOnce(check, privateKey, msg, ctx, optRand)
	if subtle.ConstantTimeCompare(sig, check) != 1 || !Verify(privateKey[2*n:], msg, ctx, sig) {
		clear(sig)
		return nil, errors.New("slhdsa: the signature doesn't verify, either the private key is damaged or the hardware is faulty")
	}
	return sig, nil
}

func signOnce(sig, sk, msg, ctx, optRand []byte) {
	skSeed, skPRF, pk := sk[:n], sk[n:2*n], sk[2*n:]
	s := newState(pk[:n], skSeed)
	defer s.wipe()

	r := sig[:n]
	mac := hmac.New(sha256.New, skPRF)
	mac.Write(optRand)
	writeMessage(mac, ctx, msg)
	var digest [sha256.Size]byte
	copy(r, mac.Sum(digest[:0]))
	clear(digest[:])
	forsLeaves, tree, keyPair := selectKeys(r, pk, ctx, msg)

	var adrs, rootsAdrs address
	var node [n]byte
	adrs.setLayerTree(0, tree)
	forsSig := sig[n:]
	for i, leaf := range forsLeaves {
		treeSig := forsSig[i*forsSigSize:][:forsSigSize]
		s.prf(treeSig[:n], &adrs, adrsFORSPRF, keyPair, 0, leaf)
		s.treeRoot(s.roots[i*n:][:n], treeSig[n:], &adrs, keyPair, leaf, true)
	}
	rootsAdrs.setType(&adrs, adrsFORSRoots, keyPair)
	s.thash(node[:], &rootsAdrs, s.roots[:])

	htSig := sig[n+forsTrees*forsSigSize:]
	for layer := range layers {
		layerSig := htSig[layer*xmssSigSize:][:xmssSigSize]
		adrs.setLayerTree(layer, tree)
		digits := wotsDigits(node[:])
		for i := range uint32(wotsChains) {
			chain := layerSig[i*n:][:n]
			s.prf(chain, &adrs, adrsWOTSPRF, keyPair, i, 0)
			s.chain(chain, &adrs, keyPair, i, 0, digits[i])
		}
		s.treeRoot(node[:], layerSig[wotsChains*n:], &adrs, 0, keyPair, false)
		keyPair = uint32(tree & xmssLeafMask)
		tree >>= xmssHeight
	}
}

// Verify reports whether sig is a valid signature of msg for the context ctx.
func Verify(publicKey, msg, ctx, sig []byte) bool {
	if len(publicKey) != PublicKeySize || len(sig) != SignatureSize || len(ctx) > MaxContextSize {
		return false
	}
	s := newState(publicKey[:n], nil)
	// Sign uses Verify on candidates it may reject, so don't leave anything derived from them behind.
	defer s.wipe()
	forsLeaves, tree, keyPair := selectKeys(sig[:n], publicKey, ctx, msg)

	var adrs, sub address
	var node [n]byte
	adrs.setLayerTree(0, tree)
	sub.setType(&adrs, adrsFORSTree, keyPair)
	forsSig := sig[n:]
	for i, leaf := range forsLeaves {
		treeSig := forsSig[i*forsSigSize:][:forsSigSize]
		root := s.roots[i*n:][:n]
		sub.setWords(0, leaf)
		s.thash(root, &sub, treeSig[:n])
		s.rootFromPath(root, &sub, leaf, treeSig[n:])
	}
	sub.setType(&adrs, adrsFORSRoots, keyPair)
	s.thash(node[:], &sub, s.roots[:])

	htSig := sig[n+forsTrees*forsSigSize:]
	for layer := range layers {
		layerSig := htSig[layer*xmssSigSize:][:xmssSigSize]
		adrs.setLayerTree(layer, tree)
		digits := wotsDigits(node[:])
		copy(s.chains[:], layerSig[:wotsChains*n])
		s.wotsPublicKey(node[:], &adrs, keyPair, &digits)
		sub.setType(&adrs, adrsTree, 0)
		s.rootFromPath(node[:], &sub, keyPair, layerSig[wotsChains*n:])
		keyPair = uint32(tree & xmssLeafMask)
		tree >>= xmssHeight
	}
	return subtle.ConstantTimeCompare(node[:], publicKey[n:]) == 1
}
