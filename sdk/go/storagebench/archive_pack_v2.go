package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"encoding/hex"
	"io"
	"sort"
)

var (
	ErrArchivePackV2 = errors.New("invalid shared archive pack v2 data")
	ErrArchivePackV2Collision = errors.New("shared archive pack v2 content ID collision")
)

const (
	archivePackV2LocationSize = 80
	archivePackV2HeaderSize = 16
)

type ArchivePackID [32]byte

// ArchivePackLocation identifies one immutable chunk within a content-addressed pack.
type ArchivePackV2LocationEntry struct {
	ID ChunkID
	Location ArchivePackLocation
}

type ArchivePackLocation struct {
	PackID ArchivePackID
	Offset uint64
	StoredLength uint32
	PlainLength uint32
}

// ArchivePackCandidate is a previously verified chunk and its source location.
// Data is retained here so predecessor reuse can be byte-verified before reference.
type ArchivePackCandidate struct {
	Location ArchivePackLocation
	Data []byte
}

// ArchivePackV2 is one newly materialized immutable pack and the complete
// chunk-to-pack location map for a generation. Reused locations point to
// predecessor packs; NewPack contains only chunks absent from that predecessor.
type ArchivePackV2 struct {
	ID ArchivePackID
	NewPack []byte
	Locations map[ChunkID]ArchivePackLocation
	NewChunkCount uint64
	ReusedChunkCount uint64
}

// BuildArchivePackV2 reuses byte-verified predecessor chunks and packs only
// newly introduced unique chunks in canonical ChunkID order. It does not
// perform filesystem I/O or publish any generation.
func BuildArchivePackV2(chunks []Chunk, predecessor map[ChunkID]ArchivePackCandidate) (ArchivePackV2, error) {
	unique, _, err := DeduplicateChunks(chunks)
	if err != nil { return ArchivePackV2{}, err }
	ids := make([]ChunkID, 0, len(unique))
	for id := range unique { ids = append(ids, id) }
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	result := ArchivePackV2{Locations: make(map[ChunkID]ArchivePackLocation, len(ids))}
	newIDs := make([]ChunkID, 0, len(ids))
	for _, id := range ids {
		data := unique[id]
		if len(data) == 0 { return ArchivePackV2{}, ErrArchivePackV2 }
		if candidate, ok := predecessor[id]; ok {
			if chunkID(candidate.Data) != id || !bytes.Equal(candidate.Data, data) ||
				uint64(len(data)) > math.MaxUint32 || candidate.Location.StoredLength != uint32(len(data)) || candidate.Location.PlainLength != uint32(len(data)) || uint64(candidate.Location.StoredLength) > math.MaxUint64-candidate.Location.Offset {
				return ArchivePackV2{}, ErrArchivePackV2Collision
			}
			if candidate.Location.PackID == (ArchivePackID{}) { return ArchivePackV2{}, ErrArchivePackV2 }
			result.Locations[id] = candidate.Location
			result.ReusedChunkCount++
			continue
		}
		newIDs = append(newIDs, id)
	}
	if len(newIDs) == 0 { return result, nil }
	var total uint64
	for _, id := range newIDs {
		n := uint64(len(unique[id]))
		if n > math.MaxUint32 || n > math.MaxUint64-total { return ArchivePackV2{}, ErrArchivePackV2 }
		total += n
	}
	if total > uint64(int(^uint(0)>>1)) { return ArchivePackV2{}, ErrArchivePackV2 }
	pack := make([]byte, 0, int(total))
	for _, id := range newIDs {
		data := unique[id]
		offset := uint64(len(pack))
		pack = append(pack, data...)
		result.Locations[id] = ArchivePackLocation{StoredLength:uint32(len(data)), PlainLength:uint32(len(data)), Offset:offset}
	}
	result.ID = archivePackV2Digest(newIDs, unique)
	for _, id := range newIDs {
		location := result.Locations[id]
		location.PackID = result.ID
		result.Locations[id] = location
	}
	result.NewPack = pack
	result.NewChunkCount = uint64(len(newIDs))
	return result, nil
}

