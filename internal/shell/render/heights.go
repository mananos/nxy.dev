package render

// heights are the rows of each block of a conversation, added up so that those
// over a block are known without going through them (a Fenwick tree).
type heights struct {
	of   []int // by block
	tree []int // tree[k-1] adds up the k&-k blocks that end in block k-1
}

// before are the rows of the blocks before block n.
func (h *heights) before(n int) int {
	sum := 0
	for k := min(n, len(h.of)); k > 0; k -= k & -k {
		sum += h.tree[k-1]
	}
	return sum
}

// set says the rows of block b.
func (h *heights) set(b, rows int) {
	for len(h.of) <= b {
		k := len(h.of) + 1
		sum := h.before(k-1) - h.before(k-k&-k)
		h.of, h.tree = append(h.of, 0), append(h.tree, sum)
	}
	by := rows - h.of[b]
	if by == 0 {
		return
	}
	h.of[b] = rows
	for k := b + 1; k <= len(h.tree); k += k & -k {
		h.tree[k-1] += by
	}
}
