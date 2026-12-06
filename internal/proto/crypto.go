package proto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

// TagSize is the AES-GCM tag that follows each sealed message.
const TagSize = 16

// Random returns n random bytes.
func Random(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand doesn't fail on supported systems
	}
	return b
}

// SHA256 of b.
func SHA256(b []byte) []byte {
	s := sha256.Sum256(b)
	return s[:]
}

// HKDF is HKDF-SHA256 (RFC 5869).
func HKDF(ikm, salt []byte, info string, n int) []byte {
	k, err := hkdf.Key(sha256.New, ikm, salt, info, n)
	if err != nil {
		panic(err) // only for n out of range, a programming error
	}
	return k
}

// NewKey makes a P-256 key for pairing.
func NewKey() *ecdh.PrivateKey {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		panic(err)
	}
	return k
}

// PublicBytes is the X9.63 uncompressed point, 04 || X || Y (65 bytes): what CryptoKit's x963Representation is.
func PublicBytes(k *ecdh.PrivateKey) []byte { return k.PublicKey().Bytes() }

// ECDH is the raw shared secret (the X coordinate) with the other side's X9.63 public key. A key that isn't a
// valid point on P-256 is an error.
func ECDH(mine *ecdh.PrivateKey, theirs []byte) ([]byte, error) {
	if len(theirs) != 65 || theirs[0] != 4 {
		return nil, errors.New("bad public key")
	}
	pub, err := ecdh.P256().NewPublicKey(theirs)
	if err != nil {
		return nil, err
	}
	return mine.ECDH(pub)
}

// PairCode is the six digits both screens show while pairing.
func PairCode(shared, computerPub, phonePub []byte) string {
	b := HKDF(shared, concat(computerPub, phonePub), "gooblink sas", 4)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(b)%1_000_000)
}

// LongTermKey is the key kept after pairing.
func LongTermKey(shared, computerPub, phonePub []byte) []byte {
	return HKDF(shared, concat(computerPub, phonePub), "gooblink ltk", 32)
}

// SessionKeys are the keys of one connection: computer → phone, phone → computer.
func SessionKeys(ltk, nonceComputer, noncePhone []byte) (toPhone, fromPhone []byte) {
	salt := concat(nonceComputer, noncePhone)
	return HKDF(ltk, salt, "gooblink m2p", 32), HKDF(ltk, salt, "gooblink p2m", 32)
}

func concat(a, b []byte) []byte { return append(append(make([]byte, 0, len(a)+len(b)), a...), b...) }

// ErrOpen is returned when a message doesn't decrypt: the wrong key, a changed byte, or one out of order.
var ErrOpen = errors.New("message didn't decrypt")

// Sealer is one direction of a connection: AES-256-GCM, the nonce is four zero bytes and the count of messages
// so far in this direction (8 bytes BE), so a replayed, dropped or reordered message fails to open. The count
// moves on with every Seal and every Open, failed or not, as in the Swift and Kotlin versions.
type Sealer struct {
	aead cipher.AEAD
	n    uint64
}

// NewSealer takes a 32-byte key.
func NewSealer(key []byte) (*Sealer, error) {
	if len(key) != 32 {
		return nil, errors.New("key must be 32 bytes")
	}
	b, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		return nil, err
	}
	return &Sealer{aead: g}, nil
}

func (s *Sealer) nonce() []byte {
	var n [12]byte
	binary.BigEndian.PutUint64(n[4:], s.n)
	s.n++
	return n[:]
}

// Seal returns the ciphertext followed by the 16-byte tag.
func (s *Sealer) Seal(plain []byte) []byte { return s.aead.Seal(nil, s.nonce(), plain, nil) }

// Open checks and decrypts the next message in this direction.
func (s *Sealer) Open(sealed []byte) ([]byte, error) {
	if len(sealed) < TagSize {
		s.n++
		return nil, ErrOpen
	}
	p, err := s.aead.Open(nil, s.nonce(), sealed, nil)
	if err != nil {
		return nil, ErrOpen
	}
	return p, nil
}

// Count is how many messages this direction has handled.
func (s *Sealer) Count() uint64 { return s.n }
