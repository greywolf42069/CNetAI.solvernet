# Capability Enforcement and Resource Economy Research 0001

Date: 2026-12-05  
Status: Research baseline; no implementation or standard adoption implied.

## Executive summary

SolverNet must separate four properties:

1. Confidentiality: can an operator learn protected inputs or intermediate state?
2. Authorization: who may request, execute, approve, or receive an operation?
3. Correctness: what evidence establishes that the authorized computation was performed correctly?
4. Disclosure control: what exact information may be released, to whom, and under which policy version?

FHE can separate computation from plaintext access, but it does not by itself confine who can evaluate public evaluation material, prove that an executor ran a requested program, or prevent authorized outputs from leaking information. A ledger can gate which outputs become accepted objects and which disclosures are released, but cannot stop enough key holders from colluding off-ledger.

For monetization, begin with a buyer-funded resource-service market, not token emissions or a speculative GPU token. Operators earn from jobs with measurable resource requirements and explicit acceptance/verification conditions. Decentralized inference can later be one workload class alongside FHE evaluation, proof generation, storage, bandwidth/relay, and other compute.

## 1. Threat model and property separation

### 1.1 Confidentiality is not authorization

An evaluator may transform ciphertexts without decrypting them. This protects plaintext confidentiality under the selected scheme and assumptions. It does not necessarily restrict the evaluator to one authorized program: if evaluation keys and ciphertexts are public, anyone may compute supported transformations.

The ledger can restrict which operation requests it admits and which submitted results it accepts. That is an application workflow rule, not cryptographic confinement of the evaluator's raw ability to compute.

### 1.2 Authorization is not correctness

A valid capability or signature proves that a request was authorized under a defined policy. It does not prove that the executor followed it. A submitted result is a claim until a verification mechanism supports a proposition about it.

Possible evidence mechanisms:
- deterministic independent re-execution;
- a sound proof system for the exact computation statement;
- a committee or threshold of independent verifiers;
- an optimistic challenge protocol with a specified dispute game;
- TEE attestation, with hardware, firmware, supply-chain, side-channel, and attestation assumptions stated.

These mechanisms are not interchangeable and must not be collapsed into a generic verified flag.

### 1.3 Correctness is not disclosure safety

A mathematically correct output can reveal protected information. Repeated queries, high-precision values, differencing, carefully chosen predicates, and collusion across audiences can reconstruct sensitive inputs. Disclosure views must specify the exact output function, audience, precision, query limits, and policy context. Some workloads may need differential privacy or query-budget controls in addition to cryptographic enforcement.

### 1.4 Ledger control is not key control

A contract can record policy versions, key epochs, approvals, and release events. It cannot prevent parties holding enough key material from decrypting ciphertexts outside the contract. The actual confidentiality threshold is determined by key generation, share distribution, threshold, resharing, and operational controls.

Revocation has limits: it can stop future protocol-mediated releases, but cannot make recipients forget plaintext already released or erase copies of old key shares. Epoch rotation protects future objects; historical-object protection may require migration/resharing and assumptions about erasure.

## 2. ERC-8525: draft worth tracking

Reference: https://eips.ethereum.org/EIPS/eip-8525  
Title: FHE Interaction Framework  
Created: 2026-11-28  
Status observed on 2026-12-05: Draft, Standards Track ERC.

The draft models activity scopes, crypto profiles, key contexts and epochs, protected objects, policy versions and authorizers, operations and executors, disclosure views and audiences, and evidence records.

Its most useful architectural split is between two independent flows:
1. an operation is requested, admitted, executed on ciphertexts, and its result accepted;
2. a disclosure is requested, authorized, and released by key holders after checking authority again at release time.

Potentially valuable ideas:
- bind requests to ledger/chain domains and use one-time nonces and validity windows;
- make objects immutable with respect to scope, key context, epoch, class, and policy version;
- require explicit compatibility between scopes, key contexts, epochs, programs, and views;
- represent evidence as a proposition plus a named mechanism, rather than one generic verification bit;
- re-check disclosure authorization at release time;
- distinguish declared, attested, re-executed, committee-verified, and ZK-proven claims;
- make failure states explicit and fail closed on unknown/undeterminable conditions;
- make test-only profiles visibly distinct from profiles that protect data.

