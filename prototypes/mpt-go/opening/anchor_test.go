package opening

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
)

type memoryGenerationAnchor struct {
	mu      sync.Mutex
	records map[string]AnchorRecord
}

func newMemoryGenerationAnchor() *memoryGenerationAnchor {
	return &memoryGenerationAnchor{records: make(map[string]AnchorRecord)}
}

func (a *memoryGenerationAnchor) Load(_ context.Context, id string) (AnchorRecord, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	record, ok := a.records[id]
	if !ok {
		return AnchorRecord{}, ErrAnchorNotFound
	}
	return record, nil
}

func (a *memoryGenerationAnchor) CompareAndSwap(_ context.Context, id string, expected *AnchorRecord, next AnchorRecord) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	current, exists := a.records[id]
	if expected == nil {
		if exists {
			return ErrAnchorConflict
		}
	} else if !exists || current != *expected {
		return ErrAnchorConflict
	}
	if next.RecordID != id || next.Generation == 0 {
		return ErrAnchorMismatch
	}
	a.records[id] = next
	return nil
}

func TestGenerationAnchorAcceptsCurrentObjectAndRejectsRollback(t *testing.T) {
	ctx := context.Background()
	anchor := newMemoryGenerationAnchor()
	record, _, _ := testStoredOpening(t)
	encodedV1, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	state1, err := AdvanceGenerationAnchor(ctx, anchor, nil, record.Context.RecordID, 1, encodedV1, false)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := VerifyAnchoredOpening(ctx, anchor, encodedV1, record.Context)
	if err != nil || loaded.StorageGeneration != 1 {
		t.Fatalf("verify generation 1: record=%+v err=%v", loaded, err)
	}

	record.StorageGeneration = 2
	record.Sealed.Ciphertext = append([]byte(nil), record.Sealed.Ciphertext...)
	record.Sealed.Ciphertext[0] ^= 0x80
	encodedV2, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	state2, err := AdvanceGenerationAnchor(ctx, anchor, &state1, record.Context.RecordID, 2, encodedV2, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyAnchoredOpening(ctx, anchor, encodedV2, record.Context); err != nil {
		t.Fatalf("verify current generation: %v", err)
	}
	if _, err := VerifyAnchoredOpening(ctx, anchor, encodedV1, record.Context); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("old snapshot error=%v, want ErrAnchorMismatch", err)
	}
	if state2.Generation != 2 {
		t.Fatalf("anchor generation=%d, want 2", state2.Generation)
	}
}

