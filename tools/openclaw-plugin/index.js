/**
 * Matrix Agent Mesh — OpenClaw Channel Plugin (v0.3 — D21 Protocol v2)
 *
 * Architecture: SessionActor per instance, self-scheduling poll, area-scoped agent session.
 *
 * Install:  cp -r this-dir ~/.openclaw/extensions/matrix-mesh/
 * Config:   channels.matrix-mesh.matrix_url + matrix_token (or env vars, or multi-account)
 */

import { MatrixClient } from "./src/matrix-client.js";
import { translateToMessage, parseAgentResponse } from "./src/contract-translator.js";

const CHANNEL_ID = "matrix-mesh";
const DEFAULT_ACCOUNT = "default";
const HEARTBEAT_MS = 25_000;
const MAX_SUBMIT_RETRIES = 3;
// Recovery is handled by server-side reaper (orphan task → accepted in 60s), not plugin-side poll.

// --- Cost protection: hard limits on LLM dispatch ---
const MAX_DISPATCHES_PER_HOUR = 120;  // max agent calls per hour (cascade: ~12 dispatches per user request)
const DEFAULT_DISPATCHES_PER_TASK = 5; // fallback if node count unknown
const DISPATCH_MULTIPLIER = 2.5;       // per-task limit = nodes × multiplier (covers retries + quality gate)

class DispatchLimiter {
  constructor(perHour) {
    this._perHour = perHour;
    this._timestamps = []; // sliding window of dispatch timestamps
    this._taskCounts = new Map(); // taskId → count
    this._taskLimits = new Map(); // taskId → dynamic per-task limit
  }

  // Set dynamic per-task limit based on workflow node count
  setTaskLimit(taskId, nodeCount) {
    const limit = Math.max(DEFAULT_DISPATCHES_PER_TASK, Math.ceil(nodeCount * DISPATCH_MULTIPLIER));
    this._taskLimits.set(taskId, limit);
  }

  _pruneWindow() {
    const cutoff = Date.now() - 3600_000;
    while (this._timestamps.length > 0 && this._timestamps[0] < cutoff) {
      this._timestamps.shift();
    }
  }

  canDispatch(taskId) {
    this._pruneWindow();
    if (this._timestamps.length >= this._perHour) return { allowed: false, reason: `hourly limit reached (${this._timestamps.length}/${this._perHour}/h)` };
    const taskCount = this._taskCounts.get(taskId) || 0;
    const taskLimit = this._taskLimits.get(taskId) || DEFAULT_DISPATCHES_PER_TASK;
    if (taskCount >= taskLimit) return { allowed: false, reason: `task dispatch limit reached (${taskCount}/${taskLimit})` };
    return { allowed: true };
  }

  record(taskId) {
    this._timestamps.push(Date.now());
    this._taskCounts.set(taskId, (this._taskCounts.get(taskId) || 0) + 1);
  }

  stop() {
    // cleanup if needed
  }
}

// --- SessionActor: owns all state for one task instance ---

class SessionActor {
  constructor({ client, taskId, instanceId, seatId, leaseGeneration, nodeId, requiredFields, areaId, log }) {
    this.client = client;
    this.taskId = taskId;
    this.instanceId = instanceId;
    this.seatId = seatId;
    this.leaseGeneration = leaseGeneration;
    this.nodeId = nodeId;
    this.requiredFields = requiredFields;
    this.areaId = areaId;
    this.log = log;
    this.state = "running"; // running | paused | completed | failed
    this._heartbeatTimer = null;
    this._submitAttempt = 0;
    // Stable idempotency keys per node (Codex C-4 fix)
    this._submitRequestId = `submit-${instanceId}-${nodeId}-${Date.now()}`;
    this._finishRequestId = `finish-${instanceId}-${nodeId}-${Date.now()}`;
  }

  startHeartbeat() {
    this.stopHeartbeat();
    const tick = async () => {
      if (this.state === "completed" || this.state === "failed") return;
      try {
        await this.client.heartbeat(this.instanceId, this.seatId, this.leaseGeneration);
      } catch (err) {
        this.log?.error?.(`[matrix-mesh] Heartbeat failed ${this.taskId}: ${err.message}`);
        // 409 = lease invalid (seat taken by another instance or released by reaper)
        if (err.message?.includes("409")) {
          this.log?.warn?.(`[matrix-mesh] Lease lost for ${this.taskId}, terminating session`);
          this.terminate("failed");
          sessions.delete(this.instanceId);
          return; // stop heartbeat loop
        }
      }
      if (this.state !== "completed" && this.state !== "failed") {
        this._heartbeatTimer = setTimeout(tick, HEARTBEAT_MS);
      }
    };
    this._heartbeatTimer = setTimeout(tick, HEARTBEAT_MS);
  }

