package storagebench

import (
	"bytes"
	"testing"
)

func TestDiskBackedLogicalRangeReaders(t *testing.T) {
	data := deterministicBytes(15*4096, 0x7a11)
	fixed, fixedChunks, err := Chunkify(data, 1024)
	if err != nil { t.Fatal(err) }
	cfg := CDCConfig{MinChunkSize:256, AvgChunkSize:1024, MaxChunkSize:4096}
	cdc, cdcChunks, err := ContentDefinedChunkify(data, cfg)
	if err != nil { t.Fatal(err) }
	segments := make([]SchemaSegment, 15)
	for i := range segments { segments[i] = SchemaSegment{Kind:1, Data:append([]byte(nil), data[i*4096:(i+1)*4096]...)} }
	schema, schemaChunks, err := SchemaAwareChunkify(segments, 1024)
	if err != nil { t.Fatal(err) }
	all := append(append(append([]Chunk(nil), fixedChunks...), cdcChunks...), schemaChunks...)
	dir := t.TempDir()
	if _, err := WriteChunkArchiveSnapshot(dir, all); err != nil { t.Fatal(err) }
	index, path, _, err := LoadChunkArchiveSnapshot(dir)
	if err != nil { t.Fatal(err) }
	offset, length := uint64(1500), uint64(777)
	want := data[int(offset):int(offset+length)]

	fixedRead, err := ReadFixedArchiveRange(index, path, fixed, offset, length)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(fixedRead.Data, want) { t.Fatal("fixed archive range differs") }
	if fixedRead.ChunksFetched != 2 || fixedRead.BytesFetched != 2048 { t.Fatalf("fixed range fetched unexpected payload: %+v", fixedRead) }
	if fixedRead.IndexStats.IndexPagesRead == 0 { t.Fatal("fixed archive range omitted index I/O") }

	cdcRead, err := ReadCDCArchiveRange(index, path, cdc, offset, length)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(cdcRead.Data, want) { t.Fatal("CDC archive range differs") }
	if cdcRead.ChunksFetched == 0 || cdcRead.IndexStats.IndexPagesRead == 0 { t.Fatalf("CDC range missing I/O accounting: %+v", cdcRead) }

	schemaRead, err := ReadSchemaArchiveRange(index, path, schema, offset, length)
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(schemaRead.Data, want) { t.Fatal("schema archive range differs") }
	if schemaRead.ChunksFetched == 0 || schemaRead.IndexStats.IndexPagesRead == 0 { t.Fatalf("schema range missing I/O accounting: %+v", schemaRead) }
}
