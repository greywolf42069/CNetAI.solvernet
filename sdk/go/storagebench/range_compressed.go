package storagebench

import (
	"bytes"
	"compress/flate"
	"fmt"
	"io"
)

// CompressedChunkStore is an in-memory at-rest model using DEFLATE per unique
// chunk. It is an experiment, not a selected production codec or storage format.
type CompressedChunkStore map[ChunkID][]byte

// CompressChunkStore verifies and deduplicates chunks before compressing each
// unique payload independently.
func CompressChunkStore(chunks []Chunk) (CompressedChunkStore, error) {
	store := make(CompressedChunkStore, len(chunks))
	plain := make(map[ChunkID][]byte, len(chunks))
	for _, chunk := range chunks {
		if chunkID(chunk.Data) != chunk.ID { return nil, ErrChunkHashMismatch }
		if previous, ok := plain[chunk.ID]; ok {
			if !bytes.Equal(previous, chunk.Data) { return nil, ErrChunkIDCollision }
			continue
		}
		var out bytes.Buffer
		writer, err := flate.NewWriter(&out, flate.DefaultCompression)
		if err != nil { return nil, err }
		if _, err := writer.Write(chunk.Data); err != nil { _ = writer.Close(); return nil, err }
		if err := writer.Close(); err != nil { return nil, err }
		plain[chunk.ID] = chunk.Data
		store[chunk.ID] = append([]byte(nil), out.Bytes()...)
	}
	return store, nil
}

// ReadFixedRangeCompressed fetches and decompresses only fixed chunks intersecting
// the requested range. BytesFetched is compressed storage I/O; BytesDecompressed
// is the full uncompressed size of the selected chunks.
func ReadFixedRangeCompressed(m Manifest, store CompressedChunkStore, offset, length uint64) (RangeRead, error) {
	if m.ChunkSize == 0 || uint64(m.ChunkSize) > uint64(int(^uint(0)>>1)) { return RangeRead{}, ErrInvalidChunkSize }
	if err := validateRange(m.TotalLength, offset, length); err != nil { return RangeRead{}, err }
	expected := uint64(0)
	if m.TotalLength > 0 { expected = (m.TotalLength-1)/uint64(m.ChunkSize)+1 }
	if expected != uint64(len(m.Chunks)) { return RangeRead{}, ErrManifestLength }
	ids, lengths := make([]ChunkID, 0), make([]uint32, 0)
	if length > 0 {
		first, last := offset/uint64(m.ChunkSize), (offset+length-1)/uint64(m.ChunkSize)
		for i := first; i <= last; i++ {
			n := m.ChunkSize
			if i == expected-1 { n = uint32(m.TotalLength-i*uint64(m.ChunkSize)) }
			ids, lengths = append(ids, m.Chunks[int(i)]), append(lengths, n)
		}
	}
	return readCompressedSelection(ids, lengths, store, func(available map[ChunkID][]byte) (RangeRead, error) {
		return ReadFixedRange(m, available, offset, length)
	})
}

// ReadCDCRangeCompressed fetches and decompresses only content-defined chunks
// intersecting the requested range.
func ReadCDCRangeCompressed(m CDCManifest, store CompressedChunkStore, offset, length uint64) (RangeRead, error) {
	if m.Algorithm != CDCAlgorithmGearWindowV1 || validateCDCConfig(m.Config) != nil { return RangeRead{}, ErrInvalidCDCConfig }
	if err := validateRange(m.TotalLength, offset, length); err != nil { return RangeRead{}, err }
	if len(m.ChunkLengths) != len(m.Chunks) { return RangeRead{}, ErrManifestLength }
	var total uint64
	for i, n := range m.ChunkLengths {
		if n == 0 || n > m.Config.MaxChunkSize || (i < len(m.Chunks)-1 && n < m.Config.MinChunkSize) || uint64(n) > m.TotalLength-total { return RangeRead{}, ErrManifestLength }
		total += uint64(n)
	}
	if total != m.TotalLength { return RangeRead{}, ErrManifestLength }
	ids, lengths := make([]ChunkID, 0), make([]uint32, 0)
	if length > 0 {
		end, start := offset+length, uint64(0)
		for i, id := range m.Chunks {
			chunkEnd := start+uint64(m.ChunkLengths[i])
			if chunkEnd > offset && start < end { ids, lengths = append(ids, id), append(lengths, m.ChunkLengths[i]) }
			start = chunkEnd
		}
	}
	return readCompressedSelection(ids, lengths, store, func(available map[ChunkID][]byte) (RangeRead, error) {
		return ReadCDCRange(m, available, offset, length)
	})
}

