// Package cksum implements the POSIX cksum checksum (the one printed by the
// cksum command). Photina uses it for lock-file names and for the change
// markers inside generated gallery fragments.
package cksum

import (
	"fmt"
	"io"
	"os"
)

var table = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for range 8 {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04C11DB7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return
}()

// Sum returns the checksum and byte count of data.
func Sum(data []byte) (uint32, int) {
	var crc uint32
	for _, b := range data {
		crc = crc<<8 ^ table[byte(crc>>24)^b]
	}
	for n := len(data); n != 0; n >>= 8 {
		crc = crc<<8 ^ table[byte(crc>>24)^byte(n)]
	}
	return ^crc, len(data)
}

// String is the "checksum:size" form used in fragment markers.
func String(data []byte) string {
	crc, n := Sum(data)
	return fmt.Sprintf("%d:%d", crc, n)
}

// File returns the "checksum:size" form of a file's contents.
func File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return "", err
	}
	return String(data), nil
}
