import assert from "node:assert/strict";
import {
  keccak256,
  toUtf8Bytes,
  TypedDataEncoder
} from "ethers";

const DOMAIN_TYPE =
  "EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)";
const CAPABILITY_TYPE =
  "Capability(address issuer,address subject,bytes32 operationHash,bytes32 dataCommitment,bytes32 policyCommitment,uint48 validAfter,uint48 expiry,uint256 nonce)";

const NAME = "CNetAI SolverNet Capability";
const VERSION = "1";
const DOMAIN_TYPEHASH =
  "0x8b73c3c69bb8fe3d512ecc4cf759cc79239f7b179b0ffacaa9a75d522b39400f";
const NAME_HASH =
  "0xbe8e4237e24ddf8face505f3d7bcdc7b6ffa49b74b3953091bff12c3457fdcd0";
const VERSION_HASH =
  "0xc89efdaa54c0f20c7adf612882df0950f5a951637e0307cdcb4c672f298b8bc6";
const CAPABILITY_TYPEHASH =
  "0xb06b6a7cc5283c0415b6ecabaa10485d7dd0e4e231ff07a20cb690014789aa25";

const DEFAULT_TEST_ADDRESS = "0x7FA9385bE102ac3EAc297483Dd6233D62b3e1496";
const ALTERNATE_TEST_ADDRESS = "0x1111222233334444555566667777888899990000";

const types = {
  Capability: [
    { name: "issuer", type: "address" },
    { name: "subject", type: "address" },
    { name: "operationHash", type: "bytes32" },
    { name: "dataCommitment", type: "bytes32" },
    { name: "policyCommitment", type: "bytes32" },
    { name: "validAfter", type: "uint48" },
    { name: "expiry", type: "uint48" },
    { name: "nonce", type: "uint256" }
  ]
};

const base = {
  issuer: "0x1111111111111111111111111111111111111111",
  subject: "0x2222222222222222222222222222222222222222",
  operationHash: "0x" + "aa".repeat(32),
  dataCommitment: "0x" + "bb".repeat(32),
  policyCommitment: "0x" + "cc".repeat(32),
  validAfter: 100n,
  expiry: 200n,
  nonce: 7n
};

function hash(value, chainId = 1n, verifyingContract = DEFAULT_TEST_ADDRESS) {
  return TypedDataEncoder.hash(
    { name: NAME, version: VERSION, chainId, verifyingContract },
    types,
    value
  );
}

function check(label, actual, expected) {
  assert.equal(actual.toLowerCase(), expected.toLowerCase(), label);
  process.stdout.write(`PASS ${label}: ${actual}\n`);
}

// Independently validate the literal type/name/version hashes.
check("domain type hash", keccak256(toUtf8Bytes(DOMAIN_TYPE)), DOMAIN_TYPEHASH);
check("name hash", keccak256(toUtf8Bytes(NAME)), NAME_HASH);
check("version hash", keccak256(toUtf8Bytes(VERSION)), VERSION_HASH);
check(
  "capability type hash",
  keccak256(toUtf8Bytes(TypedDataEncoder.from(types).encodeType("Capability"))),
  CAPABILITY_TYPEHASH
);

const defaultDomain = {
  name: NAME,
  version: VERSION,
  chainId: 1n,
  verifyingContract: DEFAULT_TEST_ADDRESS
};
check(
  "domain separator",
  TypedDataEncoder.hashDomain(defaultDomain),
  "0x83ee34a51431c3d03aed81ec2a53d5d4f087f747c9cb7ba8cd746255afdd2c83"
);
check(
  "struct hash",
  TypedDataEncoder.hashStruct("Capability", types, base),
  "0x12eec6806e0333dca7ed7ae25abaddb22e5019f7d6e2800f8e680d83f15f19b2"
);

check(
  "default EIP-712 digest",
  hash(base),
  "0x759cea02c9e2032cc48e3aeb88f71a8cc0cc059eb0b2a7504b58180c47d76b89"
);
check(
  "chain ID 2 digest",
  hash(base, 2n),
  "0xd2230caa7748e4b8d617bd1866a35baf13daf9419e0c9cbab460bfab097b7196"
);
check(
  "alternate verifying contract digest",
  hash(base, 1n, ALTERNATE_TEST_ADDRESS),
  "0xd56d90679fc795968b53ca774f2b30859d7d351539da52854e55cd540d5ae6a7"
);
check(
  "equal validity boundary digest",
  hash({ ...base, validAfter: 200n, expiry: 200n }),
  "0x9ee86c0458a4f5ad6ad5562bb71e0d51e56f64f6f9c7749ff9bc1a13b55f268b"
);

const mutations = [
  ["issuer", { ...base, issuer: "0x3333333333333333333333333333333333333333" }, "0xf76df3486ddc14195aa280a92e77a777d2c76f96536f3f2db7655faf0b2d5cdd"],
  ["subject", { ...base, subject: "0x4444444444444444444444444444444444444444" }, "0x037ff04767d179f3c17739ab1147de087a07ec6ef9e02e35e5c205f695bc2be1"],
  ["operationHash", { ...base, operationHash: "0x" + "dd".repeat(32) }, "0x6f258e30e9b5b0d927c1e05d3fca4bfd9cc0b9154c8450a76130254c651bc627"],
  ["dataCommitment", { ...base, dataCommitment: "0x" + "ee".repeat(32) }, "0x410e000e27e9c5faecdda1d10fa9ff4c879a02fd11ec7ee95ee637bd694baf69"],
  ["policyCommitment", { ...base, policyCommitment: "0x" + "ff".repeat(32) }, "0x9b208f3daf55c2b516155590d8c308521ebd3a52e0748736ec87d57b38f96760"],
  ["validAfter", { ...base, validAfter: 101n }, "0xcf59b7abeea375c7e099a96bb669ad2dccc547c266252b487e4aaa0070e3f15b"],
  ["expiry", { ...base, expiry: 201n }, "0x0a4e8a829836b84c02adf3c374d56395c480a4ea5fef9a626e9c90a0d122660b"],
  ["nonce", { ...base, nonce: 8n }, "0x008e68d1fb72b711f300785c98443097697161f2e2054a8b9142542d80616e9b"]
];

for (const [field, value, expected] of mutations) {
  check(`${field} mutation digest`, hash(value), expected);
}

process.stdout.write("All independent ethers EIP-712 vectors passed.\n");
