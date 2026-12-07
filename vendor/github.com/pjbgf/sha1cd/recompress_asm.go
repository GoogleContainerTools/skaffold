//go:build !noasm && gc && (amd64 || arm64)

package sha1cd

import (
	"math/bits"

	shared "github.com/pjbgf/sha1cd/internal"
	"github.com/pjbgf/sha1cd/ubc"
)

// collidedHW reports whether one of the DVs in mask describes an attack that
// the block, compressed by the assembly block into h, belongs to.
//
// The assembly blocks store the states before steps 56 and 64, as the SHA-1
// instructions run four steps at a time. The partner block shares the state
// before step 58 or 65 with this one, so its state at the nearest four step
// boundary is a step or two away, and recompressHW runs from there.
//
// recompressHW is called directly rather than passed in, so that its
// arguments are known not to escape and hashing stays free of allocations.
//
//go:noinline
func collidedHW(m1 *[shared.Rounds]uint32, cs *[shared.PreStepState][shared.WordBuffers]uint32,
	h *[shared.WordBuffers]uint32, mask uint32) bool {
	dvs := ubc.SHA1_dvs()
	var at58 [shared.WordBuffers]uint32
	have58 := false

	for rest := mask; rest != 0; rest &= rest - 1 {
		dv := &dvs[bits.TrailingZeros32(rest)]
		var at [shared.WordBuffers]uint32
		var from uint32

		switch dv.TestT {
		case 58:
			if !have58 {
				at58 = cs[1]
				for i := 56; i < 58; i++ {
					stepMaj(&at58, m1[i])
				}
				have58 = true
			}
			at = at58
			for i := 58; i < 60; i++ {
				stepMaj(&at, m1[i]^dv.Dm[i])
			}
			from = 60
		case 65:
			// Undoing step 64 with the partner's word instead of this
			// block's leaves A to D as they are and moves E by the
			// difference between the two words.
			at = cs[2]
			at[4] += m1[64] - (m1[64] ^ dv.Dm[64])
			from = 64
		default:
			panic("sha1cd: DV with an unsupported testT")
		}

		if recompressHW(m1, &dv.Dm, from, &at, h) {
			return true
		}
	}
	return false
}

// stepMaj runs one of steps 40 to 59 on the state s.
func stepMaj(s *[shared.WordBuffers]uint32, w uint32) {
	a, b, c, d, e := s[0], s[1], s[2], s[3], s[4]
	f := ((b | c) & d) | (b & c)
	t := bits.RotateLeft32(a, 5) + f + e + w + shared.K2
	s[0], s[1], s[2], s[3], s[4] = t, a, bits.RotateLeft32(b, 30), c, d
}
