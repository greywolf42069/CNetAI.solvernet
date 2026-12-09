package storagebench

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

func loadArchiveIndexV2IGeneration(baseDir, name string) (ArchiveIndexV2IGenerationManifest, ArchiveIndexV2IPackDictionary, ArchiveIndexV2ITree, ArchiveGenerationV2Snapshot, error) {
	var zeroManifest ArchiveIndexV2IGenerationManifest
	var zeroDictionary ArchiveIndexV2IPackDictionary
	var zeroTree ArchiveIndexV2ITree
	var zeroArchive ArchiveGenerationV2Snapshot
	if len(name) != 64 {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, ErrArchiveIndexV2IGeneration
	}
	raw, err := hex.DecodeString(name)
	if err != nil || len(raw) != 32 {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, ErrArchiveIndexV2IGeneration
	}
	var expected [32]byte
	copy(expected[:], raw)
	dir := archiveIndexV2IGenerationPath(baseDir, expected)
	if err := validateArchiveV2Directory(dir); err != nil {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
	}
	manifestBytes, err := readArchiveV2RegularFile(filepath.Join(dir, "manifest.bin"))
	if err != nil {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
	}
	manifest, id, err := DecodeArchiveIndexV2IGenerationManifest(manifestBytes)
	if err != nil || id != expected {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, ErrArchiveIndexV2IGeneration
	}
	dictionariesDir := filepath.Join(baseDir, archiveIndexV2IDictionaryDirectory)
	if err := validateArchiveV2Directory(dictionariesDir); err != nil {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
	}
	dictionaryBytes, err := readArchiveV2RegularFile(archiveIndexV2IDictionaryPath(baseDir, manifest.DictionaryHash))
	if err != nil {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
	}
	if uint64(len(dictionaryBytes)) != manifest.DictionarySize || sha256.Sum256(dictionaryBytes) != manifest.DictionaryHash || len(dictionaryBytes) < 48 {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, ErrArchiveIndexV2IGeneration
	}
	maxPacks := uint32((len(dictionaryBytes) - 48) / 32)
	dictionary, err := DecodeArchiveIndexV2IPackDictionary(dictionaryBytes, maxPacks)
	if err != nil {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
	}
	archiveName := hex.EncodeToString(manifest.ArchiveGeneration[:])
	archive, err := loadArchiveGenerationV2ByName(baseDir, archiveName)
	if err != nil {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
	}
	if uint64(len(archive.Locations)) != manifest.EntryCount {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, ErrArchiveIndexV2IGeneration
	}
	tree, pageIDs, err := validateArchiveIndexV2ITreeFromDisk(baseDir, manifest, uint32(len(dictionary.PackIDs)), func(leaf ArchiveIndexV2ILeaf) error {
		if uint64(leaf.PackIndex) >= uint64(len(dictionary.PackIDs)) {
			return ErrArchiveIndexV2I
		}
		location, ok := archive.Locations[leaf.ID]
		want := ArchivePackLocation{
			PackID: dictionary.PackIDs[leaf.PackIndex],
			Offset: leaf.Offset,
			StoredLength: leaf.StoredLength,
			PlainLength: leaf.PlainLength,
		}
		if !ok || location != want {
			return ErrArchiveIndexV2IGeneration
		}
		return nil
	})
	if err != nil {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
	}
	tree.ReachablePageIDs = pageIDs
	packIDs := make(map[ArchivePackID]struct{})
	for _, location := range archive.Locations {
		packIDs[location.PackID] = struct{}{}
	}
	for packID := range packIDs {
		if _, err := ReadArchivePackV2File(baseDir, packID, archive.Locations); err != nil {
			return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
		}
	}
	return manifest, dictionary, tree, archive, nil
}

