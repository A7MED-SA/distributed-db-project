package main

import (
	"log"
	"net/http"
	"time"
)

func StartHealthMonitor() {
	ticker := time.NewTicker(5 * time.Second)
	go func() {
		for range ticker.C {
			for i := range Workers {
				go checkWorker(i)
			}
		}
	}()
}

func checkWorker(index int) {
	worker := &Workers[index]
	client := http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(worker.Address + "/health")

	wasAlive := worker.IsAlive

	if err != nil {
		worker.IsAlive = false
		if wasAlive {
			log.Printf("⚠️  Worker %d DOWN: %s", worker.ID, worker.Address)
		}
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		worker.IsAlive = false
		if wasAlive {
			log.Printf("⚠️  Worker %d DOWN: %s (status: %d)", worker.ID, worker.Address, resp.StatusCode)
		}
		return
	}

	worker.IsAlive = true
	if !wasAlive {
		log.Printf("✅ Worker %d UP: %s", worker.ID, worker.Address)
	}
}
