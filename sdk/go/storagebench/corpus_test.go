package storagebench

import (
	"bytes"
	"compress/flate"
	"io"
	"testing"
)

func TestCorpusIsDeterministicAndSeparated(t *testing.T) {
	a := BuildCorpus()
	b := BuildCorpus()
	if len(a) != 6 || len(b) != len(a) { t.Fatalf("unexpected fixture count: %d / %d", len(a), len(b)) }
	if CorpusDigest(a) != CorpusDigest(b) { t.Fatal("same corpus version produced different digest") }
	seen := make(map[string]bool, len(a))
	for i := range a {
		if a[i].Class == "" || seen[a[i].Class] { t.Fatalf("empty or duplicate class %q", a[i].Class) }
		seen[a[i].Class] = true
		if !bytes.Equal(a[i].Data, b[i].Data) { t.Fatalf("fixture %q is nondeterministic", a[i].Class) }
	}
	a[0].Data[0] ^= 0xff
	if bytes.Equal(a[0].Data, BuildCorpus()[0].Data) { t.Fatal("BuildCorpus returned shared mutable fixture memory") }
}

func TestCorpusDigestBindsOrderAndContent(t *testing.T) {
	fixtures := BuildCorpus()
	original := CorpusDigest(fixtures)
	reversed := append([]Fixture(nil), fixtures...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	if CorpusDigest(reversed) == original { t.Fatal("digest did not bind fixture order") }
	changed := BuildCorpus()
	changed[0].Data[0] ^= 1
	if CorpusDigest(changed) == original { t.Fatal("digest did not bind fixture content") }
}

func BenchmarkCompressionBaselines(b *testing.B) {
	for _, fixture := range BuildCorpus() {
		fixture := fixture
		b.Run(fixture.Class+"/raw-copy", func(b *testing.B) {
			b.SetBytes(int64(len(fixture.Data)))
			b.ReportMetric(float64(len(fixture.Data)), "stored-B/op")
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dst := make([]byte, len(fixture.Data))
				copy(dst, fixture.Data)
				if len(dst) != len(fixture.Data) { b.Fatal("copy length mismatch") }
			}
		})
		for _, level := range []int{flate.BestSpeed, flate.DefaultCompression, flate.BestCompression} {
			level := level
			b.Run(fixture.Class+"/flate-"+levelName(level), func(b *testing.B) {
				var compressed bytes.Buffer
				b.SetBytes(int64(len(fixture.Data)))
				b.ReportMetric(float64(len(fixture.Data)), "input-B/op")
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					compressed.Reset()
					w, err := flate.NewWriter(&compressed, level)
					if err != nil { b.Fatal(err) }
					if _, err := w.Write(fixture.Data); err != nil { b.Fatal(err) }
					if err := w.Close(); err != nil { b.Fatal(err) }
				}
				b.StopTimer()
				ratio := float64(compressed.Len()) / float64(len(fixture.Data))
				b.ReportMetric(float64(compressed.Len()), "compressed-B")
				b.ReportMetric(ratio, "stored/input")
			})
		}
	}
}

func levelName(level int) string {
	switch level {
	case flate.BestSpeed:
		return "speed"
	case flate.BestCompression:
		return "max"
	default:
		return "default"
	}
}

var _ io.Writer = (*bytes.Buffer)(nil)
