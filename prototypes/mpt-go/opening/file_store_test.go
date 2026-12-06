package opening

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestFileOpeningStoreDurableContentAddressedRoundTrip(t *testing.T) {
	root := makePrivateStoreRoot(t)
	store, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	payload := encodedOpeningFixture(t)
	digest := sha256.Sum256(payload)
	ctx := context.Background()

	if err := store.PutIfAbsent(ctx, digest, payload); err != nil {
		t.Fatal(err)
	}
	if err := store.PutIfAbsent(ctx, digest, payload); err != nil {
		t.Fatalf("idempotent put: %v", err)
	}
	got, err := store.Get(ctx, digest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("get: got=%q err=%v", got, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(ctx, digest); !errors.Is(err, ErrOpeningStoreClosed) {
		t.Fatalf("get after close error=%v", err)
	}

	reopened, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, err = reopened.Get(ctx, digest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("reopen get: got=%q err=%v", got, err)
	}
}

func TestFileOpeningStoreRejectsInvalidRecordFraming(t *testing.T) {
	store, err := OpenFileOpeningStore(makePrivateStoreRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	encoded := []byte("not a stored opening")
	digest := sha256.Sum256(encoded)
	if err := store.PutIfAbsent(context.Background(), digest, encoded); !errors.Is(err, ErrStoredRecord) {
		t.Fatalf("invalid framing error=%v, want ErrStoredRecord", err)
	}
}

func TestFileOpeningStoreRejectsBadDigestAndCorruption(t *testing.T) {
	root := makePrivateStoreRoot(t)
	store, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload := encodedOpeningFixture(t)
	digest := sha256.Sum256(payload)
	wrong := sha256.Sum256([]byte("wrong"))
	if err := store.PutIfAbsent(context.Background(), wrong, payload); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("wrong digest error=%v", err)
	}
	if err := store.PutIfAbsent(context.Background(), digest, payload); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, hexDigest(digest)), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(context.Background(), digest); !errors.Is(err, ErrAnchorMismatch) {
		t.Fatalf("corrupt object error=%v", err)
	}
}

func TestFileOpeningStoreRejectsSymlinkAndPermissiveRoot(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenFileOpeningStore(link); !errors.Is(err, ErrOpeningStoreRoot) {
		t.Fatalf("symlink root error=%v", err)
	}

	permissive := filepath.Join(base, "permissive")
	if err := os.Mkdir(permissive, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenFileOpeningStore(permissive); !errors.Is(err, ErrOpeningStoreRoot) {
		t.Fatalf("permissive root error=%v", err)
	}
}

func TestFileOpeningStoreRejectsSymlinkEscape(t *testing.T) {
	root := makePrivateStoreRoot(t)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	payload := encodedOpeningFixture(t)
	digest := sha256.Sum256(payload)
	name := hexDigest(digest)
	if err := os.Symlink(outside, filepath.Join(root, name)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(context.Background(), digest); err == nil {
		t.Fatal("symlink escape unexpectedly read")
	}
}

func TestFileOpeningStoreConcurrentPutIsIdempotent(t *testing.T) {
	root := makePrivateStoreRoot(t)
	const handles = 4
	stores := make([]*FileOpeningStore, handles)
	for i := range stores {
		store, err := OpenFileOpeningStore(root)
		if err != nil {
			t.Fatal(err)
		}
		stores[i] = store
		defer store.Close()
	}
	payload := encodedOpeningFixture(t)
	digest := sha256.Sum256(payload)

	const writers = 24
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		store := stores[i%len(stores)]
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- store.PutIfAbsent(context.Background(), digest, payload)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, err := stores[0].Get(context.Background(), digest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("concurrent get: got=%q err=%v", got, err)
	}
}

func hexDigest(digest [32]byte) string {
	const hex = "0123456789abcdef"
	out := make([]byte, 64)
	for i, b := range digest {
		out[i*2] = hex[b>>4]
		out[i*2+1] = hex[b&15]
	}
	return string(out)
}

func TestFileOpeningStoreDirectorySyncFailureIsIndeterminateAndRetryable(t *testing.T) {
	store, err := OpenFileOpeningStore(makePrivateStoreRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload := encodedOpeningFixture(t)
	digest := sha256.Sum256(payload)
	store.syncDirectoryHook = func() error { return errors.New("injected directory sync failure") }
	if err := store.PutIfAbsent(context.Background(), digest, payload); !errors.Is(err, ErrOpeningStoreCommitIndeterminate) {
		t.Fatalf("put error=%v, want indeterminate commit", err)
	}
	got, err := store.Get(context.Background(), digest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("published object unavailable after injected sync failure: got=%q err=%v", got, err)
	}
	store.syncDirectoryHook = nil
	if err := store.PutIfAbsent(context.Background(), digest, payload); err != nil {
		t.Fatalf("retry after indeterminate publication: %v", err)
	}
}

func TestFileOpeningStorePublishesPrivateRegularObjectWithoutTempFiles(t *testing.T) {
	root := makePrivateStoreRoot(t)
	store, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload := encodedOpeningFixture(t)
	digest := sha256.Sum256(payload)
	if err := store.PutIfAbsent(context.Background(), digest, payload); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != hexDigest(digest) {
		t.Fatalf("unexpected directory entries: %+v", entries)
	}
	info, err := entries[0].Info()
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("published object mode=%v, want regular 0600", info.Mode())
	}
}

func TestOpeningRepositoryWithFileStoreSurvivesStoreReopen(t *testing.T) {
	ctx := context.Background()
	root := makePrivateStoreRoot(t)
	anchor := newMemoryGenerationAnchor()
	record, _, _ := testStoredOpening(t)

	store, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	repo := OpeningRepository{Objects: store, Anchor: anchor}
	if _, err := repo.Commit(ctx, nil, record); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	repo = OpeningRepository{Objects: reopened, Anchor: anchor}
	loaded, err := repo.LoadCurrent(ctx, record.Context)
	if err != nil || loaded.StorageGeneration != 1 {
		t.Fatalf("reopened repository load: generation=%d err=%v", loaded.StorageGeneration, err)
	}
}

func TestFileOpeningStoreCleansCrashLeftTemporaryNamesOnly(t *testing.T) {
	root := makePrivateStoreRoot(t)
	store, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload := encodedOpeningFixture(t)
	digest := sha256.Sum256(payload)
	if err := store.PutIfAbsent(context.Background(), digest, payload); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".tmp-crash-left"), []byte("encrypted temp"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".tmp-directory"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := store.CleanupAbandonedTemporaryObjects(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, ".tmp-crash-left")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary file remains: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, ".tmp-directory")); err != nil {
		t.Fatalf("unexpected directory cleanup: %v", err)
	}
	got, err := store.Get(context.Background(), digest)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("committed object affected by cleanup: got=%q err=%v", got, err)
	}
}

func makePrivateStoreRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "private-store")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	return root
}

func encodedOpeningFixture(t *testing.T) []byte {
	t.Helper()
	record, _, _ := testStoredOpening(t)
	encoded, err := record.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

func TestFileOpeningStoreRejectsOverexposedObjectMode(t *testing.T) {
	root := makePrivateStoreRoot(t)
	store, err := OpenFileOpeningStore(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	payload := encodedOpeningFixture(t)
	digest := sha256.Sum256(payload)
	if err := store.PutIfAbsent(context.Background(), digest, payload); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(root, hexDigest(digest)), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Get(context.Background(), digest); !errors.Is(err, ErrStoredRecord) {
		t.Fatalf("overexposed file mode error=%v, want ErrStoredRecord", err)
	}
}
