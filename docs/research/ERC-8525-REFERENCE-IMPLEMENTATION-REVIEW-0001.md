# ERC-8525 Reference Implementation: First-Pass Code Review

Date: 2026-12-05

## Review status

This is a bounded static review of the public reference repository, not a security audit, formal verification, or independent reproduction of the test suite. No source was copied into SolverNet. No Solidity compilation, Foundry test run, OpenFHE execution, fuzzing, or mutation testing was performed for this note.

The purpose is to replace the earlier specification-only review with source-grounded findings and concrete adversarial test requirements.

## Source provenance

Repository: https://github.com/garyyang-finchip/fhe-interaction-framework

Reviewed source revision: 2bf5d6e018c9bb98cecf7d835a3fb7ea06b874ed (main as observed 2026-12-05; latest repository commit returned by GitHub at review time).

Relevant source blob SHAs:

| Path | Blob SHA |
|---|---|
| assets/erc-8525/contracts/FHEIFLedger.sol | ba77d7d23d77a0bea9d5bcd438af10cc4b1a3d51 |
| assets/erc-8525/contracts/interfaces/FHEIFTypes.sol | a4923d96eeb9bb13c9e0479d6dbf36f41420a74e |
| test/FHEIFDisclosures.t.sol | 03ada64aa5f01f793fc9adfc739ea93b43b452a4 |
| test/FHEIFBase.sol | 54eada07ee66faaf9fa0182fab1cff25349bd408 |
| backend/loop.py | 3a43000c532bc45062635dc0a2b5d6c3d876251a |
| backend/fheif/worker.py | ddb3ba961be70752b4ee6fabaadbe8ab9c9a09df |
| backend/fheif/bfv.py | f6c7a8489e90e58316e8e58bdd94f8f744be5e37 |
| backend/fheif/delivery.py | 6d1f4570b688cf5bbc475fcfde6a3ba33a409619 |
| backend/README.md | 7932048c63941a84c11c901ac4aa4342d34cbf6a |

The repository README describes a draft framework, a reference implementation, a 133-test Foundry suite, and an example backend. Those are author-reported repository claims; this review did not independently execute them.

## Scope examined

- Solidity disclosure state transitions in FHEIFLedger.sol.
- Disclosure tests in FHEIFDisclosures.t.sol.
- Test epoch setup in FHEIFBase.sol.
- The example backend's release orchestration, holder contribution, serialization, partial decryption and fusion paths.
- Backend README statements about threshold shape and known limitations.

The registry and grant authorizer were located but were not given a complete line-by-line review in this pass. No claim is made that the entire Solidity system has been audited.

## Finding 1: RELEASED means quorum attestations, not completed plaintext delivery

Classification: semantic / liveness boundary; confirmed by source inspection.

In FHEIFLedger.attestRelease, the ledger records a holder attestation and changes the disclosure state to RELEASED once the epoch's releaseQuorum is reached. The ledger does not receive, validate, or record the corresponding off-chain partial-decryption contribution. The state machine has no later state for contributions collected, shares verified, fusion completed, or plaintext successfully delivered.

The example backend then treats RELEASED as the gate to contribution. Its release routine first asks every configured holder to attest, then asks every holder to produce a partial, then fuses all contributions for the audience.

Therefore RELEASED is a statement about on-chain authorization/attestation quorum. It is not evidence that the audience has received a decryptable result. Any API, UI, payment rule, or downstream protocol that interprets RELEASED as successful delivery would overstate what the ledger proves.

Required distinction for SolverNet:
- DISCLOSURE_AUTHORIZED
- RELEASE_QUORUM_REACHED
- CONTRIBUTIONS_COLLECTED
- CONTRIBUTIONS_VERIFIED
- PLAINTEXT_RECONSTRUCTED
- DELIVERY_CONFIRMED (only where meaningful and independently evidenced)

Do not collapse these into one boolean or one terminal status.

## Finding 2: the demonstrated 3-of-3 release has no post-quorum withholding recovery

Classification: liveness / availability limitation; confirmed for the example configuration.

The test fixture initializes the epoch with releaseQuorum = 3 and three holders. The backend README states that all holders are needed to decrypt. The live example's release path gathers every holder's partial and fuses the full set.

A holder can attest, help the ledger reach RELEASED, and then disappear, withhold its partial, or fail during partial decryption. In the demonstrated 3-of-3 configuration, the audience cannot reconstruct the plaintext without that holder. The ledger has already entered RELEASED and has no contribution timeout, replacement-holder protocol, alternate quorum, retry state, or recovery transition.

This is not necessarily a defect in a deliberately chosen n-of-n policy: n-of-n can be an intentional safety/availability tradeoff. It is a design limitation that must be explicit and must not be described as robust threshold availability.

Before adopting a release protocol, SolverNet must choose and document:
- the corruption threshold t and total holder count n;
- whether reconstruction is t-of-n or n-of-n;
- whether the same threshold governs authorization and cryptographic reconstruction;
- how unavailable or malicious holders are excluded or replaced;
- what happens when a quorum attests but reconstruction does not complete;
- whether a disclosure can be retried without weakening its audience, object, view, policy, or epoch bindings.

