#!/usr/bin/env python3
"""Disassemble Huff runtime bytecode and reject state/external-interaction opcodes.

This is a narrow structural check for the stateless hash primitives. It is
not a general EVM verifier, semantic proof, or substitute for bytecode review.
PUSH immediate bytes are skipped so embedded data is not misread as opcodes.
"""
from __future__ import annotations

import hashlib
import json
from pathlib import Path

ARTIFACTS = {
    "CapabilityDigest": (
        Path("artifacts/contracts/huff/CapabilityDigest.huff.json"),
        Path("artifacts-relaxed/contracts/huff/CapabilityDigest.huff.json"),
    ),
    "ApplicationDomain": (
        Path("artifacts-application-domain/contracts/huff/ApplicationDomain.huff.json"),
        Path("artifacts-application-domain-relaxed/contracts/huff/ApplicationDomain.huff.json"),
    ),
    "OperationHash": (
        Path("artifacts-operation-hash/contracts/huff/OperationHash.huff.json"),
        Path("artifacts-operation-hash-relaxed/contracts/huff/OperationHash.huff.json"),
    ),
    "ExecutionProfileHash": (
        Path("artifacts-execution-profile/contracts/huff/ExecutionProfileHash.huff.json"),
        Path("artifacts-execution-profile-relaxed/contracts/huff/ExecutionProfileHash.huff.json"),
    ),
}

FORBIDDEN = {
    0x31: "BALANCE",
    0x3B: "EXTCODESIZE",
    0x3C: "EXTCODECOPY",
    0x3F: "EXTCODEHASH",
    0x54: "SLOAD",
    0x55: "SSTORE",
    0x5C: "TLOAD",
    0x5D: "TSTORE",
    0xF0: "CREATE",
    0xF1: "CALL",
    0xF2: "CALLCODE",
    0xF4: "DELEGATECALL",
    0xF5: "CREATE2",
    0xFA: "STATICCALL",
    0xFF: "SELFDESTRUCT",
    0xA0: "LOG0",
    0xA1: "LOG1",
    0xA2: "LOG2",
    0xA3: "LOG3",
    0xA4: "LOG4",
}


def runtime_bytes(path: Path) -> bytes:
    artifact = json.loads(path.read_text(encoding="utf-8"))
    value = artifact.get("runtime")
    if not isinstance(value, str):
        raise SystemExit(f"{path}: missing runtime bytecode")
    return bytes.fromhex(value.removeprefix("0x"))


def instructions(code: bytes):
    pc = 0
    while pc < len(code):
        opcode = code[pc]
        yield pc, opcode
        pc += 1
        if 0x60 <= opcode <= 0x7F:
            pc += opcode - 0x5F
            if pc > len(code):
                raise SystemExit("truncated PUSH immediate in runtime bytecode")


def main() -> None:
    lines = []
    for name, variants in ARTIFACTS.items():
        for label, path in zip(("baseline", "relaxed"), variants, strict=True):
            code = runtime_bytes(path)
            hits = [
                (pc, FORBIDDEN[opcode])
                for pc, opcode in instructions(code)
                if opcode in FORBIDDEN
            ]
            if hits:
                rendered = ", ".join(f"{op}@0x{pc:x}" for pc, op in hits)
                raise SystemExit(f"{name}/{label}: forbidden runtime opcodes: {rendered}")
            digest = hashlib.sha256(code).hexdigest()
            line = f"{name}/{label}: runtime_bytes={len(code)} sha256={digest} forbidden_opcodes=none"
            print(line)
            lines.append(line)
    output = Path("toolchain-evidence/pure-runtime-opcode-audit.txt")
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_text("\n".join(lines) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
