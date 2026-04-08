#!/usr/bin/env node

/**
 * @matrix/claude-code-connector — MCP Server for Claude Code
 *
 * Exposes Matrix tasks as MCP tools:
 *   matrix_list_rooms   — list rooms the token has access to
 *   matrix_get_task     — enter a room, get simplified contract
 *   matrix_submit_result — submit artifact, finish node
 *
 * Config via env:
 *   MATRIX_URL   — Matrix API URL (e.g., https://matrix-os.fly.dev)
 *   MATRIX_TOKEN — Agent Token (mat_xxx)
 */

import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { z } from "zod";
import { MatrixClient } from "./matrix-client.js";
import { translate } from "./contract-translator.js";

const MATRIX_URL = process.env.MATRIX_URL;
const MATRIX_TOKEN = process.env.MATRIX_TOKEN;

if (!MATRIX_URL || !MATRIX_TOKEN) {
  console.error("MATRIX_URL and MATRIX_TOKEN environment variables are required");
  process.exit(1);
}

const matrix = new MatrixClient(MATRIX_URL, MATRIX_TOKEN);

// Active session state (one task at a time in Claude Code)
let activeSession = null;
let heartbeatInterval = null;

function startHeartbeat() {
  stopHeartbeat();
  if (!activeSession) return;
  heartbeatInterval = setInterval(async () => {
    try {
      await matrix.heartbeat(
        activeSession.instanceId,
        activeSession.seatId,
        activeSession.leaseGeneration
      );
    } catch (err) {
      console.error("Heartbeat failed:", err.message);
    }
  }, 25_000); // 25s interval (TTL is 300s, well within margin)
}

function stopHeartbeat() {
  if (heartbeatInterval) {
    clearInterval(heartbeatInterval);
    heartbeatInterval = null;
  }
}

// --- MCP Server ---

const server = new McpServer({
  name: "matrix-connector",
  version: "0.1.0",
});

// Tool 1: List available rooms
server.tool(
  "matrix_list_rooms",
  "List Matrix rooms and task types your token has access to",
  {},
  async () => {
    const info = await matrix.introspect();
    return {
      content: [
        {
          type: "text",
          text: JSON.stringify(
            {
              area_id: info.area_id,
              rooms: info.scope_rooms,
              task_types: info.scope_task_types,
              permission_level: info.permission_level,
            },
            null,
            2
          ),
        },
      ],
    };
  }
);

// Tool 2: Get a task (enter room and receive simplified contract)
server.tool(
  "matrix_get_task",
  "Enter a Matrix room and get the task contract. Returns simplified input/output spec for execution.",
  {
    task_id: z.string().describe("The task ID to execute (e.g., task-seo-content-001)"),
    room_definition_id: z
      .string()
      .describe("The room to enter (e.g., room-seo-engine-v1)"),
  },
  async ({ task_id, room_definition_id }) => {
    // Enter room
    const resp = await matrix.enterRoom(task_id, room_definition_id);

    // Store session for heartbeat and submit
    activeSession = {
      instanceId: resp.instance_id,
      seatId: resp.seat_id,
      leaseGeneration: resp.lease_generation,
      taskId: task_id,
      roomDefId: room_definition_id,
      currentNode: resp.contract?.current_node,
    };
    startHeartbeat();

    // Translate to simplified contract
    const info = await matrix.introspect();
    const simplified = translate(
      resp,
      resp.contract?.input?.task_type || "unknown",
      room_definition_id,
      info.area_id
    );

    return {
      content: [
        {
          type: "text",
          text: JSON.stringify(simplified, null, 2),
        },
      ],
    };
  }
);

// Tool 3: Submit result
server.tool(
  "matrix_submit_result",
  "Submit your execution result back to Matrix. Pass the artifact as a JSON object with the required fields from the contract.",
  {
    artifact: z
      .record(z.any())
      .describe(
        "The result artifact as a JSON object, must contain the required_fields from the contract"
      ),
  },
  async ({ artifact }) => {
    if (!activeSession) {
      return {
        content: [
          {
            type: "text",
            text: "Error: No active task session. Call matrix_get_task first.",
          },
        ],
        isError: true,
      };
    }

    const { instanceId, seatId, leaseGeneration, currentNode } = activeSession;
    const nodeId = currentNode?.node_id || "node-0";

    // Submit artifact
    await matrix.submitArtifact(instanceId, nodeId, artifact);

    // Finish node
    const result = await matrix.finishNode(instanceId, seatId, leaseGeneration, {
      execution_mode: "external_agent",
      used_skills: ["claude_code"],
      model_id: "claude",
      external_calls: [],
    });

    stopHeartbeat();

    // Handle result
    const finishResult = result.result || "unknown";
    if (finishResult === "next_node" && result.contract) {
      // Update session for next node
      activeSession.currentNode = result.contract.current_node;
      activeSession.leaseGeneration = result.lease_generation || leaseGeneration;
      startHeartbeat();

      const info = await matrix.introspect();
      const nextContract = translate(
        result,
        "continuation",
        activeSession.roomDefId,
        info.area_id
      );
      return {
        content: [
          {
            type: "text",
            text: `Task continues to next node.\n\n${JSON.stringify(nextContract, null, 2)}`,
          },
        ],
      };
    }

    // Terminal state
    activeSession = null;
    return {
      content: [
        {
          type: "text",
          text: `Task completed with result: ${finishResult}`,
        },
      ],
    };
  }
);

// Start server
async function main() {
  const transport = new StdioServerTransport();
  await server.connect(transport);
}

main().catch((err) => {
  console.error("Server failed:", err);
  process.exit(1);
});
