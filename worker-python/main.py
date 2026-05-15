import os
import logging
from fastapi import FastAPI, Header, HTTPException
from fastapi.responses import JSONResponse
from pydantic import BaseModel
from typing import Optional, Any

import db

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

app = FastAPI()

MASTER_TOKEN = os.environ.get("MASTER_TOKEN", "default-master-token")


class QueryRequest(BaseModel):
    query: str
    query_type: str
    table_name: Optional[str] = ""
    db_name: Optional[str] = ""
    params: Optional[list[Any]] = None


@app.post("/execute")
async def execute(request: QueryRequest, x_master_token: Optional[str] = Header(None)):
    if x_master_token != MASTER_TOKEN:
        return {"status": "error", "data": [], "error": "Unauthorized"}

    if not request.query:
        return {"status": "error", "data": [], "error": "Empty query"}

    db_name = request.db_name if request.db_name else "postgres"

    query_type = request.query_type.upper()

    if query_type == "CREATE_DB":
        result = db.execute_create_db(request.query, db_name)
    elif query_type == "DROP_DB":
        result = db.execute_drop_db(request.query, db_name)
    elif query_type == "SELECT":
        result = db.execute_select(request.query, db_name)
    else:
        result = db.execute_non_select(request.query, db_name, request.params)

    return result


@app.get("/health")
async def health():
    if db.is_healthy():
        return {"status": "alive"}
    return JSONResponse(status_code=503, content={"status": "down", "error": "Database unavailable"})


if __name__ == "__main__":
    import uvicorn
    port = int(os.environ.get("PORT", "8085"))
    logger.info(f"🟢 Python Worker Node running on http://localhost:{port}")
    logger.info(f"   Postgres: {db.default_conn_str}")
    logger.info(f"   Endpoints: POST /execute | GET /health")
    uvicorn.run(app, host="0.0.0.0", port=port)
