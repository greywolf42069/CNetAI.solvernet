# Huff Pure-Primitive Runtime Opcode Audit 0001

- Date: 2026-12-06
- Status: CI-verified structural check; not a semantic audit
- Script: `toolchain/huff-neo/audit-pure-runtime.py`
- Workflow: `.github/workflows/huff-toolchain.yml`
- Verified source revision: `47f2c6dce99af748242ebacae13bc3430589efd9`
- Hosted run: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47590930593

## Purpose

The current hash primitives are intended to be stateless and have no external interaction surface. Source comments alone are not sufficient evidence that the compiler output preserves that property. This check disassembles the emitted runtime bytecode and rejects selected state, logging, and external-interaction opcodes.

## Method

The script reads both baseline and relaxed-jump Huff Neo artifacts for:
- `CapabilityDigest`
- `ApplicationDomain`
- `OperationHash`
- `ExecutionProfileHash`

It walks runtime bytecode instruction-by-instruction. For `PUSH1` through `PUSH32`, it skips the immediate data bytes so opcode-looking bytes embedded in constants are not treated as instructions.

It rejects:
- state access: `SLOAD`, `SSTORE`, `TLOAD`, `TSTORE`;
- balance/code introspection: `BALANCE`, `EXTCODESIZE`, `EXTCODECOPY`, `EXTCODEHASH`;
- logs: `LOG0` through `LOG4`;
- creation and external calls: `CREATE`, `CREATE2`, `CALL`, `CALLCODE`, `DELEGATECALL`, `STATICCALL`;
- `SELFDESTRUCT`.

For each runtime it records byte length and SHA-256. The output is preserved in the Huff workflow evidence artifact as `toolchain-evidence/pure-runtime-opcode-audit.txt` and its log.

## Result

Hosted run 47590930593 passed the opcode audit for both compiler modes across all four contracts. No forbidden runtime instruction was found by the decoder. Runtime sizes and SHA-256 hashes were emitted for all eight artifacts.

## Limitations

This is a narrow structural assertion, not a full EVM semantic verifier:
- It does not prove functional correctness, safety of allowed opcodes, or compiler correctness.
- It does not detect every possible form of state dependence or environmental dependence.
- It does not replace source review, bytecode review, differential tests, fuzzing, or independent security review.
- A no-`CALL` result does not establish that a contract's inputs are trustworthy or that its outputs are authorized.
- It does not imply production readiness.

The audit is useful because it makes the intended absence of storage, logs, and external calls a repeatable CI property rather than an informal source-level assertion.
