package mpt

import (
	"errors"
	"strings"
	"testing"
)

func TestDecodeStrictJSONAcceptsValidObject(t *testing.T) {
	var got struct {
		Value string `json:"value"`
	}
	if err := DecodeStrictJSON([]byte(`{"value":"ok"}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Value != "ok" {
		t.Fatalf("value = %q", got.Value)
	}
}

func TestDecodeStrictJSONRejectsDuplicateKeys(t *testing.T) {
	var got struct {
		Value string `json:"value"`
	}
	err := DecodeStrictJSON([]byte(`{"value":"first","value":"second"}`), &got)
	if !errors.Is(err, ErrDuplicateJSONKey) {
		t.Fatalf("error = %v, want ErrDuplicateJSONKey", err)
	}
}

func TestDecodeStrictJSONRejectsUnknownFields(t *testing.T) {
	var got struct {
		Value string `json:"value"`
	}
	err := DecodeStrictJSON([]byte(`{"value":"ok","unexpected":true}`), &got)
	if err == nil {
		t.Fatal("expected unknown field rejection")
	}
}

func TestDecodeStrictJSONRejectsTrailingValue(t *testing.T) {
	var got struct {
		Value string `json:"value"`
	}
	err := DecodeStrictJSON([]byte(`{"value":"ok"} {"value":"extra"}`), &got)
	if !errors.Is(err, ErrTrailingJSON) {
		t.Fatalf("error = %v, want ErrTrailingJSON", err)
	}
}

func TestDecodeStrictJSONRejectsOversizedInput(t *testing.T) {
	var got struct{}
	err := DecodeStrictJSON(make([]byte, MaxFixtureJSONBytes+1), &got)
	if !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestDecodeStrictJSONRequiresObjectRoot(t *testing.T) {
	var got struct {
		Value string `json:"value"`
	}
	for _, raw := range []string{"null", "[]", "\"scalar\""} {
		if err := DecodeStrictJSON([]byte(raw), &got); !errors.Is(err, ErrInvalidEncoding) {
			t.Fatalf("%s: error = %v, want ErrInvalidEncoding", raw, err)
		}
	}
}

func TestDecodeStrictJSONRejectsExcessiveNesting(t *testing.T) {
	nested := strings.Repeat("[", MaxJSONDepth) + "0" + strings.Repeat("]", MaxJSONDepth)
	raw := []byte(`{"value":` + nested + `}`)
	var got struct {
		Value any `json:"value"`
	}
	if err := DecodeStrictJSON(raw, &got); !errors.Is(err, ErrBounds) {
		t.Fatalf("error = %v, want ErrBounds", err)
	}
}

func TestDecodeStrictJSONRejectsInvalidUTF8(t *testing.T) {
	raw := append([]byte(`{"value":"`), 0xff)
	raw = append(raw, []byte(`"}`)...)
	var got struct {
		Value string `json:"value"`
	}
	if err := DecodeStrictJSON(raw, &got); !errors.Is(err, ErrInvalidEncoding) {
		t.Fatalf("error = %v, want ErrInvalidEncoding", err)
	}
}

func FuzzDecodeStrictJSONNoPanic(f *testing.F) {
	f.Add([]byte(`{"value":"ok"}`))
	f.Add([]byte(`{"value":[[[0]] ]}`))
	f.Add([]byte{0xff})
	f.Add([]byte(`{"value":null} trailing`))
	f.Fuzz(func(t *testing.T, data []byte) {
		var got struct {
			Value any `json:"value"`
		}
		_ = DecodeStrictJSON(data, &got)
	})
}
