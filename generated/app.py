"""
Matrix — FastAPI application entry point.
Mounts 3 routers: admin, plugin, review.
Generated from v2_artifacts.json.

Run with:
    uv run uvicorn generated.app:app --port 8001
"""
from fastapi import FastAPI

from .api.admin import router as admin_router
from .api.plugin import router as plugin_router
from .api.review import router as review_router

app = FastAPI(
    title="Matrix",
    description="Matrix — task orchestration and governance system",
    version="0.1.0",
)

app.include_router(admin_router, prefix="/api/admin", tags=["admin"])
app.include_router(plugin_router, prefix="/api/plugin", tags=["plugin"])
app.include_router(review_router, prefix="/api/review", tags=["review"])


@app.get("/health")
def health() -> dict:
    return {"status": "ok"}
