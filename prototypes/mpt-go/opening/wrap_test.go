package opening

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"testing"
)

type testDEKWrapper struct {
	keyID string
	epoch uint64
	aead cipher.AEAD
}

func newTestDEKWrapper(t *testing.T, keyID string, epoch uint64, keyByte byte) *testDEKWrapper {
	t.Helper()
	block, err := aes.NewCipher(bytes.Repeat([]byte{keyByte}, 32))
	if err != nil { t.Fatal(err) }
	aead, err := cipher.NewGCM(block)
	if err != nil { t.Fatal(err) }
	return &testDEKWrapper{keyID: keyID, epoch: epoch, aead: aead}
}

func (w *testDEKWrapper) wrapperAAD(context []byte, keyID string, epoch uint64) []byte {
	out := append([]byte("CNetAI/test-only-DEK-wrap/v1\x00"), context...)
	out = append(out, byte(len(keyID)>>8), byte(len(keyID)))
	out = append(out, keyID...)
	var e [8]byte
	binary.BigEndian.PutUint64(e[:], epoch)
	return append(out, e[:]...)
}

func (w *testDEKWrapper) Wrap(context []byte, dek []byte) (WrappedDEK, error) {
	nonce := bytes.Repeat([]byte{byte(w.epoch)}, w.aead.NonceSize())
	aad := w.wrapperAAD(context, w.keyID, w.epoch)
	blob := append(nonce, w.aead.Seal(nil, nonce, dek, aad)...)
	return WrappedDEK{KeyID: w.keyID, KeyEpoch: w.epoch, Blob: blob}, nil
}

func (w *testDEKWrapper) Unwrap(context []byte, wrapped WrappedDEK) ([]byte, error) {
	if wrapped.KeyID != w.keyID || wrapped.KeyEpoch != w.epoch || len(wrapped.Blob) < w.aead.NonceSize()+w.aead.Overhead() {
		return nil, errors.New("test wrapper metadata mismatch")
	}
	nonce := wrapped.Blob[:w.aead.NonceSize()]
	aad := w.wrapperAAD(context, wrapped.KeyID, wrapped.KeyEpoch)
	return w.aead.Open(nil, nonce, wrapped.Blob[w.aead.NonceSize():], aad)
}

func TestKEKRewrapPreservesOpeningCiphertextAndCommitments(t *testing.T) {
	ctx := testContext()
	context, err := ctx.AssociatedData()
	if err != nil { t.Fatal(err) }
	oldWrapper := newTestDEKWrapper(t, "test-kek-old", 1, 0x81)
	newWrapper := newTestDEKWrapper(t, "test-kek-new", 2, 0x82)
	dek := bytes.Repeat([]byte{0x91}, 32)
	oldWrapped, err := oldWrapper.Wrap(context, dek)
	if err != nil { t.Fatal(err) }

	contentBlock, err := aes.NewCipher(dek)
	if err != nil { t.Fatal(err) }
	contentAEAD, err := cipher.NewGCM(contentBlock)
	if err != nil { t.Fatal(err) }
	opening := []byte("synthetic private claim and policy opening")
	sealed, err := sealWithRandom(contentAEAD, ctx, opening, bytes.NewReader(bytes.Repeat([]byte{0x83}, contentAEAD.NonceSize())))
	if err != nil { t.Fatal(err) }
	ciphertextBefore := append([]byte(nil), sealed.Ciphertext...)
	dataCommitmentBefore, policyCommitmentBefore := ctx.DataCommitment, ctx.PolicyCommitment

	newWrapped, err := RewrapDEK(context, oldWrapper, newWrapper, oldWrapped)
	if err != nil { t.Fatal(err) }
	if newWrapped.KeyID != "test-kek-new" || newWrapped.KeyEpoch != 2 { t.Fatal("new wrapping metadata not applied") }
	if !bytes.Equal(ciphertextBefore, sealed.Ciphertext) { t.Fatal("KEK rewrap modified opening ciphertext") }
	if ctx.DataCommitment != dataCommitmentBefore || ctx.PolicyCommitment != policyCommitmentBefore { t.Fatal("KEK rewrap changed commitments") }

	newDEK, err := newWrapper.Unwrap(context, newWrapped)
	if err != nil { t.Fatal(err) }
	defer clear(newDEK)
	newBlock, err := aes.NewCipher(newDEK)
	if err != nil { t.Fatal(err) }
	newAEAD, err := cipher.NewGCM(newBlock)
	if err != nil { t.Fatal(err) }
	got, err := Open(newAEAD, ctx, sealed)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(got, opening) { t.Fatal("opening changed across KEK rewrap") }
}

