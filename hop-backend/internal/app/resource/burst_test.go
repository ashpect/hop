package resource

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/conscience-ai/netlayer/internal/app/db"
)

// storingRepo keeps each new type, so the cap count sees it.
type storingRepo struct{ fakeRepo }

func (f *storingRepo) AddResourceType(name string, ownerID *string) (*db.ResourceType, error) {
	rt, _ := f.fakeRepo.AddResourceType(name, ownerID)
	f.catalogTypes[strings.ToLower(name)] = rt
	return rt, nil
}

// J-FAIL-2: creates sent at the same moment cannot pass the cap of 20 types
// per owner. Each one counts and inserts under one lock.
func TestCreateTypeCapHoldsUnderBurst(t *testing.T) {
	svc := NewService(&storingRepo{fakeRepo{catalogTypes: map[string]*db.ResourceType{}}})
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, capped := 0, 0
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := svc.CreateType("owner-1", fmt.Sprintf("t%d", i), []string{"use"})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, ErrTooManyTypes):
				capped++
			default:
				t.Errorf("create %d: %v", i, err)
			}
		}(i)
	}
	wg.Wait()
	if ok != maxCustomTypes || capped != 40-maxCustomTypes {
		t.Fatalf("40 at once: %d made, %d capped; want %d and %d", ok, capped, maxCustomTypes, 40-maxCustomTypes)
	}
}