func TestGenerationAnchorRejectsStaleCASAndGenerationSkip(t *testing.T) {
	ctx := context.Background()
	anchor := newMemoryGenerationAnchor()
	record, _, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	state1, err := AdvanceGenerationAnchor(ctx, anchor, nil, record.Context.RecordID, 1, encoded, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AdvanceGenerationAnchor(ctx, anchor, nil, record.Context.RecordID, 1, encoded, false); !errors.Is(err, ErrAnchorConflict) {
		t.Fatalf("duplicate create error=%v, want conflict", err)
	}
	if _, err := AdvanceGenerationAnchor(ctx, anchor, &state1, record.Context.RecordID, 3, encoded, false); !errors.Is(err, ErrAnchorConflict) {
		t.Fatalf("generation skip error=%v, want conflict", err)
	}
	stale := state1
	record.StorageGeneration = 2
	encodedV2, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	next, err := AdvanceGenerationAnchor(ctx, anchor, &state1, record.Context.RecordID, 2, encodedV2, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AdvanceGenerationAnchor(ctx, anchor, &stale, record.Context.RecordID, 2, encodedV2, false); !errors.Is(err, ErrAnchorConflict) {
		t.Fatalf("stale writer error=%v, want conflict", err)
	}
	if next.Generation != 2 {
		t.Fatalf("generation=%d, want 2", next.Generation)
	}
}

func TestGenerationAnchorTombstonePreventsResurrection(t *testing.T) {
	ctx := context.Background()
	anchor := newMemoryGenerationAnchor()
	record, _, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	state1, err := AdvanceGenerationAnchor(ctx, anchor, nil, record.Context.RecordID, 1, encoded, false)
	if err != nil {
		t.Fatal(err)
	}
	tombstone, err := AdvanceGenerationAnchor(ctx, anchor, &state1, record.Context.RecordID, 2, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if !tombstone.Deleted || tombstone.Digest != ([32]byte{}) {
		t.Fatalf("invalid tombstone: %+v", tombstone)
	}
	if _, err := VerifyAnchoredOpening(ctx, anchor, encoded, record.Context); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("tombstoned record error=%v, want mismatch", err)
	}
	if _, err := AdvanceGenerationAnchor(ctx, anchor, &tombstone, record.Context.RecordID, 3, encoded, false); !errors.Is(err, ErrAnchorConflict) {
		t.Fatalf("resurrection error=%v, want conflict", err)
	}
}

func TestGenerationAnchorBindsCompleteEncodingAndRecordIdentity(t *testing.T) {
	ctx := context.Background()
	anchor := newMemoryGenerationAnchor()
	record, _, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AdvanceGenerationAnchor(ctx, anchor, nil, record.Context.RecordID, 1, encoded, false); err != nil {
		t.Fatal(err)
	}
	mutated := append([]byte(nil), encoded...)
	mutated[len(mutated)-1] ^= 1
	if _, err := VerifyAnchoredOpening(ctx, anchor, mutated, record.Context); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("mutated object error=%v, want mismatch", err)
	}
	otherContext := record.Context
	otherContext.RecordID = "other-record"
	if _, err := VerifyAnchoredOpening(ctx, anchor, encoded, otherContext); !errors.Is(err, ErrAnchorNotFound) {
		t.Fatalf("other identity error=%v, want anchor not found", err)
	}
	if bytes.Equal(encoded, mutated) {
		t.Fatal("test mutation did not change bytes")
	}
}

func TestGenerationAnchorRejectsEncodedIdentityAndGenerationMismatch(t *testing.T) {
	ctx := context.Background()
	anchor := newMemoryGenerationAnchor()
	record, _, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AdvanceGenerationAnchor(ctx, anchor, nil, "different-record", 1, encoded, false); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("cross-record anchor error=%v, want mismatch", err)
	}
	record.StorageGeneration = 2
	encodedGeneration2, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := AdvanceGenerationAnchor(ctx, anchor, nil, record.Context.RecordID, 1, encodedGeneration2, false); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("encoded generation mismatch error=%v, want mismatch", err)
	}
	if _, err := anchor.Load(ctx, record.Context.RecordID); !errors.Is(err, ErrAnchorNotFound) {
		t.Fatalf("invalid attempt changed anchor: %v", err)
	}
}

func TestGenerationAnchorConcurrentCASHasSingleWinner(t *testing.T) {
	ctx := context.Background()
	anchor := newMemoryGenerationAnchor()
	record, _, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	state1, err := AdvanceGenerationAnchor(ctx, anchor, nil, record.Context.RecordID, 1, encoded, false)
	if err != nil {
		t.Fatal(err)
	}
	record.StorageGeneration = 2
	encodedV2, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}

	const writers = 32
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins := 0
	conflicts := 0
	unexpected := make([]error, 0)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := AdvanceGenerationAnchor(ctx, anchor, &state1, record.Context.RecordID, 2, encodedV2, false)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins++
			case errors.Is(err, ErrAnchorConflict):
				conflicts++
			default:
				unexpected = append(unexpected, err)
			}
		}()
	}
	wg.Wait()
	if wins != 1 || conflicts != writers-1 || len(unexpected) != 0 {
		t.Fatalf("CAS results: wins=%d conflicts=%d unexpected=%v", wins, conflicts, unexpected)
	}
	current, err := anchor.Load(ctx, record.Context.RecordID)
	if err != nil || current.Generation != 2 {
		t.Fatalf("final anchor=%+v err=%v", current, err)
	}
}
