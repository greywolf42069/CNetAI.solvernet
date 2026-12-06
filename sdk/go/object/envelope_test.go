package object

import (
	"bytes"
	"encoding/binary"
	"errors"
	"testing"
)

func TestEncodeDecodeRoundTripAndCopy(t *testing.T) {
	in := Envelope{Type: TypePayloadChunk, Payload: []byte{1, 2, 3, 4}}
	raw, err := in.Encode(32)
	if err != nil { t.Fatal(err) }
	out, err := Decode(raw, 32)
	if err != nil { t.Fatal(err) }
	if out.Type != in.Type || !bytes.Equal(out.Payload, in.Payload) { t.Fatalf("round trip mismatch: %#v", out) }
	out.Payload[0] = 99
	if in.Payload[0] != 1 { t.Fatal("decoded payload aliases caller input") }
	raw[HeaderSize] = 88
	if out.Payload[0] != 99 { t.Fatal("decoded payload unexpectedly aliases encoded input") }
}

func TestRejectsMalformedInputs(t *testing.T) {
	valid, err := (Envelope{Type: TypeCanonicalRecord, Payload: []byte("abc")}).Encode(16)
	if err != nil { t.Fatal(err) }
	cases := []struct{name string; mutate func([]byte) []byte}{
		{"truncated header", func(b []byte) []byte { return b[:HeaderSize-1] }},
		{"bad magic", func(b []byte) []byte { b[0] ^= 0xff; return b }},
		{"unknown type", func(b []byte) []byte { binary.BigEndian.PutUint16(b[8:10], 0xffff); return b }},
		{"reserved flags", func(b []byte) []byte { binary.BigEndian.PutUint16(b[10:12], 1); return b }},
		{"declared too long", func(b []byte) []byte { binary.BigEndian.PutUint32(b[12:16], 4); return b }},
		{"trailing byte", func(b []byte) []byte { return append(b, 0) }},
	}
	for _, tc := range cases { t.Run(tc.name, func(t *testing.T) {
		b := append([]byte(nil), valid...)
		if _, err := Decode(tc.mutate(b), 16); err == nil { t.Fatal("expected rejection") }
	}) }
}

func TestPayloadLimitAndEncodeType(t *testing.T) {
	raw, err := (Envelope{Type: TypePayloadChunk, Payload: []byte{1,2,3}}).Encode(3)
	if err != nil { t.Fatal(err) }
	if _, err := Decode(raw, 2); !errors.Is(err, ErrPayloadTooLarge) { t.Fatalf("got %v", err) }
	if _, err := (Envelope{Type: 0}).Encode(10); !errors.Is(err, ErrUnknownType) { t.Fatalf("got %v", err) }
	if _, err := (Envelope{Type: TypePayloadChunk, Payload: make([]byte, 2)}).Encode(1); !errors.Is(err, ErrPayloadTooLarge) { t.Fatalf("got %v", err) }
}

func TestObjectIDDomainAndContentBinding(t *testing.T) {
	a, _ := (Envelope{Type: TypePayloadChunk, Payload: []byte("a")}).Encode(10)
	b, _ := (Envelope{Type: TypePayloadChunk, Payload: []byte("b")}).Encode(10)
	if HashBytes(a) == HashBytes(b) { t.Fatal("different envelopes produced same ID") }
	if HashBytes(a) == (ID{}) { t.Fatal("zero ID") }
}

func FuzzDecodeNeverPanics(f *testing.F) {
	seed, _ := (Envelope{Type: TypePayloadChunk, Payload: []byte("seed")}).Encode(64)
	f.Add(seed)
	f.Add([]byte{})
	f.Add(make([]byte, HeaderSize))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = Decode(data, 1<<20)
	})
}