Important caveats from the draft's own security considerations:
- Whoever has a whole decryption key can decrypt outside the ledger.
- A threshold quorum protects only against fewer than the threshold colluding; at threshold, confidentiality fails.
- Public evaluation material means computation is not confined. The ledger controls accepted results and protocol-mediated release, not the ability to create arbitrary ciphertext transformations.
- Re-execution does not detect a wrong result if executor and acceptor collude.
- Incorrect or malicious partial decryptions may require proofs of correct contribution.
- Outputs and repeated views can leak inputs.
- Input well-formedness is not guaranteed unless a profile supplies proofs or other validation.
- Public records expose interaction metadata; commitments need appropriate random salts and still leak timing.
- A TEE-based stage must not be mislabeled as homomorphic evaluation.

Disposition: add ERC-8525 to standards watch; do not claim conformance or adopt its draft interfaces without independent review. Its model may be a useful starting point for our EVM interaction layer, but SolverNet must define its own threat model and evidence semantics.

## 3. Candidate enforcement compositions

No single primitive is a universal answer. Evaluate complete compositions against a concrete workload.

| Composition | What it can provide | What remains to solve |
|---|---|---|
| FHE + capability-gated ledger | Evaluator need not see plaintext; ledger gates admitted operations and accepted outputs | Anyone with public evaluation material may compute; result correctness and output leakage need separate controls |
| FHE + ZK proof | Potentially proves a specified relation between committed inputs, program, and outputs | Circuit feasibility, proof size/cost, input validity, setup assumptions, exact statement design |
| FHE + independent re-execution | Detects divergent results for deterministic workloads when verifier is independent | Replication cost; colluding executor/acceptor; nondeterministic workloads |
| Threshold FHE/MPC + release policy | Separates execution from decryption and distributes release authority | Collusion threshold, share compromise, liveness, resharing, malicious-share proofs |
| TEE + remote attestation | Can run conventional workloads with hardware-backed claims about measured code | Hardware/vendor trust, side channels, rollback, firmware, attestation availability, supply chain |
| Functional encryption / restricted decryption | May expose only a function-specific result under a formal construction | Scheme maturity, supported function classes, key delegation/revocation, leakage, implementation availability |

A signed policy object alone is not enforcement. A capability must terminate in a mechanism that makes unauthorized actions infeasible or detectable with a stated threat model. For each profile, document the exact enforcement point and the party that could bypass it.

## 4. Resource economy: initial design hypotheses

### 4.1 Start with buyer-funded services

Proposed first model:
- Buyer posts a job specification and funds escrow in a stable-value payment asset.
- Job specifies workload class, resource bounds, deadline, privacy profile, required evidence, data locality/region constraints if applicable, and output acceptance conditions.
- Providers advertise measured capacity and quote price/availability.
- Scheduler selects one or more providers based on price, performance, capability, and trust requirements.
- Provider receives payment only after the job reaches the specified acceptance state.
- Failed, late, or unverifiable jobs follow explicit refund, partial-payment, or dispute rules.

Do not require a speculative network token for the first version. Do not subsidize supply with emissions before there is evidence of organic demand. A token that providers earn and immediately sell, while buyers can pay through unrelated rails, does not create durable value capture.

### 4.2 Separate resource classes

Potential service markets:
- general CPU compute;
- GPU inference;
- FHE evaluation;
- ZK proof generation;
- storage and retrieval;
- bandwidth / privacy-preserving relay;
- data availability or encrypted-object hosting;
- specialized MPC / threshold participation.

Each class needs its own benchmark and pricing unit. A generic compute unit hides critical differences in GPU model, VRAM, interconnect, region, precision, throughput, latency, FHE parameters, proof system, storage durability, bandwidth, and geographic constraints.

### 4.3 Provider admission and quality

A provider's self-reported hardware is not evidence. Candidate controls:
- benchmark challenges with fresh unpredictable tasks;
- continuous uptime and latency measurements;
- model/runtime hashes and reproducible workload descriptors;
- random audit jobs and independent re-execution where affordable;
- collateral or bonds sized to plausible fraud loss, not arbitrary token staking;
- bounded reputation based on completed, independently evaluated jobs;
- rate limits and Sybil-aware provider identity economics;
- explicit handling of correlated providers sharing an operator, host, cloud, or upstream.

Reputation is a scheduling signal, not cryptographic proof. Stake does not make a false result correct. Slashing should occur only where misconduct is objectively adjudicable under the protocol.

### 4.4 Verification is workload-specific

