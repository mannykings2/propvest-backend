package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptrace"
	"sync"
	"time"
)

func main() {
	const numRequests = 100
	reference := "TEST-LOAD-001"

	payload := fmt.Sprintf(`{
		"event": "charge.success",
		"data": {
			"reference": "%s",
			"amount": 5000000,
			"status": "success",
			"customer": {"email": "test@example.com"}
		}
	}`, reference)

	var wg sync.WaitGroup
	var mu sync.Mutex
	connTimes := make([]time.Time, numRequests)
	statusCodes := make([]int, numRequests)

	// HTTP client with unlimited connections
	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxConnsPerHost: 0, // 0 = unlimited
		},
	}

	baseTime := time.Now()
	fmt.Printf("Starting %d concurrent requests at %s\n", numRequests, baseTime.Format("15:04:05.000"))
	fmt.Printf("Reference: %s\n\n", reference)

	for i := 0; i < numRequests; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()

			req, _ := http.NewRequest("POST",
				"http://localhost:8081/api/v1/webhooks/payment-test",
				bytes.NewBufferString(payload))
			req.Header.Set("Content-Type", "application/json")

			// httptrace: record when connection is actually obtained
			trace := &httptrace.ClientTrace{
				GotConn: func(info httptrace.GotConnInfo) {
					mu.Lock()
					connTimes[id] = time.Now()
					mu.Unlock()
					fmt.Printf("[%s] Request %d GOT CONNECTION (+%.1fms)\n",
						time.Now().Format("15:04:05.000"), id,
						time.Since(baseTime).Seconds()*1000)
				},
			}
			req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))

			resp, err := client.Do(req)
			if err != nil {
				fmt.Printf("Request %d failed: %v\n", id, err)
				return
			}
			defer resp.Body.Close()

			mu.Lock()
			statusCodes[id] = resp.StatusCode
			mu.Unlock()

			fmt.Printf("[%s] Request %d COMPLETED - Status: %d\n",
				time.Now().Format("15:04:05.000"), id, resp.StatusCode)
		}(i)
	}

	wg.Wait()

	// Calculate overlap
	fmt.Println("\n=== CONCURRENCY ANALYSIS ===")

	earliestConn := connTimes[0]
	latestConn := connTimes[0]
	for _, t := range connTimes {
		if !t.IsZero() {
			if t.Before(earliestConn) {
				earliestConn = t
			}
			if t.After(latestConn) {
				latestConn = t
			}
		}
	}

	window := latestConn.Sub(earliestConn).Milliseconds()
	fmt.Printf("All %d connections obtained within %dms window\n", numRequests, window)

	successCount := 0
	for _, code := range statusCodes {
		if code == 200 {
			successCount++
		}
	}

	fmt.Printf("%d requests returned 200 OK\n", successCount)

	if window < 100 {
		fmt.Println("✓ True concurrency confirmed")
	}

	fmt.Println("\n=== DATABASE VERIFICATION ===")
	fmt.Println("Run this query to verify:")
	fmt.Printf("SELECT COUNT(*) FROM wallet_transactions WHERE reference = '%s';\n", reference)
	fmt.Println("\nExpected results:")
	fmt.Println("  BUGGY version: Multiple errors due to race condition")
	fmt.Println("  FIXED version: 100 OK, 0 errors, 1 transaction (idempotent)")
}