  stopHeartbeat() {
    if (this._heartbeatTimer) {
      clearTimeout(this._heartbeatTimer);
      this._heartbeatTimer = null;
    }
  }

  advanceToNode(contract) {
    this.nodeId = contract.current_node?.node_id;
    this.requiredFields = contract.constraints?.output_required_fields || [];
    this._submitAttempt = 0;
    this._submitRequestId = `submit-${this.instanceId}-${this.nodeId}-${Date.now()}`;
    this._finishRequestId = `finish-${this.instanceId}-${this.nodeId}-${Date.now()}`;
  }

  terminate(finalState) {
    this.state = finalState;
    this.stopHeartbeat();
  }
}

// --- Task state tracker (replaces processedTasks Set) ---
// States: discovering → entered → completed/failed
// Allows re-entry if task is requeued after server restart (Codex H-8 fix)

class TaskTracker {
  constructor(maxSize = 2000) {
    this._map = new Map(); // taskId → { state, ts }
    this._maxSize = maxSize;
  }
  isProcessable(taskId) {
    const entry = this._map.get(taskId);
    if (!entry) return true;
    // Completed: re-processable (covers human review rejection → re-accepted)
    if (entry.state === "completed") return true;
    // Failed/blocked: cooldown 5 min before retry (reaper will reset task to accepted)
    if ((entry.state === "failed" || entry.state === "blocked") && Date.now() - entry.ts > 300_000) return true;
    // In-progress: not re-processable
    return false;
  }
  mark(taskId, state) {
    this._map.set(taskId, { state, ts: Date.now() });
    if (this._map.size > this._maxSize) {
      const firstKey = this._map.keys().next().value;
      this._map.delete(firstKey);
    }
  }
}

// --- Global session registry (keyed by instanceId, not taskId — Codex C-1 fix) ---
const sessions = new Map(); // instanceId → SessionActor

// --- Channel Plugin ---

