package product

import "testing"

type registryFixture ID

func (p registryFixture) Descriptor() Descriptor { return Descriptor{ID: ID(p)} }

func TestRegistry(t *testing.T) {
	first, second := registryFixture("first-fixture"), registryFixture("second-fixture")
	registry := NewRegistry()
	registry.Register(first)
	registry.Register(second)

	p, ok := registry.Lookup(ID(first))
	if !ok || p != first {
		t.Fatalf("lookup = %v, %t", p, ok)
	}
	if _, ok := registry.Lookup("missing-fixture"); ok {
		t.Fatal("unexpected product found")
	}
	all := registry.All()
	if len(all) != 2 || all[0] != first || all[1] != second {
		t.Fatalf("all = %v", all)
	}
	all[0] = second
	if registry.All()[0] != first {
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
			registry.Register(tt.p)
		})
	}
}
