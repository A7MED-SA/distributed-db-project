package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

func responseHelper(w http.ResponseWriter, status int, data interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func autoRegisterTable(dbName, tableName, shardKey string) bool {
	if !tableExistsOnWorker(dbName, tableName) {
		return false
	}
	meta.SetTable(dbName, TableInfo{TableName: tableName, ShardKey: shardKey})
	return true
}

func dbExistsOnWorker(dbName string) bool {
	for _, w := range Workers {
		if w.IsAlive {
			res := SendToWorker(w.ID, QueryRequest{
				Query: "SELECT 1", QueryType: "SELECT", DBName: dbName,
			})
			if res.Status == "success" {
				return true
			}
		}
	}
	return false
}

func CreateDB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName string `json:"db_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !validIdent(req.DBName) {
		responseHelper(w, 400, map[string]string{"error": "Invalid database name"})
		return
	}

	if dbExistsOnWorker(req.DBName) {
		meta.RegisterDB(req.DBName)
		responseHelper(w, 200, map[string]interface{}{
			"status": "success", "db_name": req.DBName,
			"message": "already exists in PostgreSQL, registered in metadata",
		})
		return
	}

	meta.CreateDB(req.DBName)

	query := "CREATE DATABASE " + req.DBName
	errCh := make(chan error, len(Workers))
	sent := 0
	for _, w := range Workers {
		if w.IsAlive {
			sent++
			go func(id int) {
				res := SendToWorker(id, QueryRequest{Query: query, QueryType: "CREATE_DB", DBName: req.DBName})
				if res.Status != "success" {
					errCh <- fmt.Errorf("worker %d: %s", id, res.Error)
				} else {
					errCh <- nil
				}
			}(w.ID)
		}
	}

	errors := []string{}
	for i := 0; i < sent; i++ {
		if err := <-errCh; err != nil {
			errors = append(errors, err.Error())
		}
	}

	if len(errors) > 0 {
		responseHelper(w, 200, map[string]interface{}{
			"status": "success", "db_name": req.DBName,
			"warnings": errors,
		})
		return
	}

	responseHelper(w, 200, map[string]interface{}{"status": "success", "db_name": req.DBName})
}

func DropDB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName string `json:"db_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !validIdent(req.DBName) {
		responseHelper(w, 400, map[string]string{"error": "Invalid database name"})
		return
	}

	if !meta.DBExists(req.DBName) {
		responseHelper(w, 404, map[string]string{"error": "Database not found: " + req.DBName})
		return
	}

	query := "DROP DATABASE IF EXISTS " + req.DBName
	errCh := make(chan error, len(Workers))
	sent := 0
	for _, w := range Workers {
		if w.IsAlive {
			sent++
			go func(id int) {
				res := SendToWorker(id, QueryRequest{Query: query, QueryType: "DROP_DB", DBName: req.DBName})
				if res.Status != "success" {
					errCh <- fmt.Errorf("worker %d: %s", id, res.Error)
				} else {
					errCh <- nil
				}
			}(w.ID)
		}
	}

	errors := []string{}
	for i := 0; i < sent; i++ {
		if err := <-errCh; err != nil {
			errors = append(errors, err.Error())
		}
	}

	meta.DropDB(req.DBName)

	if len(errors) > 0 {
		responseHelper(w, 200, map[string]interface{}{
			"status": "partial", "db_name": req.DBName,
			"warnings": errors,
		})
		return
	}

	responseHelper(w, 200, map[string]interface{}{"status": "success", "db_name": req.DBName})
}

