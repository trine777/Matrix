#!/bin/bash
cd "$(dirname "$0")"

CONTENT="# Test Article about AI Agent Governance\\n\\n## Section One: The Problem\\n\\nAI Agent systems lack governance. When multiple agents collaborate, there is no traceability, no audit trail, and no quality gates.\\n\\n## Section Two: The Solution\\n\\nMatrix provides execution governance runtime. It defines rules for task execution without replacing agent intelligence.\\n\\n## Section Three: How It Works\\n\\nRooms contain workflows. Workflows contain nodes. Nodes bind cells. Cells reference skills. Agents receive TaskContracts.\\n\\n## Section Four: Conclusion\\n\\nGovernance is not the opposite of freedom. It is its prerequisite."

(
echo '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"test","version":"0.1"}}}'
sleep 0.5
echo "{\"jsonrpc\":\"2.0\",\"id\":2,\"method\":\"tools/call\",\"params\":{\"name\":\"evaluate_quality\",\"arguments\":{\"content\":\"$CONTENT\",\"dimensions\":[{\"id\":\"content_completeness\",\"weight\":0.3},{\"id\":\"keyword_relevance\",\"weight\":0.2},{\"id\":\"readability\",\"weight\":0.2},{\"id\":\"originality\",\"weight\":0.2},{\"id\":\"upstream_consistency\",\"weight\":0.1}]}}}"
sleep 2
) | node server.js 2>&1
