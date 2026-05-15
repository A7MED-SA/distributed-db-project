package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

//go:embed static/*
var staticFiles embed.FS

func findStaticDir() string {
	execPath, err := os.Executable()
	if err == nil {
		execDir := filepath.Dir(execPath)
		candidates := []string{
			filepath.Join(execDir, "static"),
			filepath.Join(execDir, "..", "master-go", "static"),
			"static",
			"master-go/static",
		}
		for _, c := range candidates {
			if _, err := os.Stat(filepath.Join(c, "index.html")); err == nil {
				return c
			}
		}
	}
	return ""
}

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

	staticDir := findStaticDir()
	if staticDir != "" {
		http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				http.ServeFile(w, r, filepath.Join(staticDir, "index.html"))
				return
			}
			http.NotFound(w, r)
		})
	} else {
		staticFS, _ := fs.Sub(staticFiles, "static")
		http.Handle("/", http.FileServer(http.FS(staticFS)))
	}

	server := &http.Server{Addr: ":8080"}

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
		<-sig
		fmt.Println("\n🛑 Shutting down gracefully...")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		server.Shutdown(ctx)
	}()

	fmt.Println("🚀 Master Node on http://localhost:8080")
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

	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		fmt.Printf("❌ Server error: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("✅ Server stopped")
}
