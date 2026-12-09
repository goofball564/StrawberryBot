package main

import (
	"math/rand/v2"
	"sync"
)

type facts struct {
	mu    sync.RWMutex
	facts []string
}

var strawberryFacts = facts{}

func refreshFacts() error {
	lines, err := fileToLines("facts.txt")
	if err != nil {
		return err
	}

	strawberryFacts.mu.Lock()
	strawberryFacts.facts = lines
	strawberryFacts.mu.Unlock()
	return nil
}

func randomFact() string {
	strawberryFacts.mu.RLock()
	var fact = strawberryFacts.facts[rand.IntN(len(strawberryFacts.facts))]
	strawberryFacts.mu.RUnlock()
	return fact
}
