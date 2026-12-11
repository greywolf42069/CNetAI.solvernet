# Native Block Store: Format V1 (Research Proposal)

- Status: Draft research specification
- Date: 2026-12-06
- Parent decision: ADR-0008
- Compatibility: no deployed format; no compatibility promise yet

## 1. Scope

This document proposes a minimal immutable-object envelope. It is intentionally smaller than a block format: it identifies and validates typed objects without choosing consensus, execution, encryption, or storage backend semantics.

No production implementation currently consumes this format.

## 2. Canonical object envelope

Version 1 envelope bytes are:

| Offset | Width | Field | Rule |
|---:|---:|---|---|
| 0 | 8 | Magic | ASCII `SLVOBJ\0\1` |
| 8 | 2 | Object type | Unsigned big-endian; assigned values below |
| 10 | 2 | Flags | Unsigned big-endian; must be zero in V1 |
| 12 | 4 | Payload length | Unsigned big-endian byte count |
| 16 | N | Payload | Exactly the declared number of bytes |

The envelope has a 16-byte fixed header. V1 decoders reject any trailing bytes after the payload and any input shorter than 16 bytes.

The payload is the canonical encoding for the selected object type. The envelope does not make a non-canonical payload canonical; each type has its own strict decoder.

## 3. Object type registry (initial assignments)

| Value | Name | Payload status |
|---:|---|---|
| 1 | CanonicalRecord | Existing journal record proposal |
| 2 | Checkpoint | Not yet specified |
| 3 | EpochManifest | Not yet specified |
| 4 | ExecutionProfile | Not yet specified |
| 5 | PayloadManifest | Not yet specified |
| 6 | PayloadChunk | Opaque bytes in V1 |
| 7 | StateSnapshot | Not yet specified |
| 8 | StateDelta | Not yet specified |
| 9 | EvidenceBundle | Not yet specified |
| 10 | InstanceManifest | Not yet specified |
| 11 | DisclosurePackage | Not yet specified |
| 12 | AvailabilityReceipt | Not yet specified |

Unassigned values are invalid in V1. Assignments are permanent once V1 is frozen. A future incompatible registry uses a new envelope version.

## 4. Object identifier

The proposed V1 identifier is:

`SHA-256("SOLVERNET/OBJECT/V1\\0" || envelopeBytes)`

The domain string includes exactly one terminal NUL byte. The identifier is 32 bytes. This proposal deliberately uses SHA-256 because the current journal prototype already uses it; it is not a final post-quantum hash decision.

Object IDs are not authorization tokens and do not prove availability, consensus acceptance, or semantic validity.

## 5. Decoder requirements

A conforming V1 decoder must:
- check magic and version before interpreting fields;
- reject unknown object types and non-zero flags;
- reject payload lengths above a configured hard maximum before allocation;
- require exact equality between declared and actual payload length;
- reject trailing bytes;
- use checked arithmetic for all offsets and lengths;
- avoid allocating based solely on untrusted length fields;
- validate type-specific payloads after envelope validation;
- return typed errors without panics on arbitrary input.

The initial implementation should expose a configurable maximum payload size, with a conservative default chosen from measurements. The maximum is an implementation resource policy, not a change to the encoding.

## 6. Canonicality rules

- All integers are unsigned big-endian unless the object schema explicitly states otherwise.
- Fixed-width digests are raw bytes, never hex strings.
- Optional values use explicit tagged encodings; zero values must not ambiguously mean both absent and present.
- Lists preserve order and include a bounded item count.
- Maps, if introduced, sort keys by their canonical byte representation and reject duplicates.
- Text fields specify UTF-8 validity and normalization policy; opaque identifiers should preferably use restricted ASCII grammars.
- No decoder silently repairs, normalizes, or re-encodes malformed input.

## 7. Open decisions before freezing V1

1. Whether the envelope carries a hash-suite ID or fixes SHA-256 for the entire V1 namespace.
2. Maximum payload size and chunk size, based on resource measurements.
3. Whether compression is forbidden in the base envelope and represented as a payload-manifest transform.
4. Exact canonical schemas for checkpoint, epoch, evidence, and instance manifests.
5. Whether object IDs include the envelope or only canonical typed payload bytes. This draft chooses envelope inclusion.
6. Whether the storage API returns mmap/stream handles or bounded byte slices.
7. Whether instance IDs use a separate domain and hash suite from object IDs.

## 8. Required test vectors

Before any implementation is called conforming, publish vectors for:
- each assigned type;
- empty and maximum permitted payloads;
- unknown type and non-zero flags;
- truncated header and payload;
- declared length shorter and longer than actual bytes;
- trailing bytes;
- integer boundary values;
- byte-identical encoding across supported architectures;
- object-ID domain separation;
- malformed and adversarial fuzz corpus.

## 9. Security boundary

A valid envelope establishes only that bytes satisfy the V1 framing rules and that their object ID matches those bytes. It does not establish the truth of the payload, the authority of its creator, the validity of an execution, the availability of data elsewhere, or the confidentiality of any content.