// ReadSchemaRangeCompressed fetches and decompresses only chunks intersecting
// the requested range in the concatenated schema-segment stream.
func ReadSchemaRangeCompressed(m SchemaManifest, store CompressedChunkStore, offset, length uint64) (RangeRead, error) {
	if err := validateRange(m.TotalLength, offset, length); err != nil { return RangeRead{}, err }
	var total uint64
	for _, segment := range m.Segments {
		if len(segment.ChunkLengths) != len(segment.Chunks) || segment.Length > m.TotalLength-total { return RangeRead{}, ErrManifestLength }
		var segmentTotal uint64
		for _, n := range segment.ChunkLengths {
			if n == 0 || uint64(n) > segment.Length-segmentTotal { return RangeRead{}, ErrManifestLength }
			segmentTotal += uint64(n)
		}
		if segmentTotal != segment.Length { return RangeRead{}, ErrManifestLength }
		total += segment.Length
	}
	if total != m.TotalLength { return RangeRead{}, ErrManifestLength }
	ids, lengths := make([]ChunkID, 0), make([]uint32, 0)
	if length > 0 {
		end, segmentStart := offset+length, uint64(0)
		for _, segment := range m.Segments {
			chunkStart := segmentStart
			for i, id := range segment.Chunks {
				chunkEnd := chunkStart+uint64(segment.ChunkLengths[i])
				if chunkEnd > offset && chunkStart < end { ids, lengths = append(ids, id), append(lengths, segment.ChunkLengths[i]) }
				chunkStart = chunkEnd
			}
			segmentStart += segment.Length
		}
	}
	return readCompressedSelection(ids, lengths, store, func(available map[ChunkID][]byte) (RangeRead, error) {
		return ReadSchemaRange(m, available, offset, length)
	})
}

func readCompressedSelection(ids []ChunkID, lengths []uint32, store CompressedChunkStore, read func(map[ChunkID][]byte) (RangeRead, error)) (RangeRead, error) {
	if len(ids) != len(lengths) { return RangeRead{}, ErrManifestLength }
	available := make(map[ChunkID][]byte, len(ids))
	var compressedBytes, decompressedBytes uint64
	for i, id := range ids {
		if previous, ok := available[id]; ok {
			if uint64(len(previous)) != uint64(lengths[i]) { return RangeRead{}, ErrManifestLength }
			continue
		}
		payload, ok := store[id]
		if !ok { return RangeRead{}, fmt.Errorf("%w: %x", ErrChunkMissing, id) }
		reader := flate.NewReader(bytes.NewReader(payload))
		limited := io.LimitReader(reader, int64(lengths[i])+1)
		data, err := io.ReadAll(limited)
		closeErr := reader.Close()
		if err != nil { return RangeRead{}, err }
		if closeErr != nil { return RangeRead{}, closeErr }
		if uint64(len(data)) != uint64(lengths[i]) { return RangeRead{}, ErrManifestLength }
		available[id] = data
		compressedBytes += uint64(len(payload))
		decompressedBytes += uint64(len(data))
	}
	result, err := read(available)
	if err != nil { return RangeRead{}, err }
	result.BytesFetched = compressedBytes
	result.BytesDecompressed = decompressedBytes
	return result, nil
}
