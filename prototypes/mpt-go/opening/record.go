package opening

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

var ErrStoredRecord = errors.New("opening: invalid stored record")

const (
	storedRecordFormat uint16 = 1
	maxStoredRecordBytes = 16 << 20
	maxStoredCiphertextBytes = 8 << 20
	maxStoredWrappedKeyBytes = 1 << 20
	maxStoredNonceBytes = 64
)

var storedRecordMagic = [8]byte{'C', 'S', 'O', 'L', 'V', 'O', 'P', 'N'}

// StoredOpening is the complete non-plaintext persistence object. Context and
// wrapped-key metadata are untrusted when decoded; callers must compare Context
// with independently expected identity and authenticate via Open/DEKWrapper.
type StoredOpening struct {
	StorageGeneration uint64
	Context Context
	Sealed Sealed
	WrappedDEK WrappedDEK
}

// MarshalBinary emits a canonical, versioned, bounded binary representation.
// It provides framing, not authenticity, confidentiality, freshness, or
// rollback protection; those come from the cryptographic and storage layers.
func (r StoredOpening) MarshalBinary() ([]byte, error) {
	if r.StorageGeneration == 0 { return nil, ErrStoredRecord }
	if _, err := r.Context.AssociatedData(); err != nil {
		return nil, ErrStoredRecord
	}
	if len(r.Sealed.Nonce) == 0 || len(r.Sealed.Nonce) > maxStoredNonceBytes ||
		len(r.Sealed.Ciphertext) == 0 || len(r.Sealed.Ciphertext) > maxStoredCiphertextBytes ||
		r.WrappedDEK.KeyID == "" || len(r.WrappedDEK.KeyID) > 65535 ||
		r.WrappedDEK.KeyEpoch == 0 || len(r.WrappedDEK.Blob) == 0 ||
		len(r.WrappedDEK.Blob) > maxStoredWrappedKeyBytes {
		return nil, ErrStoredRecord
	}

	var b bytes.Buffer
	b.Grow(256 + len(r.Context.RecordID) + len(r.Context.OwnerID) + len(r.Context.ApplicationDomain) + len(r.Sealed.Nonce) + len(r.Sealed.Ciphertext) + len(r.WrappedDEK.KeyID) + len(r.WrappedDEK.Blob))
	b.Write(storedRecordMagic[:])
	writeU16(&b, storedRecordFormat)
	writeU64(&b, r.StorageGeneration)
	writeU16(&b, r.Context.RecordVersion)
	if err := writeString16(&b, r.Context.RecordID); err != nil { return nil, ErrStoredRecord }
	if err := writeString16(&b, r.Context.OwnerID); err != nil { return nil, ErrStoredRecord }
	if err := writeString16(&b, r.Context.ApplicationDomain); err != nil { return nil, ErrStoredRecord }
	b.Write(r.Context.OperationHash[:])
	b.Write(r.Context.ClaimSchemaHash[:])
	b.Write(r.Context.PolicySchemaHash[:])
	b.Write(r.Context.DataCommitment[:])
	b.Write(r.Context.PolicyCommitment[:])
	writeU64(&b, r.Context.ContentKeyEpoch)
	if err := writeBytes16(&b, r.Sealed.Nonce); err != nil { return nil, ErrStoredRecord }
	if err := writeBytes32(&b, r.Sealed.Ciphertext); err != nil { return nil, ErrStoredRecord }
	if err := writeString16(&b, r.WrappedDEK.KeyID); err != nil { return nil, ErrStoredRecord }
	writeU64(&b, r.WrappedDEK.KeyEpoch)
	if err := writeBytes32(&b, r.WrappedDEK.Blob); err != nil { return nil, ErrStoredRecord }
	if b.Len() > maxStoredRecordBytes { return nil, ErrStoredRecord }
	return b.Bytes(), nil
}

// DecodeStoredOpeningFor additionally requires the decoded record identity
// and all authenticated context fields to match an independently supplied
// expected context. Prefer this at a storage boundary over trusting metadata
// read from the record itself.
func DecodeStoredOpeningFor(encoded []byte, expected Context) (StoredOpening, error) {
	var zero StoredOpening
	expectedAAD, err := expected.AssociatedData()
	if err != nil { return zero, ErrStoredRecord }
	record, err := DecodeStoredOpening(encoded)
	if err != nil { return zero, err }
	actualAAD, err := record.Context.AssociatedData()
	if err != nil || !bytes.Equal(expectedAAD, actualAAD) {
		return zero, ErrStoredRecord
	}
	return record, nil
}

