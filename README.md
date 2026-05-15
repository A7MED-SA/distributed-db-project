# Distributed Database System

A distributed database system built with Go and Python, featuring row-level hash sharding, primary/replica replication, scatter-gather queries, and a modern web UI — backed by PostgreSQL.

> **Arabic version:** [READMEAR.md](READMEAR.md)

---

## Table of Contents

- [Overview](#overview)
- [Architecture](#architecture)
- [System Components](#system-components)
- [Key Features](#key-features)
- [Directory Structure](#directory-structure)
- [Tech Stack](#tech-stack)
- [Prerequisites](#prerequisites)
- [Installation & Setup](#installation--setup)
- [Running the System](#running-the-system)
- [API Reference](#api-reference)
- [Sharding & Replication Logic](#sharding--replication-logic)
- [Configuration](#configuration)
- [Makefile Commands](#makefile-commands)
- [Systemd Services](#systemd-services)
- [Web UI](#web-ui)
- [Troubleshooting](#troubleshooting)
- [License](#license)

---

## Overview

This project implements a **distributed database system** using a **star topology** architecture. A central **Master Node** (API Gateway) receives all client requests, routes them to the appropriate **Worker Nodes** based on a hashing algorithm, and aggregates results before responding to the client.

Data is **sharded** across workers using **FNV-32a hash sharding**, meaning each row is stored on a specific worker determined by its shard key value. For fault tolerance, every write operation is **replicated** to a secondary (replica) worker.

The system supports **multiple technology stacks** for workers (Go and Python), demonstrating interoperability in a distributed environment.

---

## Architecture

```
┌─────────────────────────────────────────────────────────────────────┐
│                            CLIENT / WEB UI                          │
│                    (Browser, curl, any HTTP client)                 │
└──────────────────────────────┬──────────────────────────────────────┘
                               │
                               │ HTTP POST
                               ▼
┌─────────────────────────────────────────────────────────────────────┐
│                        MASTER NODE (Go)                             │
│                    http://localhost:8080                            │
│  ┌─────────────────────────────────────────────────────────────┐   │
│  │  Routing Engine  │  Health Monitor  │  Metadata Store       │   │
│  │  FNV-32a Hash    │  Every 5s        │  db_metadata.json     │   │
│  │  Scatter-Gather  │  /health probe   │  mutex-protected      │   │
│  └─────────────────────────────────────────────────────────────┘   │
│                                                                     │
│  Goroutines + Channels for concurrent worker communication          │
└──────┬──────────────────┬──────────────────┬────────────────────────┘
       │                  │                  │
       │ HTTP POST        │ HTTP POST        │ HTTP POST
       │ /execute         │ /execute         │ /execute
       ▼                  ▼                  ▼
┌──────────────┐  ┌──────────────┐  ┌──────────────────┐
│ WORKER 1 (Go)│  │ WORKER 2 (Go)│  │ WORKER 3 (Python)│
│ :8081        │  │ :8082        │  │ :8085            │
│              │  │              │  │ FastAPI+psycopg2 │
│ ┌──────────┐ │  │ ┌──────────┐ │  │ ┌──────────────┐ │
│ │ lib/pq   │ │  │ │ lib/pq   │ │  │ │ psycopg2     │ │
│ └────┬─────┘ │  │ └────┬─────┘ │  │ └──────┬───────┘ │
└──────┼────────┘  └──────┼────────┘  └────────┼────────┘
       │                  │                     │
       ▼                  ▼                     ▼
┌──────────────┐  ┌──────────────┐  ┌──────────────────┐
│ PostgreSQL   │  │ PostgreSQL   │  │ PostgreSQL       │
│ Port 5432    │  │ Port 5433    │  │ Port 5434        │
│ db_node1     │  │ db_node2     │  │ db_node3         │
│ (Docker)     │  │ (Docker)     │  │ (Docker)         │
└──────────────┘  └──────────────┘  └──────────────────┘
```

### Data Flow — INSERT

```
Client ──POST /insert──▶ Master
                         │
                         ├─ Hash(shard_value) → Worker ID (Primary)
                         ├─ (Worker ID % 3) + 1 → Worker ID (Replica)
                         │
                         ├─ Goroutine 1 ──▶ Primary Worker ──▶ PostgreSQL
                         └─ Goroutine 2 ──▶ Replica Worker ──▶ PostgreSQL
                         │
                         ◀─── Merge responses ───▶ Client
```

### Data Flow — SELECT (with shard_value)

```
Client ──POST /select──▶ Master
                         │
                         ├─ Hash(shard_value) → Primary Worker
                         │
                         ├─ Send to Primary ──▶ PostgreSQL ──▶ Results
                         │
                         └─ If Primary down → Send to Replica
                         │
                         ◀─── Results ───▶ Client
```

### Data Flow — SELECT (no shard_value / scatter-gather)

```
Client ──POST /select──▶ Master
                         │
                         ├─ Goroutine 1 ──▶ Worker 1 ──▶ Results
                         ├─ Goroutine 2 ──▶ Worker 2 ──▶ Results
                         └─ Goroutine 3 ──▶ Worker 3 ──▶ Results
                         │
                         ◀─── Deduplicate + Merge ───▶ Client
```

---

## System Components

### Master Node (Go)

| Aspect | Detail |
|--------|--------|
| **Language** | Go 1.22 |
| **Port** | 8080 |
| **Role** | API Gateway, routing, replication, health monitoring |
| **Key Files** | `master-go/main.go`, `master-go/handlers.go`, `master-go/replication.go` |

**Responsibilities:**
- Receives all client HTTP requests
- Determines target worker via FNV-32a hash of shard value
- Replicates writes to primary + replica workers using goroutines
- Performs scatter-gather for broad queries (no shard value)
- Monitors worker health every 5 seconds
- Persists database/table metadata to `db_metadata.json`
- Serves the embedded web UI

### Worker Nodes

#### Worker 1 — Go

| Aspect | Detail |
|--------|--------|
| **Language** | Go 1.22 |
| **Port** | 8081 |
| **Database** | PostgreSQL on port 5432 |
| **Driver** | `github.com/lib/pq` |
| **Key Files** | `worker-go/main.go`, `worker-go/handlers.go`, `worker-go/db.go` |

#### Worker 2 — Go

| Aspect | Detail |
|--------|--------|
| **Language** | Go 1.22 |
| **Port** | 8082 |
| **Database** | PostgreSQL on port 5433 |
| **Driver** | `github.com/lib/pq` |

#### Worker 3 — Python

| Aspect | Detail |
|--------|--------|
| **Language** | Python 3 |
| **Framework** | FastAPI + uvicorn |
| **Port** | 8085 |
| **Database** | PostgreSQL on port 5434 |
| **Driver** | `psycopg2-binary` |
| **Key Files** | `worker-python/main.py`, `worker-python/db.py` |

**Worker Responsibilities:**
- Execute SQL queries received from the Master
- Manage database connections (connection pooling in Go, cached connections in Python)
- Respond with JSON results
- Expose `/health` endpoint for Master monitoring

### PostgreSQL Databases

| Database | Container | Host Port | Worker |
|----------|-----------|-----------|--------|
| `db_node1` | `postgres-worker-1` | 5432 | Worker 1 (Go) |
| `db_node2` | `postgres-worker-2` | 5433 | Worker 2 (Go) |
| `db_node3` | `postgres-worker-3` | 5434 | Worker 3 (Python) |

Each worker connects to its own PostgreSQL instance (or Docker container). Databases are created dynamically via `CREATE DATABASE` commands.

---

## Key Features

### Row-Level Hash Sharding (FNV-32a)

Each row is assigned to a specific worker based on a hash of its **shard key** value. The Master uses the **FNV-32a** algorithm:

```
worker_id = (FNV32a(shard_value) % num_workers) + 1
```

This ensures deterministic routing — the same shard value always maps to the same worker.

### Primary/Replica Replication

Every write operation (INSERT, UPDATE, DELETE) is sent to **two workers** concurrently:
- **Primary**: The worker determined by the hash function
- **Replica**: The next worker in the ring (`(primary_id % num_workers) + 1`)

If both fail, the operation returns an error. If one succeeds, the result is marked as `"partial"`.

### Scatter-Gather Queries

When a SELECT query has **no shard value**, the Master broadcasts the query to **all alive workers** concurrently using goroutines, collects results via channels, **deduplicates** rows (ignoring auto-generated `id`), and merges them into a single response.

### Health Monitoring

The Master pings every worker's `/health` endpoint **every 5 seconds**. Dead workers are marked as `IsAlive: false` and are skipped during routing. When a worker recovers, it is automatically re-added.

### Metadata Persistence

Database and table metadata is persisted to `master-go/db_metadata.json` with **mutex-protected** read/write access. Metadata survives Master restarts and is loaded on startup.

### SQL Injection Protection

The Master validates all identifiers (database names, table names, column names) against a strict regex pattern (`^[a-zA-Z_][a-zA-Z0-9_]*$`). Conditions are validated against an allowed character set and checked for reserved SQL keywords.

### Web UI

A modern, dark-themed single-page application built with **TailwindCSS**, featuring:
- Dashboard with real-time statistics
- Database management (create, register, drop)
- Table management (create, drop, list)
- Data operations (insert, select, update, delete, join)
- System status monitoring with live worker health indicators

---

## Directory Structure

```
distributed-db-project/
├── master-go/
│   ├── main.go              # Master entry point, HTTP server, embedded UI
│   ├── handlers.go          # All API endpoint handlers (940 lines)
│   ├── replication.go       # Query replication to primary + replica
│   ├── router.go            # FNV-32a sharding, worker lookup, replica ID
│   ├── health.go            # Health monitor (5s ticker)
│   ├── metadata.go          # Metadata store (JSON persistence)
│   ├── config.go            # Worker definitions, input validation
│   ├── db_metadata.json     # Persisted database/table metadata
│   ├── go.mod               # Go module definition
│   └── static/
│       └── index.html       # Web UI (TailwindCSS, SPA)
│
├── worker-go/
│   ├── main.go              # Worker entry point, HTTP server
│   ├── handlers.go          # Query execution handler
│   ├── db.go                # Database connection pool, query execution
│   ├── go.mod               # Go module (lib/pq)
│   └── go.sum               # Dependency checksums
│
├── worker-python/
│   ├── main.py              # FastAPI app, /execute and /health endpoints
│   ├── db.py                # Database connections, query execution
│   ├── requirements.txt     # Python dependencies (fastapi, uvicorn, psycopg2)
│   └── run.sh               # Shell wrapper for starting the Python worker
│
├── systemd/
│   ├── master-db.service    # Systemd unit for Master
│   ├── worker-db-1.service  # Systemd unit for Worker 1 (Go)
│   ├── worker-db-2.service  # Systemd unit for Worker 2 (Go)
│   └── worker-db-3.service  # Systemd unit for Worker 3 (Python)
│
├── bin/                     # Compiled binaries (gitignored)
│   ├── master               # Master binary
│   └── worker               # Worker binary
│
├── Makefile                 # Build, run, and management commands
├── setup.sh                 # Interactive setup script
├── run-master-auto.sh       # Master auto-restart wrapper
├── .env.example             # Environment configuration template
├── .gitignore               # Git ignore rules
├── README.md                # This file (English documentation)
├── READMEAR.md              # Arabic documentation
└── test.txt                 # Requirements and design notes
```

---

## Tech Stack

| Component | Technology |
|-----------|------------|
| **Master Node** | Go 1.22, net/http, goroutines, channels, embed |
| **Workers 1 & 2** | Go 1.22, net/http, database/sql, lib/pq |
| **Worker 3** | Python 3, FastAPI, uvicorn, psycopg2-binary |
| **Database** | PostgreSQL (Docker containers) |
| **Web UI** | HTML, JavaScript, TailwindCSS (CDN) |
| **Process Management** | Makefile, systemd, shell scripts |
| **Sharding Algorithm** | FNV-32a hash |

---

## Prerequisites

- **Go 1.22+** — for building and running the Master and Go Workers
- **Python 3.10+** — for running the Python Worker
- **Docker** — for running PostgreSQL containers
- **Make** — for running build and management commands
- **pip** — for installing Python dependencies
- **PostgreSQL client tools** (optional) — for direct database access

---

## Installation & Setup

### 1. Clone the Repository

```bash
git clone <repository-url>
cd distributed-db-project
```

### 2. Start PostgreSQL Containers

```bash
docker run -d --name postgres-worker-1 \
  -e POSTGRES_PASSWORD=ahmed \
  -p 5432:5432 \
  postgres:latest

docker run -d --name postgres-worker-2 \
  -e POSTGRES_PASSWORD=ahmed \
  -p 5433:5432 \
  postgres:latest

docker run -d --name postgres-worker-3 \
  -e POSTGRES_PASSWORD=ahmed \
  -p 5434:5432 \
  postgres:latest
```

### 3. Run the Setup Script

```bash
chmod +x setup.sh
./setup.sh
```

The setup script will:
- Verify Go, Python, and Docker installations
- Check PostgreSQL container status
- Create initial databases (`db_node1`, `db_node2`, `db_node3`)
- Install Python dependencies
- Build Go binaries
- Optionally install systemd services for auto-start

### 4. Manual Setup (Alternative)

```bash
# Install Python dependencies
pip install -r worker-python/requirements.txt

# Build Go binaries
make build
```

---

## Running the System

### Option 1: Run All Nodes (Manual)

```bash
make run-all
```

Starts all nodes in the foreground. Press `Ctrl+C` to stop.

### Option 2: Run with Auto-Restart (Recommended for Development)

```bash
make run-auto
```

- Master automatically restarts within 2 seconds if it crashes
- Workers are started as background processes
- To test auto-restart: `pkill -9 -x master`

### Option 3: Run Individual Nodes

```bash
# Master only
make run-master

# Worker 1 (Go, DB port 5432)
make run-worker-1

# Worker 2 (Go, DB port 5433)
make run-worker-2

# Worker 3 (Python, DB port 5434)
make run-worker-3
```

### Option 4: Systemd Services (Production)

```bash
# Install services
make install-service

# Enable and start all services
make enable-service

# View logs
make logs-master
make logs-worker-1
make logs-worker-2
make logs-worker-3
```

### Stopping the System

```bash
make stop-all
```

Kills all processes and frees all ports (8080, 8081, 8082, 8085).

---

## API Reference

All endpoints accept **POST** requests with **JSON** bodies. The Master runs on `http://localhost:8080`.

### Database Operations

#### Create Database

```bash
curl -X POST http://localhost:8080/db/create \
  -H "Content-Type: application/json" \
  -d '{"db_name": "mydb"}'
```

**Response:**
```json
{
  "status": "success",
  "db_name": "mydb"
}
```

#### Register Existing Database

For databases that already exist in PostgreSQL but are not tracked by the Master:

```bash
curl -X POST http://localhost:8080/db/register \
  -H "Content-Type: application/json" \
  -d '{"db_name": "mydb"}'
```

#### Drop Database

```bash
curl -X POST http://localhost:8080/db/drop \
  -H "Content-Type: application/json" \
  -d '{"db_name": "mydb"}'
```

Terminates all active connections before dropping.

#### List Databases

```bash
curl -X POST http://localhost:8080/db/list \
  -H "Content-Type: application/json" \
  -d '{}'
```

**Response:**
```json
{
  "status": "success",
  "databases": [
    {
      "db_name": "mydb",
      "tables": ["users", "orders"]
    }
  ],
  "count": 1
}
```

### Table Operations

#### Create Table

```bash
curl -X POST http://localhost:8080/table/create \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "columns": "id SERIAL PRIMARY KEY, user_id INT, name VARCHAR(50)",
    "shard_key": "user_id"
  }'
```

The `shard_key` determines which column is used for sharding calculations.

#### Drop Table

```bash
curl -X POST http://localhost:8080/table/drop \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users"
  }'
```

### Data Operations

#### Insert (with Replication)

```bash
curl -X POST http://localhost:8080/insert \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "data": {"user_id": 5, "name": "Ahmed"}
  }'
```

**Response:**
```json
{
  "status": "success",
  "db_name": "mydb",
  "primary": "success",
  "replica": "success",
  "primary_worker": 2,
  "replica_worker": 3,
  "shard_value": 5,
  "primary_address": "http://localhost:8082",
  "replica_address": "http://localhost:8085"
}
```

#### Select (Targeted — with shard_value)

```bash
curl -X POST http://localhost:8080/select \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "shard_value": 5
  }'
```

Routes to the specific worker that holds this shard. Falls back to replica if primary is down.

#### Select (Scatter-Gather — all data)

```bash
curl -X POST http://localhost:8080/select \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users"
  }'
```

Broadcasts to all alive workers, deduplicates, and merges results.

#### Select (with Condition)

```bash
curl -X POST http://localhost:8080/select \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "condition": "name = '\''Ahmed'\''",
    "shard_value": 5
  }'
```

#### Update (with Replication)

```bash
curl -X POST http://localhost:8080/update \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "data": {"name": "Ibrahem"},
    "condition": "user_id = 5",
    "shard_value": 5
  }'
```

**Response:**
```json
{
  "status": "success",
  "db_name": "mydb",
  "primary": "success",
  "replica": "success",
  "primary_worker": 2,
  "replica_worker": 3,
  "primary_address": "http://localhost:8082",
  "replica_address": "http://localhost:8085"
}
```

#### Delete (with Replication)

```bash
curl -X POST http://localhost:8080/delete \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table_name": "users",
    "condition": "user_id = 5",
    "shard_value": 5
  }'
```

#### Join Tables

```bash
curl -X POST http://localhost:8080/join \
  -H "Content-Type: application/json" \
  -d '{
    "db_name": "mydb",
    "table1": "users",
    "table2": "orders",
    "join_on": "users.user_id = orders.user_id",
    "shard_value": 5
  }'
```

**Response:**
```json
{
  "status": "success",
  "db_name": "mydb",
  "data": [
    {
      "id": 1,
      "user_id": 5,
      "name": "Ahmed",
      "product": "Laptop",
      "price": 1000
    }
  ],
  "worker": 2,
  "note": "Local Join - all data on same worker (Colocation)"
}
```

### System Operations

#### Get System Status

```bash
curl -X POST http://localhost:8080/status \
  -H "Content-Type: application/json" \
  -d '{}'
```

**Response:**
```json
{
  "databases": {
    "mydb": {
      "users": {"TableName": "users", "ShardKey": "user_id"},
      "orders": {"TableName": "orders", "ShardKey": "user_id"}
    }
  },
  "workers": [
    {"ID": 1, "Address": "http://localhost:8081", "IsAlive": true},
    {"ID": 2, "Address": "http://localhost:8082", "IsAlive": true},
    {"ID": 3, "Address": "http://localhost:8085", "IsAlive": true}
  ]
}
```

### Worker Endpoints (Internal — called by Master only)

| Endpoint | Method | Description |
|----------|--------|-------------|
| `POST /execute` | POST | Execute a SQL query (authenticated via `X-Master-Token`) |
| `GET /health` | GET | Health check — returns `{"status": "alive"}` or 503 |

---

## Sharding & Replication Logic

### Sharding Algorithm

```
┌──────────────┐     ┌──────────────┐     ┌──────────────┐
│ shard_value  │────▶│  FNV-32a     │────▶│ hash % 3 + 1 │────▶ Worker ID
│ (e.g. 5)     │     │  Hash        │     │              │     (1, 2, or 3)
└──────────────┘     └──────────────┘     └──────────────┘
```

**Example mappings:**

| shard_value | Hash (FNV-32a) | Worker ID |
|-------------|----------------|-----------|
| 1 | 0x811C9DC5 | 2 |
| 5 | 0x... | varies |
| "Ahmed" | 0x... | varies |

The exact worker depends on the hash output. The formula guarantees **deterministic routing** — the same value always maps to the same worker.

### Replica Assignment

```
Primary Worker → Replica Worker
       1       →       2
       2       →       3
       3       →       1
```

Formula: `replica_id = (primary_id % num_workers) + 1`

This creates a **ring topology** where each worker replicates to the next worker in sequence.

### Write Flow

```
                    ┌─────────────────────┐
                    │   Master receives   │
                    │   INSERT request    │
                    └──────────┬──────────┘
                               │
                    ┌──────────▼──────────┐
                    │  Hash shard_value   │
                    │  → Primary = 2      │
                    │  Replica = 3        │
                    └──────────┬──────────┘
                               │
              ┌────────────────┼────────────────┐
              │                │                │
    ┌─────────▼─────┐  ┌──────▼───────┐        │
    │ Goroutine 1   │  │ Goroutine 2  │        │
    │ → Worker 2    │  │ → Worker 3   │        │
    │ (Primary)     │  │ (Replica)    │        │
    └─────────┬─────┘  └──────┬───────┘        │
              │                │                │
              ▼                ▼                │
    ┌─────────────────────────────────┐        │
    │    Channel (taggedResponse)     │        │
    └────────────────┬────────────────┘        │
                     │                         │
          ┌──────────▼──────────┐              │
          │  Merge responses:   │              │
          │  - both success     │              │
          │  → "success"        │              │
          │  - one success      │              │
          │  → "partial"        │              │
          │  - both fail        │              │
          │  → "error"          │              │
          └──────────┬──────────┘              │
                     │                         │
                     ▼                         │
              ┌──────────────┐                 │
              │   Response   │                 │
              │   to Client  │                 │
              └──────────────┘                 │
                                               │
```

### Read Flow (Targeted)

```
Client ──▶ Master ──▶ Hash(shard_value) ──▶ Primary Worker
                                              │
                                    ┌─────────┴─────────┐
                                    │                   │
                              Success?              Failure?
                                    │                   │
                                    ▼                   ▼
                              Return Results    Try Replica Worker
                                                      │
                                              ┌───────┴───────┐
                                              │               │
                                          Success?         Failure?
                                              │               │
                                              ▼               ▼
                                        Return Results   Return Error
```

### Read Flow (Scatter-Gather)

```
Client ──▶ Master
            │
    ┌───────┼───────┐
    │       │       │
    ▼       ▼       ▼
  W1      W2      W3   (concurrent goroutines)
    │       │       │
    ▼       ▼       ▼
  ┌─┴───────┴───────┴─┐
  │   Channel         │
  │   (workerResult)  │
  └─────────┬─────────┘
            │
    ┌───────▼───────┐
    │ Deduplicate   │
    │ (ignore id)   │
    └───────┬───────┘
            │
            ▼
      Return merged,
      deduplicated
      results to Client
```

---

## Configuration

### Environment Variables

| Variable | Default | Description |
|----------|---------|-------------|
| `MASTER_TOKEN` | `default-master-token` | Authentication token for Master-Worker communication |
| `DB_PORT` | `5432` | PostgreSQL port (per worker) |
| `PORT` | `8085` | Python worker HTTP port |

### .env.example

```env
# Master Node Configuration
MASTER_TOKEN=default-master-token

# Worker Node Configuration
# Worker 1 (Go)
WORKER_1_PORT=8081
WORKER_1_DB_PORT=5432

# Worker 2 (Go)
WORKER_2_PORT=8082
WORKER_2_DB_PORT=5433

# Worker 3 (Python/FastAPI)
WORKER_3_PORT=8085
WORKER_3_DB_PORT=5434

# PostgreSQL Configuration
PG_USER=postgres
PG_PASSWORD=ahmed
PG_HOST=localhost
PG_SSLMODE=disable
```

### Worker Configuration (master-go/config.go)

```go
var Workers = []Worker{
    {ID: 1, Address: "http://localhost:8081", IsAlive: true},
    {ID: 2, Address: "http://localhost:8082", IsAlive: true},
    {ID: 3, Address: "http://localhost:8085", IsAlive: true},
}
```

To add or remove workers, modify this slice and adjust `numWorkers` accordingly.

---

## Makefile Commands

| Command | Description |
|---------|-------------|
| `make build` | Build all Go binaries (master + worker) |
| `make build-master` | Build only the Master binary |
| `make build-workers` | Build only the Worker binary |
| `make run-all` | Run all nodes manually (foreground) |
| `make run-auto` | Run all nodes with Master auto-restart |
| `make run-master` | Run Master only |
| `make run-worker-1` | Run Worker 1 (Go) |
| `make run-worker-2` | Run Worker 2 (Go) |
| `make run-worker-3` | Run Worker 3 (Python) |
| `make stop-all` | Stop all nodes and free ports |
| `make clean-ports` | Kill processes on ports 8080-8085 |
| `make clean` | Remove build artifacts |
| `make status` | Check system status via API |
| `make install-service` | Install systemd service units |
| `make enable-service` | Enable and start all systemd services |
| `make disable-service` | Stop and disable all systemd services |
| `make logs-master` | Tail Master logs (journalctl) |
| `make logs-worker-1` | Tail Worker 1 logs |
| `make logs-worker-2` | Tail Worker 2 logs |
| `make logs-worker-3` | Tail Worker 3 logs |

---

## Systemd Services

Systemd services provide **production-grade** process management with automatic restart on crash.

### Services

| Service | Description | Binary/Command |
|---------|-------------|----------------|
| `master-db.service` | Master Node | `bin/master` |
| `worker-db-1.service` | Worker 1 (Go) | `bin/worker -port 8081` |
| `worker-db-2.service` | Worker 2 (Go) | `bin/worker -port 8082` |
| `worker-db-3.service` | Worker 3 (Python) | `python3 -m uvicorn main:app --port 8085` |

### All services are configured with:

- `Restart=always` — automatic restart on any failure
- `RestartSec=2` — 2-second delay before restart
- `StandardOutput=journal` — logs available via `journalctl`

### Managing Services

```bash
# Check status
systemctl status master-db worker-db-1 worker-db-2 worker-db-3

# Restart a single service
sudo systemctl restart master-db

# View logs
journalctl -u master-db -f
journalctl -u worker-db-3 -f
```

---

## Web UI

The system includes a built-in **single-page web application** accessible at `http://localhost:8080`.

### Features

- **Dashboard** — Real-time statistics (database count, table count, worker health)
- **Databases** — Create, register, and drop databases
- **Tables** — Create and drop tables with shard key configuration
- **Data** — Insert, select, update, delete, and join operations with a query console
- **Status** — Live worker health monitoring with status cards and full JSON output

### Technology

- **TailwindCSS** (CDN) for styling
- **Dark theme** with glass-morphism effects
- **Responsive** design (mobile sidebar, desktop layout)
- **Toast notifications** for operation feedback
- **Confirmation modals** for destructive operations
- **JSON syntax highlighting** in response display

---

## Troubleshooting

### Ports Already in Use

```bash
make clean-ports
```

Or manually:
```bash
fuser -k 8080/tcp 8081/tcp 8082/tcp 8085/tcp
```

### Master Not Starting

```bash
# Check if port is free
fuser 8080/tcp

# Check logs (systemd)
journalctl -u master-db -n 50

# Run manually to see errors
make run-master
```

### Worker Not Responding

```bash
# Check worker health directly
curl http://localhost:8081/health
curl http://localhost:8082/health
curl http://localhost:8085/health

# Check PostgreSQL connectivity
docker ps | grep postgres

# Check worker logs
make logs-worker-1
```

### Python Worker Issues

```bash
# Verify dependencies
pip install -r worker-python/requirements.txt

# Test manually
cd worker-python && python3 -m uvicorn main:app --host 0.0.0.0 --port 8085
```

### Database Connection Failures

```bash
# Test PostgreSQL connection
psql -h localhost -p 5432 -U postgres -c "SELECT 1"

# Check Docker containers
docker ps -a | grep postgres

# Start stopped containers
docker start postgres-worker-1 postgres-worker-2 postgres-worker-3
```

### Metadata Corruption

```bash
# Reset metadata (WARNING: loses all database/table tracking)
rm master-go/db_metadata.json

# Restart Master to create fresh metadata file
make stop-all && make run-auto
```

### Scatter-Gather Returning Duplicates

The deduplication logic ignores the `id` column when comparing rows. If you see duplicates, ensure your tables have a consistent primary key column named `id`.

---

## License

This project is licensed under the **MIT License**.

```
MIT License

Copyright (c) 2026

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
