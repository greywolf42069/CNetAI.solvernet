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
	ErrInvalidChunkSize = errors.New("chunk size must be positive")
	ErrChunkMissing = errors.New("manifest references missing chunk")
	ErrChunkHashMismatch = errors.New("chunk bytes do not match content ID")
	ErrManifestLength = errors.New("reconstructed length does not match manifest")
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
	if chunkSize == 0 { return Manifest{}, nil, ErrInvalidChunkSize }
	m := Manifest{TotalLength: uint64(len(data)), ChunkSize: chunkSize}
	chunks := make([]Chunk, 0, (len(data)+int(chunkSize)-1)/int(chunkSize))
	for start := 0; start < len(data); start += int(chunkSize) {
		end := start + int(chunkSize)
		if end > len(data) { end = len(data) }
		part := append([]byte(nil), data[start:end]...)
		id := chunkID(part)
		m.Chunks = append(m.Chunks, id)
		chunks = append(chunks, Chunk{ID: id, Data: part})
	}
	return m, chunks, nil
}

// Reconstruct validates every chunk ID, order, and total length before
// returning the original byte sequence.
func Reconstruct(m Manifest, available map[ChunkID][]byte) ([]byte, error) {
	if m.ChunkSize == 0 { return nil, ErrInvalidChunkSize }
	if m.TotalLength > uint64(^uint(0)>>1) { return nil, ErrManifestLength }
	var out bytes.Buffer
	out.Grow(int(m.TotalLength))
	for _, id := range m.Chunks {
		data, ok := available[id]
		if !ok { return nil, fmt.Errorf("%w: %x", ErrChunkMissing, id) }
		if chunkID(data) != id { return nil, ErrChunkHashMismatch }
		if len(data) == 0 || uint64(len(data)) > uint64(m.ChunkSize) {
			return nil, ErrManifestLength
		}
		_, _ = out.Write(data)
	}
	if uint64(out.Len()) != m.TotalLength { return nil, ErrManifestLength }
	// Every non-final chunk must have the declared fixed size.
	for i := 0; i+1 < len(m.Chunks); i++ {
		if len(available[m.Chunks[i]]) != int(m.ChunkSize) { return nil, ErrManifestLength }
	}
	if m.TotalLength == 0 && len(m.Chunks) != 0 { return nil, ErrManifestLength }
	if m.TotalLength > 0 && len(m.Chunks) == 0 { return nil, ErrManifestLength }
	return out.Bytes(), nil
}

// DeduplicateChunks returns one stored copy per distinct content ID and the
// total bytes eliminated relative to storing every chunk occurrence.
func DeduplicateChunks(chunks []Chunk) (map[ChunkID][]byte, uint64) {
	unique := make(map[ChunkID][]byte, len(chunks))
	var saved uint64
	for _, chunk := range chunks {
		if existing, ok := unique[chunk.ID]; ok {
			// Treat a same-ID/different-bytes condition as a hard invariant
			// violation rather than silently accepting a hash collision.
			if !bytes.Equal(existing, chunk.Data) { panic("chunk ID collision") }
			saved += uint64(len(chunk.Data))
			continue
		}
		unique[chunk.ID] = append([]byte(nil), chunk.Data...)
	}
	return unique, saved
}

func EncodeManifest(m Manifest) ([]byte, error) {
	if m.ChunkSize == 0 { return nil, ErrInvalidChunkSize }
	if uint64(len(m.Chunks)) > uint64(^uint32(0)) { return nil, ErrManifestLength }
	out := make([]byte, 16+len(m.Chunks)*32)
	copy(out[:4], []byte{'S','L','C','M'})
	binary.BigEndian.PutUint64(out[4:12], m.TotalLength)
	binary.BigEndian.PutUint32(out[12:16], m.ChunkSize)
	for i, id := range m.Chunks { copy(out[16+i*32:16+(i+1)*32], id[:]) }
	return out, nil
}

func chunkID(data []byte) ChunkID {
	h := sha256.New()
	_, _ = h.Write([]byte(chunkDomain))
	_, _ = h.Write(data)
	var id ChunkID
	copy(id[:], h.Sum(nil))
	return id
}
