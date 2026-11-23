package main

// erforce_test.go — the force layout's invariants: a connected graph stays
// connected and near its edges' rest length, two runs agree, and no entity
// is launched to infinity.

import (
	"math"
	"testing"
)

// forceFixture is a small connected graph: a star with a tail, so the
// springs pull along real topology.
func forceFixture() ([]erEntity, []erEdge) {
	ents := []erEntity{
		{Name: "users", W: 200, H: 60},
		{Name: "orders", W: 200, H: 60},
		{Name: "order_items", W: 200, H: 60},
		{Name: "products", W: 200, H: 60},
		{Name: "reviews", W: 200, H: 60},
		{Name: "audit_log", W: 200, H: 60},
	}
	edges := []erEdge{
		{From: 0, To: 1},
		{From: 1, To: 2},
		{From: 2, To: 3},
		{From: 0, To: 4},
		{From: 0, To: 5},
	}
	return ents, edges
}

func TestForceLayoutStaysBounded(t *testing.T) {
	ents, edges := forceFixture()
	out := erforceLayout(ents, edges, 200)
	for _, e := range out {
		if math.IsNaN(float64(e.X)) || math.IsNaN(float64(e.Y)) ||
			math.IsInf(float64(e.X), 0) || math.IsInf(float64(e.Y), 0) {
			t.Fatalf("entity %s escaped to %v,%v", e.Name, e.X, e.Y)
		}
		if e.X < 0 || e.Y < 0 {
			t.Fatalf("entity %s is in negative space after normalization: %v,%v", e.Name, e.X, e.Y)
		}
	}
}

// TestForceLayoutKeepsEdgesShort pins the qualitative value of a force
// layout: spring edges resolve near their rest length instead of sprawled
// across the canvas. The exact equilibrium depends on the graph, so the
// bound is a generous multiple.
func TestForceLayoutKeepsEdgesShort(t *testing.T) {
	ents, edges := forceFixture()
	out := erforceLayout(ents, edges, 400)
	// A spring edge should sit near the rest length (mean width + 40), not
	// stretched across the canvas: after relaxation, every edge's midpoint
	// distance is below 3x the rest length.
	max := 0.0
	for _, e := range edges {
		dx := float64(out[e.To].X - out[e.From].X)
		dy := float64(out[e.To].Y - out[e.From].Y)
		d := math.Sqrt(dx*dx + dy*dy)
		if d > max {
			max = d
		}
	}
	rest := float64(springConstant(ents)) // 200 + 40 = 240
	if max > rest*3 {
		t.Fatalf("an edge stretched to %v, rest %v (3x limit)", max, rest)
	}
}

func TestForceLayoutIsDeterministic(t *testing.T) {
	ents, edges := forceFixture()
	a := erforceLayout(append([]erEntity(nil), ents...), edges, 250)
	b := erforceLayout(append([]erEntity(nil), ents...), edges, 250)
	for i := range a {
		if a[i].X != b[i].X || a[i].Y != b[i].Y {
			t.Fatalf("layouts differ at %d: (%v,%v) vs (%v,%v)",
				i, a[i].X, a[i].Y, b[i].X, b[i].Y)
		}
	}
}