const matrixMeshChannel = {
  id: CHANNEL_ID,
  meta: {
    id: CHANNEL_ID,
    label: "Matrix Agent Mesh",
    selectionLabel: "Matrix (Agent Tasks)",
    docsPath: "/plugins/matrix-mesh",
    blurb: "Receive and execute tasks from Matrix rooms",
    aliases: ["matrix-mesh"],
    exposure: { configured: true, setup: false, docs: false },
  },
  capabilities: { chatTypes: ["direct"] },
  config: {
    listAccountIds: (cfg) => {
      const ch = cfg?.channels?.[CHANNEL_ID] || {};
      const accounts = ch.accounts || {};
      const ids = Object.keys(accounts).filter((id) => {
        const a = accounts[id];
        return a.matrix_url && a.matrix_token;
      });
      if (ids.length === 0) {
        const url = ch.matrix_url || process.env.MATRIX_URL;
        const token = ch.matrix_token || process.env.MATRIX_TOKEN;
        if (url && token) return [DEFAULT_ACCOUNT];
      }
      return ids;
    },
    resolveAccount: (cfg, accountId) => {
      const ch = cfg?.channels?.[CHANNEL_ID] || {};
      const accounts = ch.accounts || {};
      const acct = accounts[accountId] || {};
      const url = acct.matrix_url || (accountId === DEFAULT_ACCOUNT ? (ch.matrix_url || process.env.MATRIX_URL) : undefined);
      const token = acct.matrix_token || (accountId === DEFAULT_ACCOUNT ? (ch.matrix_token || process.env.MATRIX_TOKEN) : undefined);
      return {
        accountId: accountId || DEFAULT_ACCOUNT,
        configured: Boolean(url && token),
        matrixUrl: url,
        matrixToken: token,
        pollIntervalMs: acct.poll_interval_ms || ch.poll_interval_ms || parseInt(process.env.MATRIX_POLL_MS || "5000", 10),
      };
    },
    isConfigured: (account) => account.configured,
    isEnabled: (account) => account.configured,
  },
  gateway: {
    startAccount: async (ctx) => {
      const { account, cfg, abortSignal, log } = ctx;
      const channelRuntime = ctx.channelRuntime;

      if (!account.configured) {
        log?.info?.("[matrix-mesh] Not configured — set channels.matrix-mesh in openclaw.json");
        return;
      }

      const client = new MatrixClient(account.matrixUrl, account.matrixToken);

      let info;
      try {
        info = await client.introspect();
      } catch (err) {
        log?.error?.(`[matrix-mesh] Failed to connect: ${err.message}`);
        return;
      }

      log?.info?.(`[matrix-mesh] Connected — area: ${info.area_id} (${info.scope_rooms?.length || 0} rooms, ${info.scope_task_types?.length || 0} task types)`);
      ctx.setStatus({ accountId: account.accountId, status: "connected" });

      const tracker = new TaskTracker();
      const limiter = new DispatchLimiter(MAX_DISPATCHES_PER_HOUR);
      let polling = false; // Reentrance guard (Codex H-6 fix)

      const poll = async () => {
        if (abortSignal?.aborted || polling) return;
        polling = true;
        try {
          const tasks = await client.pollTasks("accepted");

          for (const task of tasks) {
            if (abortSignal?.aborted) break;
            if (!tracker.isProcessable(task.task_id)) continue;
            // Skip if we already have an active session for this task
            const hasActiveSession = [...sessions.values()].some(s => s.taskId === task.task_id && s.state === "running");
            if (hasActiveSession) continue;
            if (!task.matched_room_definition_id) continue;
            // Scope gate: room scope is authoritative (task_type is implicitly bounded by room).
            if (info.scope_rooms && !info.scope_rooms.includes(task.matched_room_definition_id)) continue;

            tracker.mark(task.task_id, "discovering");
            log?.info?.(`[matrix-mesh] New task: ${task.task_id} (${task.task_type})`);
            client.reportEvent("task_discovered", { task_id: task.task_id, task_type: task.task_type });

            try {
              const room = await client.enterRoom(task.task_id, task.matched_room_definition_id);
              const contract = room.contract || {};

              const session = new SessionActor({
                client,
                taskId: task.task_id,
                instanceId: room.instance_id,
                seatId: room.seat_id,
                leaseGeneration: room.lease_generation,
                nodeId: contract.current_node?.node_id || "node-0",
                requiredFields: contract.constraints?.output_required_fields || [],
                areaId: info.area_id,
                log,
              });
              sessions.set(room.instance_id, session);
              session.startHeartbeat();
              tracker.mark(task.task_id, "entered");

              // Dynamic dispatch limit: read node count from path_resolution
              let nodeCount = 1;
              try {
                const pathInfo = typeof room.path_resolution === "string"
                  ? JSON.parse(room.path_resolution) : room.path_resolution;
                nodeCount = pathInfo?.total_nodes || pathInfo?.candidate_paths?.length || 1;
              } catch { /* fallback to 1 */ }
              // Also check contract runtime for total steps
              if (contract.runtime?.total_nodes) nodeCount = contract.runtime.total_nodes;
              if (contract.runtime?.workflow_steps) nodeCount = Math.max(nodeCount, contract.runtime.workflow_steps);
              limiter.setTaskLimit(task.task_id, nodeCount);
              client.reportEvent("room_entered", { task_id: task.task_id, node_id: session.nodeId }, room.instance_id);

              const taskMessage = translateToMessage(room, task.task_type);

              if (channelRuntime) {
                // Fire and forget — don't block poll loop (Codex H-6 fix)
                dispatchTaskToAgent({
                  taskId: task.task_id, taskMessage, session,
                  channelRuntime, cfg, accountId: account.accountId, areaId: info.area_id, log, tracker, limiter,
                }).catch((err) => {
                  log?.error?.(`[matrix-mesh] Dispatch failed for ${task.task_id}: ${err.message}`);
                  failSession(session, task.task_id, tracker);
                });
              } else {
                log?.info?.(`[matrix-mesh] No channelRuntime — task ${task.task_id} waiting`);
              }

            } catch (err) {
              log?.error?.(`[matrix-mesh] Failed to enter room for ${task.task_id}: ${err.message}`);
              client.reportEvent("enter_room_failed", { task_id: task.task_id, error: err.message });
              tracker.mark(task.task_id, "failed");
            }
          }
        } catch (err) {
          log?.error?.(`[matrix-mesh] Poll error: ${err.message}`);
        }
        polling = false;
      };

      // Self-scheduling poll (Codex: setTimeout replaces setInterval to prevent reentrance)
      const schedulePoll = () => {
        if (abortSignal?.aborted) return;
        poll().finally(() => {
          if (!abortSignal?.aborted) {
            setTimeout(schedulePoll, account.pollIntervalMs);
          }
        });
      };
      schedulePoll();

      // Wait for abort
      await new Promise((resolve) => {
        if (abortSignal?.aborted) { resolve(); return; }
        abortSignal?.addEventListener("abort", () => resolve(), { once: true });
      });

      // Cleanup all sessions for this account
      for (const [instId, session] of sessions) {
        if (session.client === client) {
          session.terminate("failed");
          sessions.delete(instId);
        }
      }
      limiter.stop();
      ctx.setStatus({ accountId: account.accountId, status: "disconnected" });
      log?.info?.("[matrix-mesh] Stopped.");
    },
  },
  outbound: { deliveryMode: "direct" },
};

