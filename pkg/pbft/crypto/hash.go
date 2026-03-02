package crypto

import "crypto/sha256"

// Hash computes a sha256 digest.
func Hash(data []byte) [32]byte {
	return sha256.Sum256(data)
}
