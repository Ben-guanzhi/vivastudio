package main

// virtualscroll_perf_test.go — where a large result actually costs.
//
// The framework's TableSource reads only the rows on screen, so painting a
// big result is already incremental. What is NOT incremental is the host:
// viewOf turns every cell of every row into a string before the grid asks
// for one, and the grid used to project every row onto the visible columns
// on every paint. These measure the two costs so the fix is aimed at the
// one that matters.

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Ben-guanzhi/dbcore"
)

// makeKernelResult builds a QueryResult of rows x cols with mixed value
// kinds (ints, strings, NULLs) so the conversion path is exercised as a real
// query would.
func makeKernelResult(rows, cols int) *dbcore.QueryResult {
	res := &dbcore.QueryResult{}
	for c := 0; c < cols; c++ {
		res.Columns = append(res.Columns, dbcore.ColumnInfo{
			Name: fmt.Sprintf("c%d", c), Type: "text",
		})
	}
	for r := 0; r < rows; r++ {
		row := make([]dbcore.Value, cols)
		for c := 0; c < cols; c++ {
			switch c % 3 {
			case 0:
				row[c] = dbcore.ValueOf(r)
			case 1:
				row[c] = dbcore.ValueOf(fmt.Sprintf("value-%d-%d", r, c))
			default:
				row[c] = dbcore.Value{} // NULL
			}
		}
		res.Rows = append(res.Rows, row)
	}
	return res
}

func BenchmarkViewOf5000x40(b *testing.B) {
	res := makeKernelResult(5000, 40)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = viewOf(res)
	}
}

// BenchmarkEagerProjection measures the old per-frame cost: resultGrid
// projected EVERY row onto the visible columns each paint.
func BenchmarkEagerProjection(b *testing.B) {
	rows := make([][]string, 5000)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("%d", i), "x", "y"}
	}
	indices := []int{0, 1, 2}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := make([][]string, len(rows))
		for r, row := range rows {
			cells := make([]string, len(indices))
			for j, c := range indices {
				cells[j] = row[c]
			}
			out[r] = cells
		}
		_ = out
	}
}

// BenchmarkLazyVisibleCells measures the new per-frame cost: a screenful of
// cells read through the grid source, nothing else.
func BenchmarkLazyVisibleCells(b *testing.B) {
	rows := make([][]string, 5000)
	for i := range rows {
		rows[i] = []string{fmt.Sprintf("%d", i), "x", "y"}
	}
	g := newGridSource(rows, nil, 0, false, false)
	const visible = 30
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for r := 0; r < visible; r++ {
			for c := 0; c < 3; c++ {
				_ = g.Cell(r, c)
			}
		}
	}
}

// TestViewOfCostScalesWithTheWholeResult documents the first finding: viewOf
// converts every row, so the cap is what keeps the eager conversion bounded.
func TestViewOfCostScalesWithTheWholeResult(t *testing.T) {
	small := makeKernelResult(100, 40)
	big := makeKernelResult(5000, 40)
	sb := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = viewOf(small)
		}
	})
	bb := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			_ = viewOf(big)
		}
	})
	t.Logf("viewOf 100 rows: %v/op %d allocs/op", sb.NsPerOp(), sb.AllocsPerOp())
	t.Logf("viewOf 5000 rows: %v/op %d allocs/op", bb.NsPerOp(), bb.AllocsPerOp())
	if bb.AllocsPerOp() <= sb.AllocsPerOp()*2 {
		t.Fatalf("viewOf looks already lazy: small=%d big=%d allocs/op",
			sb.AllocsPerOp(), bb.AllocsPerOp())
	}
}

