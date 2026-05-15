package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"time"
)

type QueryRequest struct {
	Query     string        `json:"query"`
	QueryType string        `json:"query_type"`
	TableName string        `json:"table_name"`
	DBName    string        `json:"db_name"`
	Params    []interface{} `json:"params,omitempty"`
}

type QueryResponse struct {
	Status string                   `json:"status"`
	Data   []map[string]interface{} `json:"data"`
	Error  string                   `json:"error"`
}

type taggedResponse struct {
	workerID int
	response QueryResponse
}

func SendToWorker(workerID int, req QueryRequest) QueryResponse {
	worker := GetWorkerByID(workerID)
	if worker == nil {
		return QueryResponse{Status: "error", Error: "Worker down"}
	}

	jsonData, _ := json.Marshal(req)

	reqHTTP, err := http.NewRequest("POST", worker.Address+"/execute", bytes.NewBuffer(jsonData))
	if err != nil {
		return QueryResponse{Status: "error", Error: err.Error()}
	}
	reqHTTP.Header.Set("Content-Type", "application/json")
	reqHTTP.Header.Set("X-Master-Token", MasterToken)

	timeout := 3 * time.Second
	if req.QueryType == "DROP_DB" || req.QueryType == "CREATE_DB" {
		timeout = 10 * time.Second
	}

	client := http.Client{Timeout: timeout}
	resp, err := client.Do(reqHTTP)
	if err != nil {
		return QueryResponse{Status: "error", Error: err.Error()}
	}
	defer resp.Body.Close()

	var result QueryResponse
	json.NewDecoder(resp.Body).Decode(&result)
	return result
}

func ReplicateQuery(req QueryRequest, primaryID, replicaID int) (QueryResponse, QueryResponse) {
	ch := make(chan taggedResponse, 2)

	go func() { ch <- taggedResponse{workerID: primaryID, response: SendToWorker(primaryID, req)} }()
	if replicaID != primaryID {
		go func() { ch <- taggedResponse{workerID: replicaID, response: SendToWorker(replicaID, req)} }()
	} else {
		go func() { ch <- taggedResponse{workerID: replicaID, response: QueryResponse{Status: "skipped"}} }()
	}

	var primaryRes, replicaRes QueryResponse
	for i := 0; i < 2; i++ {
		tr := <-ch
		if tr.workerID == primaryID {
			primaryRes = tr.response
		} else {
			replicaRes = tr.response
		}
	}
	return primaryRes, replicaRes
}
