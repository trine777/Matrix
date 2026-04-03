#!/usr/bin/env bash
# register_defi_engine.sh
# Compiles + registers 4 defi_engine rooms, creates Area + Box, defines inter-room Flows.
#
# Usage:
#   ./scripts/register_defi_engine.sh [BASE_URL] [CALLER_ID]
#
# Defaults:
#   BASE_URL   = http://localhost:8000
#   CALLER_ID  = owner-defi-engine

set -euo pipefail

BASE="${1:-http://localhost:8000}"
CALLER="${2:-owner-defi-engine}"
BUILD_DIR="build/defi_engine"

echo "=== Phase 1: Compile + Register rooms ==="
for manifest in manifests/defi-engine/*.yaml; do
  name=$(basename "$manifest" .yaml)
  echo "  compiling $name ..."
  ./compile-room -manifest "$manifest" -out "$BUILD_DIR/$name" 2>&1 | head -1
  echo "  registering $name ..."
  ./compile-room -manifest "$manifest" -out "$BUILD_DIR/$name" -register "$BASE" 2>&1 | tail -1
done

echo ""
echo "=== Phase 2: Create Area ==="
AREA_RESP=$(curl -s -X POST "$BASE/api/admin/create-area" \
  -H "X-Caller-ID: $CALLER" \
  -H "Content-Type: application/json" \
  -d '{"area_key": "defi_engine"}')
echo "$AREA_RESP"
AREA_ID=$(echo "$AREA_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['area_id'])")
echo "  area_id = $AREA_ID"

echo ""
echo "=== Phase 3: Register rooms to Area ==="
ROOMS=(
  "room-defi-trading-v1"
  "room-defi-analytics-v1"
  "room-contract-forge-v1"
  "room-wallet-fleet-v1"
)

for ROOM_DEF_ID in "${ROOMS[@]}"; do
  echo "  registering $ROOM_DEF_ID to area ..."
  curl -s -X POST "$BASE/api/area/register-room" \
    -H "X-Caller-ID: $CALLER" \
    -H "Content-Type: application/json" \
    -d "{\"area_id\": \"$AREA_ID\", \"room_definition_id\": \"$ROOM_DEF_ID\"}" | python3 -c "import sys,json; d=json.load(sys.stdin); print(f'    room_key={d.get(\"room_key\",\"?\")}')"
done

echo ""
echo "=== Phase 4: Set inbound flows ==="
for ROOM_DEF_ID in "${ROOMS[@]}"; do
  curl -s -X POST "$BASE/api/admin/set-room-inbound" \
    -H "X-Caller-ID: $CALLER" \
    -H "Content-Type: application/json" \
    -d "{\"area_id\": \"$AREA_ID\", \"room_definition_id\": \"$ROOM_DEF_ID\", \"accept_inbound_flows\": true}" > /dev/null
  echo "  $ROOM_DEF_ID → accept_inbound_flows=true"
done

echo ""
echo "=== Phase 5: Create Box ==="
BOX_RESP=$(curl -s -X POST "$BASE/api/admin/create-box" \
  -H "X-Caller-ID: $CALLER" \
  -H "Content-Type: application/json" \
  -d "{\"box_key\": \"defi_engine_box\", \"owner_type\": \"area\", \"owner_id\": \"$AREA_ID\"}")
echo "$BOX_RESP"
BOX_ID=$(echo "$BOX_RESP" | python3 -c "import sys,json; print(json.load(sys.stdin)['box_id'])")
echo "  box_id = $BOX_ID"

echo ""
echo "=== Phase 6: Define inter-room Flows ==="

define_room_flow() {
  local src_room="$1" src_output="$2" tgt_room="$3" tgt_task="$4"
  RESP=$(curl -s -X POST "$BASE/api/area/define-flow" \
    -H "X-Caller-ID: $CALLER" \
    -H "Content-Type: application/json" \
    -d "{
      \"area_id\": \"$AREA_ID\",
      \"source_room_key\": \"$src_room\",
      \"source_output_type\": \"$src_output\",
      \"target_type\": \"room\",
      \"target_room_key\": \"$tgt_room\",
      \"target_task_type\": \"$tgt_task\"
    }")
  FLOW_ID=$(echo "$RESP" | python3 -c "import sys,json; print(json.load(sys.stdin).get('flow_id','?'))" 2>/dev/null || echo "?")
  echo "  $src_room → room:$tgt_room ($tgt_task) flow_id=$FLOW_ID"
}

define_box_flow() {
  local src_room="$1" src_output="$2" tgt_box="$3"
  RESP=$(curl -s -X POST "$BASE/api/area/define-flow" \
    -H "X-Caller-ID: $CALLER" \
    -H "Content-Type: application/json" \
    -d "{
      \"area_id\": \"$AREA_ID\",
      \"source_room_key\": \"$src_room\",
      \"source_output_type\": \"$src_output\",
      \"target_type\": \"box\",
      \"target_box_id\": \"$tgt_box\"
    }")
  FLOW_ID=$(echo "$RESP" | python3 -c "import sys,json; print(json.load(sys.stdin).get('flow_id','?'))" 2>/dev/null || echo "?")
  echo "  $src_room → box:$tgt_box flow_id=$FLOW_ID"
}

# Room → Room flows
define_room_flow "defi_trading"   "artifact" "defi_analytics" "performance_report"
define_room_flow "contract_forge" "artifact" "defi_trading"   "direct_trade"
define_room_flow "wallet_fleet"   "artifact" "defi_trading"   "opportunity_trade"

# Room → Box flows (final deliverables into box)
define_box_flow "defi_trading"   "artifact" "$BOX_ID"
define_box_flow "defi_analytics" "artifact" "$BOX_ID"
define_box_flow "contract_forge" "artifact" "$BOX_ID"
define_box_flow "wallet_fleet"   "artifact" "$BOX_ID"

echo ""
echo "=== Done ==="
echo "Area:  $AREA_ID (key=defi_engine)"
echo "Box:   $BOX_ID (key=defi_engine_box)"
echo "Rooms: ${#ROOMS[@]}"
echo "Flows: 7 (3 room→room + 4 room→box)"
