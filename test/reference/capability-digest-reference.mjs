import assert from "node:assert/strict";
import {
  id,
  keccak256,
  toUtf8Bytes,
  TypedDataEncoder
} from "ethers";

// Independent EIP-712 reference for ADR-0006.
// This script validates the schema and fixed vectors; the Huff test runner
// separately checks that the compiled contract returns the same digests.

const DOMAIN_TYPE =
  "EIP712Domain(string name,string version,uint256 chainId,address verifyingContract)";
const FUNCTION_SIGNATURE =
  "hashCapability(address,address,bytes32,bytes32,bytes32,bytes32,uint48,uint48,uint256)";
const CAPABILITY_TYPE =
  "Capability(address issuer,address subject,bytes32 applicationDomain,bytes32 operationHash,bytes32 dataCommitment,bytes32 policyCommitment,uint48 validAfter,uint48 expiry,uint256 nonce)";

const NAME = "CNetAI SolverNet Capability";
const VERSION = "1";
const DOMAIN_TYPEHASH =
  "0x8b73c3c69bb8fe3d512ecc4cf759cc79239f7b179b0ffacaa9a75d522b39400f";
const NAME_HASH =
  "0xbe8e4237e24ddf8face505f3d7bcdc7b6ffa49b74b3953091bff12c3457fdcd0";
const VERSION_HASH =
  "0xc89efdaa54c0f20c7adf612882df0950f5a951637e0307cdcb4c672f298b8bc6";
const CAPABILITY_TYPEHASH =
  "0xfc680be5131b6ab0d3bbad3504785a017a442d8707eb2173ae7b010e6f8a24d1";

const DEFAULT_TEST_ADDRESS = "0x7FA9385bE102ac3EAc297483Dd6233D62b3e1496";
const ALTERNATE_TEST_ADDRESS = "0x1111222233334444555566667777888899990000";

const types = {
  Capability: [
    { name: "issuer", type: "address" },
    { name: "subject", type: "address" },
    { name: "applicationDomain", type: "bytes32" },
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
  applicationDomain: "0x" + "dd".repeat(32),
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

// Independently validate the ABI selector and EIP-712 type/domain hashes.
check("function selector", id(FUNCTION_SIGNATURE).slice(0, 10), "0x3a507b61");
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
  "0x0798cabcd633640f411dcc3775a5401412d3e0f580ce5f22d60919f497cbe6f6"
);

check(
  "default EIP-712 digest",
  hash(base),
  "0x2f58ef091fbe8bc338f9684b1784e6db1af77510a73241fee8933195ea87b225"
);
check(
  "chain ID 2 digest",
  hash(base, 2n),
  "0xdc78a5ea7a2c39bef1e0904f261fb7aed977693e15ffa56601ea8b0842cd8a3c"
);
check(
  "alternate verifying contract digest",
  hash(base, 1n, ALTERNATE_TEST_ADDRESS),
  "0x471cf82ae9fc2e95bdfebb80c77a3c348e90dcc6742d7590016bd72d762dd873"
);
check(
  "equal validity boundary digest",
  hash({ ...base, validAfter: 200n, expiry: 200n }),
  "0x7ae875dff05ae3d8b568f74c9d13fca240016a467b8cad5d482db4e1773645fe"
);

const maximumBoundary = {
  issuer: "0xffffffffffffffffffffffffffffffffffffffff",
  subject: "0xffffffffffffffffffffffffffffffffffffffff",
  applicationDomain: "0x" + "ff".repeat(32),
  operationHash: "0x" + "ff".repeat(32),
  dataCommitment: "0x" + "ff".repeat(32),
  policyCommitment: "0x" + "ff".repeat(32),
  validAfter: (1n << 48n) - 1n,
  expiry: (1n << 48n) - 1n,
  nonce: (1n << 256n) - 1n
};
check("maximum canonical field widths digest", hash(maximumBoundary), "0xcdd0f3d4ac4c4e86315323ec862ab1e2dd04c48ab9f58290d1f8a2076de7a150");

// Each struct member is changed independently from the same baseline.
const mutations = [
  ["issuer", { ...base, issuer: "0x3333333333333333333333333333333333333333" }, "0x56cbe25d0caf28053d8e13fb43696ee13831feb26bb15561c38464356b1bf098"],
  ["subject", { ...base, subject: "0x4444444444444444444444444444444444444444" }, "0x68c4280f398c9a69f879a8356e6733dbecd5bf9d24ef5bc9870769aaf2982f35"],
  ["applicationDomain", { ...base, applicationDomain: "0x" + "ee".repeat(32) }, "0x34fff3c0a12156cffb242f81ee63dfe87be57f91fb4ca307ad79bb8d21342437"],
  ["operationHash", { ...base, operationHash: "0x" + "ab".repeat(32) }, "0xcdbb2c5da1b8bc56e994597d7124c3a4bd55ef1f6cfb8203421c6c4a24f66770"],
  ["dataCommitment", { ...base, dataCommitment: "0x" + "bc".repeat(32) }, "0x914714edae852e85ef440d7fa263cf1f5f48c80352c3a2738a98554a782b3628"],
  ["policyCommitment", { ...base, policyCommitment: "0x" + "cd".repeat(32) }, "0x229fe584b25b45c0bcc9d35ece49aa2bcdc8dcb3222b5d9d03b2e5b0242a2781"],
  ["validAfter", { ...base, validAfter: 101n }, "0xf468f84a45856175c2abe1ff79155462f9004a1e71e3064dc6501d34b0023ec7"],
  ["expiry", { ...base, expiry: 201n }, "0x7be74d5efc10fb363929b4e7d643a28fafaf945fd669941c0a34e08c62ce07d7"],
  ["nonce", { ...base, nonce: 8n }, "0xa764c8330701905749311c4af9a06633b31db7912dbeea2c9e75691cda8e1bc8"]
];

for (const [field, value, expected] of mutations) {
  check(`${field} mutation digest`, hash(value), expected);
}

process.stdout.write("All independent ethers EIP-712 vectors passed.\n");
