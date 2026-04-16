#!/bin/bash
# Cleanup stuck discussion sessions and orphan tasks in Matrix production.
#
# Usage:
#   ./scripts/cleanup_stuck_sessions.sh              # dry-run (default)
#   ./scripts/cleanup_stuck_sessions.sh --execute     # actually run
#
# Requires: curl, python3

set -euo pipefail

BASE="${MATRIX_URL:-https://matrix-os.fly.dev}"
OWNER="${OWNER_ID:-trine}"
ADMIN_SECRET="${ADMIN_SECRET:-admin-secret}"
DRY_RUN=true

if [[ "${1:-}" == "--execute" ]]; then
    DRY_RUN=false
    echo "⚠️  EXECUTE MODE — changes will be applied to $BASE"
else
    echo "🔍 DRY-RUN MODE — no changes will be made (use --execute to apply)"
fi

echo ""
echo "=== Step 1: Resolve paused sessions with confirmations ==="

# Get all topics, find sessions that are paused
SESSIONS=$(curl -s "$BASE/api/discussion/list-topics?confirmed=false" \
    -H "X-Caller-ID: $OWNER" | python3 -c "
import json, sys, subprocess

topics = json.load(sys.stdin)
confirmed = [t for t in topics if t.get('Confirmed')]

for t in confirmed:
    dtask = t.get('DiscussionTaskID', '')
    if not dtask:
        continue
    # Get session from task instances
    detail = json.loads(subprocess.run(
        ['curl', '-s', f'$BASE/api/admin/tasks/{dtask}', '-H', 'Authorization: Bearer $ADMIN_SECRET'],
        capture_output=True, text=True, timeout=10
    ).stdout or '{}')
    for inst in detail.get('instances', []):
        iid = inst['instance_id']
        sess = json.loads(subprocess.run(
            ['curl', '-s', f'$BASE/api/discussion/get-session?session_id={iid}', '-H', 'X-Caller-ID: $OWNER'],
            capture_output=True, text=True, timeout=10
        ).stdout or '{}')
        status = sess.get('status', '?')
        speeches = len(sess.get('speeches', []))
        if status in ('paused', 'concluding', 'deliberating'):
            title = t.get('Title', '?')[:50]
            print(f'{iid}|{status}|{speeches}|{title}')
")

echo "$SESSIONS" | while IFS='|' read -r sid status speeches title; do
    [ -z "$sid" ] && continue
    echo "  $title (status=$status, speeches=$speeches)"
    if [ "$DRY_RUN" = true ]; then
        echo "    → would resolve (owner-action)"
    else
        result=$(curl -s -X POST "$BASE/api/discussion/owner-action" \
            -H "X-Caller-ID: $OWNER" \
            -H "Content-Type: application/json" \
            -d "{\"session_id\":\"$sid\",\"action\":\"resolve\"}" | python3 -c "import json,sys; d=json.load(sys.stdin); print(d.get('new_status', d.get('detail', '?')))" 2>/dev/null)
        if [ "$result" = "completed" ]; then
            echo "    ✅ resolved"
        else
            # Try cancel if resolve fails (missing confirmations)
            result2=$(curl -s -X POST "$BASE/api/discussion/owner-action" \
                -H "X-Caller-ID: $OWNER" \
                -H "Content-Type: application/json" \
                -d "{\"session_id\":\"$sid\",\"action\":\"cancel\"}" | python3 -c "import json,sys; d=json.load(sys.stdin); print(d.get('new_status', d.get('detail', '?')))" 2>/dev/null)
            echo "    → resolve failed, cancelled: $result2"
        fi
    fi
done

echo ""
echo "=== Step 2: Close orphan created tasks ==="
CREATED=$(curl -s "$BASE/api/admin/tasks?limit=50&status=created" \
    -H "Authorization: Bearer $ADMIN_SECRET" | python3 -c "
import json, sys
d = json.load(sys.stdin)
for t in d.get('tasks', []):
    print(f'{t[\"task_id\"]}|{t.get(\"requested_room_key\",\"?\")}')
")

echo "$CREATED" | while IFS='|' read -r tid room; do
    [ -z "$tid" ] && continue
    echo "  $tid (room=$room)"
    if [ "$DRY_RUN" = true ]; then
        echo "    → would close"
    else
        echo "    → close-task not yet implemented (manual cleanup needed)"
    fi
done

echo ""
echo "=== Summary ==="
echo "Sessions found: $(echo "$SESSIONS" | grep -c '.' || echo 0)"
echo "Created tasks: $(echo "$CREATED" | grep -c '.' || echo 0)"
echo "Mode: $([ "$DRY_RUN" = true ] && echo 'DRY-RUN' || echo 'EXECUTE')"
