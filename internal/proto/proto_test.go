package proto

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
)

// The vectors are the legacy apps' (mac/Tests/BridgeCoreTests/ProtoTests.swift, android/.../Vectors.kt), produced
// by CryptoKit and checked by both: this implementation must agree byte for byte.

func unhex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

func seq(n int, f func(i int) byte) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = f(i)
	}
	return b
}

var hi = []byte(`{"t":"hi"}`)

func TestHKDFVector(t *testing.T) {
	got := HKDF(unhex("0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b"), unhex("000102030405060708090a0b0c"), "gooblink", 42)
	if hex.EncodeToString(got) != "274fa78aeeae08409d23f232e822245069b5b19fb60b982f72cf06e6591d061ccb9983c717cff3467e47" {
		t.Fatalf("hkdf %x", got)
	}
}

func TestSessionVector(t *testing.T) {
	ltk := seq(32, func(i int) byte { return byte(i) })
	m2p, p2m := SessionKeys(ltk, seq(16, func(i int) byte { return 0xa0 + byte(i) }), seq(16, func(i int) byte { return 0xb0 + byte(i) }))
	if hex.EncodeToString(m2p) != "870bd3bece5a857d96a0b5d57f3a6db474bbc8c5cbf3a30da5055e488c4a86f8" {
		t.Fatalf("m2p %x", m2p)
	}
	if hex.EncodeToString(p2m) != "958aec06f07897c54dbb2bd150d98ae0ca6bf6df50470194cf53778ef3c151ec" {
		t.Fatalf("p2m %x", p2m)
	}
	s, _ := NewSealer(m2p)
	if got := hex.EncodeToString(s.Seal(hi)); got != "26a86f95ef14a3753f5811623a57cc6c5412c811dfc571e2aff0" {
		t.Fatalf("sealed 0 %s", got)
	}
	if got := hex.EncodeToString(s.Seal(hi)); got != "56794de7925194bee34ee379f86240db98f353ad7cf6766bcea0" {
		t.Fatalf("sealed 1 %s", got)
	}
	o, _ := NewSealer(m2p)
	for _, c := range []string{"26a86f95ef14a3753f5811623a57cc6c5412c811dfc571e2aff0", "56794de7925194bee34ee379f86240db98f353ad7cf6766bcea0"} {
		p, err := o.Open(unhex(c))
		if err != nil || !bytes.Equal(p, hi) {
			t.Fatalf("open %s: %v %q", c, err, p)
		}
	}
}

func TestPairCodeVector(t *testing.T) {
	shared := seq(32, func(i int) byte { return byte(i * 3) })
	mp, pp := bytes.Repeat([]byte{1}, 65), bytes.Repeat([]byte{2}, 65)
	if c := PairCode(shared, mp, pp); c != "695107" {
		t.Fatalf("code %s", c)
	}
	if k := hex.EncodeToString(LongTermKey(shared, mp, pp)); k != "2284a51898633189d9c8337044879e5d5819fc1b7508f488eb42f6a0f68e6765" {
		t.Fatalf("ltk %s", k)
	}
}

func TestPairing(t *testing.T) {
	a, b := NewKey(), NewKey()
	ap, bp := PublicBytes(a), PublicBytes(b)
	if len(ap) != 65 || ap[0] != 4 {
		t.Fatalf("public key shape %d %x", len(ap), ap[0])
	}
	s1, err1 := ECDH(a, bp)
	s2, err2 := ECDH(b, ap)
	if err1 != nil || err2 != nil || !bytes.Equal(s1, s2) || len(s1) != 32 {
		t.Fatal("ecdh disagrees")
	}
	if len(PairCode(s1, ap, bp)) != 6 {
		t.Fatal("code length")
	}
	// Not a point on the curve, wrong length, compressed form: refused.
	bad := append([]byte{4}, bytes.Repeat([]byte{0xff}, 64)...)
	for _, k := range [][]byte{bad, bp[:33], append([]byte{2}, bp[1:33]...)} {
		if _, err := ECDH(a, k); err == nil {
			t.Fatalf("accepted bad key %x", k[:4])
		}
	}
}

func TestReplayTamperReorderWrongKey(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	out, _ := NewSealer(key)
	m0, m1 := out.Seal([]byte("zero")), out.Seal([]byte("one"))

	// replay
	in, _ := NewSealer(key)
	if _, err := in.Open(m0); err != nil {
		t.Fatal(err)
	}
	if _, err := in.Open(m0); !errors.Is(err, ErrOpen) {
		t.Fatal("replay accepted")
	}
	// reordering
	in2, _ := NewSealer(key)
	if _, err := in2.Open(m1); err == nil {
		t.Fatal("out-of-order accepted")
	}
	// tampering: any single bit, ciphertext or tag
	for i := range m0 {
		c := append([]byte(nil), m0...)
		c[i] ^= 0x01
		in3, _ := NewSealer(key)
		if _, err := in3.Open(c); err == nil {
			t.Fatalf("tampered byte %d accepted", i)
		}
	}
	// wrong key
	in4, _ := NewSealer(bytes.Repeat([]byte{8}, 32))
	if _, err := in4.Open(m0); err == nil {
		t.Fatal("wrong key accepted")
	}
	// too short to hold a tag
	in5, _ := NewSealer(key)
	if _, err := in5.Open(m0[:10]); err == nil {
		t.Fatal("short accepted")
	}
}

func TestFramesSurviveAnyCut(t *testing.T) {
	stream := append(NewFrame(Data, seq(300, func(i int) byte { return byte(i) })), NewFrame(Hello, bytes.Repeat([]byte{9}, 16))...)
	for _, cut := range []int{1, 3, 20, 182, 509, len(stream)} {
		var f Framer
		var got []Frame
		for i := 0; i < len(stream); i += cut {
			fr, err := f.Feed(stream[i:min(i+cut, len(stream))])
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, fr...)
		}
		if len(got) != 2 || got[0].Type != Data || len(got[0].Body) != 300 || got[1].Type != Hello || !bytes.Equal(got[1].Body, bytes.Repeat([]byte{9}, 16)) {
			t.Fatalf("cut %d: %+v", cut, got)
		}
		if f.Pending() != 0 {
			t.Fatalf("cut %d left %d bytes", cut, f.Pending())
		}
	}
}

func TestOversizedFrameIsRefused(t *testing.T) {
	for _, head := range [][]byte{{0x7f, 0xff, 0xff, 0xff, 0}, {0, 0x10, 0, 1, 16}, {0, 0, 0, 0, 1}} {
		var f Framer
		if _, err := f.Feed(head); !errors.Is(err, ErrFrameLength) {
			t.Fatalf("%x: %v", head, err)
		}
		if f.Pending() != 0 {
			t.Fatal("kept bytes after a bad length")
		}
	}
	// exactly the limit is fine (and held until complete)
	var f Framer
	if fr, err := f.Feed([]byte{0, 0x10, 0, 0, 16}); err != nil || len(fr) != 0 {
		t.Fatal("limit refused")
	}
}

func TestEmptyBody(t *testing.T) {
	var f Framer
	fr, err := f.Feed(NewFrame(Err, nil))
	if err != nil || len(fr) != 1 || fr[0].Type != Err || len(fr[0].Body) != 0 {
		t.Fatalf("%v %+v", err, fr)
	}
}
