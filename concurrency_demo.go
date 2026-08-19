package main

import (
    "fmt"
    "sync"
    "time"
)

func synchronousExample() {
    fmt.Println("Synchronous: Task A")
    time.Sleep(200 * time.Millisecond)
    fmt.Println("Synchronous: Task B")
}

func asynchronousExample(done chan string) {
    time.Sleep(300 * time.Millisecond)
    done <- "Asynchronous: completed in a goroutine"
}

func raceConditionExample() {
    var counter int
    var wg sync.WaitGroup

    for i := 0; i < 1000; i++ {
        wg.Add(1)
        go func() {
            defer wg.Done()
            counter++
        }()
    }

    wg.Wait()
    fmt.Println("Race condition demo result:", counter)
}

func mutexExample() {
    var counter int
    var mu sync.Mutex
    var wg sync.WaitGroup

    for i := 0; i < 1000; i++ {
        wg.Add(1)
        go func() {
            defer wg.Done()
            mu.Lock()
            counter++
            mu.Unlock()
        }()
    }

    wg.Wait()
    fmt.Println("Mutex fixed result:", counter)
}

func deadlockExample() {
    var mu1, mu2 sync.Mutex

    go func() {
        mu1.Lock()
        time.Sleep(100 * time.Millisecond)
        mu2.Lock()
        mu2.Unlock()
        mu1.Unlock()
    }()

    go func() {
        mu2.Lock()
        time.Sleep(100 * time.Millisecond)
        mu1.Lock()
        mu1.Unlock()
        mu2.Unlock()
    }()

    time.Sleep(500 * time.Millisecond)
    fmt.Println("Deadlock example: two goroutines blocked each other")
}

func waitGroupExample() {
    var wg sync.WaitGroup

    for i := 1; i <= 3; i++ {
        wg.Add(1)
        go func(id int) {
            defer wg.Done()
            fmt.Println("Go routine", id, "running")
            time.Sleep(200 * time.Millisecond)
        }(i)
    }

    wg.Wait()
    fmt.Println("WaitGroup: all goroutines finished")
}

func eventExample(event chan string) {
    time.Sleep(400 * time.Millisecond)
    event <- "Event: signal received"
}

func main() {
    fmt.Println("=== Concurrency Concepts Demo ===")

    synchronousExample()

    done := make(chan string, 1)
    go asynchronousExample(done)
    fmt.Println(<-done)

    fmt.Println("\nRace condition example")
    raceConditionExample()

    fmt.Println("\nMutex example")
    mutexExample()

    fmt.Println("\nWaitGroup example")
    waitGroupExample()

    fmt.Println("\nEvent example")
    eventCh := make(chan string, 1)
    go eventExample(eventCh)
    fmt.Println(<-eventCh)

    fmt.Println("\nThread concept")
    fmt.Println("In Go, a goroutine is a lightweight thread")

    fmt.Println("\nDeadlock concept")
    deadlockExample()
}
