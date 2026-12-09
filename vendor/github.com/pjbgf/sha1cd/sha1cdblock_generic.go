// Copyright 2009 The Go Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Originally from: https://github.com/go/blob/master/src/crypto/sha1/sha1block.go
// It has been modified to support collision detection.

package sha1cd

import (
	"fmt"
	"math/bits"

	shared "github.com/pjbgf/sha1cd/internal"
	"github.com/pjbgf/sha1cd/ubc"
)

var forceGeneric bool

// blockGeneric is a portable, pure Go version of the SHA-1 block step.
// It's used by sha1block_generic.go and tests.
func blockGeneric(dig *digest, p []byte) {
	// Expand directly into the schedule retained for collision detection.
	// Every word is overwritten for each block, including rehashes.
	var m1 [shared.Rounds]uint32

	// cs stores the pre-step compression state for only the steps required for the
	// collision detection, which are 0, 58 and 65.
	// Refer to ubc/const.go for more details.
	cs := [shared.PreStepState][shared.WordBuffers]uint32{}

	h0, h1, h2, h3, h4 := dig.h[0], dig.h[1], dig.h[2], dig.h[3], dig.h[4]
	for len(p) >= shared.Chunk {
		hi := 1

		// Collision attacks are thwarted by hashing a detected near-collision block 3 times.
		// Think of it as extending SHA-1 from 80-steps to 240-steps for such blocks:
		// 		The best collision attacks against SHA-1 have complexity about 2^60,
		// 		thus for 240-steps an immediate lower-bound for the best cryptanalytic attacks would be 2^180.
		// 		An attacker would be better off using a generic birthday search of complexity 2^80.
	rehash:
		a, b, c, d, e := h0, h1, h2, h3, h4

		// Each of the four 20-iteration rounds
		// differs only in the computation of f and
		// the choice of K (K0, K1, etc).
		i := 0

		// Store pre-step compression state for the collision detection.
		cs[0] = [shared.WordBuffers]uint32{a, b, c, d, e}

		for ; i < 16; i++ {
			// load step
			j := i * 4
			m1[i] = uint32(p[j])<<24 | uint32(p[j+1])<<16 | uint32(p[j+2])<<8 | uint32(p[j+3])

			f := b&c | (^b)&d
			t := bits.RotateLeft32(a, 5) + f + e + m1[i] + shared.K0
			a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
		}
		for ; i < 20; i++ {
			tmp := m1[i-3] ^ m1[i-8] ^ m1[i-14] ^ m1[i-16]
			m1[i] = tmp<<1 | tmp>>(32-1)

			f := b&c | (^b)&d
			t := bits.RotateLeft32(a, 5) + f + e + m1[i] + shared.K0
			a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
		}
		for ; i < 40; i++ {
			tmp := m1[i-3] ^ m1[i-8] ^ m1[i-14] ^ m1[i-16]
			m1[i] = tmp<<1 | tmp>>(32-1)

			f := b ^ c ^ d
			t := bits.RotateLeft32(a, 5) + f + e + m1[i] + shared.K1
			a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
		}
		for ; i < 60; i++ {
			if i == 58 {
				// Store pre-step compression state for the collision detection.
				cs[1] = [shared.WordBuffers]uint32{a, b, c, d, e}
			}

			tmp := m1[i-3] ^ m1[i-8] ^ m1[i-14] ^ m1[i-16]
			m1[i] = tmp<<1 | tmp>>(32-1)

			f := ((b | c) & d) | (b & c)
			t := bits.RotateLeft32(a, 5) + f + e + m1[i] + shared.K2
			a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
		}
		for ; i < 80; i++ {
			if i == 65 {
				// Store pre-step compression state for the collision detection.
				cs[2] = [shared.WordBuffers]uint32{a, b, c, d, e}
			}

			tmp := m1[i-3] ^ m1[i-8] ^ m1[i-14] ^ m1[i-16]
			m1[i] = tmp<<1 | tmp>>(32-1)

			f := b ^ c ^ d
			t := bits.RotateLeft32(a, 5) + f + e + m1[i] + shared.K3
			a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
		}

		h0 += a
		h1 += b
		h2 += c
		h3 += d
		h4 += e

		if hi == 2 {
			hi++
			goto rehash
		}

		if hi == 1 {
			h := [shared.WordBuffers]uint32{h0, h1, h2, h3, h4}
			col := checkCollision(&m1, &cs, &h, ubc.CalculateDvMask(&m1))
			if col {
				dig.col = true
				hi++
				goto rehash
			}
		}

		p = p[shared.Chunk:]
	}

	dig.h[0], dig.h[1], dig.h[2], dig.h[3], dig.h[4] = h0, h1, h2, h3, h4
}

