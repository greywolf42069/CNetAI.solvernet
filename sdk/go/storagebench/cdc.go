package storagebench

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/bits"
)

const (
	CDCAlgorithmGearWindowV1 uint8 = 2
	cdcDomainSeed uint64 = 0x534f4c5645524e45
)

var ErrInvalidCDCConfig = fmt.Errorf("invalid content-defined chunking configuration")

// CDCConfig bounds variable-size content-defined chunks. AvgChunkSize must be
// a power of two; it defines the boundary mask, while Min/Max enforce hard bounds.
type CDCConfig struct {
	MinChunkSize uint32
	AvgChunkSize uint32
	MaxChunkSize uint32
}

// CDCManifest explicitly identifies the chunking algorithm and parameters.
// ChunkLengths are required because boundaries are content-dependent.
type CDCManifest struct {
	Algorithm uint8
	TotalLength uint64
	Config CDCConfig
	ChunkLengths []uint32
	Chunks []ChunkID
}

// ContentDefinedChunkify uses a deterministic gear hash and 64-byte sliding
// window to choose boundaries. The fingerprint persists across chunk boundaries
// so shifted suffixes can resynchronize. SHA-256 ChunkIDs authenticate chunk bytes.
func ContentDefinedChunkify(data []byte, cfg CDCConfig) (CDCManifest, []Chunk, error) {
	if err := validateCDCConfig(cfg); err != nil {
		return CDCManifest{}, nil, err
	}
	m := CDCManifest{Algorithm: CDCAlgorithmGearWindowV1, TotalLength: uint64(len(data)), Config: cfg}
	chunks := make([]Chunk, 0)
	var rolling uint64
	var window [64]byte
	windowPos := 0
	windowFilled := 0
	for start := 0; start < len(data); {
		end := start
		for end < len(data) {
			incoming := data[end]
			rolling = bits.RotateLeft64(rolling, 1) ^ gearValue(incoming)
			if windowFilled == len(window) {
				rolling ^= bits.RotateLeft64(gearValue(window[windowPos]), len(window))
			} else {
				windowFilled++
			}
			window[windowPos] = incoming
			windowPos = (windowPos + 1) % len(window)
			end++
			length := end - start
			if length >= int(cfg.MaxChunkSize) {
				break
			}
			if length >= int(cfg.MinChunkSize) && rolling&uint64(cfg.AvgChunkSize-1) == 0 {
				break
			}
		}
		part := append([]byte(nil), data[start:end]...)
		id := chunkID(part)
		m.ChunkLengths = append(m.ChunkLengths, uint32(len(part)))
		m.Chunks = append(m.Chunks, id)
		chunks = append(chunks, Chunk{ID: id, Data: part})
		start = end
	}
	return m, chunks, nil
}

// ReconstructCDC validates algorithm identity, bounded lengths, chunk IDs, and
// exact total length before returning a complete object.
func ReconstructCDC(m CDCManifest, available map[ChunkID][]byte, maxBytes uint64) ([]byte, error) {
	if m.Algorithm != CDCAlgorithmGearWindowV1 || validateCDCConfig(m.Config) != nil {
		return nil, ErrInvalidCDCConfig
	}
	maxInt := uint64(int(^uint(0) >> 1))
	if m.TotalLength > maxInt || m.TotalLength > maxBytes {
		return nil, ErrReconstructionTooLarge
	}
	if len(m.ChunkLengths) != len(m.Chunks) {
		return nil, ErrManifestLength
	}
	if m.TotalLength == 0 && len(m.Chunks) != 0 {
		return nil, ErrManifestLength
	}
	out := make([]byte, 0, int(m.TotalLength))
	var total uint64
	for i, id := range m.Chunks {
		length := m.ChunkLengths[i]
		if length == 0 || length > m.Config.MaxChunkSize ||
			(i < len(m.Chunks)-1 && length < m.Config.MinChunkSize) {
			return nil, ErrManifestLength
		}
		if uint64(length) > m.TotalLength-total {
			return nil, ErrManifestLength
		}
		total += uint64(length)
		data, ok := available[id]
		if !ok {
			return nil, fmt.Errorf("%w: %x", ErrChunkMissing, id)
		}
		if uint64(len(data)) != uint64(length) {
			return nil, ErrManifestLength
		}
		if chunkID(data) != id {
			return nil, ErrChunkHashMismatch
		}
		out = append(out, data...)
	}
	if total != m.TotalLength {
		return nil, ErrManifestLength
	}
	return out, nil
}

func validateCDCConfig(cfg CDCConfig) error {
	if cfg.MinChunkSize == 0 || cfg.AvgChunkSize == 0 || cfg.MaxChunkSize == 0 ||
		cfg.MinChunkSize > cfg.AvgChunkSize || cfg.AvgChunkSize > cfg.MaxChunkSize ||
		cfg.AvgChunkSize&(cfg.AvgChunkSize-1) != 0 ||
		uint64(cfg.MaxChunkSize) > uint64(int(^uint(0)>>1)) {
		return ErrInvalidCDCConfig
	}
	return nil
}

