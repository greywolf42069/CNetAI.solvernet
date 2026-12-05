# ERC-8525 Specification Review 0001

Date: 2026-12-05  
Target: ERC-8525, FHE Interaction Framework, Draft created 2026-11-28  
Review level: Specification-level review only. The Solidity reference implementation source was not retrieved or audited in this pass. No conformance or security assessment of an implementation is claimed.

## 1. Scope and disposition

ERC-8525 is a relevant draft for describing encrypted-computation workflows. Its strongest contributions are:
- explicit separation of operation admission/execution/result acceptance from disclosure authorization/release;
- separate identities for scopes, key contexts, epochs, policies, programs, views, and evidence;
- explicit distinction between a capability to act and possession of decryption material;
- per-proposition evidence rather than a generic verified flag;
- explicit refusal/failure semantics and fail-closed treatment of unknown conditions;
- acknowledgement that public FHE evaluation material does not confine computation.

Disposition: retain it on the standards watchlist and use it as a comparison document. Do not adopt its interfaces, claim conformance, or treat its reference test case as a security audit.

Primary specification: https://eips.ethereum.org/EIPS/eip-8525

## 2. Strong design ideas worth preserving

### 2.1 Separate operation from disclosure

An operation request binds scope, policy version, key context, epochs, program hash, inputs, requester, executor, nonce, and expiry. A submitted result is explicitly a claim; a separate capability holder accepts or rejects it.

Disclosure is a separate flow with an audience, view, delivery-key hash, validity window, approvals, and holder attestations. The policy is checked again at release time. This is a useful separation: permission to compute is not permission to learn.

### 2.2 Bind views to complete output objects

A view binds a scope, input classes, program hash, output hash, and key context. The specification correctly warns that returning a large ciphertext and trusting the client UI to show only a permitted field is not output minimization. Packed ciphertext slots outside the view must be cleared, isolated, or re-encapsulated.

This is important for SolverNet: disclosure boundaries must be enforced in the produced cryptographic object, not merely in a presentation layer.

### 2.3 Explicit trust declarations

The profile's evaluation class distinguishes homomorphic, mixed, and test-only flows. The conformance statement separately describes base behavior, enforcement, evidence, and records. A mechanism declaration is not a security rating. This is a useful anti-marketing constraint.

### 2.4 Policy and key epochs are separate

The draft correctly treats scope control, key-context control, and key-holder status as distinct roles. It also acknowledges that departed holders retain old shares and that epoch rotation does not retroactively erase old key material.

### 2.5 Evidence is proposition-specific

The draft separates input well-formedness, input constraints, operation correctness, decryption correctness, disclosure authorization, and business acceptance. Evidence recording does not itself transition an operation or disclosure. Preserve this distinction.

## 3. Security and protocol questions for SolverNet

These are review questions and design risks, not confirmed implementation vulnerabilities.

### R1 — Release-quorum liveness after the quorum event

The specification says holders attest first; once the release quorum is reached, the disclosure becomes RELEASED; holders contribute their partial decryptions only after that event. It argues that this prevents an early holder from giving the audience a partial set before the quorum exists.

However, an attestation is a commitment recorded on-chain, not the actual delivery of a usable partial decryption. A holder can attest, help cross the quorum, and then go offline, refuse to contribute, or send an invalid contribution. The disclosure may already be final as RELEASED while the audience still cannot reconstruct the plaintext. The draft notes that incorrect partial decryptions may be undetected without proofs, but the liveness consequence of post-quorum non-delivery deserves explicit treatment.

Questions:
- Is there a bounded contribution deadline after RELEASED?
- Can a non-contributing or invalid-contribution holder be replaced without weakening the threshold?
- Is there a second quorum/availability state distinct from authorization quorum?
- Can the protocol safely retry with alternate holders?
- What objective evidence supports penalties or slashing?
- Does a release become terminal only after the audience can verify a valid reconstruction, rather than at quorum attestation?

SolverNet should distinguish at least AUTHORIZED, QUORUM_COMMITTED, CONTRIBUTIONS_AVAILABLE, and RELEASE_VERIFIED (or equivalent states). Do not collapse authorization, availability, and successful decryption into one RELEASED event.

### R2 — Authorization to accept is not independent verification

The draft makes result acceptance a capability. It does not require that an independent verifier approve the result in every profile. That is intentional flexibility, but consumers can easily misread an accepted object as a correct object.

SolverNet should define separate states/claims:
- admitted by policy;
- submitted by executor;
- accepted by an authorized consumer;
- independently verified under a named mechanism;
- business accepted by the application.

Acceptance should never imply operation correctness unless the exact policy requires and verifies a suitable evidence proposition. The application should be able to reject a result even when it is cryptographically well-formed.

### R3 — The authorizer is a trust root

The ledger asks an authorizer contract whether a subject has a capability. The authorizer is selected by the scope controller. The framework notes that a scope is only as trustworthy as its authorizer.

Consequences:
- a malicious or compromised authorizer can grant excessive operation, acceptance, approval, or audience rights;
- a controller can select an authorizer whose behavior is difficult to inspect or whose dependencies change;
- policy hashes alone do not establish that the authorizer implements the policy document.

SolverNet should require immutable or version-pinned authorizer code, source/build provenance, deterministic policy semantics, explicit dependency disclosure, and tests that compare implementation behavior against a machine-readable policy. Any upgrade or external mutable dependency must be a new explicit trust boundary.

### R4 — Public computation and unauthorized ciphertext transformations

The draft is candid that public evaluation material permits anyone to compute on ciphertexts. The ledger controls which outputs become accepted objects and which objects are released. That is not the same as preventing arbitrary evaluation.

