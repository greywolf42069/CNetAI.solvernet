package mpt

import (
	"errors"
	"testing"
)

func TestDecodeHexBytesCanonical(t *testing.T) {
	got, err := DecodeFixedHex("0x00ff", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != 0 || got[1] != 0xff {
		t.Fatalf("decoded = %x", got)
	}
	for _, bad := range []string{"00ff", "0X00ff", "0x0", "0x00FF"} {
		if _, err := DecodeHexBytes(bad, 32); !errors.Is(err, ErrInvalidEncoding) {
			t.Fatalf("%q: error = %v, want ErrInvalidEncoding", bad, err)
		}
	}
}

func TestDecodeFixedHexLength(t *testing.T) {
	if _, err := DecodeFixedHex("0x01", 32); !errors.Is(err, ErrInvalidEncoding) {
		t.Fatalf("error = %v, want ErrInvalidEncoding", err)
	}
}

func TestParseCanonicalUint(t *testing.T) {
	n, err := ParseCanonicalUint("340282366920938463463374607431768211455", 128)
	if err != nil {
		t.Fatal(err)
	}
	if n.BitLen() != 128 {
		t.Fatalf("bit length = %d", n.BitLen())
	}
	for _, bad := range []string{"", "00", "+1", "-1", " 1", "1 ", "1_0", "256"} {
		if _, err := ParseCanonicalUint(bad, 8); !errors.Is(err, ErrInvalidEncoding) {
			t.Fatalf("%q: error = %v, want ErrInvalidEncoding", bad, err)
		}
	}
}
