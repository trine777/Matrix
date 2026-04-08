/**
 * Translates a Matrix TaskContract into a human-readable task description
 * suitable for OpenClaw agent consumption.
 *
 * Converts the contract into natural language with full operational context —
 * because OpenClaw's Brain processes messages, not structured API calls.
 */
export function translateToMessage(raw, taskType) {
  const contract = raw.contract || raw;
  const node = contract.current_node || {};
  const cell = contract.cell || {};
  const input = contract.input || {};
  const constraints = contract.constraints || {};
  const mcps = contract.mcps || [];

  // Parse task_input
  let taskInput = input.task_input;
  if (typeof taskInput === "string") {
    try { taskInput = JSON.parse(taskInput); } catch { taskInput = { text: taskInput }; }
  }
  taskInput = taskInput || {};

  // Parse upstream
  const upstream = input.upstream_artifacts || {};
  const upstreamKeys = Object.keys(upstream);

  // Build message
  const parts = [];

  // --- Header ---
  parts.push(`## Matrix Task: ${taskType}`);
  parts.push(`**Goal**: ${cell.goal || "Execute task"}`);
  if (node.node_id) parts.push(`**Node**: ${node.node_id}${node.is_final ? " (final)" : ""}`);
  parts.push("");
  parts.push("> **IMPORTANT**: You MUST reply with a JSON code block directly in this conversation. Do NOT save files to disk. Do NOT manage workflow progression — downstream nodes are handled automatically. Your JSON response IS the deliverable.");
  parts.push("");

  // --- Input Data ---
  parts.push("### Input");
  if (taskInput.intent) parts.push(`**Intent**: ${taskInput.intent}`);
  if (taskInput.file_path) parts.push(`**File**: ${taskInput.file_path}`);
  for (const [key, val] of Object.entries(taskInput)) {
    if (key !== "intent" && key !== "file_path") {
      parts.push(`**${key}**: ${typeof val === "object" ? JSON.stringify(val) : val}`);
    }
  }

  // --- Upstream Data ---
  if (upstreamKeys.length > 0) {
    parts.push("");
    parts.push("### Upstream Data (from previous steps)");
    for (const key of upstreamKeys) {
      const content = upstream[key]?.content || upstream[key];
      parts.push(`**${key}**: ${typeof content === "object" ? JSON.stringify(content).slice(0, 500) : content}`);
    }
  }

  // --- Execution Plan (full skill context) ---
  const skills = cell.skills || [];
  if (skills.length > 0) {
    parts.push("");
    parts.push("### Execution Plan");
    if (cell.plan) parts.push(`**Strategy**: ${cell.plan}`);
    parts.push("");
    skills.forEach((s, i) => {
      const name = s.name || s.skill_id || `Step ${i + 1}`;
      parts.push(`#### Step ${i + 1}: ${name}`);
      // Skill description
      if (s.description) parts.push(s.description);
      // Skill prompt/expression — the actual instruction
      const prompt = s.expression?.prompt || s.expression?.system || s.prompt || s.expression;
      if (prompt && typeof prompt === "string") {
        parts.push("");
        parts.push("**Instructions**:");
        parts.push(prompt.slice(0, 1000));
      }
      // Input/output hints
      if (s.input_schema) {
        parts.push(`**Expected input**: ${typeof s.input_schema === "object" ? JSON.stringify(s.input_schema) : s.input_schema}`);
      }
      if (s.output_schema) {
        parts.push(`**Expected output**: ${typeof s.output_schema === "object" ? JSON.stringify(s.output_schema) : s.output_schema}`);
      }
      parts.push("");
    });
  }

  // --- Available Tools (MCPs) ---
  if (mcps.length > 0) {
    parts.push("### Available Tools");
    for (const mcp of mcps) {
      const label = mcp.mcp_key || mcp.name || "tool";
      parts.push(`- **${label}** (${mcp.mcp_type || "unknown"}): ${mcp.endpoint || ""}`);
      if (mcp.config?.tool_filter) {
        parts.push(`  Tools: ${JSON.stringify(mcp.config.tool_filter)}`);
      }
    }
    parts.push("");
  }

  // --- Required Output ---
  const requiredFields = constraints.output_required_fields || [];
  if (requiredFields.length > 0) {
    parts.push("### Required Output");
    parts.push(`You MUST include these fields in your JSON response: **${requiredFields.join(", ")}**`);
    parts.push("");
    parts.push("```json");
    const example = {};
    for (const f of requiredFields) example[f] = `<your ${f} here>`;
    parts.push(JSON.stringify(example, null, 2));
    parts.push("```");
  }

  // --- Flow steering ---
  parts.push("");
  parts.push("### Downstream Actions");
  parts.push("Based on your analysis, include a `recommended_flows` field in your JSON to control what happens next.");
  parts.push("Available downstream actions:");
  parts.push("- `data_cleansing` — clean and validate the data");
  parts.push("- `smart_query` — generate SQL queries for deeper analysis");
  parts.push("- `generate_report` — produce a formatted report");
  parts.push("- `trace_lineage` — track data provenance");
  parts.push("- `register_asset` — register as formal data asset");
  parts.push("");
  parts.push("Example: `\"recommended_flows\": [\"smart_query\", \"generate_report\"]`");
  parts.push("If omitted, ALL downstream actions will be triggered automatically. Choose only what the user's intent requires.");

  // --- Clarification protocol ---
  parts.push("");
  parts.push("### If You Cannot Proceed");
  parts.push("If you lack required input (missing file, missing data source, ambiguous intent), respond with:");
  parts.push("```json");
  parts.push('{ "status": "needs_input", "missing": ["description of what you need"], "reason": "why you cannot proceed" }');
  parts.push("```");
  parts.push("The task will be paused until the missing input is provided. Do NOT make up data.");

  // --- Retry context ---
  if (cell.retry_policy) {
    parts.push("");
    parts.push(`**Retry policy**: max ${cell.retry_policy.max_retries || 3} retries`);
  }
  if (contract.previous_quality_gate?.feedback) {
    parts.push("");
    parts.push("### Previous Attempt Feedback");
    parts.push(`> ${contract.previous_quality_gate.feedback}`);
    parts.push("Please address this feedback in your response.");
  }

  return parts.join("\n");
}

/**
 * Parse the agent's response into a structured artifact.
 * Tries JSON first, falls back to wrapping text.
 */
export function parseAgentResponse(text, requiredFields) {
  // Try to extract JSON from the response
  const jsonMatch = text.match(/```(?:json)?\s*([\s\S]*?)```/) || text.match(/(\{[\s\S]*\})/);
  if (jsonMatch) {
    try {
      const parsed = JSON.parse(jsonMatch[1]);
      return { artifact: parsed, raw: text };
    } catch { /* fall through */ }
  }

  // Fallback: wrap as text artifact
  const artifact = { text: text };
  for (const field of requiredFields || []) {
    if (!(field in artifact)) artifact[field] = text;
  }
  return { artifact, raw: text };
}