func CreateTable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName    string `json:"db_name"`
		TableName string `json:"table_name"`
		Columns   string `json:"columns"`
		ShardKey  string `json:"shard_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !validIdent(req.DBName) {
		responseHelper(w, 400, map[string]string{"error": "Invalid database name"})
		return
	}
	if !validIdent(req.TableName) {
		responseHelper(w, 400, map[string]string{"error": "Invalid table name"})
		return
	}
	if !validColumns(req.Columns) {
		responseHelper(w, 400, map[string]string{"error": "Invalid columns definition"})
		return
	}
	if !validIdent(req.ShardKey) {
		responseHelper(w, 400, map[string]string{"error": "Invalid shard_key"})
		return
	}
	if !meta.DBExists(req.DBName) {
		responseHelper(w, 404, map[string]string{"error": "Database not found: " + req.DBName})
		return
	}

	if tableExistsOnWorker(req.DBName, req.TableName) {
		meta.SetTable(req.DBName, TableInfo{
			TableName: req.TableName,
			ShardKey:  req.ShardKey,
		})
		responseHelper(w, 200, map[string]interface{}{
			"status": "success", "table": req.TableName, "db_name": req.DBName,
			"shard_key": req.ShardKey,
			"message":   "already exists in PostgreSQL, registered in metadata",
		})
		return
	}

	meta.SetTable(req.DBName, TableInfo{
		TableName: req.TableName,
		ShardKey:  req.ShardKey,
	})

	query := "CREATE TABLE IF NOT EXISTS " + req.TableName + " (" + req.Columns + ")"
	errCh := make(chan error, len(Workers))
	sent := 0
	for _, w := range Workers {
		if w.IsAlive {
			sent++
			go func(id int) {
				res := SendToWorker(id, QueryRequest{
					Query: query, QueryType: "CREATE_TABLE", TableName: req.TableName, DBName: req.DBName,
				})
				if res.Status != "success" {
					errCh <- fmt.Errorf("worker %d: %s", id, res.Error)
				} else {
					errCh <- nil
				}
			}(w.ID)
		}
	}

	errors := []string{}
	for i := 0; i < sent; i++ {
		if err := <-errCh; err != nil {
			errors = append(errors, err.Error())
		}
	}

	if len(errors) > 0 {
		responseHelper(w, 200, map[string]interface{}{
			"status": "partial", "table": req.TableName, "db_name": req.DBName,
			"shard_key": req.ShardKey, "warnings": errors,
		})
		return
	}

	responseHelper(w, 200, map[string]interface{}{
		"status": "success", "table": req.TableName, "db_name": req.DBName,
		"shard_key": req.ShardKey,
		"message":   "Table created on all workers",
	})
}

func Insert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName    string                 `json:"db_name"`
		TableName string                 `json:"table_name"`
		Data      map[string]interface{} `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !meta.DBExists(req.DBName) {
		responseHelper(w, 404, map[string]string{"error": "Database not found: " + req.DBName})
		return
	}

	tableInfo, exists := meta.GetTable(req.DBName, req.TableName)
	if !exists {
		shardKey := ""
		for k := range req.Data {
			shardKey = k
			break
		}
		if autoRegisterTable(req.DBName, req.TableName, shardKey) {
			tableInfo, exists = meta.GetTable(req.DBName, req.TableName)
		}
		if !exists {
			responseHelper(w, 404, map[string]string{"error": "Table not found"})
			return
		}
	}

	shardValue, hasShardKey := req.Data[tableInfo.ShardKey]
	if !hasShardKey {
		responseHelper(w, 400, map[string]string{
			"error": "Missing shard_key: " + tableInfo.ShardKey,
		})
		return
	}

	primaryID := GetShard(shardValue)
	replicaID := GetReplicaID(primaryID)

	columns, paramRefs, params := buildInsertParts(req.Data)
	query := "INSERT INTO " + req.TableName + " (" + columns + ") VALUES (" + paramRefs + ")"

	primaryRes, replicaRes := ReplicateQuery(QueryRequest{
		Query: query, QueryType: "INSERT", TableName: req.TableName,
		DBName: req.DBName, Params: params,
	}, primaryID, replicaID)

	if primaryRes.Status != "success" && replicaRes.Status != "success" {
		responseHelper(w, 500, map[string]interface{}{
			"status": "error", "db_name": req.DBName,
			"error": "Insert failed on both primary and replica workers",
			"primary_error": primaryRes.Error, "replica_error": replicaRes.Error,
		})
		return
	}

	overall := "success"
	if primaryRes.Status != "success" || replicaRes.Status != "success" {
		overall = "partial"
	}

	primaryWorker := GetWorkerByID(primaryID)
	replicaWorker := GetWorkerByID(replicaID)

	respData := map[string]interface{}{
		"status": overall, "db_name": req.DBName,
		"primary": primaryRes.Status, "replica": replicaRes.Status,
		"primary_worker": primaryID, "replica_worker": replicaID, "shard_value": shardValue,
	}
	if primaryWorker != nil {
		respData["primary_address"] = primaryWorker.Address
	}
	if replicaWorker != nil {
		respData["replica_address"] = replicaWorker.Address
	}

	responseHelper(w, 200, respData)
}

