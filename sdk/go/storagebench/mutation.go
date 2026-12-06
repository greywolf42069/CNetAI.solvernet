package storagebench

import (
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// SchemaSegment is one independently framed logical region supplied by a
// schema-aware encoder. Kind is a stable benchmark label, not a protocol type.
type SchemaSegment struct {
	Kind uint16
	Data []byte
}

type SchemaSegmentRef struct {
	Kind         uint16
	Length       uint64
	ChunkLengths []uint32
	Chunks       []ChunkID
}

type SchemaManifest struct {
	TotalLength uint64
	Segments    []SchemaSegmentRef
}

// MutationFixture is a deterministic before/after pair. Segment boundaries
// describe the same logical records/regions as the byte-stream representation.
type MutationFixture struct {
	Name           string
	Before         []byte
	After          []byte
	BeforeSegments []SchemaSegment
	AfterSegments  []SchemaSegment
}

// MutationCorpusVersion changes whenever fixture generation semantics change.
const MutationCorpusVersion = "solvernet-storage-mutation-corpus-v1"

// BuildMutationCorpus exercises four less-friendly update shapes. The corpus
// is synthetic and intentionally makes no claim about production chain shares.
func BuildMutationCorpus() []MutationFixture {
	return []MutationFixture{
		buildShiftedRegions(),
		buildPartialRecordUpdates(),
		buildRepeatedStateSubtrees(),
		buildObjectSizeDistribution(),
	}
}

// MutationCorpusDigest binds the version, fixture names, before/after bytes,
// and schema segment boundaries so benchmark results have reproducible inputs.
func MutationCorpusDigest(fixtures []MutationFixture) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte(MutationCorpusVersion))
	var word [8]byte
	for _, fixture := range fixtures {
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(fixture.Name))
		for _, object := range [][]byte{fixture.Before, fixture.After} {
			binary.BigEndian.PutUint64(word[:], uint64(len(object)))
			_, _ = h.Write(word[:])
			_, _ = h.Write(object)
		}
		for _, segments := range [][]SchemaSegment{fixture.BeforeSegments, fixture.AfterSegments} {
			binary.BigEndian.PutUint64(word[:], uint64(len(segments)))
			_, _ = h.Write(word[:])
			for _, segment := range segments {
				var kind [2]byte
				binary.BigEndian.PutUint16(kind[:], segment.Kind)
				_, _ = h.Write(kind[:])
				binary.BigEndian.PutUint64(word[:], uint64(len(segment.Data)))
				_, _ = h.Write(word[:])
			}
		}
	}
	var digest [32]byte
	copy(digest[:], h.Sum(nil))
	return digest
}

func buildShiftedRegions() MutationFixture {
	regions := make([][]byte, 4)
	for i := range regions {
		regions[i] = deterministicBytes(128<<10, uint32(0x5100+i))
	}
	beforeSegments := make([]SchemaSegment, 0, len(regions))
	before := make([]byte, 0, 512<<10)
	for i, region := range regions {
		before = append(before, region...)
		beforeSegments = append(beforeSegments, SchemaSegment{Kind: 0x100 + uint16(i), Data: append([]byte(nil), region...)})
	}
	inserted := deterministicBytes(173, 0x51ff)
	afterSegments := []SchemaSegment{
		{Kind: 0x100, Data: append([]byte(nil), regions[0]...)},
		{Kind: 0x1ff, Data: inserted},
	}
	afterSegments = append(afterSegments,
		SchemaSegment{Kind: 0x101, Data: append([]byte(nil), regions[1]...)},
		SchemaSegment{Kind: 0x102, Data: append([]byte(nil), regions[2]...)},
		SchemaSegment{Kind: 0x103, Data: append([]byte(nil), regions[3]...)},
	)
	after := flattenSegments(afterSegments)
	return MutationFixture{Name: "shifted-regions", Before: before, After: after, BeforeSegments: beforeSegments, AfterSegments: afterSegments}
}

