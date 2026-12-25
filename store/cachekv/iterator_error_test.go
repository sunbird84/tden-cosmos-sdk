// © 2026 sunbird84
package cachekv_test

import (
	"errors"
	"testing"

	dbm "github.com/cosmos/cosmos-db"

	"github.com/cosmos/cosmos-sdk/store/v2/cachekv"
	"github.com/cosmos/cosmos-sdk/store/v2/dbadapter"
	"github.com/cosmos/cosmos-sdk/store/v2/prefix"
	"github.com/cosmos/cosmos-sdk/store/v2/types"
)

type faultStoreV1 struct {
	types.KVStore
	err error
}

type faultIteratorV1 struct {
	types.Iterator
	err error
}

func (it faultIteratorV1) Error() error { return it.err }
func (s faultStoreV1) Iterator(start, end []byte) types.Iterator {
	return faultIteratorV1{Iterator: s.KVStore.Iterator(start, end), err: s.err}
}
func (s faultStoreV1) ReverseIterator(start, end []byte) types.Iterator {
	return faultIteratorV1{Iterator: s.KVStore.ReverseIterator(start, end), err: s.err}
}

func TestNestedCachePrefixErrorV1(t *testing.T) {
	for _, populated := range []bool{false, true} {
		for _, failed := range []bool{false, true} {
			for _, reverse := range []bool{false, true} {
				db := dbm.NewMemDB()
				base := dbadapter.Store{DB: db}
				if populated {
					base.Set([]byte("sources/a"), []byte("original"))
				}
				var parent types.KVStore = base
				var failure error
				if failed {
					failure = errors.New("isolated prefix parent I/O")
					parent = faultStoreV1{KVStore: base, err: failure}
				}
				cache := cachekv.NewStore(cachekv.NewStore(prefix.NewStore(parent, []byte("sources/"))))
				var it types.Iterator
				if reverse {
					it = cache.ReverseIterator(nil, nil)
				} else {
					it = cache.Iterator(nil, nil)
				}
				count := 0
				for ; it.Valid(); it.Next() {
					count++
				}
				if failed {
					if !errors.Is(it.Error(), failure) || count != 0 {
						t.Fatal("prefix lost true error", it.Error(), count)
					}
				} else {
					want := 0
					if populated {
						want = 1
					}
					if it.Error() != nil || count != want {
						t.Fatal("healthy prefix exhaustion failed", it.Error(), count)
					}
				}
				if err := it.Close(); err != nil {
					t.Fatal(err)
				}
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
