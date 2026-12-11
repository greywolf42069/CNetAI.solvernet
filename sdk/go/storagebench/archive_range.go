package storagebench

import (
	"errors"
	"fmt"
)

// ArchiveRangeRead includes logical output, payload I/O, and index-page I/O.
type ArchiveRangeRead struct {
	Data []byte
	ChunksFetched uint64
	BytesFetched uint64
	IndexStats IndexLookupStats
}

// ReadFixedArchiveRange performs an end-to-end fixed-chunk logical range read
// from the immutable on-disk archive.
func ReadFixedArchiveRange(index ChunkIndex, archivePath string, m Manifest, offset, length uint64) (ArchiveRangeRead, error) {
	if m.ChunkSize == 0 || uint64(m.ChunkSize) > uint64(int(^uint(0)>>1)) { return ArchiveRangeRead{}, ErrInvalidChunkSize }
	if err := validateRange(m.TotalLength, offset, length); err != nil { return ArchiveRangeRead{}, err }
	expected := uint64(0)
	if m.TotalLength > 0 { expected = (m.TotalLength-1)/uint64(m.ChunkSize)+1 }
	if expected != uint64(len(m.Chunks)) { return ArchiveRangeRead{}, ErrManifestLength }
	ids := []ChunkID(nil)
	if length > 0 {
		first, last := offset/uint64(m.ChunkSize), (offset+length-1)/uint64(m.ChunkSize)
		ids = m.Chunks[int(first):int(last+1)]
	}
	return readArchiveLogicalRange(index, archivePath, ids, func(chunks map[ChunkID][]byte) (RangeRead, error) {
		return ReadFixedRange(m, chunks, offset, length)
	})
}

// ReadCDCArchiveRange performs an end-to-end CDC logical range read from disk.
func ReadCDCArchiveRange(index ChunkIndex, archivePath string, m CDCManifest, offset, length uint64) (ArchiveRangeRead, error) {
	if m.Algorithm != CDCAlgorithmGearWindowV1 || validateCDCConfig(m.Config) != nil { return ArchiveRangeRead{}, ErrInvalidCDCConfig }
	if err := validateRange(m.TotalLength, offset, length); err != nil { return ArchiveRangeRead{}, err }
	if len(m.ChunkLengths) != len(m.Chunks) { return ArchiveRangeRead{}, ErrManifestLength }
	var total uint64
	for i, n := range m.ChunkLengths {
		if n == 0 || n > m.Config.MaxChunkSize || (i < len(m.Chunks)-1 && n < m.Config.MinChunkSize) || uint64(n) > m.TotalLength-total { return ArchiveRangeRead{}, ErrManifestLength }
		total += uint64(n)
	}
	if total != m.TotalLength { return ArchiveRangeRead{}, ErrManifestLength }
	ids := make([]ChunkID, 0)
	if length > 0 {
		end, start := offset+length, uint64(0)
		for i, id := range m.Chunks {
			chunkEnd := start+uint64(m.ChunkLengths[i])
			if chunkEnd > offset && start < end { ids = append(ids,id) }
			start = chunkEnd
		}
	}
	return readArchiveLogicalRange(index, archivePath, ids, func(chunks map[ChunkID][]byte) (RangeRead, error) {
		return ReadCDCRange(m, chunks, offset, length)
	})
}

// ReadSchemaArchiveRange performs an end-to-end schema-segment logical range read.
func ReadSchemaArchiveRange(index ChunkIndex, archivePath string, m SchemaManifest, offset, length uint64) (ArchiveRangeRead, error) {
	if err := validateRange(m.TotalLength, offset, length); err != nil { return ArchiveRangeRead{}, err }
	var total uint64
	ids := make([]ChunkID, 0)
	for _, segment := range m.Segments {
		if len(segment.ChunkLengths) != len(segment.Chunks) || segment.Length > m.TotalLength-total { return ArchiveRangeRead{}, ErrManifestLength }
		var segmentTotal uint64
		for _, n := range segment.ChunkLengths {
			if n == 0 || uint64(n) > segment.Length-segmentTotal { return ArchiveRangeRead{}, ErrManifestLength }
			segmentTotal += uint64(n)
		}
		if segmentTotal != segment.Length { return ArchiveRangeRead{}, ErrManifestLength }
		if length > 0 {
			var chunkStart = total
			for i, id := range segment.Chunks {
				chunkEnd := chunkStart+uint64(segment.ChunkLengths[i])
				if chunkEnd > offset && chunkStart < offset+length { ids = append(ids,id) }
				chunkStart = chunkEnd
			}
		}
		total += segment.Length
	}
	if total != m.TotalLength { return ArchiveRangeRead{}, ErrManifestLength }
	return readArchiveLogicalRange(index, archivePath, ids, func(chunks map[ChunkID][]byte) (RangeRead, error) {
		return ReadSchemaRange(m, chunks, offset, length)
	})
}

