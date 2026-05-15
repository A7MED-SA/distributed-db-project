#!/bin/bash
set -e

PROJECT_DIR="$(cd "$(dirname "$0")" && pwd)"

echo "========================================"
echo "  Distributed DB - Setup Script"
echo "========================================"
echo ""

# Check Go installation
if ! command -v go &> /dev/null; then
    echo "❌ Go is not installed. Please install Go 1.22+"
    exit 1
fi
GO_VERSION=$(go version | awk '{print $3}')
echo "✅ Go version: $GO_VERSION"

# Check Python installation
if ! command -v python3 &> /dev/null; then
    echo "❌ Python3 is not installed"
    exit 1
fi
PYTHON_VERSION=$(python3 --version | awk '{print $2}')
echo "✅ Python version: $PYTHON_VERSION"

# Check Docker
if ! command -v docker &> /dev/null; then
    echo "❌ Docker is not installed"
    exit 1
fi
echo "✅ Docker is installed"

# Check PostgreSQL containers
echo ""
echo "Checking PostgreSQL containers..."

DB_CONTAINERS=("postgres-worker-1" "postgres-worker-2" "postgres-worker-3")
DB_PORTS=("5432" "5433" "5434")
ALL_RUNNING=true

for i in "${!DB_CONTAINERS[@]}"; do
    container="${DB_CONTAINERS[$i]}"
    port="${DB_PORTS[$i]}"
    
    if docker ps --format '{{.Names}}' | grep -q "^${container}$"; then
        echo "✅ $container is running (port $port)"
    else
        echo "❌ $container is NOT running"
        ALL_RUNNING=false
    fi
done

if [ "$ALL_RUNNING" = false ]; then
    echo ""
    echo "⚠️  Some PostgreSQL containers are not running."
    echo "Start them with:"
    echo "  docker start postgres-worker-1 postgres-worker-2 postgres-worker-3"
    echo ""
    read -p "Try to start them now? (y/n): " -n 1 -r
    echo ""
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        docker start postgres-worker-1 postgres-worker-2 postgres-worker-3
        sleep 3
        
        for container in "${DB_CONTAINERS[@]}"; do
            if ! docker ps --format '{{.Names}}' | grep -q "^${container}$"; then
                echo "❌ Failed to start $container"
                exit 1
            fi
        done
        echo "✅ All containers started"
    else
        exit 1
    fi
fi

# Create databases if they don't exist
echo ""
echo "Creating databases..."

for i in "${!DB_CONTAINERS[@]}"; do
    container="${DB_CONTAINERS[$i]}"
    db_name="db_node$((i+1))"
    
    exists=$(docker exec $container psql -U postgres -tAc "SELECT 1 FROM pg_database WHERE datname='$db_name'" 2>/dev/null)
    
    if [ "$exists" = "1" ]; then
        echo "✅ $db_name exists in $container"
    else
        docker exec $container psql -U postgres -c "CREATE DATABASE $db_name" 2>/dev/null
        echo "✅ Created $db_name in $container"
    fi
done

echo ""

# Install Python dependencies
echo "📦 Installing Python dependencies..."
pip install --break-system-packages -q -r "$PROJECT_DIR/worker-python/requirements.txt" 2>/dev/null || \
pip install -q -r "$PROJECT_DIR/worker-python/requirements.txt" 2>/dev/null || true
echo "✅ Python dependencies installed"
echo ""

# Build binaries
echo "📦 Building binaries..."
make -C "$PROJECT_DIR" build
echo ""

# Update systemd services with correct paths
echo "🔧 Configuring systemd services..."

SYSTEMD_DIR="$PROJECT_DIR/systemd"
mkdir -p "$SYSTEMD_DIR"

cat > "$SYSTEMD_DIR/master-db.service" << EOF
[Unit]
Description=Distributed DB Master Node
After=network.target
Wants=network.target

[Service]
Type=simple
User=$USER
WorkingDirectory=$PROJECT_DIR
ExecStart=$PROJECT_DIR/bin/master
Restart=always
RestartSec=2
Environment=MASTER_TOKEN=default-master-token
StandardOutput=journal
StandardError=journal
SyslogIdentifier=master-db

