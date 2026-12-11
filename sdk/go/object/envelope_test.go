package object

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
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

func TestEveryRegisteredTypeRoundTrips(t *testing.T) {
	for typ := TypeCanonicalRecord; typ <= TypeAvailabilityReceipt; typ++ {
		t.Run(string(rune('A'+typ-1)), func(t *testing.T) {
			raw, err := (Envelope{Type: typ}).Encode(0)
			if err != nil { t.Fatal(err) }
			got, err := Decode(raw, 0)
			if err != nil { t.Fatal(err) }
			if got.Type != typ || len(got.Payload) != 0 { t.Fatalf("unexpected envelope: %#v", got) }
		})
	}
}

func TestRejectsMalformedInputs(t *testing.T) {
	valid, err := (Envelope{Type: TypeCanonicalRecord, Payload: []byte("abc")}).Encode(16)
	if err != nil { t.Fatal(err) }
	cases := []struct{name string; mutate func([]byte) []byte}{
		{"truncated header", func(b []byte) []byte { return b[:HeaderSize-1] }},
		{"bad magic", func(b []byte) []byte { b[0] ^= 0xff; return b }},
		{"bad version", func(b []byte) []byte { b[7] = 2; return b }},
		{"unknown type", func(b []byte) []byte { binary.BigEndian.PutUint16(b[8:10], 0xffff); return b }},
		{"reserved flags", func(b []byte) []byte { binary.BigEndian.PutUint16(b[10:12], 1); return b }},
		{"declared too long", func(b []byte) []byte { binary.BigEndian.PutUint32(b[12:16], 4); return b }},
		{"uint32 maximum declaration", func(b []byte) []byte { binary.BigEndian.PutUint32(b[12:16], math.MaxUint32); return b }},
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
	if _, err := (Envelope{Type: TypePayloadChunk, Payload: []byte{1,2,3}}).Encode(2); !errors.Is(err, ErrPayloadTooLarge) { t.Fatalf("got %v", err) }
}

func TestObjectIDDomainAndContentBinding(t *testing.T) {
	a, _ := (Envelope{Type: TypePayloadChunk, Payload: []byte("a")}).Encode(10)
	b, _ := (Envelope{Type: TypePayloadChunk, Payload: []byte("b")}).Encode(10)
	if HashBytes(a) == HashBytes(b) { t.Fatal("different envelopes produced same ID") }
	if HashBytes(a) == (ID{}) { t.Fatal("zero ID") }
}

func TestIDForEnvelopeRejectsInvalidBytes(t *testing.T) {
	valid, err := (Envelope{Type: TypePayloadChunk, Payload: []byte("payload")}).Encode(16)
	if err != nil { t.Fatal(err) }
	got, err := IDForEnvelope(valid, 16)
	if err != nil { t.Fatal(err) }
	if got != HashBytes(valid) { t.Fatal("validated ID differs from low-level hash") }
	if _, err := IDForEnvelope(valid, 6); !errors.Is(err, ErrInvalidEnvelope) || !errors.Is(err, ErrPayloadTooLarge) {
		t.Fatalf("expected wrapped invalid-envelope and size errors, got %v", err)
	}
	if _, err := IDForEnvelope(append(valid, 0), 16); !errors.Is(err, ErrInvalidEnvelope) {
		t.Fatalf("expected malformed envelope rejection, got %v", err)
	}
}

func FuzzDecodeNeverPanics(f *testing.F) {
	seed, _ := (Envelope{Type: TypePayloadChunk, Payload: []byte("seed")}).Encode(64)
	f.Add(seed)
	f.Add([]byte{})
	f.Add(make([]byte, HeaderSize))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = Decode(data, 1<<20)
		_, _ = IDForEnvelope(data, 1<<20)
	})
}
