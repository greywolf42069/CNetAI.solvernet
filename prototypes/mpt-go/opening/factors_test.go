package opening

import (
	"bytes"
	"errors"
	"io"
	"sync"
	"testing"
)

type scriptedReader struct {
	mu      sync.Mutex
	chunks  [][]byte
	calls   int
	failAt  int
}

func (r *scriptedReader) Read(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	if r.failAt > 0 && r.calls >= r.failAt {
		return 0, errors.New("injected entropy failure")
	}
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	chunk := r.chunks[0]
	r.chunks = r.chunks[1:]
	return copy(p, chunk), nil
}

func repeatedByte(b byte) []byte { return bytes.Repeat([]byte{b}, factorSize) }

func TestGenerateFactorsUsesTwoDistinctNonzeroDraws(t *testing.T) {
	reader := &scriptedReader{chunks: [][]byte{repeatedByte(0x11), repeatedByte(0x22)}}
	got, err := generateFactorsFrom(reader)
	if err != nil {
		t.Fatal(err)
	}
	if got.Data != [factorSize]byte(bytes.Repeat([]byte{0x11}, factorSize)) {
		t.Fatal("data factor does not match first draw")
	}
	if got.Policy != [factorSize]byte(bytes.Repeat([]byte{0x22}, factorSize)) {
		t.Fatal("policy factor does not match second draw")
	}
	if reader.calls != 2 {
		t.Fatalf("entropy reads = %d, want 2 independent reads", reader.calls)
	}
}

func TestGenerateFactorsRetriesOnlyAllZeroAndRepeatedDraws(t *testing.T) {
	reader := &scriptedReader{chunks: [][]byte{
		repeatedByte(0), repeatedByte(0x31),
		repeatedByte(0x31), repeatedByte(0x32),
	}}
	got, err := generateFactorsFrom(reader)
	if err != nil {
		t.Fatal(err)
	}
	if got.Data[0] != 0x31 || got.Policy[0] != 0x32 {
		t.Fatal("did not accept the first valid distinct factors")
	}
	if reader.calls != 4 {
		t.Fatalf("entropy reads = %d, want 4", reader.calls)
	}
}

func TestGenerateFactorsFailsClosedOnEntropyError(t *testing.T) {
	reader := &scriptedReader{chunks: [][]byte{repeatedByte(0x41)}, failAt: 2}
	got, err := generateFactorsFrom(reader)
	if !errors.Is(err, ErrEntropySource) {
		t.Fatalf("error = %v, want ErrEntropySource", err)
	}
	if got != (Factors{}) {
		t.Fatal("partial factor material escaped after entropy failure")
	}
}

func TestGenerateFactorsFailsClosedOnPartialEntropyRead(t *testing.T) {
	partial := bytes.Repeat([]byte{0x61}, factorSize/2)
	_, err := generateFactorsFrom(&scriptedReader{chunks: [][]byte{partial}})
	if !errors.Is(err, ErrEntropySource) {
		t.Fatalf("error = %v, want ErrEntropySource", err)
	}
}

func TestGenerateFactorsRejectsRepeatedAllZeroDraws(t *testing.T) {
	chunks := make([][]byte, maxFactorAttempts)
	for i := range chunks {
		chunks[i] = repeatedByte(0)
	}
	_, err := generateFactorsFrom(&scriptedReader{chunks: chunks})
	if !errors.Is(err, ErrZeroFactor) {
		t.Fatalf("error = %v, want ErrZeroFactor", err)
	}
}

func TestGenerateFactorsRejectsAllZeroPolicyDrawsAsZeroFactor(t *testing.T) {
	chunks := make([][]byte, 1+maxFactorAttempts)
	chunks[0] = repeatedByte(0x51)
	for i := 1; i < len(chunks); i++ {
		chunks[i] = repeatedByte(0)
	}
	_, err := generateFactorsFrom(&scriptedReader{chunks: chunks})
	if !errors.Is(err, ErrZeroFactor) {
		t.Fatalf("error = %v, want ErrZeroFactor", err)
	}
}

func TestGenerateFactorsRejectsRepeatedPolicyFactor(t *testing.T) {
	chunks := make([][]byte, 1+maxFactorAttempts)
	chunks[0] = repeatedByte(0x51)
	for i := 1; i < len(chunks); i++ {
		chunks[i] = repeatedByte(0x51)
	}
	_, err := generateFactorsFrom(&scriptedReader{chunks: chunks})
	if !errors.Is(err, ErrFactorReuse) {
		t.Fatalf("error = %v, want ErrFactorReuse", err)
	}
}

func TestGenerateFactorsRejectsNilEntropySource(t *testing.T) {
	_, err := generateFactorsFrom(nil)
	if !errors.Is(err, ErrEntropySource) {
		t.Fatalf("error = %v, want ErrEntropySource", err)
	}
}

func TestGenerateFactorsConcurrentOSRandomSource(t *testing.T) {
	const workers = 128
	results := make(chan Factors, workers)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := GenerateFactors()
			if err != nil {
				errs <- err
				return
			}
			results <- f
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	seen := make(map[Factors]struct{}, workers)
	for f := range results {
		if f.Data == ([factorSize]byte{}) || f.Policy == ([factorSize]byte{}) || f.Data == f.Policy {
			t.Fatal("invalid factor pair generated")
		}
		if _, ok := seen[f]; ok {
			t.Fatal("duplicate factor pair generated")
		}
		seen[f] = struct{}{}
	}
	if len(seen) != workers {
		t.Fatalf("unique factor pairs = %d, want %d", len(seen), workers)
	}
}

func TestDestroyOverwritesCallerOwnedFactors(t *testing.T) {
	f := Factors{Data: [factorSize]byte(bytes.Repeat([]byte{0xa1}, factorSize)), Policy: [factorSize]byte(bytes.Repeat([]byte{0xb2}, factorSize))}
	f.Destroy()
	if f != (Factors{}) {
		t.Fatal("Destroy did not overwrite caller-owned arrays")
	}
	f.Destroy()
	var nilFactors *Factors
	nilFactors.Destroy()
}