// ReadFixedArchiveSnapshotRange reads a fixed-chunk logical range through an
// already leased immutable archive generation. The snapshot owns both the
// generation lease and the pinned payload descriptor; callers must Close it.
func ReadFixedArchiveSnapshotRange(snapshot *ChunkArchiveSnapshot, m Manifest, offset, length uint64) (ArchiveRangeRead, error) {
	if m.ChunkSize == 0 || uint64(m.ChunkSize) > uint64(int(^uint(0)>>1)) { return ArchiveRangeRead{}, ErrInvalidChunkSize }
	if err := validateRange(m.TotalLength, offset, length); err != nil { return ArchiveRangeRead{}, err }
	expected := uint64(0)
	if m.TotalLength > 0 { expected = (m.TotalLength-1)/uint64(m.ChunkSize)+1 }
	if expected != uint64(len(m.Chunks)) { return ArchiveRangeRead{}, ErrManifestLength }
	ids := []ChunkID(nil)
	if length > 0 {
		first, last := offset/uint64(m.ChunkSize), (offset+length-1)/uint64(m.ChunkSize)
		ids = m.Chunks[int(first):int(last+1)]
	}
	return readLeasedArchiveLogicalRange(snapshot, ids, func(chunks map[ChunkID][]byte) (RangeRead, error) {
		return ReadFixedRange(m, chunks, offset, length)
	})
}

// ReadCDCArchiveSnapshotRange reads a CDC logical range through a leased
// immutable archive generation.
func ReadCDCArchiveSnapshotRange(snapshot *ChunkArchiveSnapshot, m CDCManifest, offset, length uint64) (ArchiveRangeRead, error) {
	if m.Algorithm != CDCAlgorithmGearWindowV1 || validateCDCConfig(m.Config) != nil { return ArchiveRangeRead{}, ErrInvalidCDCConfig }
	if err := validateRange(m.TotalLength, offset, length); err != nil { return ArchiveRangeRead{}, err }
	if len(m.ChunkLengths) != len(m.Chunks) { return ArchiveRangeRead{}, ErrManifestLength }
	var total uint64
	for i, n := range m.ChunkLengths {
		if n == 0 || n > m.Config.MaxChunkSize || (i < len(m.Chunks)-1 && n < m.Config.MinChunkSize) || uint64(n) > m.TotalLength-total { return ArchiveRangeRead{}, ErrManifestLength }
		total += uint64(n)
	}
	if total != m.TotalLength { return ArchiveRangeRead{}, ErrManifestLength }
	ids := make([]ChunkID, 0)
	if length > 0 {
		end, start := offset+length, uint64(0)
		for i, id := range m.Chunks {
			chunkEnd := start+uint64(m.ChunkLengths[i])
			if chunkEnd > offset && start < end { ids = append(ids,id) }
			start = chunkEnd
		}
	}
	return readLeasedArchiveLogicalRange(snapshot, ids, func(chunks map[ChunkID][]byte) (RangeRead, error) {
		return ReadCDCRange(m, chunks, offset, length)
	})
}

// ReadSchemaArchiveSnapshotRange reads a schema-segment logical range through
// a leased immutable archive generation.
func ReadSchemaArchiveSnapshotRange(snapshot *ChunkArchiveSnapshot, m SchemaManifest, offset, length uint64) (ArchiveRangeRead, error) {
	if err := validateRange(m.TotalLength, offset, length); err != nil { return ArchiveRangeRead{}, err }
	var total uint64
	ids := make([]ChunkID, 0)
	for _, segment := range m.Segments {
		if len(segment.ChunkLengths) != len(segment.Chunks) || segment.Length > m.TotalLength-total { return ArchiveRangeRead{}, ErrManifestLength }
		var segmentTotal uint64
		for _, n := range segment.ChunkLengths {
			if n == 0 || uint64(n) > segment.Length-segmentTotal { return ArchiveRangeRead{}, ErrManifestLength }
			segmentTotal += uint64(n)
		}
		if segmentTotal != segment.Length { return ArchiveRangeRead{}, ErrManifestLength }
		if length > 0 {
			chunkStart := total
			for i, id := range segment.Chunks {
				chunkEnd := chunkStart+uint64(segment.ChunkLengths[i])
				if chunkEnd > offset && chunkStart < offset+length { ids = append(ids,id) }
				chunkStart = chunkEnd
			}
		}
		total += segment.Length
	}
	if total != m.TotalLength { return ArchiveRangeRead{}, ErrManifestLength }
	return readLeasedArchiveLogicalRange(snapshot, ids, func(chunks map[ChunkID][]byte) (RangeRead, error) {
		return ReadSchemaRange(m, chunks, offset, length)
	})
}

func readLeasedArchiveLogicalRange(snapshot *ChunkArchiveSnapshot, ids []ChunkID, read func(map[ChunkID][]byte) (RangeRead, error)) (ArchiveRangeRead, error) {
	if snapshot == nil { return ArchiveRangeRead{}, errors.New("chunk archive snapshot is closed") }
	chunks, indexStats, bytesRead, err := snapshot.ReadChunks(ids)
	if err != nil { return ArchiveRangeRead{}, fmt.Errorf("leased archive chunk lookup: %w", err) }
	result, err := read(chunks)
	if err != nil { return ArchiveRangeRead{}, err }
	return ArchiveRangeRead{
		Data: result.Data,
		ChunksFetched: result.ChunksFetched,
		BytesFetched: bytesRead,
		IndexStats: indexStats,
	}, nil
}

func readArchiveLogicalRange(index ChunkIndex, archivePath string, ids []ChunkID, read func(map[ChunkID][]byte) (RangeRead, error)) (ArchiveRangeRead, error) {
	chunks, indexStats, _, err := ReadChunkArchiveChunks(index, archivePath, ids)
	if err != nil { return ArchiveRangeRead{}, fmt.Errorf("archive chunk lookup: %w", err) }
	result, err := read(chunks)
	if err != nil { return ArchiveRangeRead{}, err }
	return ArchiveRangeRead{
		Data: result.Data,
		ChunksFetched: result.ChunksFetched,
		BytesFetched: result.BytesFetched,
		IndexStats: indexStats,
	}, nil
}
