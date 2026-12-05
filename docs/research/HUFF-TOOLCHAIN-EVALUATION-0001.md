# Huff Compiler and Toolchain Evaluation — 0001

Status: Research baseline; no compiler selected  
Review date: 2026-12-05  
Scope: Huff compiler, Foundry integration, test execution, and reproducible builds for SolverNet

## Executive summary

The original \`huffc\` TypeScript compiler and the Rust \`huff-rs\` compiler are legacy projects. The \`huff-rs\` repository is archived and explicitly points to a successor. The successor \`huff2\` repository is itself described by the Huff Neo project as discontinued. A separate maintained fork, **Huff Neo** (\`hnc\`), now provides a compiler and a related Foundry ecosystem.

Huff Neo is the strongest candidate found in this bounded review, but it is **not yet selected or approved for production use**. We have inspected source metadata and documentation, not built the compiler, run its tests, compared bytecode, audited its code generator, or proven reproducible builds.

The immediate next step is a small, isolated toolchain spike. No application contract should be written until that spike establishes the compiler, EVM target, Foundry integration, source-to-bytecode provenance, and test workflow.

## Why the compiler choice matters

Huff is intentionally close to the EVM. The compiler is therefore part of the security-critical build chain: parsing, macro expansion, label resolution, jump relaxation, code-table placement, constructor/runtime assembly, and target-fork opcode support can all affect deployed behavior.

For SolverNet, this is especially important because the implementation style will use composed macros, selective inlining, and specialized hot paths. A compiler bug or misunderstood expansion rule can invalidate both the bytecode and the assumptions in our source comments.

## Candidates and observed state

### Legacy TypeScript \`huffc\`

- Repository: https://github.com/huff-language/huffc
- Observed status: archived in July 2022.
- The repository's own README says it is deprecated and directs users to \`huff-rs\`.
- Not a candidate for new SolverNet work.

### Legacy Rust \`huff-rs\`

- Repository: https://github.com/huff-language/huff-rs
- Observed status: archived; repository warns that it is deprecated and no longer maintained.
- The README points to \`huff2\` as its successor.
- Not a candidate for new SolverNet work without an exceptional, documented reason.

### \`huff2\`

- Repository: https://github.com/huff-language/huff2
- Its README describes a rewrite with clearer label semantics, stricter validation, push minimization, and improved error handling.
- The same README lists missing features at the time inspected, including jump tables, ABI built-ins, and imports.
- Huff Neo's own README describes huff2 as discontinued.
- Not selected. Preserve as a source of compiler-design ideas, not as an assumed production toolchain.

### Huff Neo (\`hnc\`)

- Repository: https://github.com/cakevm/huff-neo
- Documentation: https://www.huff-neo.rs/
- Foundry integration: https://github.com/cakevm/foundry-huff-neo
- Project template: https://github.com/cakevm/huff-neo-project-template
- Observed compiler workspace version in \`Cargo.toml\`: 1.7.1.
- Observed changelog release: 1.7.1 dated 2026-10-24.
- Observed license declaration in workspace metadata: MIT OR Apache-2.0.
- The README describes it as a hard fork of huff-rs and lists compile-time loops/conditionals, first-class macros, arithmetic in constants, improved label scoping, code-table built-ins, and updated EVM support.
- Its test runner uses Foundry's EVM executor and supports Foundry cheatcodes, traces, debugging, and chain forking.
- The companion Foundry integration has its own changelog and uses Huff Neo's \`hnc\` compiler.

**Assessment:** best current candidate for an isolated evaluation. This is a provisional engineering assessment, not an endorsement, security audit, or compiler selection.

## Important technical implications for our source style

### Macro composition and inlining

Huff macros are compile-time composition mechanisms. A macro invocation should not be casually described as a runtime function call. Expansion can duplicate the macro body at each invocation site, affecting deployed bytecode size and potentially jump layout.

Our design standard should therefore distinguish:

- **Abstraction:** a named macro that makes source intent reusable and reviewable.
- **Inlining:** expansion of that macro into the invoking bytecode.
- **Runtime reuse:** an explicit control-flow structure that transfers execution to shared code and returns safely.

We should default to compositional macros for clarity, then measure expansion size. Where repeated logic materially bloats bytecode, evaluate a shared runtime routine or a different dispatch/layout strategy. Do not introduce runtime jumps merely to reduce source repetition.

### Specialization

Compile-time constants and generated variants may be useful for fixed cryptographic profiles, ABI layouts, or bounded operation classes. Specialization is acceptable only when:

- the generated variants are deterministic and inspectable;
- the parameter space is bounded;
- the source makes the specialization inputs explicit;
- tests cover each generated branch or a justified equivalence class;
- code-size growth is measured;
- no security invariant depends on an undocumented compiler behavior.

### Code tables and embedded data

Code-table and inline-embedding features can be useful for immutable constants, selectors, domain tags, or fixed tables. Their placement, reachability, and interaction with constructor/runtime code must be inspected in generated bytecode. Do not assume that an embedded table is harmless data: it changes code layout and may affect code-size and code-reading assumptions.

### New EVM opcodes

Huff Neo's README describes support for opcodes associated with newer EVM upgrades. SolverNet must explicitly pin the target EVM revision for each build. A compiler accepting an opcode does not mean the target chain executes it. No new opcode is permitted in a deployable artifact unless the target chain's activation and client support are verified and recorded.

## Proposed evaluation plan

### Phase A — toolchain provenance

1. Select an exact Huff Neo release/tag or immutable commit; do not build from a moving branch.
2. Record compiler source commit, release artifact hash, license, Rust toolchain, dependency lockfile, and build command.
3. Build from source in a clean environment.
4. Compare the locally built compiler artifact with any published release artifact where available.
5. Record host architecture and OS. Test the user's Apple Silicon environment separately from CI if it is intended to be supported.
6. Inspect install scripts before running them; prefer pinned source/build steps over an unreviewed \`curl | sh\` installation.

### Phase B — language and bytecode behavior

Build a tiny, non-production fixture set that exercises:

- nested macro expansion and first-class macro arguments;
- label scoping, shadowing, and invalid-label rejection;
- compile-time loops and conditionals;
- constants and arithmetic expressions;
- code tables and inline embedding;
- constructor/runtime separation;
- jump relaxation;
- custom errors and ABI encoding;
- target-fork opcode gating.

For each fixture, preserve source, compiler output, disassembly, bytecode hash, and expected behavior. Compare the same source under compiler versions where compatibility is claimed.

### Phase C — testing architecture

Evaluate both:

- Huff-native tests through \`hnc test\`;
- Foundry integration through \`foundry-huff-neo\` and \`forge test\`.

Use the native runner for focused macro/stack behavior where useful. Use Foundry for stateful contract tests, cheatcodes, fuzzing, invariants, fork tests, and integration behavior. Confirm that both routes compile the same canonical Huff source and agree on observable behavior.

Solidity may appear in deployment scripts, test harnesses, and independent reference models. It must not become the canonical contract implementation by convenience.

### Phase D — reproducibility and CI

A candidate toolchain passes only when:

- clean builds produce byte-identical artifacts under the pinned environment;
- the same source/configuration produces stable bytecode hashes;
- compiler version and EVM target are embedded in build metadata;
- test commands are deterministic or their nondeterminism is explicitly controlled;
- CI rebuilds from locked dependencies;
- source, disassembly, creation bytecode, runtime bytecode, and hashes are retained as artifacts.

### Phase E — performance and complexity experiment

Use the same semantic fixture to compare at least three implementations:

1. direct, straightforward macro composition;
2. aggressively inlined/specialized composition;
3. shared runtime code where appropriate.

Measure:
- deployed runtime bytecode size;
- creation bytecode size;
- deployment gas;
- execution gas across representative and adversarial inputs;
- maximum stack depth and stack safety assumptions;
- memory expansion;
- cold/warm storage access patterns;
- compilation time;
- audit/readability cost, assessed qualitatively.

Do not select a style based on a single gas measurement. Record compiler version, optimizer flags, EVM target, and exact input distributions.

## Go/no-go gates

Do not select Huff Neo for canonical production builds until:

- [ ] exact compiler revision and build provenance are pinned;
- [ ] licensing and dependency obligations are reviewed;
- [ ] Apple Silicon build/install path is verified if used locally;
- [ ] macro/label/code-table fixtures pass;
- [ ] constructor/runtime bytecode handling is understood;
- [ ] Foundry and Huff-native tests are shown to agree on fixtures;
- [ ] target EVM version is explicit;
- [ ] reproducible bytecode output is demonstrated;
- [ ] bytecode/disassembly review process is documented;
- [ ] a rollback path to the previous pinned compiler is documented.

## Risks and unresolved questions

1. The compiler and Foundry integration are separate repositories with separate release histories. Both need independent version pinning and compatibility checks.
2. The compiler workspace depends on a specific Foundry revision and a large Rust dependency graph. Build time, disk use, and memory requirements need measurement on Apple Silicon.
3. The repository's own claims of production readiness are maintainer claims, not independent verification.
4. Newer opcode support creates a risk of accidentally compiling for an EVM revision not active on a target chain.
5. Macro composition can increase bytecode size. Inlining policy must be evidence-driven.
6. We have not yet run any compiler, tests, bytecode comparison, or independent audit in this review.

## Decision

**Provisional candidate:** Huff Neo (\`hnc\`) for the next isolated toolchain spike.

**Not decided:** canonical compiler version, Foundry integration version, EVM target, or production toolchain.

**Not authorized by this research:** writing production contract code, deploying contracts, or treating any compiler as audited.

## Source record

The following files were inspected through the GitHub connector on 2026-12-05:

| Repository path | Observed blob SHA | Use |
|---|---|---|
| \`cakevm/huff-neo/README.md\` | \`c6b9858c8157f621ef82888ed13d7fb4b6d2ed2e\` | Project claims, features, ecosystem |
| \`cakevm/huff-neo/CHANGELOG.md\` | \`be281598e44b7829e09280d54fd6ae53c590872b\` | Release history |
| \`cakevm/huff-neo/Cargo.toml\` | \`10a3ba2e0d338a695f11eda741b30961281afe48\` | Version, license, dependencies |
| \`cakevm/huff-neo/Makefile\` | \`1380b703e422f6f85f08cc71228c2561b803e193\` | Build and test commands |
| \`cakevm/huff-neo/.github/workflows/ci.yaml\` | \`489657e6857e16b1b18b1473ce68548394e7ba66\` | CI checks |
| \`cakevm/foundry-huff-neo/README.md\` | \`77a01fcd0ac75081bd1400b85930158596f0e9a3\` | Foundry integration |
| \`cakevm/foundry-huff-neo/CHANGELOG.md\` | \`61ba77f119027932a85f838f41ae3abf94b6a68f\` | Integration release history |
| \`cakevm/huff-neo-project-template/README.md\` | \`0e1ef32fe057109bdd8559aca6ee098b7e38538e\` | Template workflow |
| \`huff-language/huff2/README.md\` | \`d74ab8b2fecb2ca503761cba57c01f66e0e83479\` | Successor design and missing features |
| \`huff-language/foundry-huff/README.md\` | \`7a461b9119d7a67048b1d5820f439ab94b64e801\` | Legacy integration comparison |

External documentation:
- https://www.huff-neo.rs/
- https://www.huff-neo.rs/get-started/comparison-to-huff-rs.html
- https://www.huff-neo.rs/huff-language/tests.html
- https://github.com/cakevm/huff-neo
- https://github.com/cakevm/foundry-huff-neo
- https://github.com/cakevm/huff-neo-project-template
- https://github.com/huff-language/huff-rs
- https://github.com/huff-language/huff2

This document records a bounded research pass, not a compiler security audit.


## Decision update — 2026-12-05

This research note originally identified Huff Neo as the provisional candidate for an isolated spike. That recommendation has been superseded by **ADR-0004**, following the project owner's explicit choice of the original `huffc@0.0.25` package.

Huff Neo remains documented here as a researched alternative; it is not the selected compiler. The selected `huffc` toolchain has not yet been installed or validated. See [ADR-0004](../decisions/ADR-0004-huffc-compiler-selection.md) for the accepted maintenance, dependency, license, and EVM-target risks and the required validation gates.
