import { createHash } from "crypto";

/**
 * Matrix API client for plugin use.
 * Handles: introspect, request-plugin, enter-room, submit-artifact, finish-node, heartbeat.
 */
export class MatrixClient {
  constructor(matrixUrl, rawToken) {
    this.matrixUrl = matrixUrl.replace(/\/$/, "");
    this.rawToken = rawToken;
    this.tokenHash = createHash("sha256").update(rawToken).digest("hex");
    this.tokenInfo = null; // cached introspect result
    this.verifiedRooms = new Set(); // rooms that passed request-plugin
  }

  /** Introspect token — returns { token_id, area_id, scope_rooms, scope_task_types, permission_level }. */
  async introspect() {
    if (this.tokenInfo) return this.tokenInfo;
    const resp = await this._fetch("GET", "/api/agent/token-info", null, {
      Authorization: `AgentToken ${this.rawToken}`,
    });
    this.tokenInfo = resp;
    return resp;
  }

  /** Verify agent credentials for a room (cached, called once per room). */
  async requestPlugin(roomDefId) {
    if (this.verifiedRooms.has(roomDefId)) return true;
    const info = await this.introspect();
    await this._fetch("POST", "/api/plugin/request-plugin", {
      agent_id: info.token_id,
      room_definition_id: roomDefId,
      credentials: this.tokenHash,
    });
    this.verifiedRooms.add(roomDefId);
    return true;
  }

  /** Enter a room and get the task contract. */
  async enterRoom(taskId, roomDefId) {
    await this.requestPlugin(roomDefId);
    const info = await this.introspect();
    const requestId = `enter-${taskId}-${Date.now()}`;
    return this._fetch("POST", "/api/plugin/enter-room", {
      agent_id: info.token_id,
      task_id: taskId,
      room_definition_id: roomDefId,
      enter_room_request_id: requestId,
    });
  }

  /** Submit an artifact for the current node. */
  async submitArtifact(instanceId, nodeId, artifact) {
    const requestId = `submit-${instanceId}-${Date.now()}`;
    return this._fetch("POST", "/api/plugin/submit-artifact", {
      instance_id: instanceId,
      node_id: nodeId,
      artifact_type: "json",
      content: artifact,
      submit_request_id: requestId,
    });
  }

  /** Finish the current node with execution summary. */
  async finishNode(instanceId, seatId, leaseGeneration, summary) {
    const info = await this.introspect();
    const requestId = `finish-${instanceId}-${Date.now()}`;
    return this._fetch("POST", "/api/plugin/finish-node", {
      instance_id: instanceId,
      seat_id: seatId,
      lease_generation: leaseGeneration,
      agent_id: info.token_id,
      credentials: this.tokenHash,
      finish_request_id: requestId,
      execution_summary: summary,
    });
  }

  /** Send heartbeat to keep seat alive. */
  async heartbeat(instanceId, seatId, leaseGeneration) {
    return this._fetch("POST", "/api/plugin/heartbeat", {
      instance_id: instanceId,
      seat_id: seatId,
      lease_generation: leaseGeneration,
    });
  }

  async _fetch(method, path, body, extraHeaders = {}) {
    const url = `${this.matrixUrl}${path}`;
    const headers = { "Content-Type": "application/json", ...extraHeaders };
    const opts = { method, headers };
    if (body) opts.body = JSON.stringify(body);

    const resp = await fetch(url, opts);
    const text = await resp.text();
    let data;
    try {
      data = JSON.parse(text);
    } catch {
      data = { detail: text };
    }
    if (!resp.ok) {
      throw new Error(`Matrix API ${method} ${path}: ${resp.status} ${data.detail || text}`);
    }
    return data;
  }
}
