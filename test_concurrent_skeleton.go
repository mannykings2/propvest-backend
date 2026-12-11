package main

import (
	"bytes"
	"fmt"
	"net/http"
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

	// HTTP client with unlimited connections
	client := &http.Client{
		Timeout: 30 * time.Second,
		Transport: &http.Transport{
			MaxConnsPerHost: 0, // 0 = unlimited
		},
	}

	baseTime := time.Now()
	fmt.Printf("Starting %d concurrent requests at %s\n", numRequests, baseTime.Format("15:04:05.000"))
	fmt.Printf("HTTP Client: MaxConnsPerHost=0 (unlimited)\n")
	fmt.Printf("Database Pool: DB_MAX_OPEN_CONNS=100\n\n")

	// TODO: Add httptrace import above
	// TODO: Add ClientTrace with GotConn callback in the loop below

	for i := 0; i < numRequests; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()

			req, _ := http.NewRequest("POST",
				"http://localhost:8080/api/webhooks/paystack",
				bytes.NewBufferString(payload))
			req.Header.Set("Content-Type", "application/json")

			// TODO: Add httptrace here

			resp, err := client.Do(req)
			if err != nil {
				fmt.Printf("Request %d failed: %v\n", id, err)
				return
			}
			defer resp.Body.Close()

			fmt.Printf("[%s] Request %d COMPLETED - Status: %d\n",
				time.Now().Format("15:04:05.000"), id, resp.StatusCode)
		}(i)
	}

	wg.Wait()

	// TODO: Add concurrency analysis section below
	fmt.Println("\n=== CONCURRENCY ANALYSIS ===")
	fmt.Println("Analysis code to be added...")
}
