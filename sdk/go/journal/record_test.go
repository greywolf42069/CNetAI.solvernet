package journal

import (
	"bytes"
	"errors"
	"testing"
)

func testDigest(label string) Digest { return Hash([]byte(label)) }

func testGenesis() Record {
	return Record{
		ChainID: "solvernet-stagenet",
		ProfileDigest: testDigest("profile-v1"),
		StateCommitment: testDigest("state-0"),
		EvidenceDigest: testDigest("genesis-evidence"),
	}
}

func testNext(parent Digest) Record {
	return Record{
		ChainID: "solvernet-stagenet",
		Height: 1,
		ParentHash: parent,
		ProfileDigest: testDigest("profile-v1"),
		TransactionCommit: testDigest("tx-1"),
		StateCommitment: testDigest("state-1"),
		EvidenceDigest: testDigest("evidence-1"),
	}
}

func TestCanonicalEncodingIsDeterministic(t *testing.T) {
	r := testGenesis()
	a, err := r.CanonicalBytes()
	if err != nil { t.Fatal(err) }
	b, err := r.CanonicalBytes()
	if err != nil { t.Fatal(err) }
	if !bytes.Equal(a, b) { t.Fatal("same record encoded differently") }
	ha, err := r.Hash()
	if err != nil { t.Fatal(err) }
	hb, err := r.Hash()
	if err != nil { t.Fatal(err) }
	if ha != hb { t.Fatal("same record hashed differently") }
}

func TestCanonicalEncodingBindsFields(t *testing.T) {
	base := testGenesis()
	baseBytes, err := base.CanonicalBytes()
	if err != nil { t.Fatal(err) }
	mutations := []struct{name string; mutate func(*Record)}{
		{"chain", func(r *Record) { r.ChainID += "-other" }},
		{"profile", func(r *Record) { r.ProfileDigest = testDigest("other-profile") }},
		{"state", func(r *Record) { r.StateCommitment = testDigest("other-state") }},
		{"evidence", func(r *Record) { r.EvidenceDigest = testDigest("other-evidence") }},
	}
	for _, tc := range mutations {
		t.Run(tc.name, func(t *testing.T) {
			changed := base
			tc.mutate(&changed)
			encoded, err := changed.CanonicalBytes()
			if err != nil { t.Fatal(err) }
			if bytes.Equal(baseBytes, encoded) { t.Fatal("field mutation did not change encoding") }
		})
	}
}

func TestHistoryAppendAndHead(t *testing.T) {
	h := NewHistory()
	genesisHash, err := h.Append(testGenesis())
	if err != nil { t.Fatal(err) }
	r := testNext(genesisHash)
	if _, err := h.Append(r); err != nil { t.Fatal(err) }
	head, headHash, err := h.Head()
	if err != nil { t.Fatal(err) }
	wantHash, err := r.Hash()
	if err != nil { t.Fatal(err) }
	if head.Height != 1 || headHash != wantHash { t.Fatal("unexpected head") }
	if got := len(h.Records()); got != 2 { t.Fatalf("got %d records, want 2", got) }
}

func TestHistoryRejectsInvalidAppend(t *testing.T) {
	tests := []struct{name string; mutate func(Record) Record}{
		{"wrong-parent", func(r Record) Record { r.ParentHash = testDigest("wrong"); return r }},
		{"height-gap", func(r Record) Record { r.Height++; return r }},
		{"chain-change", func(r Record) Record { r.ChainID = "other-chain"; return r }},
		{"profile-change-same-epoch", func(r Record) Record { r.ProfileDigest = testDigest("profile-v2"); return r }},
		{"transition-without-epoch", func(r Record) Record { r.TransitionDigest = testDigest("transition"); return r }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := NewHistory()
			hash, err := h.Append(testGenesis())
			if err != nil { t.Fatal(err) }
			if _, err := h.Append(tc.mutate(testNext(hash))); !errors.Is(err, ErrInvalidAppend) {
				t.Fatalf("got %v, want ErrInvalidAppend", err)
			}
		})
	}
}

func TestEpochChangeRequiresTransitionCommitment(t *testing.T) {
	h := NewHistory()
	parent, err := h.Append(testGenesis())
	if err != nil { t.Fatal(err) }
	r := testNext(parent)
	r.ProtocolEpoch = 1
	r.ProfileDigest = testDigest("profile-v2")
	if _, err := h.Append(r); !errors.Is(err, ErrInvalidAppend) {
		t.Fatalf("got %v, want ErrInvalidAppend", err)
	}
	r.TransitionDigest = testDigest("migration-manifest-and-evidence")
	if _, err := h.Append(r); err != nil { t.Fatalf("valid explicit transition rejected: %v", err) }
}

func TestHistoryRequiresGenesisFirst(t *testing.T) {
	h := NewHistory()
	if _, err := h.Append(testNext(testDigest("parent"))); !errors.Is(err, ErrInvalidAppend) {
		t.Fatalf("got %v, want ErrInvalidAppend", err)
	}
}

func TestRecordsReturnsDefensiveCopy(t *testing.T) {
	h := NewHistory()
	if _, err := h.Append(testGenesis()); err != nil { t.Fatal(err) }
	records := h.Records()
	records[0].ChainID = "mutated"
	got, _, err := h.Head()
	if err != nil { t.Fatal(err) }
	if got.ChainID != "solvernet-stagenet" { t.Fatal("caller mutated internal history") }
}
