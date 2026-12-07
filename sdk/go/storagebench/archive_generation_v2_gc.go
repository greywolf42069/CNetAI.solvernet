package storagebench

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// PruneArchivePackV2Generations removes old V2 generations and packs that are
// unreachable from every retained or actively leased generation. The exclusive
// publication lock closes the HEAD-to-lease race and serializes pack reachability.
func PruneArchivePackV2Generations(baseDir string, keepGenerations int) ([]string, error) {
	if keepGenerations < 1 { return nil, errors.New("keepGenerations must be at least one") }
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil { return nil, err }
	defer unlock()
	head, err := readArchiveGenerationV2Head(baseDir)
	if err != nil { return nil, err }
	if _, err := LoadArchiveGenerationV2Snapshot(baseDir); err != nil { return nil, err }
	current := hex.EncodeToString(head.Generation[:])
	gensDir := filepath.Join(baseDir, "generations")
	if err := validateArchiveV2Directory(gensDir); err != nil { return nil, err }
	entries, err := os.ReadDir(gensDir)
	if err != nil { return nil, err }
	generations := make([]string, 0, len(entries))
	removed := make([]string, 0)
	for _, entry := range entries {
		path := filepath.Join(gensDir, entry.Name())
		if strings.HasPrefix(entry.Name(), ".stage-") && entry.IsDir() {
			if err := os.RemoveAll(path); err != nil { return removed, err }
			removed = append(removed, entry.Name())
			continue
		}
		if !entry.IsDir() || len(entry.Name()) != 64 { continue }
		if _, err := hex.DecodeString(entry.Name()); err != nil { continue }
		info, err := os.Lstat(path)
		if err != nil { return removed, err }
		if !info.IsDir() { return removed, ErrArchiveGenerationV2 }
		generations = append(generations, entry.Name())
	}
	// Retention follows the committed predecessor chain rather than filesystem
	// mtimes, whose resolution and copy semantics are not a reliable ordering.
	retained := make(map[string]bool, keepGenerations+1)
	cursor := current
	for i := 0; i < keepGenerations && cursor != ""; i++ {
		if retained[cursor] { break }
		retained[cursor] = true
		snapshot, err := loadArchiveGenerationV2ByName(baseDir, cursor)
		if err != nil { return removed, err }
		if snapshot.Previous == ([32]byte{}) { break }
		cursor = hex.EncodeToString(snapshot.Previous[:])
		if _, err := os.Lstat(filepath.Join(gensDir, cursor)); os.IsNotExist(err) { break
		} else if err != nil { return removed, err }
	}
	leasesDir := filepath.Join(baseDir, "archive-leases")
	for _, generation := range generations {
		if retained[generation] { continue }
		lease, err := acquireChunkArchiveGenerationLease(baseDir, "v2-"+generation.name, true, true)
		if err != nil {
			if isChunkArchiveLeaseBusy(err) { retained[generation.name] = true; continue }
			return removed, err
		}
		removeErr := os.RemoveAll(filepath.Join(gensDir, generation.name))
		releaseErr := releaseChunkArchiveLock(lease)
		if removeErr != nil { return removed, removeErr }
		if releaseErr != nil { return removed, releaseErr }
		if err := os.Remove(filepath.Join(leasesDir, "v2-"+generation.name+".lock")); err != nil && !os.IsNotExist(err) { return removed, err }
		removed = append(removed, generation.name)
	}
	// Compute the complete live set before deleting any pack. A retained but
	// corrupt generation makes GC fail closed rather than risking data loss.
	livePacks := make(map[ArchivePackID]bool)
	for generation := range retained {
		snapshot, err := loadArchiveGenerationV2ByName(baseDir, generation)
		if err != nil { return removed, err }
		if err := validateArchivePackV2References(baseDir, snapshot.Locations); err != nil { return removed, err }
		for _, location := range snapshot.Locations { livePacks[location.PackID] = true }
	}
	packsDir := filepath.Join(baseDir, "packs")
	if _, err := os.Lstat(packsDir); err == nil {
		if err := validateArchiveV2Directory(packsDir); err != nil { return removed, err }
		packEntries, err := os.ReadDir(packsDir)
		if err != nil { return removed, err }
		for _, entry := range packEntries {
			name := entry.Name()
			if strings.HasPrefix(name, ".stage-") {
				if entry.IsDir() { return removed, ErrArchivePackV2 }
				if err := os.Remove(filepath.Join(packsDir, name)); err != nil { return removed, err }
				removed = append(removed, "pack:"+name)
				continue
			}
			packName := strings.TrimSuffix(name, ".refs")
			isSidecar := strings.HasSuffix(name, ".dat.refs")
			if isSidecar { packName = strings.TrimSuffix(name, ".refs") }
			if !isSidecar && !strings.HasSuffix(name, ".dat") { continue }
			idText := strings.TrimSuffix(packName, ".dat")
			idBytes, decodeErr := hex.DecodeString(idText)
			if decodeErr != nil || len(idBytes) != 32 { continue }
			var packID ArchivePackID
			copy(packID[:], idBytes)
			if livePacks[packID] { continue }
			info, err := os.Lstat(filepath.Join(packsDir, name))
			if err != nil { return removed, err }
			if !info.Mode().IsRegular() { return removed, ErrArchivePackV2 }
			if err := os.Remove(filepath.Join(packsDir, name)); err != nil { return removed, err }
			removed = append(removed, "pack:"+name)
		}
		if err := syncDirectory(packsDir); err != nil { return removed, err }
	} else if !os.IsNotExist(err) { return removed, err
	} else if len(livePacks) > 0 { return removed, ErrArchivePackV2 }
	// Remove stale V2 HEAD staging files after the committed reachability set
	// has been computed. V1's ARCHIVE_HEAD staging names are not touched.
	baseEntries, err := os.ReadDir(baseDir)
	if err != nil { return removed, err }
	for _, entry := range baseEntries {
		if strings.HasPrefix(entry.Name(), ".ARCHIVE_HEAD_V2-") && !entry.IsDir() {
			if err := os.Remove(filepath.Join(baseDir, entry.Name())); err != nil { return removed, err }
			removed = append(removed, entry.Name())
		}
	}
	if len(removed) > 0 {
		if err := syncDirectory(gensDir); err != nil { return removed, err }
		if info, statErr := os.Stat(leasesDir); statErr == nil && info.IsDir() {
			if err := syncDirectory(leasesDir); err != nil { return removed, err }
		}
		if err := syncDirectory(baseDir); err != nil { return removed, err }
	}
	return removed, nil
}

