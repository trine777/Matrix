FROM python:3.11-slim

WORKDIR /app

COPY pyproject.toml uv.lock ./
RUN pip install uv && uv sync --frozen --no-dev

COPY src/ src/
COPY matrix_client.py .

# data/ mounted as persistent volume in production
ENV MATRIX_DATA_DIR=/data

EXPOSE 8002

CMD ["uv", "run", "uvicorn", "src.app:app", "--host", "0.0.0.0", "--port", "8002"]
