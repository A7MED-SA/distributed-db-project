package main

import (
	"fmt"
	"net/http"
)

func main() {
	meta.Load()

	StartHealthMonitor()

	http.HandleFunc("/db/create", CreateDB)
	http.HandleFunc("/db/drop", DropDB)
	http.HandleFunc("/db/register", RegisterDB)
	http.HandleFunc("/db/list", ListDBs)
	http.HandleFunc("/table/create", CreateTable)
	http.HandleFunc("/table/drop", DropTable)
	http.HandleFunc("/insert", Insert)
	http.HandleFunc("/select", Select)
	http.HandleFunc("/join", Join)
	http.HandleFunc("/update", Update)
	http.HandleFunc("/delete", DeleteRecord)
	http.HandleFunc("/search", Select)
	http.HandleFunc("/status", GetStatus)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.ServeFile(w, r, "static/index.html")
			return
		}
		http.NotFound(w, r)
	})

	fmt.Println("Master Node on http://localhost:8080")
	fmt.Println("\nSharding Strategy: Row-Level Hash Sharding (FNV-32a)")
	fmt.Println("\nAll requests require \"db_name\" in the request body.")
	fmt.Println("\nEndpoints:")
	fmt.Println("POST /db/create    - Body: {db_name: \"mydb\"}")
	fmt.Println("POST /db/register  - Body: {db_name: \"mydb\"} (for existing PG databases)")
	fmt.Println("POST /db/drop      - Body: {db_name: \"mydb\"}")
	fmt.Println("POST /db/list      - Body: {} (list registered databases)")
	fmt.Println("POST /table/create - Body: {db_name, table_name, columns, shard_key}")
	fmt.Println("POST /table/drop   - Body: {db_name, table_name}")
	fmt.Println("POST /insert       - Body: {db_name, table_name, data: {user_id: 5, ...}}")
	fmt.Println("POST /select       - Body: {db_name, table_name, shard_value: 5}")
	fmt.Println("POST /join         - Body: {db_name, table1, table2, join_on, shard_value}")
	fmt.Println("POST /update       - Body: {db_name, table_name, data, condition, shard_value}")
	fmt.Println("POST /delete       - Body: {db_name, table_name, condition, shard_value}")
	fmt.Println("POST /status       - Body: {} (shows all databases and workers)")

	http.ListenAndServe(":8080", nil)
}
