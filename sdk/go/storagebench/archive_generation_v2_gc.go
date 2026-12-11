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
	if keepGenerations < 1 {
		return nil, errors.New("keepGenerations must be at least one")
	}
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	head, err := readArchiveGenerationV2Head(baseDir)
	if err != nil {
		return nil, err
	}
	if _, err := LoadArchiveGenerationV2Snapshot(baseDir); err != nil {
		return nil, err
	}
	current := hex.EncodeToString(head.Generation[:])
	gensDir := filepath.Join(baseDir, "generations")
	if err := validateArchiveV2Directory(gensDir); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(gensDir)
	if err != nil {
		return nil, err
	}
	generations := make([]string, 0, len(entries))
	staging := make([]string, 0)
	for _, entry := range entries {
		path := filepath.Join(gensDir, entry.Name())
		if strings.HasPrefix(entry.Name(), ".stage-") && entry.IsDir() {
			staging = append(staging, entry.Name())
			continue
		}
		if !entry.IsDir() || len(entry.Name()) != 64 {
			continue
		}
		if _, err := hex.DecodeString(entry.Name()); err != nil {
			continue
		}
		if err := validateArchiveV2Directory(path); err != nil {
			return nil, err
		}
		generations = append(generations, entry.Name())
	}
	// Retention follows the committed predecessor chain rather than filesystem
	// mtimes, whose resolution and copy semantics are not a reliable ordering.
	retained := make(map[string]bool, keepGenerations+1)
	cursor := current
	for i := 0; i < keepGenerations && cursor != ""; i++ {
		if retained[cursor] {
			break
		}
		snapshot, err := loadArchiveGenerationV2ByName(baseDir, cursor)
		if err != nil {
			return nil, err
		}
		retained[cursor] = true
		if snapshot.Previous == ([32]byte{}) {
			break
		}
		cursor = hex.EncodeToString(snapshot.Previous[:])
		if _, err := os.Lstat(filepath.Join(gensDir, cursor)); os.IsNotExist(err) {
			break
		} else if err != nil {
			return nil, err
		}
	}

	// V2I manifests are independent roots over V2 payload generations. Keep
	// every archive generation still named by a V2I generation directory.
	// V2I GC runs first to remove obsolete roots; V2 GC then reclaims their packs.
	v2iDir := filepath.Join(baseDir, archiveIndexV2IGenerationDirectory)
	v2iHead, v2iHeadErr := readArchiveIndexV2IHead(baseDir)
	if v2iHeadErr != nil && !os.IsNotExist(v2iHeadErr) {
		return nil, v2iHeadErr
	}
	if _, statErr := os.Lstat(v2iDir); statErr == nil {
		if err := validateArchiveV2Directory(v2iDir); err != nil {
			return nil, err
		}
		if v2iHeadErr == nil {
			headGenerationDir := archiveIndexV2IGenerationPath(baseDir, v2iHead.Generation)
			if err := validateArchiveV2Directory(headGenerationDir); err != nil {
				return nil, err
			}
			headManifestBytes, err := readArchiveV2RegularFile(filepath.Join(headGenerationDir, "manifest.bin"))
			if err != nil || sha256.Sum256(headManifestBytes) != v2iHead.ManifestHash {
				if err != nil {
					return nil, err
				}
				return nil, ErrArchiveIndexV2IGeneration
			}
			if _, id, err := DecodeArchiveIndexV2IGenerationManifest(headManifestBytes); err != nil || id != v2iHead.Generation {
				return nil, ErrArchiveIndexV2IGeneration
			}
		}
		v2iEntries, err := os.ReadDir(v2iDir)
		if err != nil {
			return nil, err
		}
		for _, entry := range v2iEntries {
			if !entry.IsDir() || len(entry.Name()) != 64 {
				continue
			}
			if _, err := hex.DecodeString(entry.Name()); err != nil {
				continue
			}
			manifest, _, _, archive, err := loadArchiveIndexV2IGeneration(baseDir, entry.Name())
			if err != nil {
				return nil, err
			}
			if hex.EncodeToString(manifest.ArchiveGeneration[:]) != hex.EncodeToString(archive.Generation[:]) {
				return nil, ErrArchiveIndexV2IGeneration
			}
			retained[hex.EncodeToString(manifest.ArchiveGeneration[:])] = true
		}
	} else if !os.IsNotExist(statErr) {
		return nil, statErr
	} else if v2iHeadErr == nil {
		return nil, ErrArchiveIndexV2IGeneration
	}

	leasesDir := filepath.Join(baseDir, "archive-leases")
	candidateLeases := make(map[string]*os.File)
	releaseCandidates := func() {
		for _, lease := range candidateLeases {
			_ = releaseChunkArchiveLock(lease)
		}
	}
	for _, generation := range generations {
		if retained[generation] {
			continue
		}
		lease, err := acquireChunkArchiveGenerationLease(baseDir, "v2-"+generation, true, true)
		if err != nil {
			if isChunkArchiveLeaseBusy(err) {
				retained[generation] = true
				continue
			}
			releaseCandidates()
			return nil, err
		}
		candidateLeases[generation] = lease
	}

	// Validate the entire retained set and compute pack reachability before
	// deleting any generation or pack. A corrupt retained root is a hard stop.
	livePacks := make(map[ArchivePackID]bool)
	for generation := range retained {
		snapshot, err := loadArchiveGenerationV2ByName(baseDir, generation)
		if err != nil {
			releaseCandidates()
			return nil, err
		}
		if err := validateArchivePackV2References(baseDir, snapshot.Locations); err != nil {
			releaseCandidates()
			return nil, err
		}
		for _, location := range snapshot.Locations {
			livePacks[location.PackID] = true
		}
	}

	removed := make([]string, 0)
	for generation, lease := range candidateLeases {
		if err := os.RemoveAll(filepath.Join(gensDir, generation)); err != nil {
			releaseCandidates()
			return removed, err
		}
		if err := releaseChunkArchiveLock(lease); err != nil {
			return removed, err
		}
		delete(candidateLeases, generation)
		if err := os.Remove(filepath.Join(leasesDir, "v2-"+generation+".lock")); err != nil && !os.IsNotExist(err) {
			releaseCandidates()
			return removed, err
		}
		removed = append(removed, generation)
	}
	for _, name := range staging {
		if err := os.RemoveAll(filepath.Join(gensDir, name)); err != nil {
			return removed, err
		}
		removed = append(removed, name)
	}
	packsDir := filepath.Join(baseDir, "packs")
	if _, err := os.Lstat(packsDir); err == nil {
		if err := validateArchiveV2Directory(packsDir); err != nil {
			return removed, err
		}
		packEntries, err := os.ReadDir(packsDir)
		if err != nil {
			return removed, err
		}
		for _, entry := range packEntries {
			name := entry.Name()
			if strings.HasPrefix(name, ".stage-") {
				if entry.IsDir() {
					return removed, ErrArchivePackV2
				}
				if err := os.Remove(filepath.Join(packsDir, name)); err != nil {
					return removed, err
				}
				removed = append(removed, "pack:"+name)
				continue
			}
			packName := strings.TrimSuffix(name, ".refs")
			isSidecar := strings.HasSuffix(name, ".dat.refs")
			if isSidecar {
				packName = strings.TrimSuffix(name, ".refs")
			}
			if !isSidecar && !strings.HasSuffix(name, ".dat") {
				continue
			}
			idText := strings.TrimSuffix(packName, ".dat")
			idBytes, decodeErr := hex.DecodeString(idText)
			if decodeErr != nil || len(idBytes) != 32 {
				continue
			}
			var packID ArchivePackID
			copy(packID[:], idBytes)
			if livePacks[packID] {
				continue
			}
			info, err := os.Lstat(filepath.Join(packsDir, name))
			if err != nil {
				return removed, err
			}
			if !info.Mode().IsRegular() {
				return removed, ErrArchivePackV2
			}
			if err := os.Remove(filepath.Join(packsDir, name)); err != nil {
				return removed, err
			}
			removed = append(removed, "pack:"+name)
		}
		if err := syncDirectory(packsDir); err != nil {
			return removed, err
		}
	} else if !os.IsNotExist(err) {
		return removed, err
	} else if len(livePacks) > 0 {
		return removed, ErrArchivePackV2
	}
	// Remove stale V2 HEAD staging files after the committed reachability set
	// has been computed. V1's ARCHIVE_HEAD staging names are not touched.
	baseEntries, err := os.ReadDir(baseDir)
	if err != nil {
		return removed, err
	}
	for _, entry := range baseEntries {
		if strings.HasPrefix(entry.Name(), ".ARCHIVE_HEAD_V2-") && !entry.IsDir() {
			if err := os.Remove(filepath.Join(baseDir, entry.Name())); err != nil {
				return removed, err
			}
			removed = append(removed, entry.Name())
		}
	}
	if len(removed) > 0 {
		if err := syncDirectory(gensDir); err != nil {
			return removed, err
		}
		if info, statErr := os.Stat(leasesDir); statErr == nil && info.IsDir() {
			if err := syncDirectory(leasesDir); err != nil {
				return removed, err
			}
		}
		if err := syncDirectory(baseDir); err != nil {
			return removed, err
		}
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
	if len(manifestBytes) > 4 && manifestBytes[4] == 3 {
		snapshot, _, err = loadArchiveGenerationV2V3Snapshot(baseDir, expected, manifestBytes)
		return snapshot, err
	}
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
