import os
import re
import logging
import psycopg2
import psycopg2.extensions
from typing import Optional

logging.basicConfig(level=logging.INFO)
logger = logging.getLogger(__name__)

MASTER_TOKEN = os.environ.get("MASTER_TOKEN", "default-master-token")
DB_PORT = os.environ.get("DB_PORT", "5432")
PORT = os.environ.get("PORT", "8085")

connections: dict[str, psycopg2.extensions.connection] = {}
default_conn_str = f"user=postgres password=ahmed dbname=postgres sslmode=disable host=localhost port={DB_PORT}"


def get_connection(db_name: str = "postgres") -> Optional[psycopg2.extensions.connection]:
    if db_name in connections:
        try:
            if not connections[db_name].closed:
                return connections[db_name]
        except Exception:
            pass
        del connections[db_name]

    try:
        conn_str = default_conn_str.replace("dbname=postgres", f"dbname={db_name}")
        conn = psycopg2.connect(conn_str)
        connections[db_name] = conn
        logger.info(f"Connected to database '{db_name}'")
        return conn
    except Exception as e:
        logger.error(f"Failed to connect to '{db_name}': {e}")
        return None


def close_connection(db_name: str):
    if db_name in connections:
        try:
            connections[db_name].close()
        except Exception:
            pass
        del connections[db_name]
        logger.info(f"Closed connection to '{db_name}'")


def terminate_connections(db_name: str):
    try:
        conn = get_connection("postgres")
        if conn:
            conn.autocommit = True
            cur = conn.cursor()
            cur.execute(
                "SELECT pg_terminate_backend(pg_stat_activity.pid) "
                "FROM pg_stat_activity "
                "WHERE pg_stat_activity.datname = %s AND pid <> pg_backend_pid()",
                (db_name,)
            )
            cur.close()
    except Exception as e:
        logger.error(f"Failed to terminate connections: {e}")


def execute_select(query: str, db_name: str) -> dict:
    try:
        conn = get_connection(db_name)
        if not conn:
            return {"status": "error", "data": [], "error": f"Cannot connect to database: {db_name}"}

        conn.autocommit = True
        cur = conn.cursor()
        cur.execute(query)

        columns = [desc[0] for desc in cur.description] if cur.description else []
        rows = cur.fetchall()

        data = []
        for row in rows:
            row_dict = {}
            for i, col in enumerate(columns):
                val = row[i]
                row_dict[col] = val
            data.append(row_dict)

        cur.close()
        return {"status": "success", "data": data}
    except Exception as e:
        return {"status": "error", "data": [], "error": str(e)}


def execute_non_select(query: str, db_name: str, params: list = None) -> dict:
    try:
        conn = get_connection(db_name)
        if not conn:
            return {"status": "error", "data": [], "error": f"Cannot connect to database: {db_name}"}

        conn.autocommit = True
        cur = conn.cursor()

        if params:
            query = re.sub(r'\$\d+', '%s', query)
            cur.execute(query, tuple(params))
        else:
            cur.execute(query)

        rows_affected = cur.rowcount
        cur.close()

        return {"status": "success", "data": [{"rows_affected": rows_affected}]}
    except Exception as e:
        return {"status": "error", "data": [], "error": str(e)}


def execute_create_db(query: str, db_name: str) -> dict:
    try:
        conn = get_connection("postgres")
        if not conn:
            return {"status": "error", "data": [], "error": "Default database not available"}

        conn.autocommit = True
        cur = conn.cursor()
        cur.execute(query)
        cur.close()

        get_connection(db_name)
        return {"status": "success", "data": []}
    except Exception as e:
        return {"status": "error", "data": [], "error": str(e)}


def execute_drop_db(query: str, db_name: str) -> dict:
    try:
        close_connection(db_name)
        terminate_connections(db_name)

        conn = get_connection("postgres")
        if not conn:
            return {"status": "error", "data": [], "error": "Default database not available"}

        conn.autocommit = True
        cur = conn.cursor()
        cur.execute(query)
        cur.close()

        return {"status": "success", "data": []}
    except Exception as e:
        return {"status": "error", "data": [], "error": str(e)}


def is_healthy() -> bool:
    try:
        conn = get_connection("postgres")
        if conn and not conn.closed:
            cur = conn.cursor()
            cur.execute("SELECT 1")
            cur.close()
            return True
    except Exception:
        pass
    return False