func Select(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName     string      `json:"db_name"`
		TableName  string      `json:"table_name"`
		Condition  string      `json:"condition"`
		ShardValue interface{} `json:"shard_value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !meta.DBExists(req.DBName) {
		responseHelper(w, 404, map[string]string{"error": "Database not found: " + req.DBName})
		return
	}

	_, exists := meta.GetTable(req.DBName, req.TableName)
	if !exists {
		if autoRegisterTable(req.DBName, req.TableName, "") {
			exists = true
		}
	}
	if !exists {
		responseHelper(w, 404, map[string]string{"error": "Table not found"})
		return
	}

	if req.Condition != "" && !validCondition(req.Condition) {
		responseHelper(w, 400, map[string]string{"error": "Invalid condition"})
		return
	}

	query := "SELECT * FROM " + req.TableName
	if req.Condition != "" {
		query += " WHERE " + req.Condition
	}

	if req.ShardValue != nil {
		primaryID := GetShard(req.ShardValue)
		replicaID := GetReplicaID(primaryID)

		result := QueryResponse{}
		worker := GetWorkerByID(primaryID)
		if worker != nil {
			result = SendToWorker(primaryID, QueryRequest{
				Query: query, QueryType: "SELECT", TableName: req.TableName, DBName: req.DBName,
			})
		}

		if result.Status != "success" {
			worker = GetWorkerByID(replicaID)
			if worker != nil {
				result = SendToWorker(replicaID, QueryRequest{
					Query: query, QueryType: "SELECT", TableName: req.TableName, DBName: req.DBName,
				})
			}
		}

		if result.Status != "success" {
			responseHelper(w, 503, map[string]string{
				"error": "All workers unreachable for this shard",
			})
			return
		}

		responseHelper(w, 200, map[string]interface{}{
			"status": "success", "db_name": req.DBName,
			"data": result.Data, "worker": primaryID,
		})
		return
	}

	scatterGatherSelect(w, query, req.TableName, req.DBName)
}

func scatterGatherSelect(w http.ResponseWriter, query, tableName, dbName string) {
	type workerResult struct {
		workerID int
		data     []map[string]interface{}
	}

	aliveCount := 0
	for _, w := range Workers {
		if w.IsAlive {
			aliveCount++
		}
	}

	if aliveCount == 0 {
		responseHelper(w, 503, map[string]string{"error": "No workers available"})
		return
	}

	ch := make(chan workerResult, aliveCount)
	for _, w := range Workers {
		if !w.IsAlive {
			continue
		}
		go func(id int) {
			res := SendToWorker(id, QueryRequest{
				Query: query, QueryType: "SELECT", TableName: tableName, DBName: dbName,
			})
			ch <- workerResult{workerID: id, data: res.Data}
		}(w.ID)
	}

	var allData []map[string]interface{}
	seen := make(map[string]bool)
	for i := 0; i < aliveCount; i++ {
		wr := <-ch
		for _, row := range wr.data {
			key := dedupKey(row)
			if !seen[key] {
				seen[key] = true
				allData = append(allData, row)
			}
		}
	}

	responseHelper(w, 200, map[string]interface{}{
		"status": "success", "db_name": dbName,
		"data": allData,
		"method": "scatter-gather (deduplicated)",
	})
}

func Join(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName     string      `json:"db_name"`
		Table1     string      `json:"table1"`
		Table2     string      `json:"table2"`
		JoinOn     string      `json:"join_on"`
		ShardValue interface{} `json:"shard_value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !meta.DBExists(req.DBName) {
		responseHelper(w, 404, map[string]string{"error": "Database not found: " + req.DBName})
		return
	}

	if req.ShardValue == nil {
		responseHelper(w, 400, map[string]string{"error": "shard_value is required for join"})
		return
	}

	_, exists1 := meta.GetTable(req.DBName, req.Table1)
	_, exists2 := meta.GetTable(req.DBName, req.Table2)
	if !exists1 {
		if autoRegisterTable(req.DBName, req.Table1, "") {
			exists1 = true
		}
	}
	if !exists2 {
		if autoRegisterTable(req.DBName, req.Table2, "") {
			exists2 = true
		}
	}
	if !exists1 || !exists2 {
		responseHelper(w, 404, map[string]string{"error": "Table not found"})
		return
	}

	if !validJoinCondition(req.JoinOn) {
		responseHelper(w, 400, map[string]string{"error": "Invalid join condition"})
		return
	}

	primaryID := GetShard(req.ShardValue)
	replicaID := GetReplicaID(primaryID)

	shardKey := getShardKey(req.DBName, req.Table1)

	var query string
	if shardKey != "" {
		query = "SELECT * FROM " + req.Table1 + " JOIN " + req.Table2 +
			" ON " + req.JoinOn +
			" WHERE " + req.Table1 + "." + shardKey + " = " + jsonString(req.ShardValue)
	} else {
		query = "SELECT * FROM " + req.Table1 + " JOIN " + req.Table2 +
			" ON " + req.JoinOn
	}

	result := QueryResponse{}
	worker := GetWorkerByID(primaryID)
	if worker != nil {
		result = SendToWorker(primaryID, QueryRequest{
			Query: query, QueryType: "SELECT", TableName: req.Table1, DBName: req.DBName,
		})
	}

	if result.Status != "success" {
		worker = GetWorkerByID(replicaID)
		if worker != nil {
			result = SendToWorker(replicaID, QueryRequest{
				Query: query, QueryType: "SELECT", TableName: req.Table1, DBName: req.DBName,
			})
		}
	}

	if result.Status != "success" {
		responseHelper(w, 503, map[string]string{
			"error": "All workers unreachable for join",
		})
		return
	}

	responseHelper(w, 200, map[string]interface{}{
		"status": "success", "db_name": req.DBName,
		"data": result.Data, "worker": primaryID,
		"note": "Local Join - all data on same worker (Colocation)",
	})
}

