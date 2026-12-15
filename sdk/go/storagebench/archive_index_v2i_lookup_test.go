package storagebench

import (
	"errors"
	"testing"
)

func TestArchiveIndexV2ITreeLookupAcrossLevels(t *testing.T) {
	records := makeV2IRecords(ArchiveIndexV2ILeafCapacity*(ArchiveIndexV2IInternalCapacity+2))
	tree, err := BuildArchiveIndexV2ITree(records, 1)
	if err != nil { t.Fatal(err) }
	for _, at := range []int{0, ArchiveIndexV2ILeafCapacity-1, ArchiveIndexV2ILeafCapacity, len(records)/2, len(records)-1} {
		got, err := LookupArchiveIndexV2ITree(tree.Root, tree.Pages, records[at].ID)
		if err != nil { t.Fatalf("lookup %d: %v", at, err) }
		if got != records[at] { t.Fatalf("lookup %d returned wrong leaf: got=%+v want=%+v", at, got, records[at]) }
	}
	if _, err := LookupArchiveIndexV2ITree(tree.Root, tree.Pages, ChunkID{255,255,255}); !errors.Is(err, ErrArchiveIndexV2IMissing) {
		t.Fatalf("missing key error=%v", err)
	}
	if _, err := LookupArchiveIndexV2ITree(ArchiveIndexV2IPageID{}, tree.Pages, records[0].ID); !errors.Is(err, ErrArchiveIndexV2IMissing) {
		t.Fatalf("empty root error=%v", err)
	}
}

func TestArchiveIndexV2ITreeLookupFailsClosedOnCorruptPage(t *testing.T) {
	tree, err := BuildArchiveIndexV2ITree(makeV2IRecords(ArchiveIndexV2ILeafCapacity+1), 1)
	if err != nil { t.Fatal(err) }
	root := append([]byte(nil), tree.Pages[tree.Root]...)
	root[100] ^= 1
	tree.Pages[tree.Root] = root
	if _, err := LookupArchiveIndexV2ITree(tree.Root, tree.Pages, ChunkID{0,0,1}); !errors.Is(err, ErrArchiveIndexV2ITree) {
		t.Fatalf("corrupt root accepted: %v", err)
	}
}
