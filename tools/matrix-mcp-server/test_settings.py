#!/usr/bin/env python3
"""settings.resolve_matrix_settings 的单元测试（仅标准库，不需要 mcp 依赖）。

运行：python3 -m unittest test_settings -v
"""

import unittest

from settings import SettingsError, resolve_matrix_settings

GOOD = "s3cr3t-from-env-9f2a"


class ResolveMatrixSettingsTest(unittest.TestCase):
    def test_env_secret_wins_over_config(self):
        cfg = {"matrix": {"base_url": "https://fly.example", "admin_secret": "admin-secret"}}
        env = {"MATRIX_ADMIN_SECRET": GOOD}
        base, secret = resolve_matrix_settings(cfg, env)
        self.assertEqual(base, "https://fly.example")
        self.assertEqual(secret, GOOD)

    def test_env_base_url_overrides_config(self):
        cfg = {"matrix": {"base_url": "https://fly.example", "admin_secret": "x"}}
        env = {"MATRIX_ADMIN_SECRET": GOOD, "MATRIX_BASE_URL": "http://127.0.0.1:8000"}
        base, _ = resolve_matrix_settings(cfg, env)
        self.assertEqual(base, "http://127.0.0.1:8000")

    def test_repo_default_secret_is_rejected(self):
        cfg = {"matrix": {"base_url": "https://fly.example", "admin_secret": "admin-secret"}}
        with self.assertRaises(SettingsError) as ctx:
            resolve_matrix_settings(cfg, {})
        self.assertIn("MATRIX_ADMIN_SECRET", str(ctx.exception))

    def test_missing_secret_is_rejected(self):
        cfg = {"matrix": {"base_url": "https://fly.example", "admin_secret": ""}}
        with self.assertRaises(SettingsError):
            resolve_matrix_settings(cfg, {})

    def test_missing_base_url_is_rejected(self):
        cfg = {"matrix": {"admin_secret": "x"}}
        with self.assertRaises(SettingsError) as ctx:
            resolve_matrix_settings(cfg, {"MATRIX_ADMIN_SECRET": GOOD})
        self.assertIn("MATRIX_BASE_URL", str(ctx.exception))

    def test_whitespace_secret_is_rejected(self):
        cfg = {"matrix": {"base_url": "https://x"}}
        with self.assertRaises(SettingsError):
            resolve_matrix_settings(cfg, {"MATRIX_ADMIN_SECRET": "   "})


if __name__ == "__main__":
    unittest.main()
