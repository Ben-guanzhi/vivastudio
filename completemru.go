package main

// completemru.go — recently-used completion items, ranked ahead of their
// peers within the same kind.
//
// A column called "id" appears in every table; after the user has picked it
// once, showing it first in the next completion is a small but constant win.
// The MRU is a tie-breaker, NOT a primary order: real catalog names still
// outrank generic keywords, and a stale MRU entry never displaces a name
// that matches the prefix being typed.
//
// The list is in memory only. It is per session and per user's actual picks,
// not a setting: persisting a completion history would either leak the names
// of tables into a config file or need a per-profile key for very little
// benefit.

import (
	"sort"
	"strings"
)

// completionMRU is an ordered most-recently-used list. Index 0 is the most
// recent. The list is capped, so a long session cannot grow it without bound.
type completionMRU struct {
	items []string
	limit int
}

// newCompletionMRU makes a list holding at most limit items.
func newCompletionMRU(limit int) *completionMRU {
	if limit <= 0 {
		limit = 20
	}
	return &completionMRU{limit: limit}
}

// record marks a choice as the most recent. Comparisons are case-insensitive:
// "ID" and "id" are the same completion to the user.
func (r *completionMRU) record(choice string) {
	choice = strings.TrimSpace(choice)
	if choice == "" {
		return
	}
	// Remove any previous entry of the same choice, then push to the front.
	out := make([]string, 0, len(r.items)+1)
	out = append(out, choice)
	for _, item := range r.items {
		if strings.EqualFold(item, choice) {
			continue
		}
		out = append(out, item)
	}
	if len(out) > r.limit {
		out = out[:r.limit]
	}
	r.items = out
}

// rank returns how recently a choice was used: 0 for the most recent, a
// larger number for older ones, and -1 for never-used items. The caller
// sorts ascending, so a used item comes before an unused one.
func (r *completionMRU) rank(choice string) int {
	for i, item := range r.items {
		if strings.EqualFold(item, choice) {
			return i
		}
	}
	return -1
}

// completionGroup is the coarse boundary the MRU may not cross: real catalog
// names (column, table, alias) come before language words (function,
// keyword). A recently-picked keyword must not outrank a table that matches
// the same prefix — the semantic order is there for a reason.
func completionGroup(k completionKind) int {
	switch k {
	case kindFunction, kindKeyword:
		return 1
	}
	return 0
}

// rankCandidates applies the MRU as a STABLE, WITHIN-GROUP ordering: items
// are grouped by kind (the caller's group function), and inside each group a
// recently-used item moves ahead of its peers. Groups never interleave — a
// stale column cannot jump ahead of a table when the context asks for both.
func rankCandidates(items []string, kinds []completionKind, group func(completionKind) int, r *completionMRU) ([]string, []completionKind) {
	n := len(items)
	if n == 0 {
		return nil, nil
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	// Stable sort by (group, mru rank). Items in the same group keep their
	// original order unless the MRU says otherwise.
	sort.SliceStable(order, func(i, j int) bool {
		a, b := order[i], order[j]
		ga, gb := group(kinds[a]), group(kinds[b])
		if ga != gb {
			return ga < gb
		}
		ra, rb := r.rank(items[a]), r.rank(items[b])
		if ra != rb {
			// Never-used (-1) sorts after everything used.
			if ra < 0 {
				return false
			}
			if rb < 0 {
				return true
			}
			return ra < rb
		}
		return a < b
	})
	outItems := make([]string, n)
	outKinds := make([]completionKind, n)
	for i, idx := range order {
		outItems[i] = items[idx]
		outKinds[i] = kinds[idx]
	}
	return outItems, outKinds
}
