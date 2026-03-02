package crypto

import (
	"bytes"
	"crypto/ed25519"
	"testing"

	"github.com/ben/pbft/pkg/pbft/types"
)

func TestHashDeterministic(t *testing.T) {
	a := Hash([]byte("abc"))
	b := Hash([]byte("abc"))
	if a != b {
		t.Fatalf("expected deterministic hash")
	}
}

func TestSignVerifyRawBytes(t *testing.T) {
	pub, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair failed: %v", err)
	}
	msg := []byte("hello pbft")
	sig, err := Sign(priv, msg)
	if err != nil {
		t.Fatalf("sign failed: %v", err)
	}
	if !Verify(pub, msg, sig) {
		t.Fatalf("verify should succeed")
	}
}

func TestVerifyFailsOnPayloadTamper(t *testing.T) {
	pub, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair failed: %v", err)
	}
	msg := []byte("hello pbft")
	sig, err := Sign(priv, msg)
	if err != nil {
		t.Fatalf("sign failed: %v", err)
	}
	tampered := []byte("hello pbft?")
	if Verify(pub, tampered, sig) {
		t.Fatalf("verify should fail for tampered payload")
	}
}

func TestVerifyFailsWithWrongPublicKey(t *testing.T) {
	_, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair failed: %v", err)
	}
	wrongPub, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair failed: %v", err)
	}
	msg := []byte("hello pbft")
	sig, err := Sign(priv, msg)
	if err != nil {
		t.Fatalf("sign failed: %v", err)
	}
	if Verify(wrongPub, msg, sig) {
		t.Fatalf("verify should fail with wrong public key")
	}
}

func TestEnvelopeSignatureRoundTrip(t *testing.T) {
	pub, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair failed: %v", err)
	}
	env := types.Envelope{
		Type:      types.MessageTypePrepare,
		View:      1,
		Seq:       2,
		Digest:    []byte("digest"),
		ReplicaID: 3,
		Timestamp: 1700000004,
		Payload:   []byte("payload"),
	}
	sig, err := SignEnvelope(priv, env)
	if err != nil {
		t.Fatalf("sign envelope failed: %v", err)
	}
	env.Signature = sig

	ok, err := VerifyEnvelope(pub, env)
	if err != nil {
		t.Fatalf("verify envelope failed: %v", err)
	}
	if !ok {
		t.Fatalf("envelope verify should succeed")
	}
}

func TestEnvelopeSignatureFailsAfterCoreFieldMutation(t *testing.T) {
	pub, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair failed: %v", err)
	}
	env := types.Envelope{
		Type:      types.MessageTypeCommit,
		View:      1,
		Seq:       2,
		Digest:    []byte("digest"),
		ReplicaID: 3,
		Timestamp: 1700000005,
		Payload:   []byte("payload"),
	}
	sig, err := SignEnvelope(priv, env)
	if err != nil {
		t.Fatalf("sign envelope failed: %v", err)
	}
	env.Signature = sig

	env.Seq = 3
	ok, err := VerifyEnvelope(pub, env)
	if err != nil {
		t.Fatalf("verify envelope failed: %v", err)
	}
	if ok {
		t.Fatalf("verify should fail after mutation")
	}
}

func TestSignRejectsInvalidPrivateKey(t *testing.T) {
	_, err := Sign(ed25519.PrivateKey([]byte("short")), []byte("a"))
	if err == nil {
		t.Fatalf("expected invalid private key error")
	}
}

func TestVerifyEnvelopeRequiresSignature(t *testing.T) {
	pub, _, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair failed: %v", err)
	}
	_, err = VerifyEnvelope(pub, types.Envelope{Type: types.MessageTypePrepare, Seq: 1, Digest: []byte("d"), Timestamp: 1})
	if err == nil {
		t.Fatalf("expected missing signature error")
	}
}

func TestCanonicalSignedBytesStable(t *testing.T) {
	_, priv, err := GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate keypair failed: %v", err)
	}
	env := types.Envelope{
		Type:      types.MessageTypePrepare,
		View:      10,
		Seq:       22,
		Digest:    []byte("digest"),
		ReplicaID: 9,
		Timestamp: 1700000006,
		Payload:   []byte("payload"),
	}
	sigA, err := SignEnvelope(priv, env)
	if err != nil {
		t.Fatalf("sign envelope failed: %v", err)
	}
	env.Signature = []byte("ignored")
	sigB, err := SignEnvelope(priv, env)
	if err != nil {
		t.Fatalf("sign envelope failed: %v", err)
	}
	if !bytes.Equal(sigA, sigB) {
		t.Fatalf("signature should only depend on canonical fields")
	}
}
