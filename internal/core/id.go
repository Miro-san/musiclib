package core

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
)

// NewUUIDv4 returns a canonical lowercase RFC 4122 version 4 UUID string
// generated from crypto/rand (zero external dependencies).
func NewUUIDv4() (string, error) {
	var b [16]byte
	if _, err := io.ReadFull(rand.Reader, b[:]); err != nil {
		return "", fmt.Errorf("core: generate uuid v4: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant 10xx

	var out [36]byte
	hex.Encode(out[0:8], b[0:4])
	out[8] = '-'
	hex.Encode(out[9:13], b[4:6])
	out[13] = '-'
	hex.Encode(out[14:18], b[6:8])
	out[18] = '-'
	hex.Encode(out[19:23], b[8:10])
	out[23] = '-'
	hex.Encode(out[24:36], b[10:16])
	return string(out[:]), nil
}

// ValidateUUIDv4 checks that id is a canonical lowercase UUID v4 string
// (8-4-4-4-12 hex digits, version nibble 4, RFC 4122 variant 8/9/a/b).
func ValidateUUIDv4(id string) error {
	if len(id) != 36 {
		return fmt.Errorf("%w: invalid UUID v4 length %d", ErrInvalidInput, len(id))
	}
	for i := 0; i < 36; i++ {
		c := id[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return fmt.Errorf("%w: invalid UUID v4 separator at index %d", ErrInvalidInput, i)
			}
			continue
		}
		if !isLowerHex(c) {
			return fmt.Errorf("%w: invalid UUID v4 character at index %d", ErrInvalidInput, i)
		}
	}
	if id[14] != '4' {
		return fmt.Errorf("%w: UUID version nibble must be 4", ErrInvalidInput)
	}
	switch id[19] {
	case '8', '9', 'a', 'b':
	default:
		return fmt.Errorf("%w: UUID variant nibble must be 8, 9, a, or b", ErrInvalidInput)
	}
	return nil
}

func isLowerHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')
}
