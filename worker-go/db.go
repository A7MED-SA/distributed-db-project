package main

import (
	"database/sql"
	"encoding/json"
	"log"
	"sync"

	_ "github.com/lib/pq"
)

var (
	dbsMu sync.RWMutex
	DBs   = make(map[string]*sql.DB)
)

var defaultConnStr string

func InitDB(connStr string) {
	defaultConnStr = connStr

	db, err := sql.Open("postgres", connStr)
	if err != nil {
		log.Fatal("Failed to connect to Postgres:", err)
	}
	err = db.Ping()
	if err != nil {
		log.Fatal("Cannot ping Postgres:", err)
	}

	dbsMu.Lock()
	DBs["postgres"] = db
	dbsMu.Unlock()

	log.Println("Connected to Postgres (default: postgres)")
}

func GetDB(dbName string) *sql.DB {
	dbsMu.RLock()
	db, ok := DBs[dbName]
	dbsMu.RUnlock()
	if ok {
		return db
	}

	connStr := replaceDBName(defaultConnStr, dbName)

	newDB, err := sql.Open("postgres", connStr)
	if err != nil {
		log.Printf("Failed to connect to database '%s': %v", dbName, err)
		return nil
	}

	err = newDB.Ping()
	if err != nil {
		log.Printf("Cannot ping database '%s': %v", dbName, err)
		newDB.Close()
		return nil
	}

	dbsMu.Lock()
	DBs[dbName] = newDB
	dbsMu.Unlock()

	log.Printf("Connected to database '%s'", dbName)
	return newDB
}

func replaceDBName(connStr, newDBName string) string {
	prefix := "dbname="
	for i := 0; i < len(connStr); i++ {
		if i+len(prefix) <= len(connStr) && connStr[i:i+len(prefix)] == prefix {
			start := i + len(prefix)
			end := start
			for end < len(connStr) && connStr[end] != ' ' {
				end++
			}
			return connStr[:start] + newDBName + connStr[end:]
		}
	}
	return connStr
}

func CloseDB(dbName string) {
	dbsMu.Lock()
	defer dbsMu.Unlock()
	if db, ok := DBs[dbName]; ok {
		db.Close()
		delete(DBs, dbName)
		log.Printf("Closed connection to database '%s'", dbName)
	}
}

type QueryResponse struct {
	Status string                   `json:"status"`
	Data   []map[string]interface{} `json:"data"`
	Error  string                   `json:"error"`
}

func ExecuteQuery(query string, params []interface{}, dbName string) QueryResponse {
	if query == "" {
		return QueryResponse{Status: "error", Error: "Empty query"}
	}

	db := GetDB(dbName)
	if db == nil {
		return QueryResponse{Status: "error", Error: "Cannot connect to database: " + dbName}
	}

	firstWord := ""
	if len(query) > 6 {
		firstWord = query[:6]
	}

	if firstWord == "SELECT" || firstWord == "select" {
		return executeSelect(db, query, params)
	}

	return executeExec(db, query, params)
}

func executeSelect(db *sql.DB, query string, params []interface{}) QueryResponse {
	rows, err := db.Query(query, params...)
	if err != nil {
		return QueryResponse{Status: "error", Error: err.Error()}
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return QueryResponse{Status: "error", Error: err.Error()}
	}

	colCount := len(columns)

	var result []map[string]interface{}

	for rows.Next() {
		values := make([]interface{}, colCount)
		valuePtrs := make([]interface{}, colCount)
		for i := range values {
			valuePtrs[i] = &values[i]
		}

		err := rows.Scan(valuePtrs...)
		if err != nil {
			return QueryResponse{Status: "error", Error: err.Error()}
		}

		rowMap := make(map[string]interface{})
		for i, col := range columns {
			val := values[i]
			if b, ok := val.([]byte); ok {
				rowMap[col] = string(b)
			} else {
				rowMap[col] = val
			}
		}

		result = append(result, rowMap)
	}

	if err = rows.Err(); err != nil {
		return QueryResponse{Status: "error", Error: err.Error()}
	}

	return QueryResponse{
		Status: "success",
		Data:   result,
	}
}

func executeExec(db *sql.DB, query string, params []interface{}) QueryResponse {
	result, err := db.Exec(query, params...)
	if err != nil {
		return QueryResponse{Status: "error", Error: err.Error()}
	}

	rowsAffected, _ := result.RowsAffected()

	return QueryResponse{
		Status: "success",
		Data: []map[string]interface{}{
			{"rows_affected": rowsAffected},
		},
	}
}

func jsonString(v interface{}) string {
	b, _ := json.Marshal(v)
	return string(b)
}
