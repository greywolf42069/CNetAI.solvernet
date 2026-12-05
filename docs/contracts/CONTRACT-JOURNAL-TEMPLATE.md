# <Contract Name>

> **Status:** Proposed / Designed / Implemented / Reviewed  
> **Canonical source:** \`contracts/huff/<path>.huff\`  
> **Current source commit:** Not implemented  
> **Last updated:** YYYY-MM-DD

## Why this contract exists

Tell the story in plain language. What problem does it solve for a user? What should become possible once it exists? What must it never be allowed to do?

## The design story

### Where we started

Record the original constraints and assumptions. Be honest about uncertainty.

### What changed our minds

Capture evidence, experiments, reviews, incidents, or failed approaches that changed the design. Preserve the chronology; do not rewrite history.

### Why this design

Explain the selected approach and its costs. State what would make us reconsider it.

## Adversarial inspiration

For each relevant inspiration, explain the connection rather than just listing a famous exploit.

| Inspiration / source | Failure pattern | Lesson applied here | Derived property or test |
|---|---|---|---|
| To be researched | — | — | — |

Clearly label direct evidence, analogy, and our own inference. A historical exploit is not automatically evidence of a vulnerability in this contract.

## Threat model

- **Assets:** 
- **Trusted components / assumptions:** 
- **Attacker capabilities:** 
- **Collusion assumptions:** 
- **Explicit non-goals:** 

## How it works

Explain the user-visible lifecycle first. Add a small state diagram if it helps.

### Entry points and callers

### State transitions

### Storage and memory

### Calldata and validation

### External calls and trust boundaries

### Huff macro map

Keep detailed stack snapshots, exact slot maps, and opcode walkthroughs in appendices.

## Security invariants

| ID | Invariant | Enforcing code | Falsifying test |
|---|---|---|---|
| INV-001 | To be defined | — | — |

## Alternatives and tradeoffs

Describe the plausible alternatives, why they were rejected or deferred, and what evidence would reopen the decision.

## Testing and review history

| Test / review | Status | Source commit | Evidence / result |
|---|---|---|---|
| Designed tests | Not run | — | — |

Never report a test as passed unless it was run against the recorded source revision.

## Open questions

- 

## Decision log

| Date | Decision or change | Reason / evidence | Commit |
|---|---|---|---|
| YYYY-MM-DD | Journal created | Initial design record | — |

## Build and provenance record

- Huff compiler and exact version:
- Dependency versions / lockfile:
- Build command and configuration:
- Source commit and working-tree state:
- Creation bytecode hash:
- Runtime bytecode hash:
- Test command and environment:
- Independent review status:
- Known limitations:

---

## Appendix A — Storage map

| Slot / key | Meaning | Read/write paths | Invariant |
|---|---|---|---|
| To be defined | — | — | — |

## Appendix B — Stack and memory contracts

For each non-trivial macro, document stack inputs and outputs in order, memory ranges, clobbers, and revert behavior.

## Appendix C — Adversarial test matrix

List malformed inputs, unauthorized callers, replay, boundary values, reentrancy/callback behavior, state-growth/DoS, cross-domain substitution, and any contract-specific attacks. Include expected outcomes and actual execution evidence separately.