// DecodeStoredOpening rejects unknown versions, oversized lengths, truncation,
// and trailing bytes before returning an object for cryptographic validation.
func DecodeStoredOpening(encoded []byte) (StoredOpening, error) {
	var out StoredOpening
	if len(encoded) == 0 || len(encoded) > maxStoredRecordBytes { return out, ErrStoredRecord }
	rd := bytes.NewReader(encoded)
	var magic [8]byte
	if _, err := io.ReadFull(rd, magic[:]); err != nil || magic != storedRecordMagic { return out, ErrStoredRecord }
	format, err := readU16(rd)
	if err != nil || format != storedRecordFormat { return out, ErrStoredRecord }
	if out.StorageGeneration, err = readU64(rd); err != nil || out.StorageGeneration == 0 { return StoredOpening{}, ErrStoredRecord }
	if out.Context.RecordVersion, err = readU16(rd); err != nil { return StoredOpening{}, ErrStoredRecord }
	if out.Context.RecordID, err = readString16(rd); err != nil { return StoredOpening{}, ErrStoredRecord }
	if out.Context.OwnerID, err = readString16(rd); err != nil { return StoredOpening{}, ErrStoredRecord }
	if out.Context.ApplicationDomain, err = readString16(rd); err != nil { return StoredOpening{}, ErrStoredRecord }
	for _, dst := range [][]byte{out.Context.OperationHash[:], out.Context.ClaimSchemaHash[:], out.Context.PolicySchemaHash[:], out.Context.DataCommitment[:], out.Context.PolicyCommitment[:]} {
		if _, err := io.ReadFull(rd, dst); err != nil { return StoredOpening{}, ErrStoredRecord }
	}
	if out.Context.ContentKeyEpoch, err = readU64(rd); err != nil { return StoredOpening{}, ErrStoredRecord }
	if out.Sealed.Nonce, err = readBytes16(rd, maxStoredNonceBytes); err != nil { return StoredOpening{}, ErrStoredRecord }
	if out.Sealed.Ciphertext, err = readBytes32(rd, maxStoredCiphertextBytes); err != nil { return StoredOpening{}, ErrStoredRecord }
	if out.WrappedDEK.KeyID, err = readString16(rd); err != nil { return StoredOpening{}, ErrStoredRecord }
	if out.WrappedDEK.KeyEpoch, err = readU64(rd); err != nil { return StoredOpening{}, ErrStoredRecord }
	if out.WrappedDEK.Blob, err = readBytes32(rd, maxStoredWrappedKeyBytes); err != nil { return StoredOpening{}, ErrStoredRecord }
	if rd.Len() != 0 { return StoredOpening{}, ErrStoredRecord }
	if _, err := out.Context.AssociatedData(); err != nil { return StoredOpening{}, ErrStoredRecord }
	if len(out.Sealed.Nonce) == 0 || len(out.Sealed.Ciphertext) == 0 ||
		out.WrappedDEK.KeyID == "" || out.WrappedDEK.KeyEpoch == 0 || len(out.WrappedDEK.Blob) == 0 {
		return StoredOpening{}, ErrStoredRecord
	}
	return out, nil
}

func writeU16(w io.Writer, v uint16) { var b [2]byte; binary.BigEndian.PutUint16(b[:], v); _, _ = w.Write(b[:]) }
func writeU64(w io.Writer, v uint64) { var b [8]byte; binary.BigEndian.PutUint64(b[:], v); _, _ = w.Write(b[:]) }
func writeString16(w io.Writer, s string) error { return writeBytes16(w, []byte(s)) }
func writeBytes16(w io.Writer, p []byte) error {
	if len(p) > 65535 { return ErrStoredRecord }
	writeU16(w, uint16(len(p)))
	_, err := w.Write(p)
	return err
}
func writeBytes32(w io.Writer, p []byte) error {
	if uint64(len(p)) > uint64(^uint32(0)) { return ErrStoredRecord }
	var b [4]byte; binary.BigEndian.PutUint32(b[:], uint32(len(p)))
	if _, err := w.Write(b[:]); err != nil { return err }
	_, err := w.Write(p)
	return err
}
func readU16(r io.Reader) (uint16, error) { var b [2]byte; _, err := io.ReadFull(r,b[:]); return binary.BigEndian.Uint16(b[:]),err }
func readU64(r io.Reader) (uint64, error) { var b [8]byte; _, err := io.ReadFull(r,b[:]); return binary.BigEndian.Uint64(b[:]),err }
func readString16(r *bytes.Reader) (string,error) { p,err:=readBytes16(r,65535); return string(p),err }
func readBytes16(r *bytes.Reader, max int) ([]byte,error) {
	n,err:=readU16(r); if err!=nil{return nil,err}
	if int(n)>max || int(n)>r.Len(){return nil,fmt.Errorf("%w: invalid 16-bit field length",ErrStoredRecord)}
	p:=make([]byte,int(n)); _,err=io.ReadFull(r,p); return p,err
}
func readBytes32(r *bytes.Reader, max int) ([]byte,error) {
	var b [4]byte; if _,err:=io.ReadFull(r,b[:]);err!=nil{return nil,err}
	n:=binary.BigEndian.Uint32(b[:])
	if uint64(n)>uint64(max) || uint64(n)>uint64(r.Len()){return nil,fmt.Errorf("%w: invalid 32-bit field length",ErrStoredRecord)}
	p:=make([]byte,int(n)); _,err:=io.ReadFull(r,p); return p,err
}
