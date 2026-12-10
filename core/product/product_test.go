package product

import "testing"

type registryFixture ID

func (p registryFixture) Descriptor() Descriptor { return Descriptor{ID: ID(p)} }

func TestRegistry(t *testing.T) {
	first, second := registryFixture("first-fixture"), registryFixture("second-fixture")
	original := All()
	t.Cleanup(func() {
		registry.Lock()
		defer registry.Unlock()
		delete(registry.byID, ID(first))
		delete(registry.byID, ID(second))
		registry.ordered = original
	})
	Register(first)
	Register(second)

	p, ok := Lookup(ID(first))
	if !ok || p != first {
		t.Fatalf("lookup = %v, %t", p, ok)
	}
	if _, ok := Lookup("missing-fixture"); ok {
		t.Fatal("unexpected product found")
	}
	all := All()
	if len(all) != 2 || all[0] != first || all[1] != second {
		t.Fatalf("all = %v", all)
	}
	all[0] = second
	if All()[0] != first {
		t.Fatal("caller modified registration order")
	}

	for _, tt := range []struct {
		name string
		p    registryFixture
	}{
		{"empty ID", ""},
		{"duplicate ID", first},
	} {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("Register did not panic")
				}
			}()
			Register(tt.p)
		})
	}
}
