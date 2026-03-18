#!/bin/bash
# Matrix Agent Daemon - Quick Setup for each Mac
# Usage: curl -sL http://<matrix-host>:8000/agent/setup.sh | bash
# Or:    bash setup.sh [matrix-server-url]

set -e

AGENT_DIR="$HOME/.matrix-agent"
MATRIX_URL="${1:-}"

echo "=== Matrix Agent Daemon Setup ==="
echo ""

# 1. Create agent directory
mkdir -p "$AGENT_DIR"
echo "Agent directory: $AGENT_DIR"

# 2. Check Python
if ! command -v python3 &> /dev/null; then
    echo "ERROR: python3 not found. Install Python 3.11+ first."
    exit 1
fi

PY_VERSION=$(python3 -c 'import sys; print(f"{sys.version_info.major}.{sys.version_info.minor}")')
echo "Python: $PY_VERSION"

# 3. Create venv
if [ ! -d "$AGENT_DIR/venv" ]; then
    echo "Creating virtual environment..."
    python3 -m venv "$AGENT_DIR/venv"
fi
source "$AGENT_DIR/venv/bin/activate"

# 4. Install dependencies
pip install -q httpx zeroconf pyyaml psutil

# 5. Copy agent code (or clone from repo)
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [ -f "$SCRIPT_DIR/daemon.py" ]; then
    echo "Copying agent code..."
    cp -r "$SCRIPT_DIR" "$AGENT_DIR/agent"
else
    echo "NOTE: Run this script from the Matrix/agent/ directory,"
    echo "      or copy the agent/ directory to $AGENT_DIR/agent/ manually."
fi

# 6. Generate config
HOSTNAME=$(hostname -s)
AGENT_ID="agent-${HOSTNAME}"
CONFIG="$AGENT_DIR/agent.yaml"

if [ ! -f "$CONFIG" ]; then
    cat > "$CONFIG" << EOF
agent_id: ${AGENT_ID}
server_url: ${MATRIX_URL}
room_definition_id: ""
credentials: ""
poll_interval: 5
heartbeat_interval: 30
executor: default
log_level: INFO
EOF
    echo "Config created: $CONFIG"
    echo "  Edit room_definition_id before starting!"
else
    echo "Config exists: $CONFIG (not overwritten)"
fi

# 7. Create launchd plist for auto-start
PLIST="$HOME/Library/LaunchAgents/com.matrix.agent.plist"
cat > "$PLIST" << EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.matrix.agent</string>
    <key>ProgramArguments</key>
    <array>
        <string>${AGENT_DIR}/venv/bin/python</string>
        <string>-m</string>
        <string>agent.daemon</string>
        <string>--config</string>
        <string>${CONFIG}</string>
    </array>
    <key>WorkingDirectory</key>
    <string>${AGENT_DIR}</string>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>${AGENT_DIR}/agent.log</string>
    <key>StandardErrorPath</key>
    <string>${AGENT_DIR}/agent.err</string>
</dict>
</plist>
EOF
echo "LaunchAgent created: $PLIST"

echo ""
echo "=== Setup Complete ==="
echo ""
echo "Next steps:"
echo "  1. Edit config:  nano $CONFIG"
echo "     Set room_definition_id to your target room"
echo "  2. Start agent:  launchctl load $PLIST"
echo "  3. Check logs:   tail -f $AGENT_DIR/agent.log"
echo "  4. Stop agent:   launchctl unload $PLIST"
echo ""
echo "Or run manually:"
echo "  source $AGENT_DIR/venv/bin/activate"
echo "  python -m agent.daemon --config $CONFIG"