// --- Helper: fail and cleanup a session ---

function failSession(session, taskId, tracker) {
  session.terminate("failed");
  sessions.delete(session.instanceId);
  if (tracker) tracker.mark(taskId, "failed");
}

// --- Dispatch task to agent ---

async function dispatchTaskToAgent({ taskId, taskMessage, session, channelRuntime, cfg, accountId, areaId, log, tracker, limiter }) {
  // Cost protection: check dispatch limits before calling LLM
  if (limiter) {
    const check = limiter.canDispatch(taskId);
    if (!check.allowed) {
      log?.error?.(`[matrix-mesh] DISPATCH BLOCKED for ${taskId}: ${check.reason}`);
      session.client.reportEvent("dispatch_blocked", { task_id: taskId, reason: check.reason }, session.instanceId);
      // Submit terminal artifact so Matrix knows why, then release
      try {
        await session.client.submitArtifact(session.instanceId, session.nodeId,
          { status: "dispatch_blocked", reason: check.reason });
        await session.client.finishNode(session.instanceId, session.seatId, session.leaseGeneration, {
          execution_mode: "external_agent", used_skills: [], model_id: "openclaw", external_calls: [],
        });
      } catch { /* best effort release */ }
      session.terminate("failed");
      sessions.delete(session.instanceId);
      if (tracker) tracker.mark(taskId, "blocked");
      return;
    }
    limiter.record(taskId);
    log?.info?.(`[matrix-mesh] Dispatch #${limiter._taskCounts.get(taskId)} for ${taskId} (${limiter._hourlyCount}/${MAX_DISPATCHES_PER_HOUR}/h)`);
  }

  const areaPeerId = `matrix-area-${areaId || accountId}`;
  // Per-task session: nodes within one task share context (retry sees previous attempt).
  // Context won't blow up because only node 0 carries raw data, subsequent nodes use small artifacts.
  const taskSessionId = `${areaPeerId}-${session.instanceId}`;

  const ctxPayload = channelRuntime.reply?.finalizeInboundContext?.({
    Body: taskMessage,
    RawBody: taskMessage,
    CommandBody: taskMessage,
    From: `matrix:${taskSessionId}`,
    To: `matrix:agent`,
    SessionKey: taskSessionId,
    AccountId: accountId,
    ChatType: "direct",
    ConversationLabel: `Matrix ${taskId}`,
    SenderName: "Matrix",
    SenderId: taskSessionId,
    Provider: CHANNEL_ID,
    Surface: CHANNEL_ID,
    OriginatingChannel: CHANNEL_ID,
    CommandAuthorized: true,
  });

  if (!ctxPayload) {
    log?.error?.(`[matrix-mesh] Failed to finalize context for ${taskId}`);
    failSession(session, taskId, tracker);
    return;
  }

  await channelRuntime.reply?.dispatchReplyWithBufferedBlockDispatcher?.({
    ctx: ctxPayload,
    cfg,
    dispatcherOptions: {
      deliver: async (payload) => {
        await handleAgentReply({ taskId, payload, session, channelRuntime, cfg, accountId, areaId, log, tracker, limiter });
      },
      onError: (err) => {
        log?.error?.(`[matrix-mesh] Agent error for ${taskId}: ${err}`);
        failSession(session, taskId, tracker);
      },
    },
  });
}

