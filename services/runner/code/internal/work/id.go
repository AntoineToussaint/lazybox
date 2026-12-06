package work

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"
)

// newID is a ULID-shaped identifier: 48 bits of milliseconds and 80 random
// bits in Crockford base32, so IDs sort by creation time.
func newID(at time.Time) string {
	const alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	var raw [16]byte
	ms := uint64(at.UnixMilli())
	for i := 5; i >= 0; i-- {
		raw[i] = byte(ms)
		ms >>= 8
	}
	_, _ = rand.Read(raw[6:])
	var out strings.Builder
	// 128 bits read as 130 with two leading zero bits: 26 characters.
	acc, bits := uint64(0), 2
	for _, b := range raw {
		acc = acc<<8 | uint64(b)
		bits += 8
		for bits >= 5 {
			bits -= 5
			out.WriteByte(alphabet[(acc>>uint(bits))&31])
		}
	}
	return out.String()
}

// shortID is a readable identifier with a kind prefix: m_3f9a2c1b.
func shortID(prefix string) string {
	var raw [4]byte
	_, _ = rand.Read(raw[:])
	return fmt.Sprintf("%s_%x", prefix, raw)
}
