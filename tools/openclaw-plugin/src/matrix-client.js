import { createHash } from "crypto";

/**
 * Matrix API client — shared between OpenClaw plugin and Claude Code connector.
 * Handles: introspect, request-plugin, enter-room, submit-artifact, finish-node, heartbeat.
 */
export class MatrixClient {
  constructor(matrixUrl, rawToken) {
    this.matrixUrl = matrixUrl.replace(/\/$/, "");
    this.rawToken = rawToken;
    this.tokenHash = createHash("sha256").update(rawToken).digest("hex");
    this.tokenInfo = null;
  }

  async introspect() {
    if (this.tokenInfo) return this.tokenInfo;
    const resp = await this._fetch("GET", "/api/agent/token-info", null, {
      Authorization: `AgentToken ${this.rawToken}`,
    });
    this.tokenInfo = resp;
    return resp;
  }

  async requestPlugin(roomDefId) {
    const info = await this.introspect();
    await this._fetch("POST", "/api/plugin/request-plugin", {
      agent_id: info.token_id,
      room_definition_id: roomDefId,
      credentials: this.tokenHash,
    });
    return true;
  }

  async pollTasks(status = "accepted") {
    const resp = await this._fetch("GET", `/api/admin/tasks?status=${status}`, null, {
      Authorization: `AgentToken ${this.rawToken}`,
    });
    return resp.tasks || [];
  }

  async enterRoom(taskId, roomDefId) {
    await this.requestPlugin(roomDefId);
    const info = await this.introspect();
    return this._fetch("POST", "/api/plugin/enter-room", {
      agent_id: info.token_id,
      task_id: taskId,
      room_definition_id: roomDefId,
      enter_room_request_id: `enter-${taskId}-${Date.now()}`,
    });
  }

  async submitArtifact(instanceId, nodeId, artifact) {
    return this._fetch("POST", "/api/plugin/submit-artifact", {
      instance_id: instanceId,
      node_id: nodeId,
      artifact_type: "json",
      content: artifact,
      submit_request_id: `submit-${instanceId}-${Date.now()}`,
    });
  }

  async finishNode(instanceId, seatId, leaseGeneration, summary) {
    const info = await this.introspect();
    return this._fetch("POST", "/api/plugin/finish-node", {
      instance_id: instanceId,
      seat_id: seatId,
      lease_generation: leaseGeneration,
      agent_id: info.token_id,
      credentials: this.tokenHash,
      finish_request_id: `finish-${instanceId}-${Date.now()}`,
      execution_summary: summary,
    });
  }

  async heartbeat(instanceId, seatId, leaseGeneration) {
    return this._fetch("POST", "/api/plugin/heartbeat", {
      instance_id: instanceId,
      seat_id: seatId,
      lease_generation: leaseGeneration,
    });
  }

  // D21 G4: Explicitly block instance on server (needs_input / context_unavailable)
  async blockInstance(instanceId, seatId, leaseGeneration, reason) {
    return this._fetch("POST", "/api/plugin/block-instance", {
      instance_id: instanceId,
      seat_id: seatId,
      lease_generation: leaseGeneration,
      block_reason: reason,
    });
  }

  async reportEvent(eventType, payload = {}, instanceId = "", roomId = "") {
    try {
      await this._fetch("POST", "/api/agent/events", {
        event_type: eventType,
        instance_id: instanceId,
        room_id: roomId,
        payload,
      }, { Authorization: `AgentToken ${this.rawToken}` });
    } catch { /* best-effort, don't block main flow */ }
  }

  async _fetch(method, path, body, extraHeaders = {}) {
    const url = `${this.matrixUrl}${path}`;
    const headers = { "Content-Type": "application/json", ...extraHeaders };
    const opts = { method, headers };
    if (body) opts.body = JSON.stringify(body);
    const resp = await fetch(url, opts);
    const text = await resp.text();
    let data;
    try { data = JSON.parse(text); } catch { data = { detail: text }; }
    if (!resp.ok) throw new Error(`Matrix ${method} ${path}: ${resp.status} ${data.detail || text}`);
    return data;
  }
}
