package main

// completemru_test.go — recently-picked completions float to the front of
// their kind, but never across the boundary between catalog names and
// language words.

import (
	"reflect"
	"testing"
)

func TestCompletionMRURecordAndRank(t *testing.T) {
	r := newCompletionMRU(3)
	r.record("id")
	r.record("name")
	if got := r.rank("id"); got != 1 {
		t.Fatalf("id rank = %d", got)
	}
	if got := r.rank("name"); got != 0 {
		t.Fatalf("name rank = %d", got)
	}
	if got := r.rank("never"); got != -1 {
		t.Fatalf("never-used rank = %d", got)
	}
	// Re-recording moves an old entry to the front and de-duplicates it.
	r.record("id")
	if got := r.rank("id"); got != 0 {
		t.Fatalf("id rank after re-record = %d", got)
	}
	if len(r.items) != 2 {
		t.Fatalf("items = %v, want no duplicate", r.items)
	}
}

func TestCompletionMRUCaseInsensitive(t *testing.T) {
	r := newCompletionMRU(5)
	r.record("ID")
	if got := r.rank("id"); got != 0 {
		t.Fatalf("case-insensitive rank = %d", got)
	}
}

func TestCompletionMRUCapped(t *testing.T) {
	r := newCompletionMRU(2)
	r.record("a")
	r.record("b")
	r.record("c")
	if len(r.items) != 2 {
		t.Fatalf("capped list = %v", r.items)
	}
	if r.rank("a") != -1 {
		t.Fatal("the oldest entry should have been evicted")
	}
}

func TestRankCandidatesWithinKind(t *testing.T) {
	r := newCompletionMRU(5)
	r.record("id")
	r.record("name") // used most recently, so it ranks first
	items := []string{"id", "name", "email"}
	kinds := []completionKind{kindColumn, kindColumn, kindColumn}
	got, gotKinds := rankCandidates(items, kinds, completionGroup, r)
	want := []string{"name", "id", "email"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ranked = %v, want %v", got, want)
	}
	if !reflect.DeepEqual(gotKinds, kinds) {
		t.Fatalf("kinds changed: %v", gotKinds)
	}
}

func TestRankCandidatesNeverCrossesGroups(t *testing.T) {
	r := newCompletionMRU(5)
	// The keyword was picked very recently; the table never was.
	r.record("SELECT")
	items := []string{"users", "SELECT"}
	kinds := []completionKind{kindTable, kindKeyword}
	got, _ := rankCandidates(items, kinds, completionGroup, r)
	// The real table MUST stay first: MRU is a tie-break within a group, not
	// a reason to bury a catalog name under a keyword.
	want := []string{"users", "SELECT"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ranked = %v, want %v", got, want)
	}
}

func TestRankCandidatesStableForUnused(t *testing.T) {
	r := newCompletionMRU(5)
	// Nothing has been used, so the original order is preserved exactly.
	items := []string{"a", "b", "c"}
	kinds := []completionKind{kindTable, kindTable, kindTable}
	got, _ := rankCandidates(items, kinds, completionGroup, r)
	if !reflect.DeepEqual(got, items) {
		t.Fatalf("ranked = %v, want %v", got, items)
	}
}

// TestMRUWiringRecordsChoices pins the host half: a picked completion enters
// the model's MRU, so the next popup can rank it higher.
func TestMRUWiringRecordsChoices(t *testing.T) {
	m := newTestModel(t)
	if m.completeMRU == nil {
		t.Fatal("the model has no completion MRU")
	}
	m.completeChoose("id")
	if got := m.completeMRU.rank("id"); got != 0 {
		t.Fatalf("the picked choice was not recorded: rank = %d", got)
	}
}