// EncodeArchivePackV2Locations serializes the complete location map in sorted
// ChunkID order. The encoding is canonical and rejects invalid lengths/offsets.
func EncodeArchivePackV2Locations(locations map[ChunkID]ArchivePackLocation) ([]byte, error) {
	if uint64(len(locations)) > (uint64(int(^uint(0)>>1))-archivePackV2HeaderSize-32)/archivePackV2LocationSize || uint64(len(locations)) > math.MaxUint32 {
		return nil, ErrArchivePackV2
	}
	ids := make([]ChunkID, 0, len(locations))
	for id := range locations { ids = append(ids, id) }
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	out := make([]byte, archivePackV2HeaderSize+len(ids)*archivePackV2LocationSize+32)
	copy(out[:4], []byte("SLPR"))
	out[4] = 2
	binary.BigEndian.PutUint32(out[8:12], uint32(len(ids)))
	for i, id := range ids {
		location := locations[id]
		if location.PackID == (ArchivePackID{}) || location.StoredLength == 0 || location.StoredLength != location.PlainLength ||
			uint64(location.StoredLength) > math.MaxUint64-location.Offset { return nil, ErrArchivePackV2 }
		base := archivePackV2HeaderSize+i*archivePackV2LocationSize
		copy(out[base:base+32], id[:])
		copy(out[base+32:base+64], location.PackID[:])
		binary.BigEndian.PutUint64(out[base+64:base+72], location.Offset)
		binary.BigEndian.PutUint32(out[base+72:base+76], location.StoredLength)
		binary.BigEndian.PutUint32(out[base+76:base+80], location.PlainLength)
	}
	sum := sha256.Sum256(append([]byte("SOLVERNET/ARCHIVE-PACK-REFS/V2\x00"), out[:len(out)-32]...))
	copy(out[len(out)-32:], sum[:])
	return out, nil
}

// DecodeArchivePackV2Locations validates framing, checksum, canonical ID order,
// nonzero pack references, and offset arithmetic before exposing locations.
func DecodeArchivePackV2LocationEntries(data []byte, maxLocations uint32) ([]ArchivePackV2LocationEntry, error) {
	if len(data) < archivePackV2HeaderSize+32 || !bytes.Equal(data[:4], []byte("SLPR")) || data[4] != 2 ||
		data[5] != 0 || data[6] != 0 || data[7] != 0 {
		return nil, ErrArchivePackV2
	}
	count := binary.BigEndian.Uint32(data[8:12])
	if binary.BigEndian.Uint32(data[12:16]) != 0 || count > maxLocations {
		return nil, ErrArchivePackV2
	}
	want := uint64(archivePackV2HeaderSize) + uint64(count)*archivePackV2LocationSize + 32
	if want != uint64(len(data)) {
		return nil, ErrArchivePackV2
	}
	checksumAt := len(data) - 32
	hash := sha256.New()
	_, _ = hash.Write([]byte("SOLVERNET/ARCHIVE-PACK-REFS/V2\x00"))
	_, _ = hash.Write(data[:checksumAt])
	sum := hash.Sum(nil)
	if !bytes.Equal(data[checksumAt:], sum) {
		return nil, ErrArchivePackV2
	}
	entries := make([]ArchivePackV2LocationEntry, count)
	var previous ChunkID
	for i := uint32(0); i < count; i++ {
		base := archivePackV2HeaderSize + int(i)*archivePackV2LocationSize
		entry := ArchivePackV2LocationEntry{}
		copy(entry.ID[:], data[base:base+32])
		copy(entry.Location.PackID[:], data[base+32:base+64])
		entry.Location.Offset = binary.BigEndian.Uint64(data[base+64:base+72])
		entry.Location.StoredLength = binary.BigEndian.Uint32(data[base+72:base+76])
		entry.Location.PlainLength = binary.BigEndian.Uint32(data[base+76:base+80])
		if entry.Location.PackID == (ArchivePackID{}) || entry.Location.StoredLength == 0 ||
			entry.Location.StoredLength != entry.Location.PlainLength ||
			uint64(entry.Location.StoredLength) > math.MaxUint64-entry.Location.Offset ||
			(i > 0 && bytes.Compare(previous[:], entry.ID[:]) >= 0) {
			return nil, ErrArchivePackV2
		}
		entries[i] = entry
		previous = entry.ID
	}
	return entries, nil
}

// DecodeArchivePackV2Locations materializes the canonical sorted reference
// encoding into a map for generation-building and mutation paths.
func DecodeArchivePackV2Locations(data []byte, maxLocations uint32) (map[ChunkID]ArchivePackLocation, error) {
	entries, err := DecodeArchivePackV2LocationEntries(data, maxLocations)
	if err != nil {
		return nil, err
	}
	locations := make(map[ChunkID]ArchivePackLocation, len(entries))
	for _, entry := range entries {
		locations[entry.ID] = entry.Location
	}
	return locations, nil
}