// --- Handle agent reply ---

async function handleAgentReply({ taskId, payload, session, channelRuntime, cfg, accountId, areaId, log, tracker, limiter }) {
  const text = payload?.text || payload?.body
    || (Array.isArray(payload?.blocks) ? payload.blocks.map((b) => b.text || "").join("\n") : "")
    || "";
  // H fix: Guard against heartbeat 409 race — session may have been terminated mid-flight
  if (session.state === "failed" || !sessions.has(session.instanceId)) {
    log?.warn?.(`[matrix-mesh] Session already dead for ${taskId}, dropping reply`);
    return;
  }

  if (!text) {
    log?.warn?.(`[matrix-mesh] Empty reply for ${taskId}, failing session`);
    try {
      await session.client.blockInstance(session.instanceId, session.seatId, session.leaseGeneration, "agent_empty_reply");
    } catch { /* best effort */ }
    session.terminate("failed");
    sessions.delete(session.instanceId);
    if (tracker) tracker.mark(taskId, "failed");
    return;
  }

  log?.info?.(`[matrix-mesh] Agent reply for ${taskId}: ${text.slice(0, 100)}...`);
  session.client.reportEvent("agent_replied", { task_id: taskId, reply_length: text.length }, session.instanceId);

  // M1: Detect agent provider errors before parsing — don't let timeout/401 become artifacts
  const agentErrorPatterns = [
    { pattern: "request timed out before a response was generated", label: "agent_timeout" },
    { pattern: "authentication_error", label: "auth_error" },
    { pattern: "rate_limit_exceeded", label: "rate_limit" },
    { pattern: "context_length_exceeded", label: "context_overflow" },
  ];
  const lowerText = text.toLowerCase();
  const agentError = agentErrorPatterns.find(p => lowerText.includes(p.pattern));
  if (agentError) {
    log?.error?.(`[matrix-mesh] Agent provider error for ${taskId}: ${agentError.label}`);
    session.client.reportEvent("agent_provider_error", { task_id: taskId, error: agentError.label }, session.instanceId);
    // Retry via dispatch if budget allows — agent may succeed on next attempt
    if (limiter && limiter.canDispatch(taskId).allowed && channelRuntime) {
      const retryMsg = `## Agent Error: ${agentError.label}\n\nYour previous response was an error from the provider. Please try again with the original task.`;
      await dispatchTaskToAgent({ taskId, taskMessage: retryMsg, session, channelRuntime, cfg, accountId, areaId, log, tracker, limiter });
      return;
    }
    // No retry budget — block instance
    try {
      await session.client.blockInstance(session.instanceId, session.seatId, session.leaseGeneration, agentError.label);
    } catch { /* best effort */ }
    session.terminate("failed");
    sessions.delete(session.instanceId);
    if (tracker) tracker.mark(taskId, "failed");
    return;
  }

  const { artifact } = parseAgentResponse(text, session.requiredFields);

  // --- Needs input: block instance on server + release seat (D21 G4) ---
  if (artifact.status === "needs_input" || artifact.needs_input) {
    const missing = artifact.missing || artifact.needs_input || artifact.reason || text;
    log?.info?.(`[matrix-mesh] Task ${taskId} needs input: ${JSON.stringify(missing).slice(0, 200)}`);
    try {
      await session.client.submitArtifact(session.instanceId, session.nodeId,
        { status: "needs_input", missing, original_reply: text.slice(0, 500) });
      // D21 G4: Explicitly block instance on server — seat released, heartbeat stops
      await session.client.blockInstance(session.instanceId, session.seatId, session.leaseGeneration, "needs_input");
    } catch (err) {
      log?.warn?.(`[matrix-mesh] Failed to block instance for ${taskId}: ${err.message}`);
    }
    session.terminate("paused");
    sessions.delete(session.instanceId);
    if (tracker) tracker.mark(taskId, "completed"); // will be re-picked after resume
    session.client.reportEvent("needs_input", { task_id: taskId, node_id: session.nodeId, missing }, session.instanceId);
    return;
  }

  // --- Submit + finish with retry ---
  let result;
  for (let attempt = 1; attempt <= MAX_SUBMIT_RETRIES; attempt++) {
    try {
      await session.client.submitArtifact(session.instanceId, session.nodeId, artifact);
      result = await session.client.finishNode(session.instanceId, session.seatId, session.leaseGeneration, {
        execution_mode: "external_agent",
        used_skills: ["openclaw_brain"],
        model_id: "openclaw",
        external_calls: [],
      });
      break;
    } catch (err) {
      session._submitAttempt = attempt;
      log?.error?.(`[matrix-mesh] Submit ${attempt}/${MAX_SUBMIT_RETRIES} failed for ${taskId}: ${err.message}`);
      session.client.reportEvent("submit_failed", { task_id: taskId, attempt, error: err.message }, session.instanceId);

      if (attempt < MAX_SUBMIT_RETRIES && channelRuntime && limiter?.canDispatch(taskId)?.allowed) {
        const retryMsg = `## Submission Failed (attempt ${attempt}/${MAX_SUBMIT_RETRIES})\n\nError: ${err.message}\n\nPlease revise your output and try again. Required fields: ${session.requiredFields.join(", ")}`;
        // dispatchTaskToAgent will record the dispatch — don't double-count here (Codex MH fix)
        await dispatchTaskToAgent({ taskId, taskMessage: retryMsg, session, channelRuntime, cfg, accountId, areaId, log, tracker, limiter });
        return;
      }

      if (attempt >= MAX_SUBMIT_RETRIES) {
        // Codex C-5 fix: submit failure artifact AND call finishNode to release instance
        log?.error?.(`[matrix-mesh] Submit exhausted for ${taskId}`);
        try {
          await session.client.submitArtifact(session.instanceId, session.nodeId,
            { status: "unable_to_complete", reason: `Failed after ${MAX_SUBMIT_RETRIES} attempts: ${err.message}` });
          await session.client.finishNode(session.instanceId, session.seatId, session.leaseGeneration, {
            execution_mode: "external_agent", used_skills: ["openclaw_brain"],
            model_id: "openclaw", external_calls: [],
          });
        } catch { /* best effort release */ }
        failSession(session, taskId, tracker);
        return;
      }
    }
  }

  session.stopHeartbeat();

  // --- Route result ---
  const nextContract = result.next_contract || result.contract;

  if (result.result === "next_node" && nextContract) {
    session.advanceToNode(nextContract);
    session.startHeartbeat();
    log?.info?.(`[matrix-mesh] Task ${taskId} → next node: ${session.nodeId}`);
    if (channelRuntime) {
      const nextMessage = translateToMessage({ contract: nextContract }, "continuation");
      await dispatchTaskToAgent({ taskId, taskMessage: nextMessage, session, channelRuntime, cfg, accountId, areaId, log, tracker, limiter });
    }

  } else if (result.result === "retry" && channelRuntime) {
    const feedback = result.quality_gate?.feedback || result.failure_reasons?.join("; ") || "Quality check failed.";
    session.startHeartbeat();
    log?.info?.(`[matrix-mesh] Task ${taskId} quality retry — feedback: ${feedback}`);
    const retryMessage = `## Quality Gate Feedback\n\nYour previous output was rejected:\n> ${feedback}\n\nPlease revise and resubmit. Required fields: ${session.requiredFields.join(", ")}`;
    await dispatchTaskToAgent({ taskId, taskMessage: retryMessage, session, channelRuntime, cfg, accountId, areaId, log, tracker, limiter });

  } else if (result.result === "blocked") {
    // D21 G5: blocked = server already blocked instance + released seat. Stop heartbeat.
    session.terminate("paused");
    sessions.delete(session.instanceId);
    if (tracker) tracker.mark(taskId, "blocked"); // 5min cooldown then re-pick
    log?.info?.(`[matrix-mesh] Task ${taskId} blocked: ${result.blocked_reason || "unknown"}`);
    session.client.reportEvent("task_blocked", { task_id: taskId, reason: result.blocked_reason }, session.instanceId);

  } else {
    // approved / pending_review / failed — terminal
    session.terminate("completed");
    sessions.delete(session.instanceId);
    if (tracker) tracker.mark(taskId, "completed");
    log?.info?.(`[matrix-mesh] Task ${taskId} completed: ${result.result}`);
    session.client.reportEvent("task_completed", { task_id: taskId, result: result.result }, session.instanceId);
  }
}

// --- Plugin Entry ---

export default {
  register(api) {
    api.registerChannel(matrixMeshChannel);
    api.logger.info("[matrix-mesh] Channel registered (v0.3 — D21 Protocol v2).");
  },
};
