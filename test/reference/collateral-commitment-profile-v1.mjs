import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import {
  AbiCoder,
  TypedDataEncoder,
  id,
  keccak256,
  toUtf8Bytes
} from "ethers";

// Candidate Private Collateral Commitment Profile v1 vector.
// All IDs and blinding factors below are deterministic test values only.
// Never reuse these values for production commitments.

const vector = JSON.parse(readFileSync(new URL("../fixtures/collateral/collateral-commitment-profile-v1.json", import.meta.url), "utf8"));
const abi = AbiCoder.defaultAbiCoder();
const claimVector = {
  chainId: 1n,
  chainTrustProfileHash: "0x" + "11".repeat(32),
  blockNumber: 20_000_000n,
  blockHash: "0x" + "22".repeat(32),
  asset: "0x3333333333333333333333333333333333333333",
  account: "0x4444444444444444444444444444444444444444",
  balance: 123456789n
};

const claimType =
  "CollateralBalanceClaimV1(uint256 chainId,bytes32 chainTrustProfileHash,uint64 blockNumber,bytes32 blockHash,address asset,address account,uint256 balance)";
const appDomainType =
  "ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion,bytes32 chainTrustProfileHash)";
const executionType =
  "CollateralThresholdExecutionV1(uint8 predicate,uint8 outputMode)";
const resultType = "CollateralPredicateResultV1(bool satisfied)";
const operationType =
  "Operation(bytes32 applicationDomain,bytes32 operationId,bytes32 inputSchemaHash,bytes32 outputSchemaHash,bytes32 executionProfileHash)";
const dataCommitmentType =
  "DataCommitment(bytes32 schemaHash,bytes32 payloadHash,bytes32 blindingFactor)";
const policyType =
  "CollateralThresholdPolicyV1(uint256 minimumBalance,uint8 outputMode)";
const policyCommitmentType =
  "PolicyCommitment(bytes32 policySchemaHash,bytes32 policyPayloadHash,bytes32 blindingFactor)";
const capabilityType =
  "Capability(address issuer,address subject,bytes32 applicationDomain,bytes32 operationHash,bytes32 dataCommitment,bytes32 policyCommitment,uint48 validAfter,uint48 expiry,uint256 nonce)";

const hashTyped = (typeString, types, values) =>
  keccak256(abi.encode(["bytes32", ...types], [id(typeString), ...values]));

const claimSchemaHash = id(claimType);
const applicationId = "0x" + "a1".repeat(32);
const namespaceVersion = 1;
const applicationDomain = hashTyped(
  appDomainType,
  ["bytes32", "uint32", "bytes32"],
  [applicationId, namespaceVersion, claimVector.chainTrustProfileHash]
);
const operationId = "0x" + "b2".repeat(32);
const outputSchemaHash = id(resultType);
const executionProfileHash = hashTyped(
  executionType,
  ["uint8", "uint8"],
  [1, 1]
);
const operationHash = hashTyped(
  operationType,
  ["bytes32", "bytes32", "bytes32", "bytes32", "bytes32"],
  [applicationDomain, operationId, claimSchemaHash, outputSchemaHash, executionProfileHash]
);

const claimPayload = abi.encode(
  ["uint256", "bytes32", "uint64", "bytes32", "address", "address", "uint256"],
  [
    claimVector.chainId,
    claimVector.chainTrustProfileHash,
    claimVector.blockNumber,
    claimVector.blockHash,
    claimVector.asset,
    claimVector.account,
    claimVector.balance
  ]
);
const payloadHash = keccak256(claimPayload);
const dataBlindingFactor = "0x" + "55".repeat(32);
const dataCommitment = hashTyped(
  dataCommitmentType,
  ["bytes32", "bytes32", "bytes32"],
  [claimSchemaHash, payloadHash, dataBlindingFactor]
);

const minimumBalance = 100_000_000n;
const outputMode = 1;
const policySchemaHash = id(policyType);
const policyPayload = abi.encode(["uint256", "uint8"], [minimumBalance, outputMode]);
const policyPayloadHash = keccak256(policyPayload);
const policyBlindingFactor = "0x" + "66".repeat(32);
const policyCommitment = hashTyped(
  policyCommitmentType,
  ["bytes32", "bytes32", "bytes32"],
  [policySchemaHash, policyPayloadHash, policyBlindingFactor]
);

const domain = {
  name: "CNetAI SolverNet Capability",
  version: "1",
  chainId: 1n,
  verifyingContract: "0x7FA9385bE102ac3EAc297483Dd6233D62b3e1496"
};
const capabilityTypes = {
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
const capability = {
  issuer: "0x1111111111111111111111111111111111111111",
  subject: "0x2222222222222222222222222222222222222222",
  applicationDomain,
  operationHash,
  dataCommitment,
  policyCommitment,
  validAfter: 100n,
  expiry: 200n,
  nonce: 7n
};
const structHash = TypedDataEncoder.hashStruct("Capability", capabilityTypes, capability);
const digest = TypedDataEncoder.hash(domain, capabilityTypes, capability);

const result = {
  profile: "PrivateCollateralCommitmentProfileV1",
  provenance: "synthetic deterministic test vector; not production randomness or real-chain evidence",
  typeStrings: {
    claim: claimType,
    applicationDomain: appDomainType,
    executionProfile: executionType,
    output: resultType,
    operation: operationType,
    dataCommitment: dataCommitmentType,
    policy: policyType,
    policyCommitment: policyCommitmentType,
    capability: capabilityType
  },
  typeHashes: {
    claimSchemaHash,
    applicationDomainTypeHash: id(appDomainType),
    executionProfileTypeHash: id(executionType),
    outputSchemaHash,
    operationTypeHash: id(operationType),
    dataCommitmentTypeHash: id(dataCommitmentType),
    policySchemaHash,
    policyCommitmentTypeHash: id(policyCommitmentType),
    capabilityTypeHash: id(capabilityType)
  },
  inputs: {
    applicationId,
    namespaceVersion,
    chainTrustProfileHash: claimVector.chainTrustProfileHash,
    operationId,
    predicate: 1,
    outputMode,
    minimumBalance: minimumBalance.toString(),
    dataBlindingFactor,
    policyBlindingFactor
  },
  claim: {
    ...Object.fromEntries(Object.entries(claimVector).map(([k, v]) => [k, String(v)])),
    canonicalPayloadBytes: claimPayload,
    canonicalPayloadLength: (claimPayload.length - 2) / 2,
    payloadHash
  },
  derived: {
    applicationDomain,
    executionProfileHash,
    operationHash,
    dataCommitment,
    policyPayloadBytes: policyPayload,
    policyPayloadLength: (policyPayload.length - 2) / 2,
    policyPayloadHash,
    policyCommitment,
    capabilityStructHash: structHash,
    capabilityDigest: digest
  }
};

assert.deepEqual(result, vector, "candidate commitment profile differs from pinned vector");
process.stdout.write(JSON.stringify(result, (_, value) => typeof value === "bigint" ? value.toString() : value, 2) + "\n");
process.stdout.write("All candidate commitment-profile values match the pinned vector using ethers 6.17.0.\n");
