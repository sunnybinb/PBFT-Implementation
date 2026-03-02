package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"

	"github.com/ben/pbft/pkg/pbft/types"
)

// GenerateKeyPair generates an ed25519 keypair.
func GenerateKeyPair() (pub ed25519.PublicKey, priv ed25519.PrivateKey, err error) {
	pub, priv, err = ed25519.GenerateKey(rand.Reader)
	return pub, priv, err
}

// Sign signs raw bytes.
func Sign(priv ed25519.PrivateKey, data []byte) ([]byte, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return nil, errors.New("invalid private key")
	}
	return ed25519.Sign(priv, data), nil
}

// Verify verifies a raw signature.
func Verify(pub ed25519.PublicKey, data []byte, sig []byte) bool {
	if len(pub) != ed25519.PublicKeySize {
		return false
	}
	if len(sig) != ed25519.SignatureSize {
		return false
	}
	return ed25519.Verify(pub, data, sig)
}

// SignEnvelope signs canonical bytes of an envelope.
func SignEnvelope(priv ed25519.PrivateKey, env types.Envelope) ([]byte, error) {
	canonical, err := types.CanonicalBytes(env)
	if err != nil {
		return nil, err
	}
	return Sign(priv, canonical)
}

// VerifyEnvelope verifies env.Signature against canonical envelope bytes.
func VerifyEnvelope(pub ed25519.PublicKey, env types.Envelope) (bool, error) {
	if len(env.Signature) == 0 {
		return false, errors.New("envelope signature is required")
	}
	canonical, err := types.CanonicalBytes(env)
	if err != nil {
		return false, err
	}
	return Verify(pub, canonical, env.Signature), nil
}
