package btree

import (
	"bytes"

	"github.com/cosmos/btree"

	"github.com/cosmos/cosmos-sdk/store/v2/types"
)

var _ types.Iterator = (*memIterator[[]byte])(nil)

// memIterator iterates over iterKVCache items.
// if value is nil, means it was deleted.
// Implements Iterator.
type memIterator[V any] struct {
	iter btree.IterG[item[V]]

	start     []byte
	end       []byte
	ascending bool
	valid     bool
}

func newMemIterator[V any](start, end []byte, items BTree[V], ascending bool) *memIterator[V] {
	var (
		valid bool
		empty V
	)
	iter := items.tree.Iter()
	if ascending {
		if start != nil {
			valid = iter.Seek(newItem(start, empty))
		} else {
			valid = iter.First()
		}
	} else {
		if end != nil {
			valid = iter.Seek(newItem(end, empty))
			if !valid {
				valid = iter.Last()
			} else {
				// end is exclusive
				valid = iter.Prev()
			}
		} else {
			valid = iter.Last()
		}
	}

	mi := &memIterator[V]{
		iter:      iter,
		start:     start,
		end:       end,
		ascending: ascending,
		valid:     valid,
	}

	if mi.valid {
		mi.valid = mi.keyInRange(mi.Key())
	}

	return mi
}

func (mi *memIterator[V]) Domain() (start, end []byte) {
	return mi.start, mi.end
}

// © 2026 sunbird84
// Close 标记纯内存迭代器失效并释放底层 btree 迭代器资源。
// Close marks the in-memory iterator invalid and releases the underlying btree iterator.
func (mi *memIterator[V]) Close() error {
	mi.valid = false
	mi.iter.Release()
	return nil
}

// © 2026 sunbird84
// Error 纯内存迭代器无 I/O 错误来源，正常耗尽不视为错误。
// Error returns nil because the in-memory iterator has no I/O error source; normal exhaustion is not an error.
func (mi *memIterator[V]) Error() error {
	return nil
}

func (mi *memIterator[V]) Valid() bool {
	return mi.valid
}

func (mi *memIterator[V]) Next() {
	mi.assertValid()

	if mi.ascending {
		mi.valid = mi.iter.Next()
	} else {
		mi.valid = mi.iter.Prev()
	}

	if mi.valid {
		mi.valid = mi.keyInRange(mi.Key())
	}
}

func (mi *memIterator[V]) keyInRange(key []byte) bool {
	if mi.ascending && mi.end != nil && bytes.Compare(key, mi.end) >= 0 {
		return false
	}
	if !mi.ascending && mi.start != nil && bytes.Compare(key, mi.start) < 0 {
		return false
	}
	return true
}

func (mi *memIterator[V]) Key() []byte {
	return mi.iter.Item().key
}

func (mi *memIterator[V]) Value() V {
	return mi.iter.Item().value
}

func (mi *memIterator[V]) assertValid() {
	if !mi.Valid() {
		panic("invalid memIterator")
	}
}