//go:noinline
func checkCollision(
	m1 *[shared.Rounds]uint32,
	cs *[shared.PreStepState][shared.WordBuffers]uint32,
	h *[shared.WordBuffers]uint32,
	mask uint32,
) bool {
	dvs := ubc.SHA1_dvs()

	// Walk the set bits rather than the table, whose entries are indexed
	// by their mask bit, so that only the candidates are read.
	for rest := mask; rest != 0; rest &= rest - 1 {
		dv := &dvs[bits.TrailingZeros32(rest)]
		var csState *[shared.WordBuffers]uint32
		switch dv.TestT {
		case 58:
			csState = &cs[1]
		case 65:
			csState = &cs[2]
		default:
			panic(fmt.Sprintf("dvs data is trying to use a testT that isn't available: %d", dv.TestT))
		}

		// The partner block is m1 XOR the DV's message difference.
		if hasCollided(dv.TestT, m1, &dv.Dm, csState, h) {
			return true
		}
	}
	return false
}

// hasCollided reports whether the partner block m1 XOR dm, whose state before
// step is state, reaches the chaining value h from some input chaining value.
//
// state holds A to E in order, as every block implementation stores them.
// The port of ubc_check.c's recompression this replaces read the state
// before step 58 in the rotated layout the C code stores it in, so it never
// confirmed an attack along the DVs that are tested from step 58.
//
//go:nosplit
func hasCollided(step uint32, m1, dm *[shared.Rounds]uint32,
	state *[shared.WordBuffers]uint32, h *[shared.WordBuffers]uint32) bool {
	// Walk back from the state before step to the partner's input chaining
	// value. Undoing step i recovers B from C, and E from the A it produced.
	a, b, c, d, e := state[0], state[1], state[2], state[3], state[4]
	i := int(step) - 1
	for ; i >= 60; i-- {
		next := a
		a, b, c, d = b, bits.RotateLeft32(c, 2), d, e
		e = next - (bits.RotateLeft32(a, 5) + (b ^ c ^ d) + shared.K3 + (m1[i] ^ dm[i]))
	}
	for ; i >= 40; i-- {
		next := a
		a, b, c, d = b, bits.RotateLeft32(c, 2), d, e
		e = next - (bits.RotateLeft32(a, 5) + ((b|c)&d | b&c) + shared.K2 + (m1[i] ^ dm[i]))
	}
	for ; i >= 20; i-- {
		next := a
		a, b, c, d = b, bits.RotateLeft32(c, 2), d, e
		e = next - (bits.RotateLeft32(a, 5) + (b ^ c ^ d) + shared.K1 + (m1[i] ^ dm[i]))
	}
	for ; i >= 0; i-- {
		next := a
		a, b, c, d = b, bits.RotateLeft32(c, 2), d, e
		e = next - (bits.RotateLeft32(a, 5) + (b&c | ^b&d) + shared.K0 + (m1[i] ^ dm[i]))
	}
	ihv := [shared.WordBuffers]uint32{a, b, c, d, e}

	// Run forward from the same state to the end of the block.
	a, b, c, d, e = state[0], state[1], state[2], state[3], state[4]
	i = int(step)
	for ; i < 20; i++ {
		t := bits.RotateLeft32(a, 5) + (b&c | ^b&d) + e + shared.K0 + (m1[i] ^ dm[i])
		a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
	}
	for ; i < 40; i++ {
		t := bits.RotateLeft32(a, 5) + (b ^ c ^ d) + e + shared.K1 + (m1[i] ^ dm[i])
		a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
	}
	for ; i < 60; i++ {
		t := bits.RotateLeft32(a, 5) + ((b|c)&d | b&c) + e + shared.K2 + (m1[i] ^ dm[i])
		a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
	}
	for ; i < 80; i++ {
		t := bits.RotateLeft32(a, 5) + (b ^ c ^ d) + e + shared.K3 + (m1[i] ^ dm[i])
		a, b, c, d, e = t, a, bits.RotateLeft32(b, 30), c, d
	}

	return ((ihv[0]+a)^h[0])|((ihv[1]+b)^h[1])|((ihv[2]+c)^h[2])|((ihv[3]+d)^h[3])|((ihv[4]+e)^h[4]) == 0
}