// PruneArchiveIndexV2IGenerations retains the current V2I generation, the
// requested predecessor depth, and every generation with an active reader
// lease. It validates all retained roots, dictionaries, pages, and referenced
// V2 packs before deleting any V2I generation, page, or dictionary object.
func PruneArchiveIndexV2IGenerations(baseDir string, keepGenerations int) ([]string, error) {
	if keepGenerations < 1 {
		return nil, errors.New("keepGenerations must be at least one")
	}
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	// Once the authoritative V2 HEAD names a V3 manifest, any old
	// two-HEAD V2I generation is legacy state. Do not let its stale HEAD
	// pin the pre-V3 generation forever; the helper preserves active leases.
	v2Head, v2HeadErr := readArchiveGenerationV2Head(baseDir)
	if v2HeadErr == nil {
		v2ManifestBytes, readErr := readArchiveV2RegularFile(filepath.Join(baseDir, "generations", hex.EncodeToString(v2Head.Generation[:]), "manifest.bin"))
		if readErr != nil { return nil, readErr }
		if len(v2ManifestBytes) > 4 && v2ManifestBytes[4] == 3 {
			if sha256.Sum256(v2ManifestBytes) != v2Head.ManifestHash {
				return nil, ErrArchiveGenerationV2ManifestV3
			}
			_, generation, decodeErr := DecodeArchiveGenerationV2ManifestV3(v2ManifestBytes)
			if decodeErr != nil || generation != v2Head.Generation {
				return nil, ErrArchiveGenerationV2ManifestV3
			}
			return pruneArchiveV2V3IndexObjectsLocked(baseDir)
		}
	} else if !os.IsNotExist(v2HeadErr) {
		return nil, v2HeadErr
	}
	head, err := readArchiveIndexV2IHead(baseDir)
	if err != nil {
		if os.IsNotExist(err) {
			return pruneArchiveV2V3IndexObjectsLocked(baseDir)
		}
		return nil, err
	}
	current := hex.EncodeToString(head.Generation[:])
	currentManifestBytes, err := readArchiveV2RegularFile(filepath.Join(archiveIndexV2IGenerationPath(baseDir, head.Generation), "manifest.bin"))
	if err != nil {
		return nil, err
	}
	if sha256.Sum256(currentManifestBytes) != head.ManifestHash {
		return nil, ErrArchiveIndexV2IGeneration
	}
	if _, id, err := DecodeArchiveIndexV2IGenerationManifest(currentManifestBytes); err != nil || id != head.Generation {
		return nil, ErrArchiveIndexV2IGeneration
	}
	gensDir := filepath.Join(baseDir, archiveIndexV2IGenerationDirectory)
	if err := validateArchiveV2Directory(gensDir); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(gensDir)
	if err != nil {
		return nil, err
	}
	generations := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || len(entry.Name()) != 64 {
			continue
		}
		if _, err := hex.DecodeString(entry.Name()); err != nil {
			continue
		}
		if err := validateArchiveV2Directory(filepath.Join(gensDir, entry.Name())); err != nil {
			return nil, err
		}
		generations = append(generations, entry.Name())
	}
	retained := make(map[string]bool)
	cursor := current
	for i := 0; i < keepGenerations && cursor != ""; i++ {
		if retained[cursor] {
			break
		}
		manifest, _, _, _, err := loadArchiveIndexV2IGeneration(baseDir, cursor)
		if err != nil {
			return nil, err
		}
		retained[cursor] = true
		if manifest.Previous == ([32]byte{}) {
			break
		}
		cursor = hex.EncodeToString(manifest.Previous[:])
	}
	leasesDir := filepath.Join(baseDir, "archive-leases")
	candidateLeases := make(map[string]*os.File)
	for _, generation := range generations {
		if retained[generation] {
			continue
		}
		lease, err := acquireChunkArchiveGenerationLease(baseDir, "v2i-"+generation, true, true)
		if err != nil {
			if isChunkArchiveLeaseBusy(err) {
				retained[generation] = true
				continue
			}
			for _, held := range candidateLeases {
				_ = releaseChunkArchiveLock(held)
			}
			return nil, err
		}
		candidateLeases[generation] = lease
	}
	livePages := make(map[ArchiveIndexV2IPageID]bool)
	liveDictionaries := make(map[[32]byte]bool)
	for generation := range retained {
		manifest, _, tree, _, err := loadArchiveIndexV2IGeneration(baseDir, generation)
		if err != nil {
			for _, held := range candidateLeases {
				_ = releaseChunkArchiveLock(held)
			}
			return nil, err
		}
		liveDictionaries[manifest.DictionaryHash] = true
		for id := range tree.ReachablePageIDs {
			livePages[id] = true
		}
	}
	// V2 manifest-v3 generations use this same content-addressed page and
	// dictionary store, but are protected by their V2 generation leases.
	// Preserve every extant v3 root; V2 generation GC removes obsolete manifests
	// first, and a subsequent V2I GC can then reclaim their orphaned objects.
	v2GenerationsDir := filepath.Join(baseDir, "generations")
	if v2Entries, readErr := os.ReadDir(v2GenerationsDir); readErr == nil {
		for _, entry := range v2Entries {
			if !entry.IsDir() || len(entry.Name()) != 64 { continue }
			raw, decodeErr := hex.DecodeString(entry.Name())
			if decodeErr != nil || len(raw) != 32 { continue }
			var expected [32]byte
			copy(expected[:], raw)
			manifestBytes, readErr := readArchiveV2RegularFile(filepath.Join(v2GenerationsDir, entry.Name(), "manifest.bin"))
			if readErr != nil {
				for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
				return nil, readErr
			}
			if len(manifestBytes) <= 4 || manifestBytes[4] != 3 { continue }
			manifest, id, decodeErr := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
			if decodeErr != nil || id != expected {
				for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
				return nil, ErrArchiveGenerationV2ManifestV3
			}
			v3Snapshot, _, loadErr := loadArchiveGenerationV2V3Snapshot(baseDir, expected, manifestBytes)
			if loadErr != nil {
				for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
				return nil, loadErr
			}
			if err := validateArchivePackV2References(baseDir, v3Snapshot.Locations); err != nil {
				for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
				return nil, err
			}
			v3Manifest := ArchiveIndexV2IGenerationManifest{
				Root: manifest.Root, DictionaryHash: manifest.DictionaryHash,
				DictionarySize: manifest.DictionarySize, EntryCount: manifest.EntryCount,
				PageCount: manifest.PageCount, Depth: manifest.Depth,
			}
			tree, loadErr := loadArchiveIndexV2ITreeFromDisk(baseDir, v3Manifest, uint32((manifest.DictionarySize-48)/32))
			if loadErr != nil {
				for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
				return nil, loadErr
			}
			liveDictionaries[manifest.DictionaryHash] = true
			for id := range tree.ReachablePageIDs { livePages[id] = true }
		}
	} else if !os.IsNotExist(readErr) {
		for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
		return nil, readErr
	}
	removed := make([]string, 0)
	for generation, lease := range candidateLeases {
		if err := os.RemoveAll(filepath.Join(gensDir, generation)); err != nil {
			for _, held := range candidateLeases {
				_ = releaseChunkArchiveLock(held)
			}
			return removed, err
		}
		if err := releaseChunkArchiveLock(lease); err != nil {
			return removed, err
		}
		if err := os.Remove(filepath.Join(leasesDir, "v2i-"+generation+".lock")); err != nil && !os.IsNotExist(err) {
			return removed, err
		}
		removed = append(removed, "generation:"+generation)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".stage-generation-") {
			if err := os.RemoveAll(filepath.Join(gensDir, entry.Name())); err != nil {
				return removed, err
			}
			removed = append(removed, "generation:"+entry.Name())
		}
	}
	pagesDir := filepath.Join(baseDir, archiveIndexV2IPageDirectory)
	if _, err := os.Lstat(pagesDir); err == nil {
		if err := validateArchiveV2Directory(pagesDir); err != nil {
			return removed, err
		}
		pageEntries, err := os.ReadDir(pagesDir)
		if err != nil {
			return removed, err
		}
		for _, entry := range pageEntries {
			name := entry.Name()
			if strings.HasPrefix(name, ".stage-page-") {
				if entry.IsDir() {
					return removed, ErrArchiveIndexV2IPageStore
				}
				if err := os.Remove(filepath.Join(pagesDir, name)); err != nil {
					return removed, err
				}
				removed = append(removed, "page:"+name)
				continue
			}
			if !strings.HasSuffix(name, ".page") {
				continue
			}
			idBytes, err := hex.DecodeString(strings.TrimSuffix(name, ".page"))
			if err != nil || len(idBytes) != 32 {
				continue
			}
			var id ArchiveIndexV2IPageID
			copy(id[:], idBytes)
			if livePages[id] {
				continue
			}
			info, err := os.Lstat(filepath.Join(pagesDir, name))
			if err != nil {
				return removed, err
			}
			if !info.Mode().IsRegular() {
				return removed, ErrArchiveIndexV2IPageStore
			}
			if err := os.Remove(filepath.Join(pagesDir, name)); err != nil {
				return removed, err
			}
			removed = append(removed, "page:"+name)
		}
		if err := syncDirectory(pagesDir); err != nil {
			return removed, err
		}
	} else if !os.IsNotExist(err) {
		return removed, err
	} else if len(livePages) > 0 {
		return removed, ErrArchiveIndexV2IPageStore
	}
	dictionariesDir := filepath.Join(baseDir, archiveIndexV2IDictionaryDirectory)
	if _, err := os.Lstat(dictionariesDir); err == nil {
		if err := validateArchiveV2Directory(dictionariesDir); err != nil {
			return removed, err
		}
		dictionaryEntries, err := os.ReadDir(dictionariesDir)
		if err != nil {
			return removed, err
		}
		for _, entry := range dictionaryEntries {
			name := entry.Name()
			if strings.HasPrefix(name, ".stage-object-") {
				if entry.IsDir() {
					return removed, ErrArchiveIndexV2IGeneration
				}
				if err := os.Remove(filepath.Join(dictionariesDir, name)); err != nil {
					return removed, err
				}
				removed = append(removed, "dictionary:"+name)
				continue
			}
			if !strings.HasSuffix(name, ".dict") {
				continue
			}
			hashBytes, err := hex.DecodeString(strings.TrimSuffix(name, ".dict"))
			if err != nil || len(hashBytes) != 32 {
				continue
			}
			var hash [32]byte
			copy(hash[:], hashBytes)
			if liveDictionaries[hash] {
				continue
			}
			info, err := os.Lstat(filepath.Join(dictionariesDir, name))
			if err != nil {
				return removed, err
			}
			if !info.Mode().IsRegular() {
				return removed, ErrArchiveIndexV2IGeneration
			}
			if err := os.Remove(filepath.Join(dictionariesDir, name)); err != nil {
				return removed, err
			}
			removed = append(removed, "dictionary:"+name)
		}
		if err := syncDirectory(dictionariesDir); err != nil {
			return removed, err
		}
	} else if !os.IsNotExist(err) {
		return removed, err
	} else if len(liveDictionaries) > 0 {
		return removed, ErrArchiveIndexV2IGeneration
	}
	baseEntries, err := os.ReadDir(baseDir)
	if err != nil {
		return removed, err
	}
	for _, entry := range baseEntries {
		if strings.HasPrefix(entry.Name(), ".ARCHIVE_INDEX_HEAD_V2I-") && !entry.IsDir() {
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


// pruneArchiveV2V3IndexObjectsLocked is the V3-only GC path when no legacy
// standalone V2I HEAD exists. It preserves every extant V2 v3 manifest root;
// V2 generation pruning removes old manifests, after which this pass reclaims
// pages and dictionaries no longer reachable from any extant V3 generation.
func pruneArchiveV2V3IndexObjectsLocked(baseDir string) ([]string, error) {
	gensDir := filepath.Join(baseDir, "generations")
	entries, err := os.ReadDir(gensDir)
	if err != nil && !os.IsNotExist(err) { return nil, err }
	livePages := make(map[ArchiveIndexV2IPageID]bool)
	liveDictionaries := make(map[[32]byte]bool)
	for _, entry := range entries {
		if !entry.IsDir() || len(entry.Name()) != 64 { continue }
		raw, decodeErr := hex.DecodeString(entry.Name())
		if decodeErr != nil || len(raw) != 32 { continue }
		var expected [32]byte
		copy(expected[:], raw)
		manifestBytes, readErr := readArchiveV2RegularFile(filepath.Join(gensDir, entry.Name(), "manifest.bin"))
		if readErr != nil { return nil, readErr }
		if len(manifestBytes) <= 4 || manifestBytes[4] != 3 { continue }
		manifest, id, decodeErr := DecodeArchiveGenerationV2ManifestV3(manifestBytes)
		if decodeErr != nil || id != expected { return nil, ErrArchiveGenerationV2ManifestV3 }
		snapshot, _, loadErr := loadArchiveGenerationV2V3Snapshot(baseDir, expected, manifestBytes)
		if loadErr != nil { return nil, loadErr }
		if err := validateArchivePackV2References(baseDir, snapshot.Locations); err != nil { return nil, err }
		v3Manifest := ArchiveIndexV2IGenerationManifest{
			Root: manifest.Root, DictionaryHash: manifest.DictionaryHash,
			DictionarySize: manifest.DictionarySize, EntryCount: manifest.EntryCount,
			PageCount: manifest.PageCount, Depth: manifest.Depth,
		}
		tree, loadErr := loadArchiveIndexV2ITreeFromDisk(baseDir, v3Manifest, uint32((manifest.DictionarySize-48)/32))
		if loadErr != nil { return nil, loadErr }
		liveDictionaries[manifest.DictionaryHash] = true
		for id := range tree.ReachablePageIDs { livePages[id] = true }
	}
	removed := make([]string, 0)
	// Remove obsolete standalone V2I generation manifests when V3 is
	// authoritative. A leased legacy snapshot keeps its generation and page
	// graph alive until the next GC pass after that snapshot closes.
	legacyGenerationsDir := filepath.Join(baseDir, archiveIndexV2IGenerationDirectory)
	legacyEntries, legacyReadErr := os.ReadDir(legacyGenerationsDir)
	if legacyReadErr != nil && !os.IsNotExist(legacyReadErr) { return nil, legacyReadErr }
	candidateLeases := make(map[string]*os.File)
	for _, entry := range legacyEntries {
		if !entry.IsDir() || len(entry.Name()) != 64 { continue }
		if _, decodeErr := hex.DecodeString(entry.Name()); decodeErr != nil { continue }
		lease, leaseErr := acquireChunkArchiveGenerationLease(baseDir, "v2i-"+entry.Name(), true, true)
		if leaseErr != nil {
			if isChunkArchiveLeaseBusy(leaseErr) {
				manifest, _, tree, _, loadErr := loadArchiveIndexV2IGeneration(baseDir, entry.Name())
				if loadErr != nil {
					for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
					return nil, loadErr
				}
				liveDictionaries[manifest.DictionaryHash] = true
				for id := range tree.ReachablePageIDs { livePages[id] = true }
				continue
			}
			for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
			return nil, leaseErr
		}
		candidateLeases[entry.Name()] = lease
	}
	for generation, lease := range candidateLeases {
		if err := os.RemoveAll(filepath.Join(legacyGenerationsDir, generation)); err != nil {
			for _, held := range candidateLeases { _ = releaseChunkArchiveLock(held) }
			return removed, err
		}
		if err := releaseChunkArchiveLock(lease); err != nil { return removed, err }
		if err := os.Remove(filepath.Join(baseDir, "archive-leases", "v2i-"+generation+".lock")); err != nil && !os.IsNotExist(err) {
			return removed, err
		}
		removed = append(removed, "generation:"+generation)
	}
	if err := os.Remove(filepath.Join(baseDir, archiveIndexV2IHeadName)); err != nil && !os.IsNotExist(err) {
		return removed, err
	} else if err == nil {
		removed = append(removed, "head:"+archiveIndexV2IHeadName)
	}
	if len(removed) > 0 {
		if err := syncDirectory(legacyGenerationsDir); err != nil && !os.IsNotExist(err) { return removed, err }
		if err := syncDirectory(baseDir); err != nil { return removed, err }
	}
	pagesDir := filepath.Join(baseDir, archiveIndexV2IPageDirectory)
	if pageEntries, readErr := os.ReadDir(pagesDir); readErr == nil {
		for _, entry := range pageEntries {
			name := entry.Name()
			if strings.HasPrefix(name, ".stage-page-") {
				if entry.IsDir() { return removed, ErrArchiveIndexV2IPageStore }
				if err := os.Remove(filepath.Join(pagesDir, name)); err != nil { return removed, err }
				removed = append(removed, "page:"+name)
				continue
			}
			if !strings.HasSuffix(name, ".page") { continue }
			raw, decodeErr := hex.DecodeString(strings.TrimSuffix(name, ".page"))
			if decodeErr != nil || len(raw) != 32 { continue }
			var id ArchiveIndexV2IPageID
			copy(id[:], raw)
			if livePages[id] { continue }
			info, err := os.Lstat(filepath.Join(pagesDir, name))
			if err != nil { return removed, err }
			if !info.Mode().IsRegular() { return removed, ErrArchiveIndexV2IPageStore }
			if err := os.Remove(filepath.Join(pagesDir, name)); err != nil { return removed, err }
			removed = append(removed, "page:"+name)
		}
		if len(removed) > 0 { if err := syncDirectory(pagesDir); err != nil { return removed, err } }
	} else if !os.IsNotExist(readErr) { return removed, readErr
	} else if len(livePages) > 0 { return removed, ErrArchiveIndexV2IPageStore }
	dictionariesDir := filepath.Join(baseDir, archiveIndexV2IDictionaryDirectory)
	if dictionaryEntries, readErr := os.ReadDir(dictionariesDir); readErr == nil {
		for _, entry := range dictionaryEntries {
			name := entry.Name()
			if strings.HasPrefix(name, ".stage-object-") {
				if entry.IsDir() { return removed, ErrArchiveIndexV2IGeneration }
				if err := os.Remove(filepath.Join(dictionariesDir, name)); err != nil { return removed, err }
				removed = append(removed, "dictionary:"+name)
				continue
			}
			if !strings.HasSuffix(name, ".dict") { continue }
			raw, decodeErr := hex.DecodeString(strings.TrimSuffix(name, ".dict"))
			if decodeErr != nil || len(raw) != 32 { continue }
			var hash [32]byte
			copy(hash[:], raw)
			if liveDictionaries[hash] { continue }
			info, err := os.Lstat(filepath.Join(dictionariesDir, name))
			if err != nil { return removed, err }
			if !info.Mode().IsRegular() { return removed, ErrArchiveIndexV2IGeneration }
			if err := os.Remove(filepath.Join(dictionariesDir, name)); err != nil { return removed, err }
			removed = append(removed, "dictionary:"+name)
		}
		if len(removed) > 0 { if err := syncDirectory(dictionariesDir); err != nil { return removed, err } }
	} else if !os.IsNotExist(readErr) { return removed, readErr
	} else if len(liveDictionaries) > 0 { return removed, ErrArchiveIndexV2IGeneration }
	if len(removed) > 0 { if err := syncDirectory(baseDir); err != nil { return removed, err } }
	return removed, nil
}
