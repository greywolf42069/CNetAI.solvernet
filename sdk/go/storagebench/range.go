package storagebench

import (
	"fmt"
)

// RangeRead reports the exact requested bytes and the physical chunk payload
// fetched to produce them. Manifest bytes and index lookup costs are measured
// separately by the benchmark; this struct intentionally reports chunk I/O only.
type RangeRead struct {
	Data          []byte
		ChunksFetched uint64
		BytesFetched  uint64
	BytesDecompressed uint64
}

// ReadFixedRange reconstructs [offset, offset+length) without loading unrelated
// chunks. Every fetched chunk is content-hash verified before bytes are exposed.
func ReadFixedRange(m Manifest, available map[ChunkID][]byte, offset, length uint64) (RangeRead, error) {
	if m.ChunkSize == 0 || uint64(m.ChunkSize) > uint64(int(^uint(0)>>1)) {
		return RangeRead{}, ErrInvalidChunkSize
	}
	if err := validateRange(m.TotalLength, offset, length); err != nil { return RangeRead{}, err }
	expected := uint64(0)
	if m.TotalLength > 0 { expected = (m.TotalLength-1)/uint64(m.ChunkSize)+1 }
	if expected != uint64(len(m.Chunks)) { return RangeRead{}, ErrManifestLength }
	out := make([]byte, 0, int(length))
	result := RangeRead{Data: out}
	if length == 0 { return result, nil }
	first := offset / uint64(m.ChunkSize)
	last := (offset+length-1) / uint64(m.ChunkSize)
	for index := first; index <= last; index++ {
		id := m.Chunks[int(index)]
		data, ok := available[id]
		if !ok { return RangeRead{}, fmt.Errorf("%w: %x", ErrChunkMissing, id) }
		want := uint64(m.ChunkSize)
		if index == expected-1 { want = m.TotalLength-index*uint64(m.ChunkSize) }
		if uint64(len(data)) != want { return RangeRead{}, ErrManifestLength }
		if chunkID(data) != id { return RangeRead{}, ErrChunkHashMismatch }
		chunkStart := index*uint64(m.ChunkSize)
		from := max64(offset, chunkStart)-chunkStart
		to := min64(offset+length, chunkStart+want)-chunkStart
		result.Data = append(result.Data, data[int(from):int(to)]...)
		result.ChunksFetched++
		result.BytesFetched += uint64(len(data))
	}
	if uint64(len(result.Data)) != length { return RangeRead{}, ErrManifestLength }
	return result, nil
}

// ReadCDCRange retrieves only content-defined chunks intersecting the requested
// byte range. The manifest's full length layout is checked before any lookup.
func ReadCDCRange(m CDCManifest, available map[ChunkID][]byte, offset, length uint64) (RangeRead, error) {
	if m.Algorithm != CDCAlgorithmGearWindowV1 || validateCDCConfig(m.Config) != nil {
		return RangeRead{}, ErrInvalidCDCConfig
	}
	if err := validateRange(m.TotalLength, offset, length); err != nil { return RangeRead{}, err }
	if len(m.ChunkLengths) != len(m.Chunks) { return RangeRead{}, ErrManifestLength }
	var total uint64
	for i, n := range m.ChunkLengths {
		if n == 0 || n > m.Config.MaxChunkSize || (i < len(m.Chunks)-1 && n < m.Config.MinChunkSize) || uint64(n) > m.TotalLength-total {
			return RangeRead{}, ErrManifestLength
		}
		total += uint64(n)
	}
	if total != m.TotalLength { return RangeRead{}, ErrManifestLength }
	result := RangeRead{Data: make([]byte, 0, int(length))}
	if length == 0 { return result, nil }
	end := offset+length
	var chunkStart uint64
	for i, id := range m.Chunks {
		chunkEnd := chunkStart+uint64(m.ChunkLengths[i])
		if chunkEnd > offset && chunkStart < end {
			data, ok := available[id]
			if !ok { return RangeRead{}, fmt.Errorf("%w: %x", ErrChunkMissing, id) }
			if uint64(len(data)) != uint64(m.ChunkLengths[i]) { return RangeRead{}, ErrManifestLength }
			if chunkID(data) != id { return RangeRead{}, ErrChunkHashMismatch }
			from := max64(offset, chunkStart)-chunkStart
			to := min64(end, chunkEnd)-chunkStart
			result.Data = append(result.Data, data[int(from):int(to)]...)
			result.ChunksFetched++
			result.BytesFetched += uint64(len(data))
		}
		chunkStart = chunkEnd
	}
	if uint64(len(result.Data)) != length { return RangeRead{}, ErrManifestLength }
	return result, nil
}

// ReadSchemaRange addresses the schema manifest's concatenated logical byte
// stream. It fetches only chunks intersecting the range, preserving segment order.
func ReadSchemaRange(m SchemaManifest, available map[ChunkID][]byte, offset, length uint64) (RangeRead, error) {
	if err := validateRange(m.TotalLength, offset, length); err != nil { return RangeRead{}, err }
	var total uint64
	for _, segment := range m.Segments {
		if len(segment.ChunkLengths) != len(segment.Chunks) || segment.Length > m.TotalLength-total {
			return RangeRead{}, ErrManifestLength
		}
		var segmentTotal uint64
		for i, n := range segment.ChunkLengths {
			if n == 0 || uint64(n) > segment.Length-segmentTotal { return RangeRead{}, ErrManifestLength }
			segmentTotal += uint64(n)
			_ = i
		}
		if segmentTotal != segment.Length { return RangeRead{}, ErrManifestLength }
		total += segment.Length
	}
	if total != m.TotalLength { return RangeRead{}, ErrManifestLength }
	result := RangeRead{Data: make([]byte, 0, int(length))}
	if length == 0 { return result, nil }
	end := offset+length
	var segmentStart uint64
	for _, segment := range m.Segments {
		var chunkStart = segmentStart
		for i, id := range segment.Chunks {
			chunkEnd := chunkStart+uint64(segment.ChunkLengths[i])
			if chunkEnd > offset && chunkStart < end {
				data, ok := available[id]
				if !ok { return RangeRead{}, fmt.Errorf("%w: %x", ErrChunkMissing, id) }
				if uint64(len(data)) != uint64(segment.ChunkLengths[i]) { return RangeRead{}, ErrManifestLength }
				if chunkID(data) != id { return RangeRead{}, ErrChunkHashMismatch }
				from := max64(offset, chunkStart)-chunkStart
				to := min64(end, chunkEnd)-chunkStart
				result.Data = append(result.Data, data[int(from):int(to)]...)
				result.ChunksFetched++
				result.BytesFetched += uint64(len(data))
			}
			chunkStart = chunkEnd
		}
		segmentStart += segment.Length
	}
	if uint64(len(result.Data)) != length { return RangeRead{}, ErrManifestLength }
	return result, nil
}

func validateRange(total, offset, length uint64) error {
	if total > uint64(int(^uint(0)>>1)) || offset > total || length > total-offset {
		return ErrReconstructionTooLarge
	}
	return nil
}

func max64(a, b uint64) uint64 { if a > b { return a }; return b }
func min64(a, b uint64) uint64 { if a < b { return a }; return b }