func archivePackV2Digest(ids []ChunkID, chunks map[ChunkID][]byte) ArchivePackID {
	h := sha256.New()
	_, _ = h.Write([]byte("SOLVERNET/ARCHIVE-PACK/V2\x00"))
	var word [8]byte
	for _, id := range ids {
		data := chunks[id]
		_, _ = h.Write(id[:])
		binary.BigEndian.PutUint64(word[:], uint64(len(data)))
		_, _ = h.Write(word[:])
		_, _ = h.Write(data)
	}
	var result ArchivePackID
	copy(result[:], h.Sum(nil))
	return result
}
// VerifyArchivePackV2 validates one immutable pack against the generation's
// complete location table. Its referenced records must cover the pack
// contiguously in canonical ChunkID order, each chunk ID must match its bytes,
// and the domain-separated pack digest must equal packID.
func VerifyArchivePackV2(packID ArchivePackID, pack []byte, locations map[ChunkID]ArchivePackLocation) error {
	ids := make([]ChunkID, 0)
	for id, location := range locations { if location.PackID == packID { ids = append(ids, id) } }
	if len(ids) == 0 || packID == (ArchivePackID{}) { return ErrArchivePackV2 }
	sort.Slice(ids, func(i, j int) bool { return bytes.Compare(ids[i][:], ids[j][:]) < 0 })
	chunks := make(map[ChunkID][]byte, len(ids))
	var expectedOffset uint64
	for _, id := range ids {
		location := locations[id]
		if location.Offset != expectedOffset || location.StoredLength == 0 || location.StoredLength != location.PlainLength ||
			uint64(location.StoredLength) > uint64(len(pack))-expectedOffset { return ErrArchivePackV2 }
		end := expectedOffset+uint64(location.StoredLength)
		data := pack[int(expectedOffset):int(end)]
		if chunkID(data) != id { return ErrArchivePackV2 }
		chunks[id] = data
		expectedOffset = end
	}
	if expectedOffset != uint64(len(pack)) || archivePackV2Digest(ids, chunks) != packID { return ErrArchivePackV2 }
	return nil
}
// WriteArchivePackV2File durably publishes one immutable content-addressed pack
// under <baseDir>/packs. It serializes with the archive publication lock, verifies
// the pack against the complete location table before writing, syncs the staged
// file, renames it to its content-derived name, and syncs the packs directory.
// An empty pack ID is a no-op for generations that reuse every chunk.
func WriteArchivePackV2File(baseDir string, packID ArchivePackID, pack []byte, locations map[ChunkID]ArchivePackLocation) (string, error) {
	if packID == (ArchivePackID{}) {
		if len(pack) != 0 {
			return "", ErrArchivePackV2
		}
		return "", nil
	}
	packLocations := archivePackV2LocationsForPack(packID, locations)
	if err := VerifyArchivePackV2(packID, pack, packLocations); err != nil {
		return "", err
	}
	if _, err := EncodeArchivePackV2Locations(packLocations); err != nil {
		return "", err
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return "", err
	}
	unlock, err := acquireChunkArchiveLock(baseDir)
	if err != nil {
		return "", err
	}
	defer unlock()
	return writeArchivePackV2FileLocked(baseDir, packID, pack, packLocations)
}

// writeArchivePackV2FileLocked is the no-recursive-lock variant used by V2
// generation publication while it holds the archive publication lock across
// pack staging, generation staging, and HEAD replacement.
func writeArchivePackV2FileLocked(baseDir string, packID ArchivePackID, pack []byte, packLocations map[ChunkID]ArchivePackLocation) (string, error) {
	if packID == (ArchivePackID{}) {
		if len(pack) != 0 {
			return "", ErrArchivePackV2
		}
		return "", nil
	}
	if err := VerifyArchivePackV2(packID, pack, packLocations); err != nil {
		return "", err
	}
	references, err := EncodeArchivePackV2Locations(packLocations)
	if err != nil {
		return "", err
	}
	packsDir := filepath.Join(baseDir, "packs")
	if err := os.MkdirAll(packsDir, 0o700); err != nil {
		return "", err
	}
	info, err := os.Lstat(packsDir)
	if err != nil || !info.IsDir() {
		return "", ErrArchivePackV2
	}
	if err := syncDirectory(baseDir); err != nil {
		return "", err
	}
	name := hex.EncodeToString(packID[:]) + ".dat"
	final := filepath.Join(packsDir, name)
	if existingInfo, statErr := os.Lstat(final); statErr == nil {
		if !existingInfo.Mode().IsRegular() {
			return "", ErrArchivePackV2
		}
		existingFile, openErr := openChunkArchiveRegularFile(final)
		if openErr != nil {
			return "", openErr
		}
		existing, readErr := io.ReadAll(existingFile)
		closeErr := existingFile.Close()
		if readErr != nil {
			return "", readErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if !bytes.Equal(existing, pack) || VerifyArchivePackV2(packID, existing, packLocations) != nil {
			return "", ErrArchivePackV2
		}
		if err := writeArchiveV2ImmutableFile(final+".refs", references); err != nil {
			return "", err
		}
		if err := syncDirectory(packsDir); err != nil {
			return "", err
		}
		return final, nil
	} else if !os.IsNotExist(statErr) {
		return "", statErr
	}
	stage, err := os.CreateTemp(packsDir, ".stage-pack-")
	if err != nil {
		return "", err
	}
	stageName := stage.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(stageName)
		}
	}()
	n, writeErr := stage.Write(pack)
	if writeErr != nil {
		_ = stage.Close()
		return "", writeErr
	}
	if n != len(pack) {
		_ = stage.Close()
		return "", io.ErrShortWrite
	}
	if err := stage.Sync(); err != nil {
		_ = stage.Close()
		return "", err
	}
	if err := stage.Close(); err != nil {
		return "", err
	}
	if err := os.Link(stageName, final); err != nil {
		if !os.IsExist(err) {
			return "", err
		}
		existingFile, openErr := openChunkArchiveRegularFile(final)
		if openErr != nil {
			return "", openErr
		}
		existing, readErr := io.ReadAll(existingFile)
		closeErr := existingFile.Close()
		if readErr != nil {
			return "", readErr
		}
		if closeErr != nil {
			return "", closeErr
		}
		if !bytes.Equal(existing, pack) || VerifyArchivePackV2(packID, existing, packLocations) != nil {
			return "", ErrArchivePackV2Collision
		}
	}
	if err := os.Remove(stageName); err != nil {
		return "", err
	}
	published = true
	if err := writeArchiveV2ImmutableFile(final+".refs", references); err != nil {
		return "", err
	}
	if err := syncDirectory(packsDir); err != nil {
		return "", err
	}
	return final, nil
}

