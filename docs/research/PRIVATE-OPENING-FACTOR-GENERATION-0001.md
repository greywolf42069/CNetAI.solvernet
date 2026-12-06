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

This code does not protect factors at rest or in transit. It does not bind openings to owner, tenant, application domain, operation hash, schema identities, commitments, or key epoch. It does not define access control, backup/recovery, deletion, rotation, or audit semantics. It is not called by the MPT proof adapter or any production service.

Next, define a narrow storage/envelope interface and adversarially test its context binding, corruption handling, recovery, and rotation with test doubles. Only after those boundaries are reviewed should a concrete AEAD/KMS/HSM provider or service runtime be selected. Never route raw factors through logs, traces, metrics, command arguments, public proof inputs, or ordinary queue payloads.