func Update(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName     string                 `json:"db_name"`
		TableName  string                 `json:"table_name"`
		Data       map[string]interface{} `json:"data"`
		Condition  string                 `json:"condition"`
		ShardValue interface{}            `json:"shard_value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !meta.DBExists(req.DBName) {
		responseHelper(w, 404, map[string]string{"error": "Database not found: " + req.DBName})
		return
	}

	_, tableExists := meta.GetTable(req.DBName, req.TableName)
	if !tableExists {
		if autoRegisterTable(req.DBName, req.TableName, "") {
			tableExists = true
		}
	}
	if !tableExists {
		responseHelper(w, 404, map[string]string{"error": "Table not found"})
		return
	}

	if req.ShardValue == nil {
		responseHelper(w, 400, map[string]string{"error": "shard_value is required"})
		return
	}

	if req.Condition == "" {
		responseHelper(w, 400, map[string]string{"error": "condition is required"})
		return
	}
	if !validCondition(req.Condition) {
		responseHelper(w, 400, map[string]string{"error": "Invalid condition"})
		return
	}

	primaryID := GetShard(req.ShardValue)
	replicaID := GetReplicaID(primaryID)

	setClause, params := buildSetClause(req.Data)
	query := "UPDATE " + req.TableName + " SET " + setClause + " WHERE " + req.Condition

	primaryRes, replicaRes := ReplicateQuery(QueryRequest{
		Query: query, QueryType: "UPDATE", TableName: req.TableName,
		DBName: req.DBName, Params: params,
	}, primaryID, replicaID)

	if primaryRes.Status != "success" && replicaRes.Status != "success" {
		responseHelper(w, 500, map[string]interface{}{
			"status": "error", "error": "Update failed on both workers",
		})
		return
	}

	overall := "success"
	if primaryRes.Status != "success" || replicaRes.Status != "success" {
		overall = "partial"
	}

	primaryWorker := GetWorkerByID(primaryID)
	replicaWorker := GetWorkerByID(replicaID)

	respData := map[string]interface{}{
		"status": overall, "db_name": req.DBName,
		"primary": primaryRes.Status, "replica": replicaRes.Status,
		"primary_worker": primaryID, "replica_worker": replicaID,
	}
	if primaryWorker != nil {
		respData["primary_address"] = primaryWorker.Address
	}
	if replicaWorker != nil {
		respData["replica_address"] = replicaWorker.Address
	}

	responseHelper(w, 200, respData)
}

func DeleteRecord(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName     string      `json:"db_name"`
		TableName  string      `json:"table_name"`
		Condition  string      `json:"condition"`
		ShardValue interface{} `json:"shard_value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !meta.DBExists(req.DBName) {
		responseHelper(w, 404, map[string]string{"error": "Database not found: " + req.DBName})
		return
	}

	if _, exists := meta.GetTable(req.DBName, req.TableName); !exists {
		if autoRegisterTable(req.DBName, req.TableName, "") {
			exists = true
		}
	}
	if _, exists := meta.GetTable(req.DBName, req.TableName); !exists {
		responseHelper(w, 404, map[string]string{"error": "Table not found"})
		return
	}

	if req.ShardValue == nil {
		responseHelper(w, 400, map[string]string{"error": "shard_value is required"})
		return
	}

	if req.Condition == "" {
		responseHelper(w, 400, map[string]string{"error": "condition is required"})
		return
	}
	if !validCondition(req.Condition) {
		responseHelper(w, 400, map[string]string{"error": "Invalid condition"})
		return
	}

	primaryID := GetShard(req.ShardValue)
	replicaID := GetReplicaID(primaryID)

	query := "DELETE FROM " + req.TableName + " WHERE " + req.Condition

	primaryRes, replicaRes := ReplicateQuery(QueryRequest{
		Query: query, QueryType: "DELETE", TableName: req.TableName,
		DBName: req.DBName,
	}, primaryID, replicaID)

	if primaryRes.Status != "success" && replicaRes.Status != "success" {
		responseHelper(w, 500, map[string]interface{}{
			"status": "error", "error": "Delete failed on both workers",
		})
		return
	}

	overall := "success"
	if primaryRes.Status != "success" || replicaRes.Status != "success" {
		overall = "partial"
	}

	primaryWorker := GetWorkerByID(primaryID)
	replicaWorker := GetWorkerByID(replicaID)

	respData := map[string]interface{}{
		"status": overall, "db_name": req.DBName,
		"primary": primaryRes.Status, "replica": replicaRes.Status,
		"primary_worker": primaryID, "replica_worker": replicaID,
	}
	if primaryWorker != nil {
		respData["primary_address"] = primaryWorker.Address
	}
	if replicaWorker != nil {
		respData["replica_address"] = replicaWorker.Address
	}

	responseHelper(w, 200, respData)
}

