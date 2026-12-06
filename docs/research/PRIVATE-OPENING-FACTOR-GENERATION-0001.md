# Private opening factor generation prototype 0001

**Status:** isolated Go prototype; not an accepted production profile.

## Purpose

The commitment-profile tests already prove that the synthetic claim and policy openings recompute the expected commitments and reject mutations. Their factor values are deterministic fixture inputs. They do not establish a production entropy source or test runtime factor generation.

This prototype adds one narrow operation: obtain a nonzero data blinding factor and a separate nonzero policy blinding factor from Go's operating-system-backed cryptographic random source. It deliberately does not implement persistence, envelope encryption, KMS/HSM integration, proof-job transport, or a network service.

## Implementation boundary

Location: `prototypes/mpt-go/opening/factors.go`.

- `GenerateFactors` reads two independent 32-byte draws from `crypto/rand.Reader`.
- The second factor is sampled separately; it is not derived from, copied from, or reused as the first factor.
- An all-zero factor is rejected. The implementation makes at most eight complete draws for each factor before failing closed.
- A repeated policy factor equal to the data factor is rejected and retried, also with a bounded attempt count. This is a defensive collision check, not evidence of statistical independence or entropy quality.
- Any read error aborts the complete operation. Partial material is cleared before returning; there is no weak, deterministic, or time-based fallback.
- The test-only reader injection is unexported. Callers cannot pass an arbitrary reader through the exported convenience API.
- `Factors.Destroy` overwrites the caller-owned arrays. Go does not guarantee secure erasure of compiler, allocator, stack, swap, or crash-dump copies; this is best-effort hygiene only.

The 256-bit width is a representation size, not a claim that the source provides 256 bits of min-entropy. The OS/runtime entropy path, platform behavior, VM snapshot and fork behavior, and operational environment still require review for any production deployment.

## Adversarial test coverage

`factors_test.go` exercises:

1. Two distinct 32-byte draws are consumed.
2. All-zero draws are retried and accepted only after a nonzero draw.
3. Reuse of the data factor as the policy factor is retried.
4. Entropy-source failure aborts without returning partial factors.
5. Repeated all-zero draws for either factor exhaust the bounded retry and fail closed.
6. Repeated policy-factor collisions exhaust the bounded retry and fail closed.
7. A nil entropy source is rejected.
8. Concurrent calls through the OS random source return nonzero, non-identical factor pairs.
9. Caller-owned arrays are overwritten by `Destroy`.

The concurrent uniqueness test is a regression check, not a statistical RNG test. The deterministic reader tests validate control flow and failure semantics, not entropy.

## Explicit non-claims and next gate

Factor generation alone does not protect factors at rest or in transit. The separate envelope experiment now binds openings to a stable record ID, owner, application domain, operation hash, schema identities, commitments, record version, and content-key epoch. The package still does not define production access control, durable backup/recovery, deletion, operational rotation, or audit semantics. It is not called by the MPT proof adapter or any production service.

Next, design a durable storage/recovery test adapter with restart, atomic-write, corruption, rollback, and deletion semantics. Only after those boundaries are reviewed should a concrete AEAD/KMS/HSM provider or service runtime be selected. Never route raw factors through logs, traces, metrics, command arguments, public proof inputs, or ordinary queue payloads.


## Context-bound envelope experiment

A second isolated package increment now exists in `opening/envelope.go`. It accepts a caller-supplied Go `cipher.AEAD` implementation and authenticates a canonical associated-data encoding containing:

- record format version;
- stable record identifier, owner/tenant identifier, and application domain (length-prefixed);
- operation hash;
- claim and policy schema hashes;
- data and policy commitments;
- **content-key epoch**.

The epoch is deliberately named `ContentKeyEpoch`, not a generic wrapping-key epoch. It identifies the encryption epoch of the ciphertext. A KEK rewrap must not silently change this AAD field: the wrapped-DEK metadata and its key-service context need a separately specified integrity contract so that KEK rotation can preserve the ciphertext and commitments.

The tests instantiate AES-GCM with fixed synthetic test keys solely as an authenticated-encryption test vehicle. This does **not** select AES-GCM, define production nonce limits, choose a key hierarchy, or implement KMS/HSM wrapping. Production callers must supply a reviewed AEAD and key lifecycle; the prototype does not construct or persist keys.

Adversarial tests cover round-trip, every AAD field mutation (including stable record ID), cross-owner and cross-commitment substitution, same-owner/same-commitment cross-record swaps, nonce/ciphertext/tag mutation, truncated envelope fields, nonce-source failure, variable-length field ambiguity, and content-key epoch encoding. The nonce-source injection is unexported and exists only for deterministic failure testing.

The test suite now also exercises a DEK rotation: the same opening plaintext is re-encrypted under a new DEK with an incremented content-key epoch, while both commitments remain unchanged; old key/context combinations cannot open the rotated ciphertext. This is a test-level lifecycle proof, not a production rotation service. The package still does not implement a durable storage adapter, provider-defined wrapped-DEK format, access-control service, recovery workflow, deletion, or telemetry redaction.


## Wrapped-DEK rotation boundary experiment

The package now defines a narrow `DEKWrapper` interface and `RewrapDEK` operation in `opening/wrap.go`. The wrapper returns an opaque blob plus a key identifier and wrapping-key epoch. The interface contract requires the provider adapter to authenticate the supplied record context and its own key ID/epoch; no KMS/HSM provider or wire format is implemented.

A test-only in-memory wrapper uses synthetic AES-GCM keys to exercise the contract. Tests verify that KEK rewrapping changes only wrapped-DEK metadata/blob while preserving the exact opening ciphertext, content-key epoch, and both commitments. They also reject wrong-context use, key-ID substitution, epoch substitution, malformed input metadata, empty unwrapped DEKs, and destination-wrapper failure. The test wrapper is not production key management and its fixed synthetic keys/nonces are not suitable outside tests.

The distinction is now explicit:

- **KEK rewrap:** same DEK, same opening ciphertext, same content-key epoch, same commitments; only wrapped-key blob and wrapping-key metadata change.
- **DEK rotation:** same opening plaintext and commitments, but a new DEK and new ciphertext; content-key epoch advances.
- **Blinding-factor rotation:** new factors and new commitments; this is a protocol/capability migration.

A separate test proves DEK rotation semantics: new DEK, new ciphertext, incremented content-key epoch, same plaintext and commitments, and rejection under old-key or old-epoch contexts. This remains a test harness rather than an operational rotation workflow. Durable storage and recovery are not implemented.


## Versioned stored-record codec experiment

`opening/record.go` adds a bounded, deterministic binary codec for a complete stored-opening object: authenticated context, nonce/ciphertext, and opaque wrapped-DEK metadata. The decoder rejects unknown format versions, malformed magic, truncated fields, oversized declared lengths, missing required fields, zero storage generation, and trailing bytes. The serialized storage generation is an untrusted CAS hint, not an authenticated anti-rollback counter; only an independent monotonic anchor can establish freshness. `DecodeStoredOpeningFor` additionally requires every decoded context field to match an independently supplied expected context before returning the record. Round-trip tests require byte-for-byte canonical re-encoding and then authenticate the decoded ciphertext with the context. A dedicated CI fuzz target exercises arbitrary decoder input.

This codec is framing only. It does not provide integrity for serialized metadata, freshness, rollback protection, atomic persistence, access control, or recovery. The decoded context is untrusted and must be checked against independently expected record identity; the opening AEAD and provider wrapper must authenticate their respective contexts. The opaque wrapped blob remains provider-defined. No durable storage adapter has been selected.
