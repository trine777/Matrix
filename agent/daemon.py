"""Matrix Agent Daemon.

Long-running process that:
1. Discovers Matrix server on LAN via mDNS (or uses explicit URL)
2. Registers this device's capabilities
3. Polls for assigned tasks
4. Executes tasks through the Plugin API chain
5. Sends heartbeats to keep seats alive

Usage:
    python -m agent.daemon
    python -m agent.daemon --server http://192.168.1.100:8000
    python -m agent.daemon --config agent.yaml
"""

import argparse
import logging
import signal
import sys
import threading
import time
from pathlib import Path

import yaml

from . import capabilities, discovery, executors
from .worker import TaskWorker

log = logging.getLogger("matrix-agent")

DEFAULT_CONFIG = {
    "agent_id": None,            # auto-generated from hostname if None
    "server_url": None,          # auto-discover via mDNS if None
    "room_definition_id": None,  # required: which room to work in
    "credentials": "",
    "poll_interval": 5,          # seconds between task polls
    "heartbeat_interval": 30,    # seconds between heartbeats
    "discovery_timeout": 15,     # mDNS discovery timeout
    "max_concurrent_tasks": 1,   # tasks to run in parallel
    "executor": "default",       # executor type: default, llm, shell
    "log_level": "INFO",
}


class AgentDaemon:
    """Main daemon process."""

    def __init__(self, config: dict):
        self.config = {**DEFAULT_CONFIG, **config}
        self.agent_id = self.config["agent_id"] or _default_agent_id()
        self.server_url: str | None = self.config["server_url"]
        self._running = False
        self._active_workers: list[TaskWorker] = []
        self._heartbeat_thread: threading.Thread | None = None
        self._device_caps = capabilities.detect()

    def start(self):
        """Start the daemon. Blocks until stopped."""
        logging.basicConfig(
            level=self.config["log_level"],
            format="%(asctime)s [%(name)s] %(levelname)s %(message)s",
        )

        log.info("Matrix Agent Daemon starting")
        log.info("Agent ID: %s", self.agent_id)
        log.info("Device: %s, %s, %.1fGB RAM",
                 self._device_caps.get("hostname", "?"),
                 self._device_caps.get("chip", "?"),
                 self._device_caps.get("memory_gb", 0))

        # Step 1: Discover or connect to Matrix server
        if not self.server_url:
            self.server_url = self._discover_server()
            if not self.server_url:
                log.error("Could not discover Matrix server on LAN")
                sys.exit(1)
        log.info("Matrix server: %s", self.server_url)

        # Step 2: Health check
        if not self._health_check():
            log.error("Matrix server health check failed")
            sys.exit(1)

        # Step 3: Register device
        self._register_device()

        # Step 4: Start heartbeat thread
        self._running = True
        self._heartbeat_thread = threading.Thread(
            target=self._heartbeat_loop, daemon=True
        )
        self._heartbeat_thread.start()

        # Step 5: Main poll loop
        log.info("Entering poll loop (interval=%ds)", self.config["poll_interval"])
        self._poll_loop()

    def stop(self):
        """Signal the daemon to stop."""
        log.info("Stopping daemon...")
        self._running = False
        for w in self._active_workers:
            w.close()

    def _discover_server(self) -> str | None:
        """Discover Matrix server via mDNS/Bonjour."""
        log.info("Discovering Matrix server via mDNS...")
        disc = discovery.MatrixDiscovery()
        try:
            result = disc.discover(timeout=self.config["discovery_timeout"])
            if result:
                return result["url"]
            return None
        finally:
            disc.close()

    def _health_check(self) -> bool:
        """Check if Matrix server is reachable."""
        import httpx
        try:
            r = httpx.get(f"{self.server_url}/health", timeout=5)
            return r.status_code == 200
        except Exception as e:
            log.error("Health check failed: %s", e)
            return False

    def _register_device(self):
        """Register this device with Matrix server.
        Currently logs capabilities. Future: POST /api/agent/register
        """
        log.info("Device capabilities: %s", self._device_caps)
        # TODO: When Matrix adds /api/agent/register endpoint:
        # httpx.post(f"{self.server_url}/api/agent/register", json={
        #     "agent_id": self.agent_id,
        #     "capabilities": self._device_caps,
        # })

    def _poll_loop(self):
        """Main loop: poll for available tasks and execute them."""
        room_id = self.config.get("room_definition_id")
        if not room_id:
            log.error("No room_definition_id configured. Set it in config.")
            return

        while self._running:
            try:
                task_id = self._poll_for_task()
                if task_id:
                    self._execute_task(task_id)
                else:
                    time.sleep(self.config["poll_interval"])
            except KeyboardInterrupt:
                break
            except Exception as e:
                log.error("Poll loop error: %s", e)
                time.sleep(self.config["poll_interval"])

    def _poll_for_task(self) -> str | None:
        """Poll Matrix for a task assigned to this agent.

        Current approach: check a known task queue file or API.
        Future: GET /api/agent/poll?agent_id=...
        """
        import httpx
        try:
            # Try the agent poll endpoint (to be added to Matrix)
            r = httpx.get(
                f"{self.server_url}/api/agent/poll",
                params={"agent_id": self.agent_id},
                timeout=10,
            )
            if r.status_code == 200:
                data = r.json()
                return data.get("task_id")
            # 404 = no endpoint yet, 204 = no tasks available
            return None
        except Exception:
            return None

    def _execute_task(self, task_id: str):
        """Execute a task using the Plugin API chain."""
        room_id = self.config["room_definition_id"]
        log.info("Executing task %s", task_id)

        worker = TaskWorker(
            base_url=self.server_url,
            agent_id=self.agent_id,
            room_definition_id=room_id,
            executor=executors.dispatch,
        )
        self._active_workers.append(worker)

        try:
            result = worker.run_task(
                task_id=task_id,
                credentials=self.config.get("credentials", ""),
            )
            log.info("Task %s completed: %s", task_id, result)
        except Exception as e:
            log.error("Task %s failed: %s", task_id, e)
        finally:
            worker.close()
            self._active_workers.remove(worker)

    def _heartbeat_loop(self):
        """Background thread: send heartbeats for all active workers."""
        interval = self.config["heartbeat_interval"]
        while self._running:
            for w in list(self._active_workers):
                w.heartbeat()
            time.sleep(interval)


