package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
)

const chunkDomain = "SOLVERNET/CHUNK/V1\x00"

var (
	ErrInvalidChunkSize = errors.New("chunk size must be positive and addressable")
	ErrChunkMissing = errors.New("manifest references missing chunk")
	ErrChunkHashMismatch = errors.New("chunk bytes do not match content ID")
	ErrManifestLength = errors.New("manifest length or chunk layout is invalid")
	ErrChunkIDCollision = errors.New("distinct chunk bytes share a content ID")
	ErrReconstructionTooLarge = errors.New("manifest exceeds reconstruction byte limit")
)

// ChunkID identifies immutable chunk bytes. It is independent of where the
// chunk is stored and can therefore be reused by multiple manifests.
type ChunkID [32]byte

// Chunk is a content-addressed byte range. Data ownership belongs to the caller.
type Chunk struct {
	ID ChunkID
	Data []byte
}

// Manifest describes the exact ordered chunks needed to reconstruct one object.
type Manifest struct {
	TotalLength uint64
	ChunkSize uint32
	Chunks []ChunkID
}

// Chunkify uses deterministic fixed-size chunking as a baseline. It is not a
// content-defined chunker: insertion near the front may shift later boundaries.
func Chunkify(data []byte, chunkSize uint32) (Manifest, []Chunk, error) {
	if chunkSize == 0 || uint64(chunkSize) > uint64(int(^uint(0)>>1)) {
		return Manifest{}, nil, ErrInvalidChunkSize
	}
	size := int(chunkSize)
	count := 0
	if len(data) > 0 { count = (len(data)-1)/size + 1 }
	m := Manifest{TotalLength: uint64(len(data)), ChunkSize: chunkSize}
	chunks := make([]Chunk, 0, count)
	for start := 0; start < len(data); {
		end := start + size
		if end < start || end > len(data) { end = len(data) }
		part := append([]byte(nil), data[start:end]...)
		id := chunkID(part)
		m.Chunks = append(m.Chunks, id)
		chunks = append(chunks, Chunk{ID: id, Data: part})
		start = end
	}
	return m, chunks, nil
}

// Reconstruct validates the complete fixed-chunk layout, each content ID, and
// total length before returning the original byte sequence.
func Reconstruct(m Manifest, available map[ChunkID][]byte, maxBytes uint64) ([]byte, error) {
	if m.ChunkSize == 0 || uint64(m.ChunkSize) > uint64(int(^uint(0)>>1)) {
		return nil, ErrInvalidChunkSize
	}
	maxInt := uint64(int(^uint(0) >> 1))
	if m.TotalLength > maxInt { return nil, ErrManifestLength }
	if m.TotalLength > maxBytes { return nil, ErrReconstructionTooLarge }
	expected := uint64(0)
	if m.TotalLength > 0 { expected = (m.TotalLength-1)/uint64(m.ChunkSize) + 1 }
	if expected != uint64(len(m.Chunks)) { return nil, ErrManifestLength }

	out := make([]byte, 0, int(m.TotalLength))
	for i, id := range m.Chunks {
		data, ok := available[id]
		if !ok { return nil, fmt.Errorf("%w: %x", ErrChunkMissing, id) }
		if chunkID(data) != id { return nil, ErrChunkHashMismatch }
		want := uint64(m.ChunkSize)
		if i == len(m.Chunks)-1 {
			want = m.TotalLength - uint64(i)*uint64(m.ChunkSize)
		}
		if uint64(len(data)) != want { return nil, ErrManifestLength }
		out = append(out, data...)
	}
	return out, nil
}

// DeduplicateChunks returns one stored copy per distinct content ID and the
// total bytes eliminated relative to storing every chunk occurrence.
func DeduplicateChunks(chunks []Chunk) (map[ChunkID][]byte, uint64, error) {
	unique := make(map[ChunkID][]byte, len(chunks))
	var saved uint64
	for _, chunk := range chunks {
		if chunkID(chunk.Data) != chunk.ID { return nil, 0, ErrChunkHashMismatch }
		if existing, ok := unique[chunk.ID]; ok {
			if !bytes.Equal(existing, chunk.Data) { return nil, 0, ErrChunkIDCollision }
			saved += uint64(len(chunk.Data))
			continue
		}
		unique[chunk.ID] = append([]byte(nil), chunk.Data...)
	}
	return unique, saved, nil
}

// EncodeManifest returns a canonical fixed-width encoding for benchmark use.
// It is not yet the protocol PayloadManifest schema.
func EncodeManifest(m Manifest) ([]byte, error) {
	if m.ChunkSize == 0 || uint64(m.ChunkSize) > uint64(int(^uint(0)>>1)) {
		return nil, ErrInvalidChunkSize
	}
	maxInt := uint64(int(^uint(0) >> 1))
	count := uint64(len(m.Chunks))
	if count > (maxInt-16)/32 || count > uint64(^uint32(0)) { return nil, ErrManifestLength }
	expected := uint64(0)
	if m.TotalLength > 0 { expected = (m.TotalLength-1)/uint64(m.ChunkSize) + 1 }
	if expected != count { return nil, ErrManifestLength }
	out := make([]byte, 16+len(m.Chunks)*32)
	copy(out[:4], []byte{'S','L','C','M'})
	binary.BigEndian.PutUint64(out[4:12], m.TotalLength)
	binary.BigEndian.PutUint32(out[12:16], m.ChunkSize)
	for i, id := range m.Chunks { copy(out[16+i*32:16+(i+1)*32], id[:]) }
	return out, nil
}

// DecodeManifest parses the benchmark manifest encoding with caller-controlled
// limits. It checks the complete framing and layout before allocating the ID list.
func DecodeManifest(data []byte, maxChunks uint32, maxObjectBytes uint64) (Manifest, error) {
	if len(data) < 16 || !bytes.Equal(data[:4], []byte{'S', 'L', 'C', 'M'}) {
		return Manifest{}, ErrManifestLength
	}
	total := binary.BigEndian.Uint64(data[4:12])
	chunkSize := binary.BigEndian.Uint32(data[12:16])
	if chunkSize == 0 || uint64(chunkSize) > uint64(int(^uint(0)>>1)) {
		return Manifest{}, ErrInvalidChunkSize
	}
	if total > maxObjectBytes || total > uint64(int(^uint(0)>>1)) {
		return Manifest{}, ErrReconstructionTooLarge
	}
	payloadLen := len(data) - 16
	if payloadLen%32 != 0 {
		return Manifest{}, ErrManifestLength
	}
	count := uint64(payloadLen / 32)
	if count > uint64(maxChunks) {
		return Manifest{}, ErrManifestLength
	}
	expected := uint64(0)
	if total > 0 {
		expected = (total-1)/uint64(chunkSize) + 1
	}
	if expected != count {
		return Manifest{}, ErrManifestLength
	}
	m := Manifest{TotalLength: total, ChunkSize: chunkSize, Chunks: make([]ChunkID, int(count))}
	for i := range m.Chunks {
		copy(m.Chunks[i][:], data[16+i*32:16+(i+1)*32])
	}
	return m, nil
}

func chunkID(data []byte) ChunkID {
	h := sha256.New()
	_, _ = h.Write([]byte(chunkDomain))
	_, _ = h.Write(data)
	var id ChunkID
	copy(id[:], h.Sum(nil))
	return id
}
