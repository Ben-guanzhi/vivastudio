package main

// erforce.go — force-directed layout for the ER diagram. The default grid
// places tables in reading order; a force layout groups related tables, so
// a connected cluster of a hundred tables reads as clusters instead of a
// wall. The forces are the classic ones with a clean scale:
//
//   - the spring pulls connected tables together (Hooke, towards rest length),
//   - the repulsion pushes every pair apart (Coulomb, inverse square),
//   - a gentle global cluster pushes everything toward the origin so a graph
//     with one distant cluster does not wander off.
//
// The graph is small (a catalog's tables, typically tens to a few hundred),
// so the O(n²) pair loop is acceptable and correct; a Barnes-Hut grid would
// only pay off past a few thousand nodes. Positions are randomized around
// the origin so the iteration actually relaxes.

import "math"

// erforceLayout repositions entities so that related ones sit together. The
// sizes and the edge list are taken as given; the dimension of each box is
// fixed, only X/Y move. It returns the entities with the new positions.
func erforceLayout(entities []erEntity, edges []erEdge, rounds int) []erEntity {
	if len(entities) == 0 {
		return entities
	}
	if rounds <= 0 {
		rounds = 300
	}
	var (
		k   = springConstant(entities) // spring rest: mean box width
		q   = k * k * 0.8              // charge: scales repulsion to the layout
		c   = k * 0.02                 // low-gravity: keeps the graph centred
		t   = k * 0.25
		sum = len(entities) + len(edges) + 1
	)
	// Seed: spread entities around the origin in a ring-ish cloud. Identical
	// starting positions plus identical forces would stall; a deterministic
	// pseudo-random offset still relaxes to a deterministic layout.
	spread := float32(math.Sqrt(float64(sum))) * k * 0.6
	for i := range entities {
		angle := float64(i) * 2.399963229728653 // golden angle, no two overlap
		r := float64(int(i/sum)+1) * float64(k) * 0.5 / float64(sum) * float64(spread)
		entities[i].X = float32(math.Cos(angle)*r) + k
		entities[i].Y = float32(math.Sin(angle)*r) + k
	}

	// Force integrates the hook + charge + gravity system and returns the
	// largest displacement of this step (the cooling signal).
	iterate := func() float32 {
		fxs := make([]float32, len(entities))
		fys := make([]float32, len(entities))
		maxMove := float32(0)
		// Charge pair.
		for i := 0; i < len(entities); i++ {
			for j := i + 1; j < len(entities); j++ {
				dx := entities[j].X - entities[i].X
				dy := entities[j].Y - entities[i].Y
				distSq := dx*dx + dy*dy
				if distSq < 1 {
					distSq = 1
				}
				dist := float32(math.Sqrt(float64(distSq)))
				f := q / distSq // inverse-square separation
				fx, fy := f*dx/dist, f*dy/dist
				fxs[i] -= fx
				fys[i] -= fy
				fxs[j] += fx
				fys[j] += fy
			}
		}
		// Spring (only along edges) and gravity (towards 0).
		for i := range entities {
			for _, e := range edges {
				if e.From == i {
					j := e.To
					dx := entities[j].X - entities[i].X
					dy := entities[j].Y - entities[i].Y
					dist := float32(math.Sqrt(float64(dx*dx + dy*dy)))
					if dist < 1 {
						dist = 1
					}
					// Hooke: pull along the edge towards rest length k.
					f := (dist - k) * 0.15
					fxs[i] += f * dx / dist
					fys[i] += f * dy / dist
				}
			}
			// Gravity to the origin: the graph must not drift off-canvas.
			fxs[i] -= entities[i].X * c
			fys[i] -= entities[i].Y * c
		}
		// Step, bounded so a single step cannot launch an entity away.
		for i := range entities {
			ax, ay := clampS(fxs[i], t), clampS(fys[i], t)
			move := float32(math.Sqrt(float64(ax*ax + ay*ay)))
			if move > t*0.05 {
				move = t * 0.05
			}
			entities[i].X += ax
			entities[i].Y += ay
			if d := absf32(ax) + absf32(ay); d > maxMove {
				maxMove = d
			}
		}
		return maxMove
	}

	// Run, cooling the step size as the movement dies down. The initial
	// phase moves fast; the final phases polish.
	for r := 0; r < rounds; r++ {
		_ = iterate()
		if r < rounds*2/3 {
			t *= 0.998
		} else {
			t *= 0.99
		}
		if t < 1.0 {
			t = 1.0
		}
	}
	// Normalize to positive, origin-anchored coordinates so the caller can
	// draw without scrolling into negative space.
	normalizeERPositions(entities)
	return entities
}

// springConstant is the natural edge length: a bit more than the mean box
// width, so boxes do not overlap once the springs settle.
func springConstant(entities []erEntity) float32 {
	if len(entities) == 0 {
		return 100
	}
	w := float32(0)
	for _, e := range entities {
		w += e.W
	}
	return w/float32(len(entities)) + 40
}

// clampS bounds a force component.
func clampS(v, m float32) float32 {
	if v > m {
		return m
	}
	if v < -m {
		return -m
	}
	return v
}

func absf32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// normalizeERPositions shifts and scales the layout so the smallest X/Y is
// the padding and everything is in the first quadrant.
func normalizeERPositions(entities []erEntity) {
	if len(entities) == 0 {
		return
	}
	minX, minY := entities[0].X, entities[0].Y
	for _, e := range entities {
		if e.X < minX {
			minX = e.X
		}
		if e.Y < minY {
			minY = e.Y
		}
	}
	const pad = float32(40)
	for i := range entities {
		entities[i].X = entities[i].X - minX + pad
		entities[i].Y = entities[i].Y - minY + pad
	}
}
