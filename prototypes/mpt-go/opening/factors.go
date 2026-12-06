// Package opening contains the isolated Go prototype for private commitment
// opening material. It is not a persistence, encryption, or key-management
// implementation.
package opening

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
)

const (
	factorSize       = 32
	maxFactorAttempts = 8
)

var (
	ErrEntropySource = errors.New("opening: entropy source unavailable")
	ErrZeroFactor    = errors.New("opening: entropy source repeatedly returned an all-zero factor")
	ErrFactorReuse   = errors.New("opening: entropy source repeated the data factor for the policy factor")
)

// Factors holds the two independently sampled 256-bit commitment blinders.
// The arrays are separate values; callers must not serialize them into public
// proof inputs or telemetry. Destroy is best-effort process-memory hygiene,
// not a guarantee that compiler, allocator, swap, or crash-dump copies vanish.
type Factors struct {
	Data   [factorSize]byte
	Policy [factorSize]byte
}

// GenerateFactors obtains two separate factors from the operating system's
// cryptographically secure random source. A source failure aborts the entire
// operation; there is no deterministic or weak fallback.
func GenerateFactors() (Factors, error) {
	return generateFactorsFrom(rand.Reader)
}

// generateFactorsFrom is kept private so callers cannot accidentally wire an
// arbitrary reader into the production-facing convenience function.
func generateFactorsFrom(source io.Reader) (Factors, error) {
	var result Factors
	if source == nil {
		return result, fmt.Errorf("%w: nil reader", ErrEntropySource)
	}

	data, err := readNonZeroFactor(source, nil)
	if err != nil {
		return result, err
	}
	policy, err := readNonZeroFactor(source, &data)
	if err != nil {
		clear(data[:])
		return result, err
	}
	result.Data = data
	result.Policy = policy
	return result, nil
}

func readNonZeroFactor(source io.Reader, differentFrom *[factorSize]byte) ([factorSize]byte, error) {
	var factor [factorSize]byte
	sawNonZeroCollision := false
	for attempt := 0; attempt < maxFactorAttempts; attempt++ {
		if _, err := io.ReadFull(source, factor[:]); err != nil {
			clear(factor[:])
			return [factorSize]byte{}, fmt.Errorf("%w: read factor: %v", ErrEntropySource, err)
		}
		if factor == ([factorSize]byte{}) {
			continue
		}
		if differentFrom != nil && factor == *differentFrom {
			sawNonZeroCollision = true
			continue
		}
		return factor, nil
	}
	clear(factor[:])
	if sawNonZeroCollision {
		return [factorSize]byte{}, ErrFactorReuse
	}
	return [factorSize]byte{}, ErrZeroFactor
}

// Destroy overwrites the caller-owned arrays. Go does not promise secure
// erasure of every copy; this method must never be described as such.
func (f *Factors) Destroy() {
	if f == nil {
		return
	}
	clear(f.Data[:])
	clear(f.Policy[:])
}