func DropTable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName    string `json:"db_name"`
		TableName string `json:"table_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !validIdent(req.DBName) {
		responseHelper(w, 400, map[string]string{"error": "Invalid database name"})
		return
	}
	if !validIdent(req.TableName) {
		responseHelper(w, 400, map[string]string{"error": "Invalid table name"})
		return
	}
	if !meta.DBExists(req.DBName) {
		responseHelper(w, 404, map[string]string{"error": "Database not found: " + req.DBName})
		return
	}

	query := "DROP TABLE IF EXISTS " + req.TableName
	errCh := make(chan error, len(Workers))
	sent := 0
	for _, w := range Workers {
		if w.IsAlive {
			sent++
			go func(id int) {
				res := SendToWorker(id, QueryRequest{
					Query: query, QueryType: "DROP_TABLE", TableName: req.TableName, DBName: req.DBName,
				})
				if res.Status != "success" {
					errCh <- fmt.Errorf("worker %d: %s", id, res.Error)
				} else {
					errCh <- nil
				}
			}(w.ID)
		}
	}

	errors := []string{}
	for i := 0; i < sent; i++ {
		if err := <-errCh; err != nil {
			errors = append(errors, err.Error())
		}
	}

	meta.DropTable(req.DBName, req.TableName)

	if len(errors) > 0 {
		responseHelper(w, 200, map[string]interface{}{
			"status": "partial", "db_name": req.DBName,
			"table": req.TableName, "warnings": errors,
		})
		return
	}

	responseHelper(w, 200, map[string]interface{}{"status": "success", "db_name": req.DBName, "table": req.TableName})
}

func RegisterDB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	var req struct {
		DBName string `json:"db_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		responseHelper(w, 400, map[string]string{"error": "Invalid JSON: " + err.Error()})
		return
	}

	if !validIdent(req.DBName) {
		responseHelper(w, 400, map[string]string{"error": "Invalid database name"})
		return
	}

	if meta.DBExists(req.DBName) {
		responseHelper(w, 200, map[string]interface{}{
			"status": "success", "db_name": req.DBName, "message": "already registered",
		})
		return
	}

	if !dbExistsOnWorker(req.DBName) {
		responseHelper(w, 404, map[string]string{
			"error": "Database not found on any worker: " + req.DBName,
		})
		return
	}

	meta.RegisterDB(req.DBName)

	responseHelper(w, 200, map[string]interface{}{
		"status": "success", "db_name": req.DBName, "message": "registered existing database",
	})
}

