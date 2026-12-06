package opening

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"testing"
)

func testStoredOpening(t *testing.T) (StoredOpening, cipher.AEAD, []byte) {
	t.Helper()
	ctx := testContext()
	dek := bytes.Repeat([]byte{0xC1}, 32)
	block, err := aes.NewCipher(dek)
	if err != nil { t.Fatal(err) }
	aead, err := cipher.NewGCM(block)
	if err != nil { t.Fatal(err) }
	plaintext := []byte("synthetic private opening material")
	sealed, err := sealWithRandom(aead, ctx, plaintext, bytes.NewReader(bytes.Repeat([]byte{0xC2}, aead.NonceSize())))
	if err != nil { t.Fatal(err) }
	return StoredOpening{
		StorageGeneration: 1,
		Context: ctx,
		Sealed: sealed,
		WrappedDEK: WrappedDEK{KeyID:"test-kek", KeyEpoch:3, Blob:[]byte("opaque-provider-blob")},
	}, aead, plaintext
}

func TestStoredOpeningBinaryRoundTripAuthenticatesAfterDecode(t *testing.T) {
	record, aead, plaintext := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeStoredOpening(encoded)
	if err != nil { t.Fatal(err) }
	reencoded, err := decoded.MarshalBinary()
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(encoded, reencoded) { t.Fatal("record codec is not canonical") }
	got, err := Open(aead, decoded.Context, decoded.Sealed)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, plaintext) { t.Fatal("decoded record changed opening plaintext") }
	if decoded.StorageGeneration != record.StorageGeneration { t.Fatal("storage generation changed during serialization") }
	if decoded.WrappedDEK.KeyID != record.WrappedDEK.KeyID ||
		decoded.WrappedDEK.KeyEpoch != record.WrappedDEK.KeyEpoch ||
		!bytes.Equal(decoded.WrappedDEK.Blob, record.WrappedDEK.Blob) {
		t.Fatal("wrapped-DEK metadata changed during serialization")
	}
}

func TestStoredOpeningCodecRejectsMalformedFraming(t *testing.T) {
	record, _, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil { t.Fatal(err) }
	cases := []struct{name string; data []byte}{
		{"truncated", encoded[:len(encoded)-1]},
		{"trailing", append(append([]byte(nil), encoded...), 0)},
		{"bad magic", func() []byte { b:=append([]byte(nil),encoded...); b[0]^=1; return b }()},
		{"unknown format", func() []byte { b:=append([]byte(nil),encoded...); binary.BigEndian.PutUint16(b[8:10],99); return b }()},
		{"oversized input", bytes.Repeat([]byte{0xFF}, maxStoredRecordBytes+1)},
	}
	for _, tc := range cases {
		t.Run(tc.name,func(t *testing.T){
			if _,err:=DecodeStoredOpening(tc.data); !errors.Is(err,ErrStoredRecord) {
				t.Fatalf("decode error=%v, want ErrStoredRecord",err)
			}
		})
	}
}

func TestStoredOpeningCodecRejectsAuthenticatedFieldMutation(t *testing.T) {
	record, aead, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil { t.Fatal(err) }
	decoded, err := DecodeStoredOpening(encoded)
	if err != nil { t.Fatal(err) }
	decoded.Context.RecordID = "attacker-selected-record"
	if _, err := Open(aead, decoded.Context, decoded.Sealed); !errors.Is(err,ErrAuthentication) {
		t.Fatalf("mutated record identity open error=%v, want ErrAuthentication",err)
	}
	decoded, err = DecodeStoredOpening(encoded)
	if err != nil { t.Fatal(err) }
	decoded.Sealed.Ciphertext[0] ^= 1
	if _, err := Open(aead, decoded.Context, decoded.Sealed); !errors.Is(err,ErrAuthentication) {
		t.Fatalf("mutated ciphertext open error=%v, want ErrAuthentication",err)
	}
}

func TestStoredOpeningCodecRejectsInvalidObjects(t *testing.T) {
	record, _, _ := testStoredOpening(t)
	cases := []struct{name string; mutate func(*StoredOpening)}{
		{"zero storage generation",func(r *StoredOpening){r.StorageGeneration=0}},
		{"missing record ID",func(r *StoredOpening){r.Context.RecordID=""}},
		{"empty nonce",func(r *StoredOpening){r.Sealed.Nonce=nil}},
		{"empty ciphertext",func(r *StoredOpening){r.Sealed.Ciphertext=nil}},
		{"missing wrapping key ID",func(r *StoredOpening){r.WrappedDEK.KeyID=""}},
		{"zero wrapping epoch",func(r *StoredOpening){r.WrappedDEK.KeyEpoch=0}},
		{"empty wrapped blob",func(r *StoredOpening){r.WrappedDEK.Blob=nil}},
		{"oversized ciphertext",func(r *StoredOpening){r.Sealed.Ciphertext=make([]byte,maxStoredCiphertextBytes+1)}},
		{"oversized wrapped blob",func(r *StoredOpening){r.WrappedDEK.Blob=make([]byte,maxStoredWrappedKeyBytes+1)}},
	}
	for _,tc:=range cases {
		t.Run(tc.name,func(t *testing.T){
			changed:=record
			changed.Sealed=Sealed{Nonce:append([]byte(nil),record.Sealed.Nonce...),Ciphertext:append([]byte(nil),record.Sealed.Ciphertext...)}
			changed.WrappedDEK=WrappedDEK{KeyID:record.WrappedDEK.KeyID,KeyEpoch:record.WrappedDEK.KeyEpoch,Blob:append([]byte(nil),record.WrappedDEK.Blob...)}
			tc.mutate(&changed)
			if _,err:=changed.MarshalBinary(); !errors.Is(err,ErrStoredRecord) {
				t.Fatalf("marshal error=%v, want ErrStoredRecord",err)
			}
		})
	}
}


func FuzzDecodeStoredOpeningNoPanic(f *testing.F) {
	f.Add([]byte{})
	f.Add(append([]byte(nil), storedRecordMagic[:]...))
	f.Add([]byte("CSOLVOPN"))
	f.Add(bytes.Repeat([]byte{0xFF}, 128))
	f.Fuzz(func(t *testing.T, encoded []byte) {
		_, _ = DecodeStoredOpening(encoded)
	})
}


func TestDecodeStoredOpeningForRequiresIndependentExpectedContext(t *testing.T) {
	record, _, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil { t.Fatal(err) }
	loaded, err := DecodeStoredOpeningFor(encoded, record.Context)
	if err != nil { t.Fatal(err) }
	if loaded.Context.RecordID != record.Context.RecordID { t.Fatal("expected record identity changed") }

	wrong := record.Context
	wrong.RecordID = "different-record"
	if _, err := DecodeStoredOpeningFor(encoded, wrong); !errors.Is(err, ErrStoredRecord) {
		t.Fatalf("cross-record load error=%v, want ErrStoredRecord", err)
	}
	wrong = record.Context
	wrong.OwnerID = "different-tenant"
	if _, err := DecodeStoredOpeningFor(encoded, wrong); !errors.Is(err, ErrStoredRecord) {
		t.Fatalf("cross-tenant load error=%v, want ErrStoredRecord", err)
	}
}
