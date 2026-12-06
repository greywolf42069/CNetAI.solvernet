package opening

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"testing"
)

type memoryImmutableOpeningStore struct {
	mu      sync.Mutex
	objects map[[32]byte][]byte
}

func newMemoryImmutableOpeningStore() *memoryImmutableOpeningStore {
	return &memoryImmutableOpeningStore{objects: make(map[[32]byte][]byte)}
}

func (s *memoryImmutableOpeningStore) PutIfAbsent(_ context.Context, digest [32]byte, encoded []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sha256.Sum256(encoded) != digest {
		return ErrAnchorMismatch
	}
	if existing, ok := s.objects[digest]; ok {
		if !bytes.Equal(existing, encoded) {
			return ErrOpeningObjectConflict
		}
		return nil
	}
	s.objects[digest] = append([]byte(nil), encoded...)
	return nil
}

func (s *memoryImmutableOpeningStore) Get(_ context.Context, digest [32]byte) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	encoded, ok := s.objects[digest]
	if !ok {
		return nil, ErrOpeningObjectNotFound
	}
	return append([]byte(nil), encoded...), nil
}

func TestOpeningRepositoryCommitAndLoadCurrent(t *testing.T) {
	ctx := context.Background()
	objects := newMemoryImmutableOpeningStore()
	anchor := newMemoryGenerationAnchor()
	repo := OpeningRepository{Objects: objects, Anchor: anchor}
	record, _, _ := testStoredOpening(t)

	state1, err := repo.Commit(ctx, nil, record)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := repo.LoadCurrent(ctx, record.Context)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.StorageGeneration != 1 || loaded.Context.RecordID != record.Context.RecordID {
		t.Fatalf("unexpected loaded record: %+v", loaded)
	}

	record.StorageGeneration = 2
	record.Sealed.Ciphertext = append([]byte(nil), record.Sealed.Ciphertext...)
	record.Sealed.Ciphertext[0] ^= 0x40
	state2, err := repo.Commit(ctx, &state1, record)
	if err != nil {
		t.Fatal(err)
	}
	loaded, err = repo.LoadCurrent(ctx, record.Context)
	if err != nil || loaded.StorageGeneration != 2 || state2.Generation != 2 {
		t.Fatalf("load generation 2: generation=%d err=%v", loaded.StorageGeneration, err)
	}
}

func TestOpeningRepositoryAnchorFailureLeavesRetryableOrphan(t *testing.T) {
	ctx := context.Background()
	objects := newMemoryImmutableOpeningStore()
	anchor := newMemoryGenerationAnchor()
	repo := OpeningRepository{Objects: objects, Anchor: anchor}
	record, _, _ := testStoredOpening(t)
	state1, err := repo.Commit(ctx, nil, record)
	if err != nil {
		t.Fatal(err)
	}

	record.StorageGeneration = 2
	record.Sealed.Ciphertext = append([]byte(nil), record.Sealed.Ciphertext...)
	record.Sealed.Ciphertext[0] ^= 0x20
	encoded, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(encoded)
	staleExpected := state1
	staleExpected.Digest[0] ^= 1
	if _, err := repo.Commit(ctx, &staleExpected, record); !errors.Is(err, ErrAnchorConflict) {
		t.Fatalf("commit error=%v, want stale CAS conflict", err)
	}
	if _, err := objects.Get(ctx, digest); err != nil {
		t.Fatalf("durable orphan missing after CAS failure: %v", err)
	}
	current, err := repo.LoadCurrent(ctx, record.Context)
	if err != nil || current.StorageGeneration != 1 {
		t.Fatalf("orphan became current: generation=%d err=%v", current.StorageGeneration, err)
	}
	state2, err := repo.Commit(ctx, &state1, record)
	if err != nil || state2.Generation != 2 {
		t.Fatalf("idempotent retry failed: state=%+v err=%v", state2, err)
	}
}

func TestOpeningRepositoryDeleteTombstoneBlocksLoad(t *testing.T) {
	ctx := context.Background()
	objects := newMemoryImmutableOpeningStore()
	anchor := newMemoryGenerationAnchor()
	repo := OpeningRepository{Objects: objects, Anchor: anchor}
	record, _, _ := testStoredOpening(t)
	state, err := repo.Commit(ctx, nil, record)
	if err != nil {
		t.Fatal(err)
	}
	tombstone, err := repo.Delete(ctx, state)
	if err != nil || !tombstone.Deleted || tombstone.Generation != 2 {
		t.Fatalf("delete: state=%+v err=%v", tombstone, err)
	}
	if _, err := repo.LoadCurrent(ctx, record.Context); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("load tombstoned record error=%v, want mismatch", err)
	}
	if _, err := repo.Commit(ctx, &tombstone, record); !errors.Is(err, ErrAnchorConflict) {
		t.Fatalf("resurrection error=%v, want conflict", err)
	}
}

func TestVerifyObjectDigest(t *testing.T) {
	encoded := []byte("ciphertext-only fixture")
	digest := sha256.Sum256(encoded)
	if err := VerifyObjectDigest(digest, encoded); err != nil {
		t.Fatal(err)
	}
	if err := VerifyObjectDigest(digest, []byte("different")); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("mutated object error=%v", err)
	}
}