// gearValue is a platform-independent deterministic 64-bit mixing function.
// It avoids a 256-entry mutable table while preserving a stable boundary rule.
func gearValue(b byte) uint64 {
	x := uint64(b) + cdcDomainSeed
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}


// EncodeCDCManifest returns a strict fixed-width benchmark encoding. It is not
// the canonical protocol PayloadManifest schema.
func EncodeCDCManifest(m CDCManifest) ([]byte, error) {
	if m.Algorithm != CDCAlgorithmGearWindowV1 || validateCDCConfig(m.Config) != nil {
		return nil, ErrInvalidCDCConfig
	}
	if len(m.ChunkLengths) != len(m.Chunks) || uint64(len(m.Chunks)) > uint64(^uint32(0)) {
		return nil, ErrManifestLength
	}
	count := uint64(len(m.Chunks))
	maxInt := uint64(int(^uint(0) >> 1))
	if count > (maxInt-32)/36 {
		return nil, ErrManifestLength
	}
	var total uint64
	for i, length := range m.ChunkLengths {
		if length == 0 || length > m.Config.MaxChunkSize ||
			(i < len(m.ChunkLengths)-1 && length < m.Config.MinChunkSize) ||
			uint64(length) > m.TotalLength-total {
			return nil, ErrManifestLength
		}
		total += uint64(length)
	}
	if total != m.TotalLength {
		return nil, ErrManifestLength
	}
	out := make([]byte, 32+int(count)*36)
	copy(out[:4], []byte{'S', 'L', 'C', 'D'})
	out[4] = 1 // benchmark encoding version
	out[5] = m.Algorithm
	binary.BigEndian.PutUint64(out[8:16], m.TotalLength)
	binary.BigEndian.PutUint32(out[16:20], m.Config.MinChunkSize)
	binary.BigEndian.PutUint32(out[20:24], m.Config.AvgChunkSize)
	binary.BigEndian.PutUint32(out[24:28], m.Config.MaxChunkSize)
	binary.BigEndian.PutUint32(out[28:32], uint32(count))
	for i, id := range m.Chunks {
		offset := 32 + i*36
		binary.BigEndian.PutUint32(out[offset:offset+4], m.ChunkLengths[i])
		copy(out[offset+4:offset+36], id[:])
	}
	return out, nil
}

// DecodeCDCManifest validates framing, caller limits, configuration, and the
// complete variable-length layout before allocating manifest slices.
func DecodeCDCManifest(data []byte, maxChunks uint32, maxObjectBytes uint64) (CDCManifest, error) {
	if len(data) < 32 || !bytes.Equal(data[:4], []byte{'S', 'L', 'C', 'D'}) {
		return CDCManifest{}, ErrManifestLength
	}
	if data[4] != 1 {
		return CDCManifest{}, ErrManifestLength
	}
	if data[6] != 0 || data[7] != 0 {
		return CDCManifest{}, ErrManifestLength
	}
	algorithm := data[5]
	if algorithm != CDCAlgorithmGearWindowV1 {
		return CDCManifest{}, ErrInvalidCDCConfig
	}
	total := binary.BigEndian.Uint64(data[8:16])
	cfg := CDCConfig{
		MinChunkSize: binary.BigEndian.Uint32(data[16:20]),
		AvgChunkSize: binary.BigEndian.Uint32(data[20:24]),
		MaxChunkSize: binary.BigEndian.Uint32(data[24:28]),
	}
	if err := validateCDCConfig(cfg); err != nil {
		return CDCManifest{}, err
	}
	maxInt := uint64(int(^uint(0) >> 1))
	if total > maxObjectBytes || total > maxInt {
		return CDCManifest{}, ErrReconstructionTooLarge
	}
	count := uint64(binary.BigEndian.Uint32(data[28:32]))
	if count > uint64(maxChunks) || count > uint64((len(data)-32)/36) {
		return CDCManifest{}, ErrManifestLength
	}
	if uint64(len(data)) != 32+count*36 {
		return CDCManifest{}, ErrManifestLength
	}
	var sum uint64
	for i := uint64(0); i < count; i++ {
		offset := 32 + int(i)*36
		length := binary.BigEndian.Uint32(data[offset : offset+4])
		if length == 0 || length > cfg.MaxChunkSize ||
			(i+1 < count && length < cfg.MinChunkSize) ||
			uint64(length) > total-sum {
			return CDCManifest{}, ErrManifestLength
		}
		sum += uint64(length)
	}
	if sum != total {
		return CDCManifest{}, ErrManifestLength
	}
	m := CDCManifest{
		Algorithm: algorithm,
		TotalLength: total,
		Config: cfg,
		ChunkLengths: make([]uint32, int(count)),
		Chunks: make([]ChunkID, int(count)),
	}
	for i := 0; i < int(count); i++ {
		offset := 32 + i*36
		m.ChunkLengths[i] = binary.BigEndian.Uint32(data[offset : offset+4])
		copy(m.Chunks[i][:], data[offset+4:offset+36])
	}
	return m, nil
}
