// Package storagebench provides deterministic synthetic fixtures for storage
// experiments. These fixtures are not a substitute for captured chain data.
package storagebench

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"math/rand"
)

// Fixture is one named storage workload sample. Class names are stable benchmark
// labels, not protocol object types.
type Fixture struct {
	Class string
	Data  []byte
}

// CorpusVersion changes whenever fixture generation semantics change.
const CorpusVersion = "solvernet-storage-corpus-v1"

// BuildCorpus returns deterministic fixtures with deliberately different
// entropy and repetition profiles. The caller owns the returned byte slices.
func BuildCorpus() []Fixture {
	return []Fixture{
		{Class: "canonical-records", Data: repeatedRecords(2048)},
		{Class: "state-deltas", Data: stateDeltas(4096)},
		{Class: "receipts-and-logs", Data: receiptStream(2048)},
		{Class: "witness-like", Data: randomBytes(256<<10, 0x51a7e)},
		{Class: "payload-text", Data: repeatedText(256<<10)},
		{Class: "opaque-ciphertext", Data: randomBytes(256<<10, 0xc1f3)},
	}
}

// CorpusDigest commits to version, fixture order, class labels, lengths and bytes.
func CorpusDigest(fixtures []Fixture) [32]byte {
	h := sha256.New()
	_, _ = h.Write([]byte(CorpusVersion))
	var length [8]byte
	for _, fixture := range fixtures {
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(fixture.Class))
		binary.BigEndian.PutUint64(length[:], uint64(len(fixture.Data)))
		_, _ = h.Write(length[:])
		_, _ = h.Write(fixture.Data)
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

func repeatedRecords(count int) []byte {
	var out bytes.Buffer
	for i := 0; i < count; i++ {
		var row [96]byte
		binary.BigEndian.PutUint64(row[0:8], uint64(i))
		binary.BigEndian.PutUint64(row[8:16], uint64(i/64))
		copy(row[16:48], []byte("solvernet-canonical-parent-commitment"))
		copy(row[48:80], []byte("solvernet-profile-digest-v1"))
		binary.BigEndian.PutUint64(row[80:88], uint64(i%17))
		binary.BigEndian.PutUint64(row[88:96], uint64(i%5))
		out.Write(row[:])
	}
	return out.Bytes()
}

func stateDeltas(count int) []byte {
	var out bytes.Buffer
	for i := 0; i < count; i++ {
		// Stable key locality plus sparse changing values models a delta stream.
		key := uint32((i * 17) % 1024)
		value := uint64(i * 7919)
		_ = binary.Write(&out, binary.BigEndian, key)
		_ = binary.Write(&out, binary.BigEndian, uint8(i%4))
		_ = binary.Write(&out, binary.BigEndian, value)
	}
	return out.Bytes()
}

func receiptStream(count int) []byte {
	var out bytes.Buffer
	for i := 0; i < count; i++ {
		_ = binary.Write(&out, binary.BigEndian, uint32(i))
		_ = binary.Write(&out, binary.BigEndian, uint16(i%32))
		_ = binary.Write(&out, binary.BigEndian, uint64((i%11)*1000))
		_, _ = out.Write([]byte("Transfer(address,address,uint256)"))
	}
	return out.Bytes()
}

func repeatedText(size int) []byte {
	const dictionary = "solvernet epoch checkpoint canonical history execution profile authenticated object payload manifest "
	out := make([]byte, size)
	for i := range out {
		out[i] = dictionary[i%len(dictionary)]
	}
	return out
}

func randomBytes(size int, seed int64) []byte {
	r := rand.New(rand.NewSource(seed))
	out := make([]byte, size)
	if n, err := r.Read(out); err != nil || n != len(out) {
		panic(fmt.Sprintf("deterministic fixture generation failed: n=%d err=%v", n, err))
	}
	return out
}
