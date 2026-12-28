package circuit

import "math"

// lu solves the island's equations A·x = b again and again. The matrices
// are small and mostly empty and keep the same shape, so the elimination
// is planned once (analyse: which rows and columns in which order, and
// exactly which entries take part) and then replayed on new numbers
// (factor), touching nothing that is zero. When the numbers have changed
// so much that a planned pivot became tiny, it is planned again.
type lu struct {
	n    int
	w    []float64 // the entries of L and U
	from []int32   // for each matrix slot: where it goes in w
	pr   []int32   // pivot order: the row of step k
	pc   []int32   // and its column
	piv  []int32   // the pivot's place in w
	// Row k of U right of the pivot: places in w and their columns.
	uAt  []int32
	uIdx []int32
	uCol []int32
	// The rows eliminated by step k: for row r in lAt[k]..lAt[k+1]: the
	// factor's place, its row, and where its update targets start in tgt.
	lAt  []int32
	lIdx []int32
	lRow []int32
	lTgt []int32
	tgt  []int32
	y    []float64
	ok   bool
}

type slotPos struct{ r, c int32 }

// analyse plans the elimination for the entries pos with the present
// numbers a. Pivots are chosen large enough to be accurate and, among
// those, to create as few new entries as possible (Markowitz).
func (m *lu) analyse(n int, pos []slotPos, a []float64) bool {
	m.n = n
	m.ok = false
	idx := make([]int32, n*n) // 0: empty, else place in w + 1
	m.w = m.w[:0]
	m.from = make([]int32, len(pos))
	for s, p := range pos {
		if s == 0 {
			continue // (slot 0 is the bin for ground's row and column)
		}
		k := int(p.r)*n + int(p.c)
		if idx[k] == 0 {
			m.w = append(m.w, 0)
			idx[k] = int32(len(m.w))
		}
		m.from[s] = idx[k] - 1
		m.w[idx[k]-1] += a[s]
	}
	w := append([]float64(nil), m.w...)
	rows := make([][]int32, n) // the columns with entries, per active row
	colN := make([]int, n)
	for r := 0; r < n; r++ {
		for c := 0; c < n; c++ {
			if idx[r*n+c] != 0 {
				rows[r] = append(rows[r], int32(c))
				colN[c]++
			}
		}
	}
	colRows := make([][]int32, n)
	for r := range rows {
		for _, c := range rows[r] {
			colRows[c] = append(colRows[c], int32(r))
		}
	}
	m.pr, m.pc, m.piv = m.pr[:0], m.pc[:0], m.piv[:0]
	m.uAt, m.uIdx, m.uCol = append(m.uAt[:0], 0), m.uIdx[:0], m.uCol[:0]
	m.lAt, m.lIdx, m.lRow, m.lTgt, m.tgt = append(m.lAt[:0], 0), m.lIdx[:0], m.lRow[:0], m.lTgt[:0], m.tgt[:0]
	rowDone, colDone := make([]bool, n), make([]bool, n)
	for k := 0; k < n; k++ {
		br, bc, bCost, bVal := -1, -1, math.MaxInt, 0.0
		for c := 0; c < n; c++ {
			if colDone[c] || (colN[c]-1) > bCost {
				continue
			}
			big := 0.0
			for _, r := range colRows[c] {
				if !rowDone[r] {
					big = max(big, math.Abs(w[idx[int(r)*n+c]-1]))
				}
			}
			if big == 0 {
				continue
			}
			for _, r := range colRows[c] {
				if rowDone[r] {
					continue
				}
				v := math.Abs(w[idx[int(r)*n+c]-1])
				if v < 0.01*big {
					continue
				}
				cost := (colN[c] - 1) * (len(rows[r]) - 1)
				if cost < bCost || cost == bCost && v > bVal {
					br, bc, bCost, bVal = int(r), c, cost, v
				}
			}
		}
		if br < 0 {
			return false // singular
		}
		rowDone[br], colDone[bc] = true, true
		pi := idx[br*n+bc] - 1
		m.pr, m.pc, m.piv = append(m.pr, int32(br)), append(m.pc, int32(bc)), append(m.piv, pi)
		var ucols []int32
		for _, c := range rows[br] {
			colN[c]--
			if int(c) != bc {
				ucols = append(ucols, c)
				m.uIdx = append(m.uIdx, idx[br*n+int(c)]-1)
				m.uCol = append(m.uCol, c)
			}
		}
		m.uAt = append(m.uAt, int32(len(m.uIdx)))
		for _, r := range colRows[bc] {
			if rowDone[r] {
				continue
			}
			li := idx[int(r)*n+bc] - 1
			f := w[li] / w[pi]
			w[li] = f
			m.lIdx, m.lRow, m.lTgt = append(m.lIdx, li), append(m.lRow, r), append(m.lTgt, int32(len(m.tgt)))
			for _, c := range ucols {
				t := int(r)*n + int(c)
				if idx[t] == 0 { // a new entry
					w = append(w, 0)
					m.w = append(m.w, 0)
					idx[t] = int32(len(w))
					rows[r] = append(rows[r], c)
					colRows[c] = append(colRows[c], r)
					colN[c]++
				}
				m.tgt = append(m.tgt, idx[t]-1)
				w[idx[t]-1] -= f * w[idx[br*n+int(c)]-1]
			}
			// The column is done: it no longer counts in the row.
			for i, c := range rows[r] {
				if int(c) == bc {
					rows[r][i] = rows[r][len(rows[r])-1]
					rows[r] = rows[r][:len(rows[r])-1]
					break
				}
			}
		}
		m.lAt = append(m.lAt, int32(len(m.lIdx)))
	}
	m.y = make([]float64, n)
	m.w = w
	m.ok = true
	return true
}

// factor replays the plan on the numbers a. false: a pivot got too small
// for the plan.
func (m *lu) factor(a []float64) bool {
	w := m.w
	clear(w)
	for s := 1; s < len(a); s++ {
		w[m.from[s]] += a[s]
	}
	for k := 0; k < m.n; k++ {
		p := w[m.piv[k]]
		u := m.uIdx[m.uAt[k]:m.uAt[k+1]]
		if ap := math.Abs(p); ap < 1e-18 || ap != ap {
			return false
		}
		ip := 1 / p
		for li := m.lAt[k]; li < m.lAt[k+1]; li++ {
			f := w[m.lIdx[li]]
			if f == 0 {
				continue
			}
			f *= ip
			if f > 1e6 || f < -1e6 { // the plan's pivot is far too small beside this row
				return false
			}
			w[m.lIdx[li]] = f
			t := m.tgt[m.lTgt[li]:]
			t = t[:len(u)]
			for j, ui := range u {
				w[t[j]] -= f * w[ui]
			}
		}
	}
	return true
}

// solve finds x for the right-hand side b (both without ground).
func (m *lu) solve(b, x []float64) {
	// Forward: the same row operations on b.
	y := m.y
	copy(y, b)
	for k := 0; k < m.n; k++ {
		v := y[m.pr[k]]
		if v == 0 {
			continue
		}
		for li := m.lAt[k]; li < m.lAt[k+1]; li++ {
			y[m.lRow[li]] -= m.w[m.lIdx[li]] * v
		}
	}
	for k := m.n - 1; k >= 0; k-- {
		v := y[m.pr[k]]
		for ui := m.uAt[k]; ui < m.uAt[k+1]; ui++ {
			v -= m.w[m.uIdx[ui]] * x[m.uCol[ui]]
		}
		x[m.pc[k]] = v / m.w[m.piv[k]]
	}
}
