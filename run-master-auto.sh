#!/bin/bash
# Master auto-restart wrapper script
# This script will restart the master if it crashes

MASTER_BIN="./bin/master"
RESTART_DELAY=2

echo "🔄 Master auto-restart wrapper started"

while true; do
    echo "🚀 Starting Master..."
    $MASTER_BIN
    EXIT_CODE=$?
    
    if [ $EXIT_CODE -eq 0 ]; then
        echo "✅ Master stopped gracefully"
        exit 0
    fi
    
    echo "⚠️  Master crashed (exit code: $EXIT_CODE), restarting in ${RESTART_DELAY}s..."
    sleep $RESTART_DELAY
done