def _default_agent_id() -> str:
    import socket
    hostname = socket.gethostname().replace(".local", "").replace(".", "-")
    return f"agent-{hostname}"


def load_config(path: str | None) -> dict:
    """Load config from YAML file, with defaults."""
    if path and Path(path).exists():
        with open(path) as f:
            return yaml.safe_load(f) or {}
    return {}


def main():
    parser = argparse.ArgumentParser(description="Matrix Agent Daemon")
    parser.add_argument("--server", help="Matrix server URL (skip mDNS discovery)")
    parser.add_argument("--config", help="Config YAML file path")
    parser.add_argument("--agent-id", help="Override agent ID")
    parser.add_argument("--room", help="Room definition ID to work in")
    parser.add_argument("--task", help="Execute a specific task then exit")
    args = parser.parse_args()

    config = load_config(args.config)
    if args.server:
        config["server_url"] = args.server
    if args.agent_id:
        config["agent_id"] = args.agent_id
    if args.room:
        config["room_definition_id"] = args.room

    daemon = AgentDaemon(config)

    # Handle signals
    def _shutdown(sig, frame):
        daemon.stop()
    signal.signal(signal.SIGINT, _shutdown)
    signal.signal(signal.SIGTERM, _shutdown)

    if args.task:
        # One-shot mode: execute a single task
        logging.basicConfig(level="INFO",
                            format="%(asctime)s [%(name)s] %(levelname)s %(message)s")
        if not config.get("server_url"):
            disc = discovery.MatrixDiscovery()
            result = disc.discover(timeout=10)
            disc.close()
            if result:
                config["server_url"] = result["url"]
            else:
                print("Could not discover Matrix server")
                sys.exit(1)

        worker = TaskWorker(
            base_url=config["server_url"],
            agent_id=config.get("agent_id") or _default_agent_id(),
            room_definition_id=config.get("room_definition_id", ""),
            executor=executors.dispatch,
        )
        try:
            result = worker.run_task(args.task, config.get("credentials", ""))
            print(f"Task completed: {result}")
        finally:
            worker.close()
    else:
        daemon.start()


if __name__ == "__main__":
    main()