- Deterministic CPU jobs may use re-execution or optimistic challenges.
- ZK proof generation can be checked by verifying the proof, though the proof statement and input commitments must be correct.
- FHE evaluation needs proof/re-execution/committee mechanisms appropriate to the scheme and computation.
- LLM inference is harder: outputs may be nondeterministic across kernels, hardware, quantization, and sampling. Candidate validation includes deterministic settings where possible, model and tokenizer hashes, runtime configuration commitments, sampled recomputation, redundant execution, or specialized proofs. Each has costs and attack surfaces.
- A provider proving that it ran a model does not necessarily prove the model is useful, unbiased, or appropriate. Quality evaluation is distinct from execution integrity.

### 4.5 Revenue model hypotheses

Potential network revenue:
- small settlement/coordination fee on completed paid jobs;
- premium scheduling and service-level guarantees;
- verification/proof marketplace fees;
- storage and bandwidth metering;
- enterprise/private deployment support;
- optional provider financing or capacity reservation only after reliable utilization data exists.

Avoid extracting fees from failed jobs unless the fee corresponds to a clearly delivered service, such as an independently verified reservation or cancellation cost.

## 5. Decentralized inference: future workload, not current scope

Inference could be attractive because it turns idle or underutilized GPUs into a service that users and agents can buy programmatically. But the market is competitive with centralized APIs and ordinary GPU rental. The durable differentiator cannot merely be decentralization or token rewards. It must be a concrete buyer-valued property such as censorship resistance/provider neutrality, verifiable model and runtime identity, private inputs or outputs, user-controlled routing, transparent pricing and availability, or auditable settlement.

A sensible first inference pilot, much later:
1. one open-weight model and pinned artifact hashes;
2. one defined hardware class and deterministic serving configuration;
3. a buyer-funded job with escrow;
4. independent sampled validation or redundant execution;
5. measured cost per token, time-to-first-token, tokens/sec, failure rate, and validation overhead;
6. no token emissions and no claims of cryptographic proof unless the mechanism actually proves the stated property.

Do not start with distributed tensor-parallel inference across arbitrary consumer machines. Network bandwidth, VRAM fragmentation, heterogeneous kernels, model loading, and straggler coordination make that a separate research problem.

## 6. Proposed next research gates

### Gate A — enforcement matrix
For the private-collateral workload, define exact input encoding and validity conditions; permitted program set; executor visibility; key-holder visibility; output views and recipients; correctness statement and evidence mechanism; collusion thresholds; revocation and key-epoch semantics; leakage budget and repeated-query policy.

### Gate B — ERC-8525 review
Review its draft text, reference implementation, test vectors, and interfaces. Record reusable concepts, omissions or assumptions incompatible with SolverNet, contract-level invariants worth testing, required divergence, and whether to track the draft or contribute upstream.

### Gate C — service-market economics
Build a workload-specific unit economics model before designing tokenomics: buyer willingness to pay; provider marginal energy/hardware/network cost; utilization and idle capacity; validation overhead; escrow/dispute cost; protocol fee; provider gross margin and failure risk.

### Gate D — inference feasibility
Only after the resource protocol and verification model are defined, benchmark one pinned open model on a small set of known hardware. Establish whether decentralized supply can compete on cost, reliability, or trust properties that buyers actually value.

## 7. Research sources

1. ERC-8525, FHE Interaction Framework (Draft, 2026-11-28): https://eips.ethereum.org/EIPS/eip-8525
2. NIST Privacy-Enhancing Cryptography / FHE overview: https://csrc.nist.gov/Projects/pec/fhe
3. Bernabé-Rodríguez et al., Systematic Review on Verifiable Fully Homomorphic Encryption: Integrity, Proofs and Open Problems, ACM Computing Surveys (2026): https://doi.org/10.1145/3797902
4. Galaxy Research, Inference Capital Markets (2026-07-13): https://www.galaxy.com/insights/research/inference-capital-markets-ai-compute-gpu-futures-onchain-crypto
5. Nardini et al., A Blockchain-based Decentralized Electronic Marketplace for Computing Resources (2020): https://link.springer.com/article/10.1007/s42979-020-00243-7
6. DeCLAI, Decentralized Compute Credit System for Large Language Model Inference (2025 preprint; revised 2026): https://doi.org/10.13140/RG.2.2.21788.19848/1

## 8. Status and non-claims

- This is a research note, not an implementation.
- No FHE, FE, ZK, MPC, threshold, or TEE backend has been selected.
- No ERC-8525 conformance is claimed.
- No token, payment asset, fee schedule, staking, or slashing design has been selected.
- Decentralized inference is a future candidate workload, not a current delivery commitment.
- All provider quality, proof, privacy, and economic claims require workload-specific tests.
