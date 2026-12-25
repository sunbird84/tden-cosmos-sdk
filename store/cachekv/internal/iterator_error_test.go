// © 2026 sunbird84
package internal

import (
	"errors"
	"testing"

	"github.com/cosmos/cosmos-sdk/store/v2/internal/btree"
	"github.com/cosmos/cosmos-sdk/store/v2/types"
)

func TestIteratorNormalEndV1(t *testing.T) {
	for _, ascending := range []bool{true, false} {
		for _, populated := range []bool{true, false} {
			parent, cache := btree.NewBTree[[]byte](), btree.NewBTree[[]byte]()
			if populated {
				parent.Set([]byte("a"), []byte("old"))
				parent.Set([]byte("b"), []byte("deleted"))
				cache.Set([]byte("a"), []byte("new"))
				cache.Set([]byte("b"), nil)
				cache.Set([]byte("c"), []byte("cache"))
			}
			makeIterator := func(bt btree.BTree[[]byte]) types.Iterator {
				var it types.Iterator
				var err error
				if ascending {
					it, err = bt.Iterator(nil, nil)
				} else {
					it, err = bt.ReverseIterator(nil, nil)
				}
				if err != nil {
					t.Fatal(err)
				}
				return it
			}
			it := NewCacheMergeIterator(makeIterator(parent), makeIterator(cache), ascending, types.BytesIsZero)
			var keys string
			for ; it.Valid(); it.Next() {
				keys += string(it.Key())
				if err := it.Error(); err != nil {
					t.Fatal(err)
				}
			}
			want := ""
			if populated {
				want = "ac"
				if !ascending {
					want = "ca"
				}
			}
			if keys != want || it.Error() != nil {
				t.Fatalf("normal scan keys=%q want=%q error=%v", keys, want, it.Error())
			}
			func() {
				defer func() {
					if recover() == nil {
						t.Error("Next past end did not panic")
					}
				}()
				it.Next()
			}()
			if err := it.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

type errorIteratorV1 struct {
	types.Iterator
	after    int
	next     int
	err      error
	closeErr error
	closed   bool
}

func (it *errorIteratorV1) Valid() bool {
	return it.Iterator.Valid() && (it.after < 0 || it.next < it.after)
}
func (it *errorIteratorV1) Next() { it.Iterator.Next(); it.next++ }
func (it *errorIteratorV1) Error() error {
	if it.after < 0 || it.next >= it.after {
		return it.err
	}
	return it.Iterator.Error()
}
func (it *errorIteratorV1) Close() error {
	it.closed = true
	return errors.Join(it.Iterator.Close(), it.closeErr)
}

func TestIteratorUnderlyingFailureV1(t *testing.T) {
	for _, side := range []string{"parent", "cache"} {
		for _, after := range []int{-1, 0, 1} {
			parent, cache := btree.NewBTree[[]byte](), btree.NewBTree[[]byte]()
			parent.Set([]byte("a"), []byte("parent"))
			cache.Set([]byte("b"), []byte("cache"))
			p, _ := parent.Iterator(nil, nil)
			c, _ := cache.Iterator(nil, nil)
			fault := errors.New("isolated " + side + " scan failure")
			var failing *errorIteratorV1
			if side == "parent" {
				failing = &errorIteratorV1{Iterator: p, after: after, err: fault}
				p = failing
			} else {
				failing = &errorIteratorV1{Iterator: c, after: after, err: fault}
				c = failing
			}
			it := NewCacheMergeIterator(p, c, true, types.BytesIsZero)
			for ; it.Valid(); it.Next() {
				if it.Error() != nil {
					t.Fatal("valid iterator exposed failure")
				}
			}
			if !errors.Is(it.Error(), fault) {
				t.Fatalf("%s after=%d lost error: %v", side, after, it.Error())
			}
			if err := it.Close(); err != nil || !failing.closed {
				t.Fatal("failed iterator not closed", err)
			}
		}
	}
}

func TestIteratorClosesBothChildrenV1(t *testing.T) {
	parent, cache := btree.NewBTree[[]byte](), btree.NewBTree[[]byte]()
	p, _ := parent.Iterator(nil, nil)
	c, _ := cache.Iterator(nil, nil)
	parentErr, cacheErr := errors.New("parent close"), errors.New("cache close")
	pFault := &errorIteratorV1{Iterator: p, after: -1, closeErr: parentErr}
	cFault := &errorIteratorV1{Iterator: c, after: -1, closeErr: cacheErr}
	it := NewCacheMergeIterator(pFault, cFault, true, types.BytesIsZero)
	err := it.Close()
	if !pFault.closed || !cFault.closed || !errors.Is(err, parentErr) || !errors.Is(err, cacheErr) {
		t.Fatal("close did not preserve both errors", err)
	}
}
