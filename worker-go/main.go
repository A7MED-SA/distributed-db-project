package main

import (
	"flag"
	"log"
	"net/http"
	"os"
)

var MasterToken string

func init() {
	MasterToken = os.Getenv("MASTER_TOKEN")
	if MasterToken == "" {
		MasterToken = "default-master-token"
	}
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}
	db_port := os.Getenv("DB_PORT")
	if db_port == "" {
		db_port = "5432"
	}

	p := flag.String("port", port, "Port to run worker on")
	db_p := flag.String("db_port", db_port, "Port to run database on")
	flag.Parse()

	connStr := "user=postgres password=ahmed dbname=postgres sslmode=disable host=localhost port=" + *db_p

	InitDB(connStr)

	http.HandleFunc("/execute", executeHandler)
	http.HandleFunc("/health", healthHandler)

	addr := ":" + *p
	log.Printf("🟢 Worker Node running on http://localhost%s", addr)
	log.Printf("   Postgres: %s", connStr)
	log.Printf("   Endpoints: POST /execute | GET /health")

	err := http.ListenAndServe(addr, nil)
	if err != nil {
		log.Fatal("Server failed:", err)
	}
}