func loadArchiveGenerationV2ByName(baseDir, name string) (ArchiveGenerationV2Snapshot, error) {
	var snapshot ArchiveGenerationV2Snapshot
	if len(name) != 64 { return snapshot, ErrArchiveGenerationV2 }
	idBytes, err := hex.DecodeString(name)
	if err != nil || len(idBytes) != 32 { return snapshot, ErrArchiveGenerationV2 }
	var expected [32]byte
	copy(expected[:], idBytes)
	gensDir := filepath.Join(baseDir, "generations")
	if err := validateArchiveV2Directory(gensDir); err != nil { return snapshot, err }
	dir := filepath.Join(gensDir, name)
	if err := validateArchiveV2Directory(dir); err != nil { return snapshot, err }
	manifestBytes, err := readArchiveV2RegularFile(filepath.Join(dir, "manifest.bin"))
	if err != nil { return snapshot, err }
	manifest, generation, err := DecodeArchiveGenerationV2Manifest(manifestBytes)
	if err != nil || generation != expected { return snapshot, ErrArchiveGenerationV2 }
	refs, err := readArchiveV2RegularFile(filepath.Join(dir, "pack-refs.bin"))
	if err != nil { return snapshot, err }
	if uint64(len(refs)) != manifest.ReferencesSize || sha256.Sum256(refs) != manifest.ReferencesHash { return snapshot, ErrArchiveGenerationV2 }
	locations, err := DecodeArchivePackV2Locations(refs, uint32(len(refs)/archivePackV2LocationSize))
	if err != nil { return snapshot, err }
	return ArchiveGenerationV2Snapshot{Generation:generation, Previous:manifest.Previous, Locations:locations, References:refs}, nil
}

func validateArchivePackV2References(baseDir string, locations map[ChunkID]ArchivePackLocation) error {
	packIDs := make(map[ArchivePackID]bool)
	for _, location := range locations { packIDs[location.PackID] = true }
	if len(packIDs) == 0 { return nil }
	packsDir := filepath.Join(baseDir, "packs")
	if err := validateArchiveV2Directory(packsDir); err != nil { return err }
	for packID := range packIDs {
		path := filepath.Join(packsDir, hex.EncodeToString(packID[:])+".dat")
		file, err := openChunkArchiveRegularFile(path)
		if err != nil { return err }
		info, err := file.Stat()
		if err != nil { _ = file.Close(); return err }
		sidecar, err := readArchiveV2RegularFile(path+".refs")
		if err != nil { _ = file.Close(); return err }
		packLocations, err := DecodeArchivePackV2Locations(sidecar, uint32(len(sidecar)/archivePackV2LocationSize))
		if err != nil { _ = file.Close(); return err }
		if err := validateArchivePackV2Layout(packID, packLocations, uint64(info.Size())); err != nil { _ = file.Close(); return err }
		for id, location := range locations {
			if location.PackID == packID && packLocations[id] != location { _ = file.Close(); return ErrArchivePackV2 }
		}
		if err := file.Close(); err != nil { return err }
	}
	return nil
}
