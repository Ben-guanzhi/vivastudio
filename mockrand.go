package main

// mockrand.go — the seeded RNG behind the mock data generator. A thin type
// so the generator's signature reads as its own and tests can pin a seed.

import "math/rand"

type mockRand struct{ r *rand.Rand }

func newMockRand(seed int64) *mockRand {
	return &mockRand{r: rand.New(rand.NewSource(seed))}
}

func (m *mockRand) Intn(n int) int {
	if n <= 0 {
		return 0
	}
	return m.r.Intn(n)
}

func (m *mockRand) Float64() float64 { return m.r.Float64() }

func (m *mockRand) Uint64() uint64 { return m.r.Uint64() }
