"""Advertise Matrix server on LAN via mDNS/Bonjour.

Run on the same machine as the Matrix server:
    python -m agent.advertise --port 8000

All agent daemons on the LAN will auto-discover this server.
"""

import argparse
import logging
import signal
import sys

from .discovery import MatrixAdvertiser

log = logging.getLogger("matrix-advertise")


def main():
    parser = argparse.ArgumentParser(description="Advertise Matrix server via mDNS")
    parser.add_argument("--port", type=int, default=8000, help="Matrix API port")
    parser.add_argument("--name", default="Matrix", help="Service name")
    args = parser.parse_args()

    logging.basicConfig(
        level="INFO",
        format="%(asctime)s [%(name)s] %(levelname)s %(message)s",
    )

    advertiser = MatrixAdvertiser(port=args.port, name=args.name)

    def _shutdown(sig, frame):
        log.info("Shutting down advertiser...")
        advertiser.stop()
        sys.exit(0)

    signal.signal(signal.SIGINT, _shutdown)
    signal.signal(signal.SIGTERM, _shutdown)

    advertiser.start()
    log.info("Press Ctrl+C to stop")

    # Block forever
    signal.pause()


if __name__ == "__main__":
    main()
