"""Device capability detection for Apple Silicon Macs."""

import platform
import socket
import subprocess


def detect() -> dict:
    """Detect current device hardware capabilities."""
    info = {
        "hostname": socket.gethostname(),
        "platform": platform.platform(),
        "arch": platform.machine(),
        "cpu_count": _cpu_count(),
        "memory_gb": _memory_gb(),
        "chip": _apple_chip(),
        "gpu_cores": _gpu_cores(),
        "neural_engine_cores": _neural_engine_cores(),
    }
    return {k: v for k, v in info.items() if v is not None}


def _cpu_count() -> int:
    try:
        out = subprocess.check_output(
            ["sysctl", "-n", "hw.ncpu"], text=True
        ).strip()
        return int(out)
    except Exception:
        import os
        return os.cpu_count() or 0


def _memory_gb() -> float:
    try:
        out = subprocess.check_output(
            ["sysctl", "-n", "hw.memsize"], text=True
        ).strip()
        return round(int(out) / (1024 ** 3), 1)
    except Exception:
        return 0.0


def _apple_chip() -> str | None:
    """Detect Apple Silicon chip model (M1/M2/M3/M4/M5)."""
    try:
        out = subprocess.check_output(
            ["sysctl", "-n", "machdep.cpu.brand_string"], text=True
        ).strip()
        return out
    except Exception:
        return None


def _gpu_cores() -> int | None:
    """Detect GPU core count via system_profiler."""
    try:
        out = subprocess.check_output(
            ["system_profiler", "SPDisplaysDataType", "-json"],
            text=True, timeout=5,
        )
        import json
        data = json.loads(out)
        displays = data.get("SPDisplaysDataType", [])
        for d in displays:
            cores = d.get("sppci_cores")
            if cores:
                return int(cores.replace("-core", "").strip())
    except Exception:
        pass
    return None


def _neural_engine_cores() -> int | None:
    """Detect Neural Engine core count (Apple Silicon)."""
    try:
        out = subprocess.check_output(
            ["ioreg", "-r", "-c", "AppleARMIODevice", "-n", "ane0"],
            text=True, timeout=5,
        )
        # Neural Engine presence indicates 16-core ANE on M1+
        if "ane0" in out:
            return 16
    except Exception:
        pass
    return None
