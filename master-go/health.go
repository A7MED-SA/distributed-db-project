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
	if err != nil {
		worker.IsAlive = false
		log.Printf("DOWN Worker %s", worker.Address)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		worker.IsAlive = false
		log.Printf("DOWN Worker %s (status: %d)", worker.Address, resp.StatusCode)
		return
	}

	worker.IsAlive = true
	log.Printf("UP Worker %s", worker.Address)
}