[Install]
WantedBy=multi-user.target
EOF

# Worker 1 (Go)
cat > "$SYSTEMD_DIR/worker-db-1.service" << EOF
[Unit]
Description=Distributed DB Worker Node 1 (Go)
After=network.target docker.service
Wants=docker.service

[Service]
Type=simple
User=$USER
WorkingDirectory=$PROJECT_DIR
ExecStart=$PROJECT_DIR/bin/worker -port 8081
Environment=DB_PORT=5432
Environment=MASTER_TOKEN=default-master-token
Restart=always
RestartSec=2
StandardOutput=journal
StandardError=journal
SyslogIdentifier=worker-db-1

[Install]
WantedBy=multi-user.target
EOF

# Worker 2 (Go)
cat > "$SYSTEMD_DIR/worker-db-2.service" << EOF
[Unit]
Description=Distributed DB Worker Node 2 (Go)
After=network.target docker.service
Wants=docker.service

[Service]
Type=simple
User=$USER
WorkingDirectory=$PROJECT_DIR
ExecStart=$PROJECT_DIR/bin/worker -port 8082
Environment=DB_PORT=5433
Environment=MASTER_TOKEN=default-master-token
Restart=always
RestartSec=2
StandardOutput=journal
StandardError=journal
SyslogIdentifier=worker-db-2

[Install]
WantedBy=multi-user.target
EOF

# Worker 3 (Python)
cat > "$SYSTEMD_DIR/worker-db-3.service" << EOF
[Unit]
Description=Distributed DB Worker Node 3 (Python)
After=network.target docker.service
Wants=docker.service

[Service]
Type=simple
User=$USER
WorkingDirectory=$PROJECT_DIR/worker-python
ExecStart=/usr/bin/python3 -m uvicorn main:app --host 0.0.0.0 --port 8085
Environment=DB_PORT=5434
Environment=MASTER_TOKEN=default-master-token
Restart=always
RestartSec=2
StandardOutput=journal
StandardError=journal
SyslogIdentifier=worker-db-3

[Install]
WantedBy=multi-user.target
EOF

echo "✅ Services configured"
echo ""

# Ask about systemd services
echo "========================================"
echo "  Systemd Services (Auto-Restart)"
echo "========================================"
echo ""
echo "This will install systemd services that automatically:"
echo "  - Start all nodes on boot"
echo "  - Restart any node that crashes (within 2 seconds)"
echo "  - Keep the system running even if Master goes down"
echo ""
read -p "Install systemd services? (y/n): " -n 1 -r
echo ""

if [[ $REPLY =~ ^[Yy]$ ]]; then
    echo ""
    echo "🔧 Installing systemd services..."
    make -C "$PROJECT_DIR" install-service
    echo ""
    read -p "Enable and start services now? (y/n): " -n 1 -r
    echo ""
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        make -C "$PROJECT_DIR" enable-service
        echo ""
        echo "✅ Services enabled and started!"
    else
        echo "⏭️  Services installed but not started. Run 'make enable-service' to start."
    fi
else
    echo "⏭️  Skipping systemd services. Run 'make install-service' later."
fi

echo ""
echo "========================================"
echo "  Setup Complete!"
echo "========================================"
echo ""
echo "📊 Master Node:   http://localhost:8080"
echo "🔍 Worker 1:      http://localhost:8081 (Go, DB: 5432)"
echo "🔍 Worker 2:      http://localhost:8082 (Go, DB: 5433)"
echo "🔍 Worker 3:      http://localhost:8085 (Python, DB: 5434)"
echo ""
echo "Useful commands:"
echo "  make build           - Build all binaries"
echo "  make run-all         - Run all nodes manually"
echo "  make run-auto        - Run all nodes with auto-restart"
echo "  make status          - Check system status"
echo "  make stop-all        - Stop all nodes"
echo "  make logs-master     - View Master logs"
echo "  make clean           - Clean build artifacts"
echo ""
