#!/bin/bash
cd /media/ahmedelewaa/01D8D2F130BAA800/Projects/distributed-db-project/worker-python
export DB_PORT=${1:-5432}
export PORT=${2:-8085}
exec python3 -m uvicorn main:app --host 0.0.0.0 --port "$PORT"
