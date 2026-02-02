package main

import (
	"fmt"
	"sync"
	"testing"
)

func TestRaceCondition(t *testing.T) {
	var regular int
	var wg sync.WaitGroup

	for range 50 {
		wg.Go(func() {
			for range 1000 {
				regular += 1
			}
		})
	}

	wg.Wait()
	fmt.Println("regular:", regular)
}
