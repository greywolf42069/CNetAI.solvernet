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
	tree, err := loadArchiveIndexV2ITreeFromDisk(baseDir, manifest)
	if err != nil {
		return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
	}
	if err := ValidateArchiveIndexV2ITree(tree, uint32(len(dictionary.PackIDs))); err != nil {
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
	for _, encoded := range tree.Pages {
		page, _, err := DecodeArchiveIndexV2IPage(encoded)
		if err != nil {
			return zeroManifest, zeroDictionary, zeroTree, zeroArchive, err
		}
		if page.Level != 0 {
			continue
		}
		for _, leaf := range page.Leaves {
			if uint64(leaf.PackIndex) >= uint64(len(dictionary.PackIDs)) {
				return zeroManifest, zeroDictionary, zeroTree, zeroArchive, ErrArchiveIndexV2I
			}
			location, ok := archive.Locations[leaf.ID]
			want := ArchivePackLocation{
				PackID: dictionary.PackIDs[leaf.PackIndex],
				Offset: leaf.Offset,
				StoredLength: leaf.StoredLength,
				PlainLength: leaf.PlainLength,
			}
			if !ok || location != want {
				return zeroManifest, zeroDictionary, zeroTree, zeroArchive, ErrArchiveIndexV2IGeneration
			}
		}
	}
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
	head, err := readArchiveIndexV2IHead(baseDir)
	if err != nil {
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
		for id := range tree.Pages {
			livePages[id] = true
		}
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
