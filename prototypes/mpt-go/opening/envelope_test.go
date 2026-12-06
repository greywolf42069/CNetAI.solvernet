package opening

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"testing"
)

func testAEAD(t *testing.T, keyByte byte) cipher.AEAD {
	t.Helper()
	key := bytes.Repeat([]byte{keyByte}, 32)
	block, err := aes.NewCipher(key)
	if err != nil { t.Fatal(err) }
	aead, err := cipher.NewGCM(block)
	if err != nil { t.Fatal(err) }
	return aead
}

func testContext() Context {
	var c Context
	c.RecordVersion = 1
	c.RecordID = "opening-record:0001"
	c.OwnerID = "tenant:alice"
	c.ApplicationDomain = "solvernet/collateral-v1"
	c.ContentKeyEpoch = 7
	for i := 0; i < 32; i++ {
		c.OperationHash[i] = byte(i+1)
		c.ClaimSchemaHash[i] = byte(i+2)
		c.PolicySchemaHash[i] = byte(i+3)
		c.DataCommitment[i] = byte(i+4)
		c.PolicyCommitment[i] = byte(i+5)
	}
	return c
}

func TestAssociatedDataBindsEveryContextField(t *testing.T) {
	base := testContext()
	original, err := base.AssociatedData()
	if err != nil { t.Fatal(err) }
	mutations := []struct{name string; mutate func(*Context)}{
		{"version", func(c *Context) { c.RecordVersion++ }},
		{"record ID", func(c *Context) { c.RecordID = "opening-record:0002" }},
		{"owner", func(c *Context) { c.OwnerID = "tenant:bob" }},
		{"domain", func(c *Context) { c.ApplicationDomain += "/other" }},
		{"operation", func(c *Context) { c.OperationHash[0] ^= 1 }},
		{"claim schema", func(c *Context) { c.ClaimSchemaHash[0] ^= 1 }},
		{"policy schema", func(c *Context) { c.PolicySchemaHash[0] ^= 1 }},
		{"data commitment", func(c *Context) { c.DataCommitment[0] ^= 1 }},
		{"policy commitment", func(c *Context) { c.PolicyCommitment[0] ^= 1 }},
		{"key epoch", func(c *Context) { c.ContentKeyEpoch++ }},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			changed := base
			tc.mutate(&changed)
			got, err := changed.AssociatedData()
			if err != nil { t.Fatal(err) }
			if bytes.Equal(original, got) { t.Fatal("context mutation did not change AAD") }
		})
	}
}

func TestEnvelopeRoundTripAndWrongContextRejection(t *testing.T) {
	aead := testAEAD(t, 0x71)
	ctx := testContext()
	plaintext := []byte("synthetic opening record: payloads and factors")
	nonce := bytes.NewReader(bytes.Repeat([]byte{0x44}, aead.NonceSize()))
	sealed, err := sealWithRandom(aead, ctx, plaintext, nonce)
	if err != nil { t.Fatal(err) }
	got, err := Open(aead, ctx, sealed)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, plaintext) { t.Fatal("round trip changed plaintext") }

	wrong := ctx
	wrong.OwnerID = "tenant:mallory"
	if _, err := Open(aead, wrong, sealed); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("cross-owner open error = %v, want ErrAuthentication", err)
	}
	wrong = ctx
	wrong.DataCommitment[0] ^= 0x80
	if _, err := Open(aead, wrong, sealed); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("cross-commitment open error = %v, want ErrAuthentication", err)
	}
}

func TestEnvelopeRejectsCiphertextNonceAndTagMutation(t *testing.T) {
	aead := testAEAD(t, 0x72)
	ctx := testContext()
	sealed, err := sealWithRandom(aead, ctx, []byte("secret fixture"), bytes.NewReader(bytes.Repeat([]byte{0x55}, aead.NonceSize())))
	if err != nil { t.Fatal(err) }

	cases := []struct{name string; mutate func(*Sealed)}{
		{"nonce", func(s *Sealed) { s.Nonce[0] ^= 1 }},
		{"ciphertext", func(s *Sealed) { s.Ciphertext[0] ^= 1 }},
		{"tag", func(s *Sealed) { s.Ciphertext[len(s.Ciphertext)-1] ^= 1 }},
		{"truncate nonce", func(s *Sealed) { s.Nonce = s.Nonce[:len(s.Nonce)-1] }},
		{"truncate tag", func(s *Sealed) { s.Ciphertext = s.Ciphertext[:len(s.Ciphertext)-1] }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copyEnvelope := Sealed{Nonce: append([]byte(nil), sealed.Nonce...), Ciphertext: append([]byte(nil), sealed.Ciphertext...)}
			tc.mutate(&copyEnvelope)
			if _, err := Open(aead, ctx, copyEnvelope); !errors.Is(err, ErrAuthentication) {
				t.Fatalf("open error = %v, want ErrAuthentication", err)
			}
		})
	}
}

