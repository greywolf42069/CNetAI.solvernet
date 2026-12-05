package mpt

import (
	"errors"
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