func ListDBs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}

	dbNames := meta.ListDBs()
	dbDetails := []map[string]interface{}{}
	for _, name := range dbNames {
		tables := meta.GetTableNames(name)
		dbDetails = append(dbDetails, map[string]interface{}{
			"db_name": name,
			"tables":  tables,
		})
	}

	responseHelper(w, 200, map[string]interface{}{
		"status": "success", "databases": dbDetails, "count": len(dbDetails),
	})
}

func GetStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		responseHelper(w, 405, map[string]string{"error": "Only POST allowed"})
		return
	}
	responseHelper(w, 200, meta.GetStatus())
}

func buildInsertParts(data map[string]interface{}) (cols, paramRefs string, params []interface{}) {
	first := true
	idx := 1
	for col, val := range data {
		if !validIdent(col) {
			continue
		}
		if !first {
			cols += ", "
			paramRefs += ", "
		}
		cols += col
		paramRefs += fmt.Sprintf("$%d", idx)
		params = append(params, val)
		first = false
		idx++
	}
	return
}

func buildSetClause(data map[string]interface{}) (string, []interface{}) {
	result := ""
	first := true
	idx := 1
	var params []interface{}
	for col, val := range data {
		if !validIdent(col) {
			continue
		}
		if !first {
			result += ", "
		}
		result += col + fmt.Sprintf(" = $%d", idx)
		params = append(params, val)
		first = false
		idx++
	}
	return result, params
}

func getShardKey(dbName, tableName string) string {
	info, ok := meta.GetTable(dbName, tableName)
	if !ok {
		return ""
	}
	return info.ShardKey
}

func jsonString(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func dedupKey(row map[string]interface{}) string {
	dedup := make(map[string]interface{})
	for k, v := range row {
		if k == "id" {
			continue
		}
		dedup[k] = v
	}
	b, _ := json.Marshal(dedup)
	return string(b)
}
