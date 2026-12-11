package storagebench

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)

func TestIndexSnapshotRoundTripAndImmutableGenerationReuse(t *testing.T) {
	dir := t.TempDir()
	index := buildSnapshotTestIndex(t, 0x31)
	generation, err := WriteIndexSnapshot(dir, index)
	if err != nil { t.Fatal(err) }
	loaded, loadedGeneration, err := LoadIndexSnapshot(dir)
	if err != nil { t.Fatal(err) }
	if generation != loadedGeneration || !reflect.DeepEqual(loaded, index) { t.Fatal("snapshot round trip differs") }

	generationAgain, err := WriteIndexSnapshot(dir, index)
	if err != nil { t.Fatal(err) }
	if generationAgain != generation { t.Fatal("identical snapshot produced a different generation ID") }
	entries, err := os.ReadDir(filepath.Join(dir, "generations"))
	if err != nil { t.Fatal(err) }
	generationDirs := 0
	for _, entry := range entries { if entry.IsDir() && entry.Name() == generation { generationDirs++ } }
	if generationDirs != 1 { t.Fatalf("generation directory count=%d", generationDirs) }

	next := buildSnapshotTestIndex(t, 0x72)
	nextGeneration, err := WriteIndexSnapshot(dir, next)
	if err != nil { t.Fatal(err) }
	if nextGeneration == generation { t.Fatal("different index reused generation ID") }
	loaded, loadedGeneration, err = LoadIndexSnapshot(dir)
	if err != nil { t.Fatal(err) }
	if loadedGeneration != nextGeneration || !reflect.DeepEqual(loaded, next) { t.Fatal("new HEAD did not publish new generation") }
}

func TestIndexSnapshotInterruptionPreservesOldOrPublishesWholeNewGeneration(t *testing.T) {
	stages := []struct {
		name string
		wantNew bool
	}{
		{"generation_synced", false},
		{"generation_published", false},
		{"head_temp_synced", false},
		{"head_published", true},
	}
	for _, stage := range stages {
		t.Run(stage.name, func(t *testing.T) {
			dir := t.TempDir()
			oldIndex := buildSnapshotTestIndex(t, 0x11)
			newIndex := buildSnapshotTestIndex(t, 0x99)
			if _, err := WriteIndexSnapshot(dir, oldIndex); err != nil { t.Fatal(err) }
			crash := errors.New("simulated interruption")
			_, err := writeIndexSnapshotWithHook(dir, newIndex, func(current string) error {
				if current == stage.name { return crash }
				return nil
			})
			if !errors.Is(err, crash) { t.Fatalf("hook error=%v", err) }
			got, _, err := LoadIndexSnapshot(dir)
			if err != nil { t.Fatal(err) }
			want := oldIndex
			if stage.wantNew { want = newIndex }
			if !reflect.DeepEqual(got, want) { t.Fatalf("stage %s exposed partial or wrong generation", stage.name) }
		})
	}
}

func TestIndexSnapshotRejectsCorruptHeadAndPageFiles(t *testing.T) {
	dir := t.TempDir()
	index := buildSnapshotTestIndex(t, 0x44)
	generation, err := WriteIndexSnapshot(dir, index)
	if err != nil { t.Fatal(err) }
	headPath := filepath.Join(dir, "HEAD")
	head, err := os.ReadFile(headPath)
	if err != nil { t.Fatal(err) }
	corruptHead := append([]byte(nil), head...)
	corruptHead[20] ^= 1
	if err := os.WriteFile(headPath, corruptHead, 0o600); err != nil { t.Fatal(err) }
	if _, _, err := LoadIndexSnapshot(dir); !errors.Is(err, ErrIndexSnapshotHead) {
		t.Fatalf("corrupt HEAD: %v", err)
	}
	if err := os.WriteFile(headPath, head, 0o600); err != nil { t.Fatal(err) }

	generationDir := filepath.Join(dir, "generations", generation)
	rootPath := filepath.Join(generationDir, "root.bin")
	root, err := os.ReadFile(rootPath)
	if err != nil { t.Fatal(err) }
	root[100] ^= 1
	if err := os.WriteFile(rootPath, root, 0o600); err != nil { t.Fatal(err) }
	if _, _, err := LoadIndexSnapshot(dir); !errors.Is(err, ErrChunkIndexPageChecksum) {
		t.Fatalf("corrupt root page: %v", err)
	}
}

