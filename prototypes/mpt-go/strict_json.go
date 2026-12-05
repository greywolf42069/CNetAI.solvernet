package mpt

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

const MaxFixtureJSONBytes = 4 << 20
const MaxJSONDepth = 64

var (
	ErrDuplicateJSONKey = errors.New("duplicate JSON object key")
	ErrTrailingJSON     = errors.New("trailing data after JSON value")
)

func scanJSONValue(dec *json.Decoder, depth int) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	if depth >= MaxJSONDepth {
		return fmt.Errorf("%w: JSON nesting exceeds %d", ErrBounds, MaxJSONDepth)
	}
	switch delim {
	case '{':
		seen := make(map[string]struct{})
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("JSON object key is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("%w: %q", ErrDuplicateJSONKey, key)
			}
			seen[key] = struct{}{}
			if err := scanJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil {
			return err
		}
		if end != json.Delim('}') {
			return errors.New("unterminated JSON object")
		}
	case '[':
		for dec.More() {
			if err := scanJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil {
			return err
		}
		if end != json.Delim(']') {
			return errors.New("unterminated JSON array")
		}
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", delim)
	}
	return nil
}

// DecodeStrictJSON bounds input, rejects duplicate keys and trailing values,
// and rejects fields not represented by dst. It is a transport parser, not a
// substitute for semantic validation or the versioned JSON Schema.
func DecodeStrictJSON(data []byte, dst any) error {
	if len(data) > MaxFixtureJSONBytes {
		return fmt.Errorf("%w: JSON input exceeds %d bytes", ErrBounds, MaxFixtureJSONBytes)
	}
	if !utf8.Valid(data) {
		return fmt.Errorf("%w: JSON input is not valid UTF-8", ErrInvalidEncoding)
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return fmt.Errorf("%w: root must be a JSON object", ErrInvalidEncoding)
	}
	scanner := json.NewDecoder(bytes.NewReader(data))
	if err := scanJSONValue(scanner, 0); err != nil {
		return err
	}
	if _, err := scanner.Token(); err != io.EOF {
		if err == nil {
			return ErrTrailingJSON
		}
		return err
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			return ErrTrailingJSON
		}
		return err
	}
	return nil
}