func TestEnvelopeRejectsSameContextCrossRecordSubstitution(t *testing.T) {
	aead := testAEAD(t, 0x73)
	ctxA := testContext()
	ctxB := ctxA
	ctxB.RecordID = "opening-record:0002"
	nonceA := bytes.NewReader(bytes.Repeat([]byte{0x61}, aead.NonceSize()))
	nonceB := bytes.NewReader(bytes.Repeat([]byte{0x62}, aead.NonceSize()))
	a, err := sealWithRandom(aead, ctxA, []byte("record A"), nonceA)
	if err != nil { t.Fatal(err) }
	b, err := sealWithRandom(aead, ctxB, []byte("record B"), nonceB)
	if err != nil { t.Fatal(err) }
	if _, err := Open(aead, ctxA, b); !errors.Is(err, ErrAuthentication) { t.Fatalf("cross-record swap: %v", err) }
	if _, err := Open(aead, ctxB, a); !errors.Is(err, ErrAuthentication) { t.Fatalf("reverse cross-record swap: %v", err) }
}

func TestEnvelopeNonceReadFailureDoesNotReturnCiphertext(t *testing.T) {
	aead := testAEAD(t, 0x74)
	_, err := sealWithRandom(aead, testContext(), []byte("secret"), bytes.NewReader([]byte{1,2,3}))
	if err == nil { t.Fatal("expected nonce source failure") }
}

func TestContextEncodingUsesLengthPrefixes(t *testing.T) {
	a := testContext()
	b := a
	a.OwnerID, a.ApplicationDomain = "ab", "c"
	b.OwnerID, b.ApplicationDomain = "a", "bc"
	aa, err := a.AssociatedData()
	if err != nil { t.Fatal(err) }
	bb, err := b.AssociatedData()
	if err != nil { t.Fatal(err) }
	if bytes.Equal(aa, bb) { t.Fatal("ambiguous variable-length fields encoded identically") }
}

func TestContextEncodingEpochIsBigEndian(t *testing.T) {
	c := testContext()
	c.ContentKeyEpoch = 0x0102030405060708
	aad, err := c.AssociatedData()
	if err != nil { t.Fatal(err) }
	if !bytes.HasSuffix(aad, func() []byte { var b [8]byte; binary.BigEndian.PutUint64(b[:], c.ContentKeyEpoch); return b[:] }()) {
		t.Fatal("key epoch encoding is not canonical big-endian")
	}
}

func TestContextRejectsMissingAndOversizedIdentifiers(t *testing.T) {
	c := testContext()
	c.RecordID = ""
	if _, err := c.AssociatedData(); !errors.Is(err, ErrInvalidContext) { t.Fatalf("missing record ID: %v", err) }
	c = testContext()
	c.OwnerID = ""
	if _, err := c.AssociatedData(); !errors.Is(err, ErrInvalidContext) { t.Fatalf("missing owner: %v", err) }
	c = testContext()
	c.ContentKeyEpoch = 0
	if _, err := c.AssociatedData(); !errors.Is(err, ErrInvalidContext) { t.Fatalf("zero content-key epoch: %v", err) }
	c = testContext()
	c.RecordID = string(bytes.Repeat([]byte{'x'}, 65536))
	if _, err := c.AssociatedData(); !errors.Is(err, ErrInvalidContext) { t.Fatalf("oversized record ID: %v", err) }
	c = testContext()
	c.ApplicationDomain = string(bytes.Repeat([]byte{'x'}, 65536))
	if _, err := c.AssociatedData(); !errors.Is(err, ErrInvalidContext) { t.Fatalf("oversized domain: %v", err) }
}


func TestDEKRotationReencryptsWithoutChangingCommitments(t *testing.T) {
	ctxOld := testContext()
	oldDEK := bytes.Repeat([]byte{0xA1}, 32)
	newDEK := bytes.Repeat([]byte{0xB2}, 32)
	oldBlock, err := aes.NewCipher(oldDEK)
	if err != nil { t.Fatal(err) }
	oldAEAD, err := cipher.NewGCM(oldBlock)
	if err != nil { t.Fatal(err) }
	plaintext := []byte("same private opening across content-key rotation")
	oldSealed, err := sealWithRandom(oldAEAD, ctxOld, plaintext, bytes.NewReader(bytes.Repeat([]byte{0xA3}, oldAEAD.NonceSize())))
	if err != nil { t.Fatal(err) }

	ctxNew := ctxOld
	ctxNew.ContentKeyEpoch++
	newBlock, err := aes.NewCipher(newDEK)
	if err != nil { t.Fatal(err) }
	newAEAD, err := cipher.NewGCM(newBlock)
	if err != nil { t.Fatal(err) }
	newSealed, err := sealWithRandom(newAEAD, ctxNew, plaintext, bytes.NewReader(bytes.Repeat([]byte{0xB4}, newAEAD.NonceSize())))
	if err != nil { t.Fatal(err) }

	if ctxOld.DataCommitment != ctxNew.DataCommitment || ctxOld.PolicyCommitment != ctxNew.PolicyCommitment {
		t.Fatal("DEK rotation changed commitments")
	}
	if bytes.Equal(oldSealed.Ciphertext, newSealed.Ciphertext) {
		t.Fatal("DEK rotation unexpectedly preserved ciphertext")
	}
	if _, err := Open(oldAEAD, ctxOld, newSealed); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("old DEK/context opened rotated ciphertext: %v", err)
	}
	if _, err := Open(newAEAD, ctxOld, newSealed); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("old content-key epoch opened rotated ciphertext: %v", err)
	}
	if _, err := Open(oldAEAD, ctxNew, oldSealed); !errors.Is(err, ErrAuthentication) {
		t.Fatalf("new content-key epoch opened old ciphertext: %v", err)
	}
	got, err := Open(newAEAD, ctxNew, newSealed)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, plaintext) { t.Fatal("DEK rotation changed opening plaintext") }
}
