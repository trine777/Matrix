# Matrix Agent Daemon

Distributed agent daemon for executing Matrix tasks across LAN-connected Macs.

## Architecture

```
                    ┌──────────────────────────┐
                    │   Matrix Server (Go)     │
                    │   mDNS: _matrix-gov._tcp │
                    │   POST /api/agent/poll   │
                    └────────┬─────────────────┘
                             │ LAN (mDNS)
              ┌──────────────┼──────────────┐
              │              │              │
        ┌─────▼────┐  ┌─────▼────┐  ┌─────▼────┐
        │  Mac #1  │  │  Mac #2  │  │  Mac #3  │
        │  agent   │  │  agent   │  │  agent   │
        │  daemon  │  │  daemon  │  │  daemon  │
        └──────────┘  └──────────┘  └──────────┘
```

## Quick Start

```bash
# Install dependencies
pip install -r requirements.txt

# Run agent daemon (auto-discovers Matrix server via mDNS)
python -m agent.daemon

# Or specify server directly
python -m agent.daemon --server http://192.168.1.100:8000

# Run with config file
python -m agent.daemon --config agent.yaml
```

## Server-side: Advertise Matrix via mDNS

```bash
python -m agent.advertise --port 8000
```