A numeric releaseQuorum field alone does not prove that the cryptographic backend can reconstruct from that many shares.

## Finding 3: the example does not prove partial-decryption correctness

Classification: explicitly declared limitation; confirmed by source inspection and the repository's own conformance description.

The BFV backend calls OpenFHE multiparty partial-decryption functions and later combines the resulting plaintext contributions. The worker's fusion path catches an exception and returns values = null; it does not verify a proof that each submitted contribution was correctly generated from the named holder's share for the named ciphertext.

The backend README explicitly says that proofs of correct partial decryption are not implemented. The specification's own example conformance statement also declares this absence.

Consequences:
- malformed contributions may make reconstruction fail;
- the recipient has no proof object establishing that each contribution is correct;
- the example does not establish robustness against a malicious holder;
- successful fusion alone must not be advertised as proof that every holder followed the protocol.

A production profile needs a scheme-specific answer: verifiable decryption shares, robust threshold decryption, or another independently justified mechanism. The mechanism must detect invalid contributions and define whether a malicious share causes safe abort, can be excluded, or can bias the reconstructed plaintext. Noise flooding is a privacy technique; it is not, by itself, a proof of share correctness.

## Finding 4: the backend contribution envelope is not self-binding

Classification: integration hardening requirement; confirmed in the inspected example serialization path.

The example's partial-decryption function serializes the returned partial ciphertexts as a packed object. The packed object framing identifies the ciphertext list, but the contribution bytes themselves do not carry an authenticated envelope binding them to all of:
- disclosure identifier;
- protected-object commitment;
- key-context identifier and epoch;
- holder identity and share index;
- lead/main contribution role;
- crypto profile and parameter/version identifier;
- request nonce or one-time contribution identifier.

The demo coordinates these values in its local process and directory layout. A distributed deployment cannot rely on that local orchestration as a cryptographic binding. Sealed-box delivery encrypts a contribution to the audience's delivery key, but recipient-only encryption is not sender authentication and does not prove which holder produced the enclosed bytes.

SolverNet should require a canonical, authenticated contribution envelope. The recipient must verify every binding before passing a share to the threshold library. Replay, substitution, cross-object mixing, wrong-epoch shares, duplicate shares, and wrong-holder claims must fail closed.

## Finding 5: the backend's delivery gate checks RELEASED, not the holder's own attestation

Classification: conditional conformance gap; requires an explicit test and design clarification.

The example backend's deliver routine checks that the disclosure state is RELEASED and then produces a partial for the supplied holder. It does not independently check the ledger's hasAttested(disclosureId, holder) record.

The example release orchestration attests every holder before calling deliver, so this is not exercised as a failure in the happy path. But the ledger permits release after releaseQuorum attestations, and the backend function itself does not enforce that the particular contributing holder attested. If a profile permits releaseQuorum < total holders, the implementation's intended relationship between attestation and contribution becomes ambiguous.

Decide whether every contributing holder must personally attest, or whether quorum attestation authorizes a wider set of holders to contribute. Then encode that rule in the backend and tests. If personal attestation is required, check the holder's attestation against the exact disclosure before partial decryption.

## Adversarial tests required before reuse

1. A holder attests, then terminates permanently before producing a partial. Confirm the ledger state and audience-visible outcome; test timeout and recovery.
2. A holder attests, then withholds after other holders reach quorum.
3. A holder returns malformed serialized partial-decryption bytes.
4. A holder returns a syntactically valid but incorrect partial contribution.
5. A contribution from another object is substituted.
6. A contribution from another key epoch or profile is substituted.
7. A contribution is replayed into a second disclosure for the same object.
8. A contribution is attributed to the wrong holder or share index.
9. A contribution is duplicated while another holder's contribution is omitted.
10. releaseQuorum is lower than the holder count; test whether non-attesting holders may contribute and whether the threshold backend can actually reconstruct from the configured subset.
11. The chain reorgs after the quorum event but before off-chain contribution and delivery.
12. The recipient receives fewer than the reconstruction threshold and must not treat partial output as success.
13. One holder colludes with the requester or executor and supplies a contribution for a different ciphertext/program result.
14. The delivery key is replaced, malformed, or controlled by an unintended audience; confirm request binding and recipient behavior.

## What this review does not establish

- No confirmed exploitable Solidity vulnerability is reported in this pass.
- No independent validation of the claimed Foundry test count or pass status.
- No review of all registry, authorizer, signature, policy-version, epoch-carryover, or anchoring paths.
- No cryptanalysis of OpenFHE or the selected BFV parameters.
- No claim that the backend's current threshold scheme supports arbitrary t-of-n reconstruction.
- No claim that the code is safe to deploy or suitable for direct reuse.

## Recommendation for SolverNet

Do not copy ERC-8525 contracts or backend code into SolverNet at this stage. Reuse the useful conceptual separation between operation authorization and disclosure authorization, but design SolverNet's release protocol independently around an explicit threshold/corruption model, verifiable contribution handling, authenticated contribution envelopes, reorg/finality rules, and a liveness state machine.

The next review should be a narrowly scoped state-machine and backend protocol audit, followed by adversarial tests. Only after those results should we decide whether any ERC-8525 interface concepts are worth adapting.
