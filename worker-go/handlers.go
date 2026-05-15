package main

import (
	"encoding/json"
	"net/http"
)

type QueryRequest struct {
	Query     string        `json:"query"`
	QueryType string        `json:"query_type"`
	TableName string        `json:"table_name"`
	DBName    string        `json:"db_name"`
	Params    []interface{} `json:"params,omitempty"`
}

func executeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Only POST allowed", http.StatusMethodNotAllowed)
		return
	}

	token := r.Header.Get("X-Master-Token")
	if token != MasterToken {
		responseJSON(w, QueryResponse{Status: "error", Error: "Unauthorized"})
		return
	}

	var req QueryRequest
	err := json.NewDecoder(r.Body).Decode(&req)
	if err != nil {
		responseJSON(w, QueryResponse{Status: "error", Error: "Invalid JSON: " + err.Error()})
		return
	}

	if req.Query == "" {
		responseJSON(w, QueryResponse{Status: "error", Error: "Empty query"})
		return
	}

	dbName := req.DBName
	if dbName == "" {
		dbName = "postgres"
	}

	switch req.QueryType {
	case "CREATE_DB":
		defaultDB := GetDB("postgres")
		if defaultDB == nil {
			responseJSON(w, QueryResponse{Status: "error", Error: "Default database not available"})
			return
		}
		_, err := defaultDB.Exec(req.Query)
		if err != nil {
			responseJSON(w, QueryResponse{Status: "error", Error: err.Error()})
			return
		}
		GetDB(dbName)
		responseJSON(w, QueryResponse{Status: "success"})
		return

	case "DROP_DB":
		CloseDB(dbName)
		defaultDB := GetDB("postgres")
		if defaultDB == nil {
			responseJSON(w, QueryResponse{Status: "error", Error: "Default database not available"})
			return
		}
		_, _ = defaultDB.Exec("SELECT pg_terminate_backend(pg_stat_activity.pid) FROM pg_stat_activity WHERE pg_stat_activity.datname = $1 AND pid <> pg_backend_pid()", dbName)
		_, err := defaultDB.Exec(req.Query)
		if err != nil {
			responseJSON(w, QueryResponse{Status: "error", Error: err.Error()})
			return
		}
		responseJSON(w, QueryResponse{Status: "success"})
		return
	}

	result := ExecuteQuery(req.Query, req.Params, dbName)

	responseJSON(w, result)
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	defaultDB := GetDB("postgres")
	if defaultDB == nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{"status": "down", "error": "default database unavailable"})
		return
	}
	err := defaultDB.Ping()
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		json.NewEncoder(w).Encode(map[string]string{"status": "down", "error": err.Error()})
		return
	}

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(map[string]string{"status": "alive"})
}

func responseJSON(w http.ResponseWriter, res QueryResponse) {
	w.Header().Set("Content-Type", "application/json")
	if res.Status != "success" {
		w.WriteHeader(http.StatusBadRequest)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	json.NewEncoder(w).Encode(res)
}
