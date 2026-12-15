package core

import (
	"bytes"
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"testing"
)

func testSeed(t *testing.T) []byte {
	t.Helper()
	seed := make([]byte, SignatureSeedBytes)
	if _, err := rand.Read(seed); err != nil {
		t.Fatal(err)
	}
	return seed
}

// TestSignatureRoundTrip: the hybrid signs and verifies; its public key and
// signature are ML-DSA-44's followed by Ed25519's.
func TestSignatureRoundTrip(t *testing.T) {
	msg := []byte(`{"install_id":"x"}`)
	for alg, sizes := range map[string][2]int{
		SignatureAlgMLDSA44Ed25519: {mldsa.MLDSA44PublicKeySize + ed25519.PublicKeySize, mldsa.MLDSA44SignatureSize + ed25519.SignatureSize},
	} {
		s, err := NewSigner(alg, testSeed(t))
		if err != nil {
			t.Fatalf("%s: %v", alg, err)
		}
		if s.Alg() != alg || len(s.PublicKey()) != sizes[0] {
			t.Errorf("%s: alg %q, public key %d bytes, want %d", alg, s.Alg(), len(s.PublicKey()), sizes[0])
		}
		sig, err := s.Sign(msg)
		if err != nil || len(sig) != sizes[1] {
			t.Fatalf("%s: signature %d bytes, %v; want %d", alg, len(sig), err, sizes[1])
		}
		if err := VerifySignature(alg, s.PublicKey(), msg, sig); err != nil {
			t.Errorf("%s: a good signature failed: %v", alg, err)
		}
		if err := VerifySignature(alg, s.PublicKey(), append(msg, ' '), sig); err == nil {
			t.Errorf("%s: a signature verified over other bytes", alg)
		}
	}
}

// TestHybridNeedsBothHalves: a signature whose ML-DSA or Ed25519 half is
// changed, missing or taken from another key is refused.
func TestHybridNeedsBothHalves(t *testing.T) {
	msg := []byte("report")
	s, _ := NewSigner(SignatureAlgMLDSA44Ed25519, testSeed(t))
	other, _ := NewSigner(SignatureAlgMLDSA44Ed25519, testSeed(t))
	sig, _ := s.Sign(msg)
	otherSig, _ := other.Sign(msg)
	split := mldsa.MLDSA44SignatureSize
	flip := func(i int) []byte {
		b := bytes.Clone(sig)
		b[i] ^= 1
		return b
	}
	for name, bad := range map[string][]byte{
		"ML-DSA half changed":    flip(10),
		"Ed25519 half changed":   flip(split + 10),
		"ML-DSA half of another": append(bytes.Clone(otherSig[:split]), sig[split:]...),
		"Ed25519 half of other":  append(bytes.Clone(sig[:split]), otherSig[split:]...),
		"Ed25519 half only":      sig[split:],
		"ML-DSA half only":       sig[:split],
		"truncated":              sig[:len(sig)-1],
		"empty":                  nil,
	} {
		if err := VerifySignature(SignatureAlgMLDSA44Ed25519, s.PublicKey(), msg, bad); err == nil {
			t.Errorf("%s: verified", name)
		}
	}
	// nor does a key of the wrong length, or an unknown algorithm
	if err := VerifySignature(SignatureAlgMLDSA44Ed25519, s.PublicKey()[1:], msg, sig); err == nil {
		t.Error("a short public key verified")
	}
	if err := VerifySignature(SignatureAlgEd25519, s.PublicKey(), msg, sig); err == nil {
		t.Error("a hybrid signature verified as Ed25519")
	}
	if err := VerifySignature("rsa", s.PublicKey(), msg, sig); err == nil {
		t.Error("an unknown algorithm verified")
	}
}

// TestSignerSeedRule: the Ed25519 half of a hybrid is the Ed25519 key of
// the seed itself, the ML-DSA half is not made from the seed itself, and the
// same seed gives the same key.
func TestSignerSeedRule(t *testing.T) {
	seed := testSeed(t)
	hybrid, _ := NewSigner(SignatureAlgMLDSA44Ed25519, seed)
	again, _ := NewSigner(SignatureAlgMLDSA44Ed25519, seed)
	if !bytes.Equal(hybrid.PublicKey()[mldsa.MLDSA44PublicKeySize:], ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)) {
		t.Error("the hybrid's Ed25519 half is not the seed's Ed25519 key")
	}
	if !bytes.Equal(hybrid.PublicKey(), again.PublicKey()) {
		t.Error("the same seed made different hybrid keys")
	}
	direct, _ := mldsa.NewPrivateKey(mldsa.MLDSA44(), seed)
	if bytes.Equal(hybrid.PublicKey()[:mldsa.MLDSA44PublicKeySize], direct.PublicKey().Bytes()) {
		t.Error("the ML-DSA half is made from the seed itself, not from its own derived seed")
	}
	for _, bad := range [][]byte{nil, seed[:31], append(bytes.Clone(seed), 0)} {
		if _, err := NewSigner(SignatureAlgMLDSA44Ed25519, bad); err == nil {
			t.Errorf("a seed of %d bytes was taken", len(bad))
		}
	}
	if _, err := NewSigner("rsa", seed); err == nil {
		t.Error("an unknown algorithm was taken")
	}
	for _, component := range []string{SignatureAlgMLDSA44, SignatureAlgEd25519} {
		if _, err := NewSigner(component, seed); err == nil {
			t.Errorf("the component %s alone was taken as an algorithm", component)
		}
	}
}
