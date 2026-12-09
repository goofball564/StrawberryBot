package main

import (
	"slices"
	"testing"
)

func TestFacts(t *testing.T) {
	err := refreshFacts()
	if err != nil {
		t.Fatal("could not refresh facts")
	}

	if len(strawberryFacts.facts) == 0 {
		t.Fatal("no strawberry facts")
	}
	for i, f := range strawberryFacts.facts {
		if f == "" || len(f) > 500 {
			t.Errorf("fact %d has invalid length %d", i, len(f))
		}
	}
	for range 100 {
		if f := randomFact(); !slices.Contains(strawberryFacts.facts, f) {
			t.Fatalf("randomFact returned unknown fact %q", f)
		}
	}
}