func buildPartialRecordUpdates() MutationFixture {
	const count, recordSize, recordsPerPage = 4096, 96, 64
	beforeSegments := make([]SchemaSegment, 0, count/recordsPerPage)
	afterSegments := make([]SchemaSegment, 0, count/recordsPerPage)
	for page := 0; page < count/recordsPerPage; page++ {
		beforePage := make([]byte, 0, recordSize*recordsPerPage)
		afterPage := make([]byte, 0, recordSize*recordsPerPage)
		for slot := 0; slot < recordsPerPage; slot++ {
			i := page*recordsPerPage + slot
			record := make([]byte, recordSize)
			binary.BigEndian.PutUint64(record[0:8], uint64(i))
			binary.BigEndian.PutUint64(record[8:16], uint64(i/64))
			copy(record[16:48], []byte("solvernet-state-record-v1"))
			copy(record[48:80], deterministicBytes(32, uint32(i*17+3)))
			binary.BigEndian.PutUint64(record[80:88], uint64(i%13))
			binary.BigEndian.PutUint64(record[88:96], uint64(i%7))
			updated := append([]byte(nil), record...)
			if i%97 == 0 {
				updated[48+(i%32)] ^= byte(0x5a + i%31)
			}
			beforePage = append(beforePage, record...)
			afterPage = append(afterPage, updated...)
		}
		beforeSegments = append(beforeSegments, SchemaSegment{Kind: 0x201, Data: beforePage})
		afterSegments = append(afterSegments, SchemaSegment{Kind: 0x201, Data: afterPage})
	}
	return MutationFixture{Name: "partial-record-updates", Before: flattenSegments(beforeSegments), After: flattenSegments(afterSegments), BeforeSegments: beforeSegments, AfterSegments: afterSegments}
}

func buildRepeatedStateSubtrees() MutationFixture {
	const subtreeCount, subtreeSize = 128, 4096
	beforeSegments := make([]SchemaSegment, subtreeCount)
	afterSegments := make([]SchemaSegment, subtreeCount)
	for i := 0; i < subtreeCount; i++ {
		subtree := deterministicBytes(subtreeSize, uint32(0x7000+i))
		updated := append([]byte(nil), subtree...)
		// Mutate a small number of leaves in a small number of subtrees.
		if i == 7 || i == 61 || i == 109 || i == 122 {
			for leaf := 0; leaf < 4; leaf++ {
				offset := leaf*512 + 24
				updated[offset] ^= byte(0xa1 + leaf)
			}
		}
		beforeSegments[i] = SchemaSegment{Kind: 0x300, Data: subtree}
		afterSegments[i] = SchemaSegment{Kind: 0x300, Data: updated}
	}
	return MutationFixture{Name: "repeated-state-subtrees", Before: flattenSegments(beforeSegments), After: flattenSegments(afterSegments), BeforeSegments: beforeSegments, AfterSegments: afterSegments}
}

func buildObjectSizeDistribution() MutationFixture {
	sizes := []int{96, 160, 256, 512, 1024, 2048, 4096, 8192, 16384, 65536}
	beforeSegments := make([]SchemaSegment, 192)
	afterSegments := make([]SchemaSegment, 192)
	for i := range beforeSegments {
		size := sizes[(i*37+i/7)%len(sizes)]
		object := deterministicBytes(size, uint32(0x9000+i))
		updated := append([]byte(nil), object...)
		if i%10 == 0 {
			// A partial field update leaves most of each object untouched.
			updated[len(updated)/2] ^= byte(0x33 + i%71)
		}
		kind := uint16(0x400 + i%5)
		beforeSegments[i] = SchemaSegment{Kind: kind, Data: object}
		afterSegments[i] = SchemaSegment{Kind: kind, Data: updated}
	}
	return MutationFixture{Name: "object-size-distribution", Before: flattenSegments(beforeSegments), After: flattenSegments(afterSegments), BeforeSegments: beforeSegments, AfterSegments: afterSegments}
}

func deterministicBytes(size int, seed uint32) []byte {
	out := make([]byte, size)
	x := seed | 1
	for i := range out {
		x ^= x << 13
		x ^= x >> 17
		x ^= x << 5
		out[i] = byte(x)
	}
	return out
}

func flattenSegments(segments []SchemaSegment) []byte {
	var out []byte
	for _, segment := range segments {
		out = append(out, segment.Data...)
	}
	return out
}

