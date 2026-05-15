package main

import (
	"os"
	"regexp"
	"strings"
)

type Worker struct {
	ID      int
	Address string
	IsAlive bool
}

var Workers = []Worker{
	{ID: 1, Address: "http://localhost:8081", IsAlive: true},
	{ID: 2, Address: "http://localhost:8082", IsAlive: true},
	{ID: 3, Address: "http://localhost:8083", IsAlive: true},
}

var numWorkers = len(Workers)

var MasterToken string

var identRE = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)

func init() {
	MasterToken = os.Getenv("MASTER_TOKEN")
	if MasterToken == "" {
		MasterToken = "default-master-token"
	}
}

func validIdent(s string) bool {
	return identRE.MatchString(s)
}

var safeConditionRE = regexp.MustCompile(`^[a-zA-Z0-9_\s=<>!,'()]+$`)
var reservedWords = map[string]bool{
	"SELECT": true, "DROP": true, "DELETE": true, "INSERT": true,
	"UPDATE": true, "CREATE": true, "ALTER": true, "TRUNCATE": true,
	"EXEC": true, "EXECUTE": true, "UNION": true, "--": true,
}

func validCondition(s string) bool {
	if !safeConditionRE.MatchString(s) {
		return false
	}
	upper := strings.ToUpper(s)
	for word := range reservedWords {
		if strings.Contains(upper, word) {
			return false
		}
	}
	return true
}

func validColumns(s string) bool {
	if s == "" {
		return false
	}
	colsRE := regexp.MustCompile(`^[a-zA-Z0-9_,\s()]+$`)
	return colsRE.MatchString(s)
}

func validJoinCondition(s string) bool {
	if s == "" {
		return false
	}
	joinRE := regexp.MustCompile(`^[a-zA-Z0-9_.\s=]+$`)
	return joinRE.MatchString(s)
}

func tableExistsOnWorker(dbName, tableName string) bool {
	for _, w := range Workers {
		if w.IsAlive {
			res := SendToWorker(w.ID, QueryRequest{
				Query: "SELECT 1 FROM " + tableName + " LIMIT 1", QueryType: "SELECT", DBName: dbName,
			})
			if res.Status == "success" {
				return true
			}
		}
	}
	return false
}
