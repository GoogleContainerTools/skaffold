package ubc

import "math/bits"

//go:generate go run ../internal/ubcgen -out .

// tailCheck says that bit a of W[i] XOR bit b of W[j] must equal c.
type tailCheck struct {
	i, a, j, b, c uint8
}

// tailSpan locates the checks of one DV in a tailChecks table.
type tailSpan struct {
	start uint16
	n     uint8
}

// tail rules out, among the DVs in mask, those for which one of their checks
// fails. Each form's prefix leaves few DVs standing, so the tail visits only
// the checks that belong to them. Together with the prefix the checks span
// each DV's unavoidable bit conditions, so the result is exactly the mask the
// full set of conditions gives.
func tail(W *[80]uint32, mask uint32, checks []tailCheck, spans *[32]tailSpan) uint32 {
	out := mask
	for rest := mask; rest != 0; rest &= rest - 1 {
		dv := bits.TrailingZeros32(rest)
		s := spans[dv]
		for _, c := range checks[s.start : int(s.start)+int(s.n)] {
			if (W[c.i]>>c.a^W[c.j]>>c.b)&1 != uint32(c.c) {
				out &^= 1 << dv
				break
			}
		}
	}
	return out
}

// calculateDvMaskGeneric is the portable implementation of CalculateDvMask.
func calculateDvMaskGeneric(W *[80]uint32) uint32 {
	mask := prefixScalar(W)
	if mask == 0 {
		return 0
	}
	return tail(W, mask, tailChecksScalar[:], &tailSpansScalar)
}
