package mcpserver

import (
	"container/heap"
	"math/rand/v2"
	"slices"
)

// TopKHeap maintains the top k items according to less (where less(a, b) means a ranks before b).
// Internally it stores the worst item at index 0 so retained memory stays O(k).
type TopKHeap[T any] struct {
	k     int
	inner maxHeap[T]
}

type maxHeap[T any] struct {
	items []T
	less  func(a, b T) bool
}

func (h maxHeap[T]) Len() int           { return len(h.items) }
func (h maxHeap[T]) Less(i, j int) bool { return h.less(h.items[j], h.items[i]) } // worst first
func (h maxHeap[T]) Swap(i, j int)      { h.items[i], h.items[j] = h.items[j], h.items[i] }
func (h *maxHeap[T]) Push(x any)        { h.items = append(h.items, x.(T)) }
func (h *maxHeap[T]) Pop() any {
	n := len(h.items)
	item := h.items[n-1]
	var zero T
	h.items[n-1] = zero
	h.items = h.items[:n-1]
	return item
}

// NewTopKHeap constructs a bounded heap keeping at most k items.
func NewTopKHeap[T any](k int, less func(a, b T) bool) *TopKHeap[T] {
	return &TopKHeap[T]{
		k: k,
		inner: maxHeap[T]{
			items: make([]T, 0, max(k, 0)),
			less:  less,
		},
	}
}

// Push inserts item if the heap has fewer than k entries or item outranks the current worst.
func (h *TopKHeap[T]) Push(item T) {
	if h.k <= 0 {
		return
	}
	if len(h.inner.items) < h.k {
		heap.Push(&h.inner, item)
		return
	}
	if h.inner.less(item, h.inner.items[0]) {
		h.inner.items[0] = item
		heap.Fix(&h.inner, 0)
	}
}

// Items returns the retained items sorted in output order (best first).
func (h *TopKHeap[T]) Items() []T {
	out := slices.Clone(h.inner.items)
	slices.SortFunc(out, func(a, b T) int {
		switch {
		case h.inner.less(a, b):
			return -1
		case h.inner.less(b, a):
			return 1
		default:
			return 0
		}
	})
	return out
}

// Reservoir performs uniform single-pass reservoir sampling (Algorithm R) of size k.
type Reservoir[T any] struct {
	k     int
	n     int
	rng   *rand.Rand
	items []T
}

// NewReservoir constructs a Reservoir of size k using rng (or the crypto-seeded math/rand/v2 default when nil).
func NewReservoir[T any](k int, rng *rand.Rand) *Reservoir[T] {
	return &Reservoir[T]{
		k:     k,
		rng:   rng,
		items: make([]T, 0, max(k, 0)),
	}
}

// Push offers item to the reservoir.
func (r *Reservoir[T]) Push(item T) {
	if r.k <= 0 {
		return
	}
	r.n++
	if len(r.items) < r.k {
		r.items = append(r.items, item)
		return
	}
	var j int
	if r.rng != nil {
		j = r.rng.IntN(r.n)
	} else {
		j = rand.IntN(r.n)
	}
	if j < r.k {
		r.items[j] = item
	}
}

// Items returns a copy of the sampled items.
func (r *Reservoir[T]) Items() []T {
	return slices.Clone(r.items)
}