// TestLazySourceCostsOnlyVisibleRows pins the fix's point: reading a
// screenful through the grid source costs the same whether the result holds
// 100 rows or 5000, because it touches only the rows asked for.
func TestLazySourceCostsOnlyVisibleRows(t *testing.T) {
	build := func(n int) *gridSource {
		rows := make([][]string, n)
		for i := range rows {
			rows[i] = []string{fmt.Sprintf("%d", i), "x"}
		}
		return newGridSource(rows, nil, 0, false, false)
	}
	readScreenful := func(g *gridSource) {
		sum := 0
		for r := 0; r < 30 && r < g.Len(); r++ {
			sum += len(g.Cell(r, 0))
		}
		_ = sum
	}
	small := build(100)
	big := build(5000)
	sb := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			readScreenful(small)
		}
	})
	bb := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			readScreenful(big)
		}
	})
	t.Logf("read 30 rows of 100: %v/op", sb.NsPerOp())
	t.Logf("read 30 rows of 5000: %v/op", bb.NsPerOp())
	// A screenful is a screenful: the result's size must not multiply the
	// cost. The bound is 4x, not tighter, because a benchmark run under
	// load shows run-to-run noise of that order at nanosecond scale — the
	// claim being tested is an order-of-magnitude independence, which the
	// eager path (50x) violates and the lazy path keeps.
	if float64(bb.NsPerOp()) > float64(sb.NsPerOp())*4 {
		t.Fatalf("the lazy read scales with the whole result: 100=%v 5000=%v",
			sb.NsPerOp(), bb.NsPerOp())
	}
}

// BenchmarkTransposedView measures the transposed grid's per-frame cost. It
// used to materialize the whole transpose (transposedResult) on every paint;
// the view reads the result column-major instead.
func BenchmarkTransposedView(b *testing.B) {
	view := viewOf(makeKernelResult(5000, 40))
	m := newModel()
	m.transposed = true
	m.result = view
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		g := m.gridView(view, &m.queryGrid)
		for r := 0; r < 30 && r < g.Len(); r++ {
			for c := 0; c < 5; c++ {
				_ = g.Cell(r, c)
			}
		}
	}
}

// TestTransposedViewCostsOnlyVisibleRows pins the same property for the
// transpose: a screenful of a transposed 5,000-row result costs what a
// screenful of a 100-row one does.
func TestTransposedViewCostsOnlyVisibleRows(t *testing.T) {
	build := func(n int) *gridView {
		res := viewOf(makeKernelResult(n, 40))
		m := newModel()
		m.transposed = true
		m.result = res
		return m.gridView(res, &m.queryGrid)
	}
	read := func(g *gridView) {
		for r := 0; r < 30 && r < g.Len(); r++ {
			for c := 0; c < 5; c++ {
				_ = g.Cell(r, c)
			}
		}
	}
	small, big := build(100), build(5000)
	sb := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			read(small)
		}
	})
	bb := testing.Benchmark(func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			read(big)
		}
	})
	t.Logf("transposed screenful of 100 rows: %v/op", sb.NsPerOp())
	t.Logf("transposed screenful of 5000 rows: %v/op", bb.NsPerOp())
	// Same noise tolerance as TestLazySourceCostsOnlyVisibleRows (4x): the
	// eager transpose this guards against is ~50x, so the order-of-magnitude
	// claim stands; 2.5x was tighter than its sibling for no reason and tripped
	// under full-suite load while passing alone.
	if float64(bb.NsPerOp()) > float64(sb.NsPerOp())*4 {
		t.Fatalf("the transposed view scales with the whole result: 100=%v 5000=%v",
			sb.NsPerOp(), bb.NsPerOp())
	}
}

// TestRowCapBoundsTheMaterializedRows documents the guard that already
// exists: the cap is what keeps the eager conversion bounded at all.
func TestRowCapBoundsTheMaterializedRows(t *testing.T) {
	res := makeKernelResult(rowCap+3000, 5)
	view := viewOf(res)
	if len(view.Rows) != rowCap {
		t.Fatalf("materialized %d rows, want the cap %d", len(view.Rows), rowCap)
	}
	if !view.Trunc {
		t.Fatal("a capped result must report itself truncated")
	}
	if !strings.Contains(view.Note, fmt.Sprintf("%d", rowCap)) {
		t.Fatalf("the note does not name the cap: %q", view.Note)
	}
}