// SchemaAwareChunkify preserves caller-provided logical boundaries and only
// chunks within each segment. It does not infer or validate application schemas.
func SchemaAwareChunkify(segments []SchemaSegment, chunkSize uint32) (SchemaManifest, []Chunk, error) {
	if chunkSize == 0 || uint64(chunkSize) > uint64(int(^uint(0)>>1)) {
		return SchemaManifest{}, nil, ErrInvalidChunkSize
	}
	m := SchemaManifest{Segments: make([]SchemaSegmentRef, 0, len(segments))}
	var chunks []Chunk
	for _, segment := range segments {
		ref := SchemaSegmentRef{Kind: segment.Kind, Length: uint64(len(segment.Data))}
		for start := 0; start < len(segment.Data); {
			end := start + int(chunkSize)
			if end < start || end > len(segment.Data) {
				end = len(segment.Data)
			}
			part := append([]byte(nil), segment.Data[start:end]...)
			id := chunkID(part)
			ref.ChunkLengths = append(ref.ChunkLengths, uint32(len(part)))
			ref.Chunks = append(ref.Chunks, id)
			chunks = append(chunks, Chunk{ID: id, Data: part})
			start = end
		}
		m.TotalLength += uint64(len(segment.Data))
		m.Segments = append(m.Segments, ref)
	}
	return m, chunks, nil
}

// ReconstructSchema verifies every segment's ordered chunk sequence and exact
// lengths before returning the original ordered logical segments.
func ReconstructSchema(m SchemaManifest, available map[ChunkID][]byte, maxBytes uint64) ([]SchemaSegment, error) {
	if m.TotalLength > maxBytes || m.TotalLength > uint64(int(^uint(0)>>1)) {
		return nil, ErrReconstructionTooLarge
	}
	out := make([]SchemaSegment, 0, len(m.Segments))
	var total uint64
	for _, segment := range m.Segments {
		if len(segment.ChunkLengths) != len(segment.Chunks) ||
			segment.Length > uint64(int(^uint(0)>>1)) || segment.Length > m.TotalLength-total {
			return nil, ErrManifestLength
		}
		var segmentTotal uint64
		data := make([]byte, 0, int(segment.Length))
		for i, id := range segment.Chunks {
			length := segment.ChunkLengths[i]
			if length == 0 || uint64(length) > segment.Length-segmentTotal {
				return nil, ErrManifestLength
			}
			chunk, ok := available[id]
			if !ok {
				return nil, fmt.Errorf("%w: %x", ErrChunkMissing, id)
			}
			if uint64(len(chunk)) != uint64(length) {
				return nil, ErrManifestLength
			}
			if chunkID(chunk) != id {
				return nil, ErrChunkHashMismatch
			}
			segmentTotal += uint64(length)
			data = append(data, chunk...)
		}
		if segmentTotal != segment.Length {
			return nil, ErrManifestLength
		}
		total += segmentTotal
		out = append(out, SchemaSegment{Kind: segment.Kind, Data: data})
	}
	if total != m.TotalLength {
		return nil, ErrManifestLength
	}
	return out, nil
}

// EncodeSchemaManifest is a bounded benchmark encoding, not a protocol schema.
func EncodeSchemaManifest(m SchemaManifest) ([]byte, error) {
	maxInt := uint64(int(^uint(0) >> 1))
	if uint64(len(m.Segments)) > uint64(^uint32(0)) ||
		uint64(len(m.Segments)) > (maxInt-20)/14 {
		return nil, ErrManifestLength
	}
	var total uint64
	var refs uint64
	for _, segment := range m.Segments {
		if uint64(len(segment.Chunks)) != uint64(len(segment.ChunkLengths)) || uint64(len(segment.Chunks)) > uint64(^uint32(0)) {
			return nil, ErrManifestLength
		}
		var segmentTotal uint64
		for _, length := range segment.ChunkLengths {
			if length == 0 || uint64(length) > segment.Length-segmentTotal {
				return nil, ErrManifestLength
			}
			segmentTotal += uint64(length)
		}
		if segmentTotal != segment.Length {
			return nil, ErrManifestLength
		}
		if segment.Length > ^uint64(0)-total {
			return nil, ErrManifestLength
		}
		total += segment.Length
		refs += uint64(len(segment.Chunks))
	}
	segmentBytes := uint64(len(m.Segments)) * 14
	if total != m.TotalLength || segmentBytes > maxInt-20 || refs > (maxInt-20-segmentBytes)/36 {
		return nil, ErrManifestLength
	}
	out := make([]byte, 20+int(refs)*36+int(segmentBytes))
	copy(out[:4], []byte{'S', 'L', 'S', 'M'})
	out[4] = 1
	binary.BigEndian.PutUint64(out[8:16], m.TotalLength)
	binary.BigEndian.PutUint32(out[16:20], uint32(len(m.Segments)))
	offset := 20
	for _, segment := range m.Segments {
		binary.BigEndian.PutUint16(out[offset:offset+2], segment.Kind)
		binary.BigEndian.PutUint64(out[offset+2:offset+10], segment.Length)
		binary.BigEndian.PutUint32(out[offset+10:offset+14], uint32(len(segment.Chunks)))
		offset += 14
		for i, id := range segment.Chunks {
			binary.BigEndian.PutUint32(out[offset:offset+4], segment.ChunkLengths[i])
			copy(out[offset+4:offset+36], id[:])
			offset += 36
		}
	}
	return out, nil
}

