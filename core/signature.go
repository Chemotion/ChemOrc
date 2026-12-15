package core

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/mldsa"
	"crypto/sha256"
	"slices"
	"strings"
)

// Signature algorithms (the "Signatures" constants in constants.go): one seed
// makes a key of any of them; a hybrid's public key and signature are its
// components' concatenated, and it verifies only when every component does.
// Switching the algorithm of new keys is InstallationKeyAlg; a new component
// is an entry in signatureComponents.

// signatureComponent is one classical or post-quantum signature scheme.
type signatureComponent struct {
	pubSize, sigSize int
	// newKey makes the key of a seed of SignatureSeedBytes: its public key
	// and a function that signs with it
	newKey func(seed []byte) (pub []byte, sign func(msg []byte) ([]byte, error), err error)
	verify func(pub, msg, sig []byte) bool
}

var signatureComponents = map[string]signatureComponent{
	SignatureAlgEd25519: {
		pubSize: ed25519.PublicKeySize, sigSize: ed25519.SignatureSize,
		newKey: func(seed []byte) ([]byte, func([]byte) ([]byte, error), error) {
			priv := ed25519.NewKeyFromSeed(seed)
			return priv.Public().(ed25519.PublicKey), func(msg []byte) ([]byte, error) { return ed25519.Sign(priv, msg), nil }, nil
		},
		verify: func(pub, msg, sig []byte) bool { return ed25519.Verify(pub, msg, sig) },
	},
	SignatureAlgMLDSA44: {
		pubSize: mldsa.MLDSA44PublicKeySize, sigSize: mldsa.MLDSA44SignatureSize,
		newKey: func(seed []byte) ([]byte, func([]byte) ([]byte, error), error) {
			priv, err := mldsa.NewPrivateKey(mldsa.MLDSA44(), seed)
			if err != nil {
				return nil, nil, err
			}
			// hedged (randomised) signing, the message signed directly with
			// the empty context
			return priv.PublicKey().Bytes(), func(msg []byte) ([]byte, error) { return priv.Sign(nil, msg, &mldsa.Options{}) }, nil
		},
		verify: func(pub, msg, sig []byte) bool {
			pk, err := mldsa.NewPublicKey(mldsa.MLDSA44(), pub)
			return err == nil && mldsa.Verify(pk, msg, sig, nil) == nil
		},
	},
}

// signatureAlgs are the algorithms a key may have, by their components in
// the order of concatenation. A component alone (mldsa44, ed25519) is not
// one.
var signatureAlgs = map[string][]string{
	SignatureAlgMLDSA44Ed25519: {SignatureAlgMLDSA44, SignatureAlgEd25519},
}

// componentSeed is the seed of one component: Ed25519 takes the seed as it
// is, any other its HKDF-SHA256 with the component's own info.
func componentSeed(name string, seed []byte) ([]byte, error) {
	if name == SignatureAlgEd25519 {
		return seed, nil
	}
	return hkdf.Key(sha256.New, seed, nil, SignatureSeedInfo+name, SignatureSeedBytes)
}

// Signer signs with a key of one of the signature algorithms. Its public key
// may be shown and sent; the seed it was made from never leaves it.
type Signer struct {
	alg   string
	pub   []byte
	signs []func(msg []byte) ([]byte, error)
}

// NewSigner makes the key of alg from a seed of SignatureSeedBytes.
func NewSigner(alg string, seed []byte) (*Signer, error) {
	names, ok := signatureAlgs[alg]
	if !ok {
		return nil, ToError("unknown signature algorithm %q", alg)
	}
	if len(seed) != SignatureSeedBytes {
		return nil, ToError("a %s key needs a seed of %d bytes", alg, SignatureSeedBytes)
	}
	s := &Signer{alg: alg}
	for _, name := range names {
		cs, err := componentSeed(name, seed)
		if err != nil {
			return nil, err
		}
		pub, sign, err := signatureComponents[name].newKey(cs)
		if err != nil {
			return nil, ToError("could not make the %s half of a %s key: %w", name, alg, err)
		}
		s.pub = append(s.pub, pub...)
		s.signs = append(s.signs, sign)
	}
	return s, nil
}

// Alg is the signer's algorithm.
func (s *Signer) Alg() string { return s.alg }

// PublicKey is the public key: the components' concatenated.
func (s *Signer) PublicKey() []byte { return slices.Clone(s.pub) }

// Sign signs msg with every component; the signature is theirs
// concatenated.
func (s *Signer) Sign(msg []byte) ([]byte, error) {
	var sig []byte
	for _, sign := range s.signs {
		part, err := sign(msg)
		if err != nil {
			return nil, err
		}
		sig = append(sig, part...)
	}
	return sig, nil
}

// VerifySignature checks sig over msg against the public key pub of alg:
// the lengths must be alg's exactly, and every component must verify.
func VerifySignature(alg string, pub, msg, sig []byte) error {
	names, ok := signatureAlgs[alg]
	if !ok {
		return ToError("unknown signature algorithm %q", alg)
	}
	pubSize, sigSize := 0, 0
	for _, name := range names {
		pubSize += signatureComponents[name].pubSize
		sigSize += signatureComponents[name].sigSize
	}
	if len(pub) != pubSize || len(sig) != sigSize {
		return ToError("not a %s public key and signature", alg)
	}
	var failed []string
	for _, name := range names {
		c := signatureComponents[name]
		if !c.verify(pub[:c.pubSize], msg, sig[:c.sigSize]) {
			failed = append(failed, name)
		}
		pub, sig = pub[c.pubSize:], sig[c.sigSize:]
	}
	if len(failed) > 0 {
		return ToError("the %s signature does not verify (%s)", alg, strings.Join(failed, ", "))
	}
	return nil
}
