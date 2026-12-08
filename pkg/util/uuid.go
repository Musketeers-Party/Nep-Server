package util

import (
	"crypto/rand"
	"fmt"
	"time"
)

// NewUUIDv7 generates a new UUID version 7 as a canonical string representation.
func NewUUIDv7() (string, error) {
	var value [16]byte

	// Get current timestamp in milliseconds
	timestamp := time.Now().UnixMilli()

	// Timestamp: 48 bits (6 bytes)
	value[0] = byte(timestamp >> 40)
	value[1] = byte(timestamp >> 32)
	value[2] = byte(timestamp >> 24)
	value[3] = byte(timestamp >> 16)
	value[4] = byte(timestamp >> 8)
	value[5] = byte(timestamp)

	// Random bytes for the rest
	_, err := rand.Read(value[6:])
	if err != nil {
		return "", err
	}

	// Set version to 7 (bits 4-7 of byte 6)
	value[6] = (value[6] & 0x0f) | 0x70

	// Set variant to 2 (bits 6-7 of byte 8, variant 1: 10xx)
	value[8] = (value[8] & 0x3f) | 0x80

	return fmt.Sprintf("%x-%x-%x-%x-%x",
		value[0:4],
		value[4:6],
		value[6:8],
		value[8:10],
		value[10:16]), nil
}