type mutationStats struct {
	originalBytes  uint64
	uniqueBytes    uint64
	manifestBytes  uint64
	compressedBytes uint64
	chunkRefs      uint64
}

func compressBytes(data []byte) (uint64, error) {
	var out bytes.Buffer
	writer, err := flate.NewWriter(&out, flate.DefaultCompression)
	if err != nil {
		return 0, err
	}
	if _, err := writer.Write(data); err != nil {
		return 0, err
	}
	if err := writer.Close(); err != nil {
		return 0, err
	}
	return uint64(out.Len()), nil
}

func measureMutation(fixture MutationFixture, strategy string) (mutationStats, error) {
	stats := mutationStats{originalBytes: uint64(len(fixture.Before) + len(fixture.After))}
	var chunks []Chunk
	var manifests [][]byte
	switch strategy {
	case "raw-pair":
		stats.uniqueBytes = stats.originalBytes
		return stats, nil
	case "whole-flate":
		for _, object := range [][]byte{fixture.Before, fixture.After} {
			compressed, err := compressBytes(object)
			if err != nil { return stats, err }
			stats.compressedBytes += compressed
		}
		stats.uniqueBytes = stats.originalBytes
		return stats, nil
	case "fixed-4k", "fixed-16k":
		chunkSize := uint32(4096)
		if strategy == "fixed-16k" { chunkSize = 16384 }
		for _, object := range [][]byte{fixture.Before, fixture.After} {
			m, c, err := Chunkify(object, chunkSize)
			if err != nil { return stats, err }
			encoded, err := EncodeManifest(m)
			if err != nil { return stats, err }
			manifests = append(manifests, encoded)
			chunks = append(chunks, c...)
		}
	case "cdc-2k", "cdc-4k", "cdc-8k":
		avg := uint32(4096)
		if strategy == "cdc-2k" { avg = 2048 }
		if strategy == "cdc-8k" { avg = 8192 }
		cfg := CDCConfig{MinChunkSize: avg / 4, AvgChunkSize: avg, MaxChunkSize: avg * 4}
		for _, object := range [][]byte{fixture.Before, fixture.After} {
			m, c, err := ContentDefinedChunkify(object, cfg)
			if err != nil { return stats, err }
			encoded, err := EncodeCDCManifest(m)
			if err != nil { return stats, err }
			manifests = append(manifests, encoded)
			chunks = append(chunks, c...)
		}
	case "schema-4k":
		for _, segments := range [][]SchemaSegment{fixture.BeforeSegments, fixture.AfterSegments} {
			m, c, err := SchemaAwareChunkify(segments, 4096)
			if err != nil { return stats, err }
			encoded, err := EncodeSchemaManifest(m)
			if err != nil { return stats, err }
			manifests = append(manifests, encoded)
			chunks = append(chunks, c...)
		}
	default:
		return stats, fmt.Errorf("unknown mutation strategy %q", strategy)
	}
	unique, _, err := DeduplicateChunks(chunks)
	if err != nil { return stats, err }
	for _, chunk := range unique {
		stats.uniqueBytes += uint64(len(chunk))
		compressed, err := compressBytes(chunk)
		if err != nil { return stats, err }
		stats.compressedBytes += compressed
	}
	for _, manifest := range manifests {
		stats.manifestBytes += uint64(len(manifest))
		compressed, err := compressBytes(manifest)
		if err != nil { return stats, err }
		stats.compressedBytes += compressed
	}
	stats.chunkRefs = uint64(len(chunks))
	return stats, nil
}