SolverNet must decide whether unadmitted ciphertext transformations are merely harmless wasted compute or can be dangerous because a holder might be tricked into decrypting them. If harmful, holders need a cryptographic origin-binding and release-validation mechanism that they can independently check; a UI or off-chain convention is insufficient.

### R5 — Output composition and repeated-query leakage

The draft acknowledges that views and repeated requests can reveal inputs. A view hash constrains a particular output layout and program, but a policy still needs a global leakage model across views and time.

SolverNet should model:
- differencing across adjacent queries;
- overlapping cohorts and chosen subsets;
- repeated predicates;
- adaptive queries where outputs inform later queries;
- collusion between recipients;
- output precision and rounding;
- metadata/timing/count leakage.

Potential controls include query budgets, minimum cohort sizes, rate limits, privacy accounting, delayed aggregation, output coarsening, or differential privacy where the workload permits it. These controls are not substitutes for cryptographic confidentiality.

### R6 — Input well-formedness is an external obligation

The draft allows profiles to leave input well-formedness as a trust assumption. For private collateral, an invalid or adversarially encoded input can corrupt the result or create an oracle against other inputs.

SolverNet must make input validity an explicit proposition with a mechanism:
- proof that ciphertext encodes a value in a permitted range;
- proof of correct encryption/commitment relation;
- authenticated source or credential where the application requires provenance;
- explicit declared/trusted-input mode, visibly weaker than proven validity.

### R7 — Partial decryption correctness

The draft notes that malicious partial decryptions may make release fail or alter output, and that proof of correct contribution may be absent. A threshold count does not prove share correctness.

For any selected threshold scheme, determine:
- whether publicly verifiable decryption shares are available;
- whether each contribution can be proven correct;
- how malformed shares are detected and excluded;
- whether robustness is guaranteed against a stated number of malicious holders;
- whether denial-of-service by withholding can be tolerated;
- how the audience verifies the final plaintext against the ciphertext/object commitment.

### R8 — Reorg/finality and irreversible release

The draft warns that a holder contributing before the quorum block is final can release against a state later removed by a reorganization. SolverNet must define chain-specific finality assumptions and require holders to wait before releasing irreversible plaintext. The economic model must not treat an on-chain authorization as equivalent to completed delivery.

### R9 — Metadata privacy is limited

Committed records hide record contents only if commitments are correctly salted and the off-chain records are available to authorized auditors. They do not hide timing, and open records reveal participant relationships. SolverNet's network privacy architecture must account for ledger metadata, relayer identity, transaction timing, and off-chain traffic correlation separately.

## 4. Resource economy integration

ERC-8525 explicitly leaves work accounting and payment to other systems. It says operation/evidence records may be read by systems that account for work, but whether work was wanted, useful, or paid is outside its scope.

That is a clean separation. SolverNet should not overload the cryptographic interaction ledger with the full resource marketplace.

Proposed separation:
- Capability/compute protocol: defines authorized job, protected inputs, program, outputs, evidence, disclosure.
- Resource market: quotes, provider selection, reservation, escrow, deadlines, metering, disputes, settlement.
- Provider identity/quality: measured capacity, reliability history, correlated-operator risk, security profile.
- Application acceptance: whether the result is useful for the buyer's actual task.

A job should bind to the exact compute request and required evidence policy, but payment should use a separate settlement state machine. For example, provider payment can require a verified job completion claim, while buyer acceptance or challenge windows govern final release of escrow. The correct policy depends on the workload; a long-running FHE job, a ZK proof job, and a streaming inference job have different metering and failure semantics.

Do not pay merely for a provider's on-chain attestation that it started or completed work. Metering needs verifiable units or an explicitly trusted measurement mechanism.

## 5. Test cases to require before any SolverNet implementation

1. Executor submits a result for a different program hash.
2. Executor substitutes an input or changes the input order.
3. Result acceptor colludes with executor and accepts a wrong result.
4. Authorizer grants a capability contrary to the published policy.
5. Authorizer code or dependency changes after policy activation.
6. A packed ciphertext contains hidden values outside the declared view.
7. A recipient combines two individually permitted views to recover a forbidden value.
8. Repeated and adaptive queries reconstruct a protected input.
9. A holder attests to release then withholds its partial decryption.
10. A holder supplies a malformed or malicious partial decryption.
11. A quorum is reached, then the chain reorganizes before finality.
12. A departed holder retains old shares and decrypts an old object outside the ledger.
13. A new epoch is opened but old objects are not correctly converted.
14. A ciphertext is transformed outside the ledger and a holder is asked to release it.
15. The object locator serves bytes that do not match the committed object.
16. An unknown profile, key epoch, policy version, program, or mechanism is treated as success.
17. A provider reports completion but supplies no verifiable resource measurement.
18. Provider collusion/Sybil identities make a committee appear more independent than it is.

## 6. What is not established by this review

- No Solidity implementation has been audited.
- No test suite has been independently run.
- No FHE scheme or parameter set has been selected.
- No claim is made that ERC-8525 has a vulnerability; R1-R9 are design questions and risks for review.
- No claim of ERC-8525 conformance is made for SolverNet.
- No resource market, payment token, fee, or slashing system has been selected.

## 7. References

- ERC-8525 specification: https://eips.ethereum.org/EIPS/eip-8525
- EIP/ERC draft mirror: https://ercs.ethereum.org/ERCS/erc-8525
- NIST Privacy-Enhancing Cryptography / FHE: https://csrc.nist.gov/Projects/pec/fhe