func TestIndexSnapshotRejectsMissingAndUnexpectedPageFiles(t *testing.T) {
	for _, mode := range []string{"missing", "unexpected"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			index := buildSnapshotTestIndex(t, 0x55)
			generation, err := WriteIndexSnapshot(dir, index)
			if err != nil { t.Fatal(err) }
			generationDir := filepath.Join(dir, "generations", generation)
			entries, err := os.ReadDir(generationDir)
			if err != nil { t.Fatal(err) }
			var pagePath string
			for _, entry := range entries {
				if len(entry.Name()) > 5 && entry.Name()[:5] == "page-" {
					pagePath = filepath.Join(generationDir, entry.Name())
					break
				}
			}
			if pagePath == "" { t.Fatal("test index did not produce a page") }
			if mode == "missing" {
				if err := os.Remove(pagePath); err != nil { t.Fatal(err) }
			} else {
				if err := os.WriteFile(filepath.Join(generationDir, "junk.bin"), []byte("junk"), 0o600); err != nil { t.Fatal(err) }
			}
			if _, _, err := LoadIndexSnapshot(dir); err == nil { t.Fatal("expected invalid generation error") }
		})
	}
}

func TestIndexSnapshotSurvivesSubprocessTerminationAtPublicationBoundaries(t *testing.T) {
	stages := []struct {
		name string
		wantNew bool
	}{
		{"generation_synced", false},
		{"generation_published", false},
		{"head_temp_synced", false},
		{"head_published", true},
	}
	for _, stage := range stages {
		t.Run(stage.name, func(t *testing.T) {
			dir := t.TempDir()
			oldIndex := buildSnapshotTestIndex(t, 0x21)
			newIndex := buildSnapshotTestIndex(t, 0x82)
			if _, err := WriteIndexSnapshot(dir, oldIndex); err != nil { t.Fatal(err) }

			cmd := exec.Command(os.Args[0], "-test.run=^TestIndexSnapshotCrashHelper$")
			cmd.Env = append(os.Environ(),
				"SOLVERNET_INDEX_CRASH_DIR="+dir,
				"SOLVERNET_INDEX_CRASH_STAGE="+stage.name,
			)
			err := cmd.Run()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 86 {
				t.Fatalf("helper exit=%v, want simulated crash code 86", err)
			}

			got, _, err := LoadIndexSnapshot(dir)
			if err != nil { t.Fatal(err) }
			want := oldIndex
			if stage.wantNew { want = newIndex }
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("stage %s exposed partial or wrong generation", stage.name)
			}
		})
	}
}

// TestIndexSnapshotCrashHelper runs only in the subprocess launched by the
// parent test. os.Exit deliberately bypasses cleanup to model process death.
func TestIndexSnapshotCrashHelper(t *testing.T) {
	dir := os.Getenv("SOLVERNET_INDEX_CRASH_DIR")
	stage := os.Getenv("SOLVERNET_INDEX_CRASH_STAGE")
	if dir == "" || stage == "" { return }
	index := buildSnapshotTestIndex(t, 0x82)
	_, err := writeIndexSnapshotWithHook(dir, index, func(current string) error {
		if current == stage { os.Exit(86) }
		return nil
	})
	if err != nil { os.Exit(87) }
	os.Exit(88)
}

func TestIndexSnapshotRoundTripsEmptyIndex(t *testing.T) {
	dir := t.TempDir()
	if _, err := WriteIndexSnapshot(dir, ChunkIndex{}); err != nil { t.Fatal(err) }
	index, _, err := LoadIndexSnapshot(dir)
	if err != nil { t.Fatal(err) }
	if len(index.Entries) != 0 || len(index.Pages) != 0 || index.RootLevel != 0 { t.Fatal("unexpected empty snapshot") }
}

func buildSnapshotTestIndex(t *testing.T, seed uint32) ChunkIndex {
	t.Helper()
	data := deterministicBytes(32*1024, seed)
	_, chunks, err := Chunkify(data, 1024)
	if err != nil { t.Fatal(err) }
	index, err := BuildChunkIndex(chunks, nil)
	if err != nil { t.Fatal(err) }
	return index
}
