"""Matrix MCP server settings — env-first, fail-closed.

规则：
  1. `MATRIX_ADMIN_SECRET` 环境变量优先；config.yaml 只作为本地占位。
  2. 缺失或等于弱口令（admin-secret / changeme / secret）→ 拒绝启动。
  3. `MATRIX_BASE_URL` 可覆盖 config.yaml 的 matrix.base_url。

这样仓库里不再携带任何可用的默认口令；clone 下来直接跑会失败并给出明确提示。
"""

from __future__ import annotations

import os

# 仓库里出现过的默认值 / 常见弱口令，一律拒绝
WEAK_SECRETS = {
    "",
    "admin-secret",
    "admin",
    "changeme",
    "change-me",
    "secret",
    "password",
    "matrix",
}


class SettingsError(RuntimeError):
    """配置缺失或不合规。"""


def resolve_matrix_settings(cfg: dict, env: dict | None = None) -> tuple[str, str]:
    """返回 (base_url, admin_secret)；不合规抛 SettingsError。"""
    env = os.environ if env is None else env
    matrix = (cfg or {}).get("matrix") or {}

    base_url = (env.get("MATRIX_BASE_URL") or matrix.get("base_url") or "").strip()
    secret = (env.get("MATRIX_ADMIN_SECRET") or matrix.get("admin_secret") or "").strip()

    if not base_url:
        raise SettingsError(
            "MATRIX_BASE_URL (or matrix.base_url in config.yaml) is required"
        )
    if secret.lower() in WEAK_SECRETS:
        raise SettingsError(
            "MATRIX_ADMIN_SECRET is required and must not be a default/weak value; "
            "export MATRIX_ADMIN_SECRET=<your admin secret>"
        )
    return base_url, secret
