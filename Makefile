.PHONY: build build-master build-workers run-master run-worker-1 run-worker-2 run-worker-3 run-all run-auto clean clean-ports stop-all status install-service enable-service disable-service logs-master logs-worker-1 logs-worker-2 logs-worker-3

BUILD_DIR := bin
PYTHON_WORKER := cd worker-python && DB_PORT=5434 python3 -m uvicorn main:app --host 0.0.0.0 --port 8085

build: build-master build-workers
	@echo "✅ All binaries built successfully"

build-master:
	@mkdir -p $(BUILD_DIR)
	@cd master-go && go build -o ../$(BUILD_DIR)/master
	@echo "✅ Master built → $(BUILD_DIR)/master"

build-workers:
	@mkdir -p $(BUILD_DIR)
	@cd worker-go && go build -o ../$(BUILD_DIR)/worker
	@echo "✅ Worker built → $(BUILD_DIR)/worker"

run-master:
	@cd master-go && go run .

run-worker-1:
	@cd worker-go && DB_PORT=5432 go run . -port 8081

run-worker-2:
	@cd worker-go && DB_PORT=5433 go run . -port 8082

run-worker-3:
	@$(PYTHON_WORKER)

run-all:
	@echo "🚀 Starting all nodes..."
	@echo "   Master:   http://localhost:8080"
	@echo "   Worker 1: http://localhost:8081 (Go, DB: 5432)"
	@echo "   Worker 2: http://localhost:8082 (Go, DB: 5433)"
	@echo "   Worker 3: http://localhost:8085 (Python, DB: 5434)"
	@echo ""
	@cd master-go && go run . &
	@cd worker-go && DB_PORT=5432 go run . -port 8081 &
	@cd worker-go && DB_PORT=5433 go run . -port 8082 &
	@$(PYTHON_WORKER) &
	@echo "✅ All nodes started. Press Ctrl+C to stop."
	@wait

run-auto: build
	@echo "🚀 Starting all nodes with AUTO-RESTART..."
	@echo "   Master:   http://localhost:8080 (auto-restart on crash)"
	@echo "   Worker 1: http://localhost:8081 (Go, DB: 5432)"
	@echo "   Worker 2: http://localhost:8082 (Go, DB: 5433)"
	@echo "   Worker 3: http://localhost:8085 (Python, DB: 5434)"
	@echo ""
	@# Kill any existing processes
	@-pkill -9 -x master 2>/dev/null || true
	@-pkill -9 -x worker 2>/dev/null || true
	@-pkill -9 -f "uvicorn" 2>/dev/null || true
	@sleep 1
	@# Start workers
	@DB_PORT=5432 $(BUILD_DIR)/worker -port 8081 &
	@DB_PORT=5433 $(BUILD_DIR)/worker -port 8082 &
	@$(PYTHON_WORKER) &
	@# Start master with auto-restart wrapper
	@./run-master-auto.sh &
	@echo "✅ All nodes started with auto-restart. Press Ctrl+C to stop."
	@echo ""
	@echo "💡 To test auto-restart: pkill -9 -x master"
	@echo "   Master will restart within 2 seconds."
	@echo ""
	@# Wait for all background processes
	@trap 'pkill -9 -x worker 2>/dev/null; pkill -9 -x master 2>/dev/null; pkill -9 -f run-master-auto 2>/dev/null; pkill -9 -f "uvicorn" 2>/dev/null; exit 0' INT TERM
	@wait

stop-all:
	@-pkill -9 -x master 2>/dev/null || true
	@-pkill -9 -x worker 2>/dev/null || true
	@-pkill -9 -f run-master-auto 2>/dev/null || true
	@-pkill -9 -f "uvicorn" 2>/dev/null || true
	@-fuser -k 8080/tcp 2>/dev/null || true
	@-fuser -k 8081/tcp 2>/dev/null || true
	@-fuser -k 8082/tcp 2>/dev/null || true
	@-fuser -k 8085/tcp 2>/dev/null || true
	@sleep 1
	@echo "🛑 All nodes stopped"

clean-ports:
	@-fuser -k 8080/tcp 2>/dev/null || true
	@-fuser -k 8081/tcp 2>/dev/null || true
	@-fuser -k 8082/tcp 2>/dev/null || true
	@-fuser -k 8085/tcp 2>/dev/null || true
	@sleep 1
	@echo "🧹 Ports cleared"

clean:
	@rm -rf $(BUILD_DIR)
	@go clean -cache
	@echo "🧹 Cleaned build artifacts"

status:
	@curl -s -X POST http://localhost:8080/status 2>/dev/null | python3 -m json.tool 2>/dev/null || echo "❌ Master is not running"

install-service:
	@echo "🔧 Installing systemd services..."
	@sudo cp systemd/master-db.service /etc/systemd/system/
	@sudo cp systemd/worker-db-1.service /etc/systemd/system/
	@sudo cp systemd/worker-db-2.service /etc/systemd/system/
	@sudo cp systemd/worker-db-3.service /etc/systemd/system/
	@sudo systemctl daemon-reload
	@echo "✅ Services installed"

enable-service:
	@sudo systemctl enable master-db worker-db-1 worker-db-2 worker-db-3
	@sudo systemctl start master-db worker-db-1 worker-db-2 worker-db-3
	@echo "✅ All services enabled and started"

disable-service:
	@sudo systemctl stop master-db worker-db-1 worker-db-2 worker-db-3
	@sudo systemctl disable master-db worker-db-1 worker-db-2 worker-db-3
	@echo "✅ All services disabled and stopped"

logs-master:
	@journalctl -u master-db -f --no-pager

logs-worker-1:
	@journalctl -u worker-db-1 -f --no-pager

logs-worker-2:
	@journalctl -u worker-db-2 -f --no-pager

logs-worker-3:
	@journalctl -u worker-db-3 -f --no-pager