func TestRewrapRejectsWrongContextAndTamperedMetadata(t *testing.T) {
	ctx := testContext()
	context, err := ctx.AssociatedData()
	if err != nil { t.Fatal(err) }
	oldWrapper := newTestDEKWrapper(t, "test-kek-old", 1, 0x84)
	newWrapper := newTestDEKWrapper(t, "test-kek-new", 2, 0x85)
	wrapped, err := oldWrapper.Wrap(context, bytes.Repeat([]byte{0x86}, 32))
	if err != nil { t.Fatal(err) }

	wrongContext := append([]byte(nil), context...)
	wrongContext[len(wrongContext)-1] ^= 1
	if _, err := RewrapDEK(wrongContext, oldWrapper, newWrapper, wrapped); !errors.Is(err, ErrKeyWrap) {
		t.Fatalf("wrong-context rewrap error = %v, want ErrKeyWrap", err)
	}
	tampered := wrapped
	tampered.KeyEpoch++
	if _, err := RewrapDEK(context, oldWrapper, newWrapper, tampered); !errors.Is(err, ErrKeyWrap) {
		t.Fatalf("tampered epoch error = %v, want ErrKeyWrap", err)
	}
	tampered = wrapped
	tampered.KeyID = "attacker-key"
	if _, err := RewrapDEK(context, oldWrapper, newWrapper, tampered); !errors.Is(err, ErrKeyWrap) {
		t.Fatalf("tampered key ID error = %v, want ErrKeyWrap", err)
	}
}

func TestRewrapFailsClosedWhenNewWrapperFails(t *testing.T) {
	ctx := testContext()
	context, err := ctx.AssociatedData()
	if err != nil { t.Fatal(err) }
	oldWrapper := newTestDEKWrapper(t, "test-kek-old", 1, 0x87)
	wrapped, err := oldWrapper.Wrap(context, bytes.Repeat([]byte{0x88}, 32))
	if err != nil { t.Fatal(err) }
	failing := &failingDEKWrapper{}
	if _, err := RewrapDEK(context, oldWrapper, failing, wrapped); !errors.Is(err, ErrKeyWrap) {
		t.Fatalf("failed destination wrapper error = %v, want ErrKeyWrap", err)
	}
}

type failingDEKWrapper struct{}
func (*failingDEKWrapper) Wrap([]byte, []byte) (WrappedDEK, error) { return WrappedDEK{}, errors.New("injected wrap failure") }
func (*failingDEKWrapper) Unwrap([]byte, WrappedDEK) ([]byte, error) { return nil, errors.New("injected unwrap failure") }


type emptyDEKWrapper struct{}
func (*emptyDEKWrapper) Wrap([]byte, []byte) (WrappedDEK, error) {
	return WrappedDEK{}, errors.New("must not wrap empty DEK")
}
func (*emptyDEKWrapper) Unwrap([]byte, WrappedDEK) ([]byte, error) {
	return nil, nil
}

func TestRewrapRejectsMalformedInputAndEmptyUnwrappedDEK(t *testing.T) {
	ctx := testContext()
	context, err := ctx.AssociatedData()
	if err != nil { t.Fatal(err) }
	oldWrapper := newTestDEKWrapper(t, "test-kek-old", 1, 0x89)
	newWrapper := newTestDEKWrapper(t, "test-kek-new", 2, 0x8A)
	valid, err := oldWrapper.Wrap(context, bytes.Repeat([]byte{0x8B}, 32))
	if err != nil { t.Fatal(err) }

	malformed := valid
	malformed.KeyID = ""
	if _, err := RewrapDEK(context, oldWrapper, newWrapper, malformed); !errors.Is(err, ErrKeyWrap) {
		t.Fatalf("empty input key ID error = %v, want ErrKeyWrap", err)
	}
	malformed = valid
	malformed.KeyEpoch = 0
	if _, err := RewrapDEK(context, oldWrapper, newWrapper, malformed); !errors.Is(err, ErrKeyWrap) {
		t.Fatalf("zero input key epoch error = %v, want ErrKeyWrap", err)
	}
	malformed = valid
	malformed.Blob = nil
	if _, err := RewrapDEK(context, oldWrapper, newWrapper, malformed); !errors.Is(err, ErrKeyWrap) {
		t.Fatalf("empty input blob error = %v, want ErrKeyWrap", err)
	}
	empty := &emptyDEKWrapper{}
	if _, err := RewrapDEK(context, empty, newWrapper, valid); !errors.Is(err, ErrKeyWrap) {
		t.Fatalf("empty unwrapped DEK error = %v, want ErrKeyWrap", err)
	}
}