// ReadArchivePackV2File opens and verifies an immutable pack. The caller must
// already hold the generation lease that keeps this pack reachable during the read.
func ReadArchivePackV2File(baseDir string, packID ArchivePackID, locations map[ChunkID]ArchivePackLocation) ([]byte, error) {
	if packID == (ArchivePackID{}) { return nil, ErrArchivePackV2 }
	packsDir := filepath.Join(baseDir, "packs")
	if err := validateArchiveV2Directory(packsDir); err != nil { return nil, err }
	path := filepath.Join(packsDir, hex.EncodeToString(packID[:])+".dat")
	file, err := openChunkArchiveRegularFile(path)
	if err != nil { return nil, err }
	pack, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil { return nil, readErr }
	if closeErr != nil { return nil, closeErr }
	referenceBytes, err := readArchiveV2RegularFile(path+".refs")
	if err != nil { return nil, err }
	packLocations, err := DecodeArchivePackV2Locations(referenceBytes, uint32(len(referenceBytes)/archivePackV2LocationSize))
	if err != nil { return nil, err }
	if err := VerifyArchivePackV2(packID, pack, packLocations); err != nil { return nil, err }
	for id, location := range locations {
		if location.PackID != packID { continue }
		if packLocations[id] != location { return nil, ErrArchivePackV2 }
	}
	return pack, nil
}
func validateArchiveV2Directory(path string) error {
	info, err := os.Lstat(path)
	if err != nil { return err }
	if !info.IsDir() { return ErrArchivePackV2 }
	return nil
}


// archivePackV2LocationsForPack extracts the complete pack-local inventory
// from a generation's location table. A later generation may reference only a
// subset; the pack sidecar preserves the immutable full inventory.
func archivePackV2LocationsForPack(packID ArchivePackID, locations map[ChunkID]ArchivePackLocation) map[ChunkID]ArchivePackLocation {
	out := make(map[ChunkID]ArchivePackLocation)
	for id, location := range locations {
		if location.PackID == packID { out[id] = location }
	}
	return out
}

func writeArchiveV2ImmutableFile(path string, data []byte) error {
	if existing, err := readArchiveV2RegularFile(path); err == nil {
		if !bytes.Equal(existing, data) { return ErrArchivePackV2 }
		return nil
	} else if !os.IsNotExist(err) { return err }
	dir := filepath.Dir(path)
	stage, err := os.CreateTemp(dir, ".stage-meta-")
	if err != nil { return err }
	stageName := stage.Name()
	published := false
	defer func() { if !published { _ = os.Remove(stageName) } }()
	n, err := stage.Write(data)
	if err != nil { _ = stage.Close(); return err }
	if n != len(data) { _ = stage.Close(); return io.ErrShortWrite }
	if err := stage.Sync(); err != nil { _ = stage.Close(); return err }
	if err := stage.Close(); err != nil { return err }
	if err := os.Rename(stageName, path); err != nil { return err }
	published = true
	return nil
}
