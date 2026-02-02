package main

import (
	"bufio"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

func main() {

	// 1. Race Conditions
	// atomicOperations()

	// 2. Concurrent Write on Map - Fails
	// collectionsOperations()

	// 3. Concurrent Write on Map - Succeeds
	// mutexCollectionOperations()
	// rwMutexCollectionOperations()
	// syncMapCollectionOperations()

	// 4. File Writing
	// unbufferedFileWriter()
	// bufferedFileWriter()

	// 5. Context Switching
	runtime.GOMAXPROCS(1)
	contextSwitchingOperations()
}

func atomicOperations() {
	fmt.Println("\n--------------------------------")
	fmt.Println("atomicOperations")
	fmt.Println("--------------------------------")
	var regular int
	var ops atomic.Uint64
	var wg sync.WaitGroup

	for range 50 {
		wg.Go(func() {
			for range 1000 {
				regular += 1
				ops.Add(1)
			}
		})
	}

	wg.Wait()
	fmt.Println("ops:", ops.Load())
	fmt.Println("regular:", regular)
	fmt.Println("--------------------------------")
}

func collectionsOperations() {
	fmt.Println("\n--------------------------------")
	fmt.Println("collectionsOperations")
	fmt.Println("--------------------------------")

	var dict map[int]int
	dict = make(map[int]int)

	var wg sync.WaitGroup
	num_routines := 50

	for g := 1; g <= num_routines; g++ {
		wg.Go(func() {
			for i := 1; i <= 1000; i++ {
				dict[g*1000+i] = 1
			}
		})
	}
	wg.Wait()
	fmt.Println("len(dict):", len(dict))
	fmt.Println("--------------------------------")

}

func mutexCollectionOperations() {
	fmt.Println("\n--------------------------------")
	fmt.Println("mutexCollectionOperations")
	fmt.Println("--------------------------------")
	start := time.Now()
	var (
		dict map[int]int
		mu   sync.Mutex
	)
	dict = make(map[int]int)

	var wg sync.WaitGroup
	num_routines := 50

	for g := 1; g <= num_routines; g++ {
		wg.Go(func() {
			for i := 1; i <= 1000; i++ {
				mu.Lock()
				dict[g*1000+i] = 1
				mu.Unlock()
			}

		})
	}

	wg.Wait()
	fmt.Println("len(dict):", len(dict))
	timeTaken(start, "mutexCollectionOperations")
	fmt.Println("--------------------------------")
}

func rwMutexCollectionOperations() {
	fmt.Println("\n--------------------------------")
	fmt.Println("rwMutexCollectionOperations")
	fmt.Println("--------------------------------")
	start := time.Now()
	var (
		dict map[int]int
		mu   sync.RWMutex
	)
	dict = make(map[int]int)

	var wg sync.WaitGroup
	num_routines := 50

	for g := 1; g <= num_routines; g++ {
		wg.Go(func() {
			for i := 1; i <= 1000; i++ {
				mu.Lock()
				dict[g*1000+i] = 1
				mu.Unlock()
			}

		})
	}

	wg.Wait()
	fmt.Println("len(dict):", len(dict))
	timeTaken(start, "rwMutexCollectionOperations")
	fmt.Println("--------------------------------")
}

func syncMapCollectionOperations() {
	fmt.Println("\n--------------------------------")
	fmt.Println("syncMapCollectionOperations")
	fmt.Println("--------------------------------")
	start := time.Now()
	var dict sync.Map

	var wg sync.WaitGroup
	num_routines := 50

	for g := 1; g <= num_routines; g++ {
		wg.Go(func() {
			for i := 1; i <= 1000; i++ {
				dict.Store(g*1000+i, i)
			}

		})
	}

	wg.Wait()
	count := 0
	dict.Range(func(key, value any) bool {
		count++
		return true
	})
	fmt.Printf("len(dict): %d\n", count)
	timeTaken(start, "syncMapCollectionOperations")
	fmt.Println("--------------------------------")
}

// References: https://gobyexample.com/writing-files
func unbufferedFileWriter() {
	fmt.Println("\n--------------------------------")
	fmt.Println("unbufferedFileWriter")
	fmt.Println("--------------------------------")
	file, err := os.Create("unbufferedFileWriter.txt")
	if err != nil {
		fmt.Println("Error creating file:", err)
		return
	}

	start := time.Now()
	defer file.Close()

	for i := 0; i < 100000; i++ {
		file.Write([]byte("Writing to file...." + strconv.Itoa(i) + "\n"))
	}

	timeTaken(start, "unbufferedFileWriter")
	fmt.Println("--------------------------------")
}

// References: https://gobyexample.com/writing-files
// https://pkg.go.dev/bufio#Writer.WriteString
func bufferedFileWriter() {
	fmt.Println("\n--------------------------------")
	fmt.Println("bufferedFileWriter")
	fmt.Println("--------------------------------")
	start := time.Now()
	file, err := os.Create("bufferedFileWriter.txt")
	if err != nil {
		fmt.Println("Error creating file:", err)
		return
	}
	defer file.Close()

	writer := bufio.NewWriter(file)
	for i := 0; i < 100000; i++ {
		writer.WriteString("Writing to file...." + strconv.Itoa(i) + "\n")
	}
	writer.Flush()
	timeTaken(start, "bufferedFileWriter")
	fmt.Println("--------------------------------")
}

func contextSwitchingOperations() {
	fmt.Println("\n--------------------------------")
	fmt.Println("contextSwitchingOperations")
	fmt.Println("--------------------------------")

	var wg sync.WaitGroup

	// Channel Operations Referred from https://gobyexample.com/channel-synchronization
	ch := make(chan int)
	start := time.Now()

	wg.Go(func() {
		for i := 0; i < 1000000; i++ {
			ch <- i //Write to channel
			<-ch    // Read from channel
		}
	})

	wg.Go(func() {
		for i := 0; i < 1000000; i++ {
			<-ch    // Read from channel
			ch <- i //Write to channel
		}
	})

	wg.Wait()
	timeTaken(start, "contextSwitchingOperations")
	fmt.Println("Average Switch Time:", time.Since(start).Seconds()/2000000)
	fmt.Println("--------------------------------")
}

func timeTaken(start time.Time, funcName string) {
	fmt.Printf("%s took %f seconds\n", funcName, time.Since(start).Seconds())
}
