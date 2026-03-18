"""mDNS/Bonjour discovery for Matrix server on LAN.

Server side: advertise Matrix API via _matrix-gov._tcp.local.
Agent side:  discover Matrix server automatically.
"""

import logging
import socket
import time

from zeroconf import ServiceBrowser, ServiceInfo, ServiceStateChange, Zeroconf

log = logging.getLogger(__name__)

SERVICE_TYPE = "_matrix-gov._tcp.local."


# ── Server-side: Advertise ───────────────────────────────────────────────────


class MatrixAdvertiser:
    """Advertise a Matrix server on the LAN via mDNS."""

    def __init__(self, port: int, name: str = "Matrix"):
        self._zc = Zeroconf()
        hostname = socket.gethostname()
        local_ip = _get_local_ip()
        self._info = ServiceInfo(
            SERVICE_TYPE,
            f"{name}.{SERVICE_TYPE}",
            addresses=[socket.inet_aton(local_ip)],
            port=port,
            properties={"version": "1", "hostname": hostname},
            server=f"{hostname}.local.",
        )
        self._registered = False

    def start(self):
        self._zc.register_service(self._info)
        self._registered = True
        addr = socket.inet_ntoa(self._info.addresses[0])
        log.info("Matrix advertised at %s:%d", addr, self._info.port)

    def stop(self):
        if self._registered:
            self._zc.unregister_service(self._info)
            self._registered = False
        self._zc.close()


# ── Agent-side: Discover ─────────────────────────────────────────────────────


class MatrixDiscovery:
    """Discover Matrix server on the LAN via mDNS."""

    def __init__(self):
        self._zc = Zeroconf()
        self._found: dict | None = None

    def discover(self, timeout: float = 10.0) -> dict | None:
        """Block until a Matrix server is found or timeout.

        Returns {"host": "...", "port": ..., "url": "http://..."}
        or None if not found.
        """
        browser = ServiceBrowser(self._zc, SERVICE_TYPE, handlers=[self._on_change])
        deadline = time.monotonic() + timeout
        while self._found is None and time.monotonic() < deadline:
            time.sleep(0.2)
        browser.cancel()
        return self._found

    def close(self):
        self._zc.close()

    def _on_change(self, zeroconf: Zeroconf, service_type: str,
                   name: str, state_change: ServiceStateChange):
        if state_change != ServiceStateChange.Added:
            return
        info = zeroconf.get_service_info(service_type, name)
        if info is None:
            return
        addresses = info.parsed_addresses()
        if not addresses:
            return
        host = addresses[0]
        port = info.port
        self._found = {
            "host": host,
            "port": port,
            "url": f"http://{host}:{port}",
            "properties": {
                k.decode(): v.decode() if isinstance(v, bytes) else v
                for k, v in (info.properties or {}).items()
            },
        }
        log.info("Discovered Matrix at %s:%d", host, port)


# ── Helpers ──────────────────────────────────────────────────────────────────


def _get_local_ip() -> str:
    """Get the local IP address (non-loopback)."""
    try:
        s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
        s.connect(("10.255.255.255", 1))
        ip = s.getsockname()[0]
        s.close()
        return ip
    except Exception:
        return "127.0.0.1"
