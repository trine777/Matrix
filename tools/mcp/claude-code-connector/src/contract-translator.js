/**
 * Translates a Matrix TaskContract into a Simplified Contract View.
 * Hides internal concepts (skill/node/cell/seat/lease).
 * Exposes only business-level fields.
 */
export function translate(raw, taskType, roomKey, areaKey) {
  const contract = raw.contract || raw;

  // input: flatten task_input + upstream_artifacts
  const taskInput = parseTaskInput(contract.input?.task_input);
  const upstreamData = flattenUpstream(contract.input?.upstream_artifacts);

  // expected_output: from constraints + cell
  const requiredFields = contract.constraints?.output_required_fields || [];
  const schema = contract.cell?.output_schema || null;

  // tools: from mcps
  const tools = (contract.mcps || []).map((m) => ({
    name: m.mcp_key,
    description: m.mcp_type || "",
    endpoint: m.endpoint || "",
  }));

  return {
    task_type: taskType,
    input: {
      task_input: taskInput,
      upstream_data: upstreamData,
    },
    expected_output: {
      required_fields: requiredFields,
      schema,
    },
    context: {
      room_key: roomKey || contract.room_definition_id || "",
      area_key: areaKey || "",
    },
    tools_available: tools,
    constraints: {
      max_cost_usd: null,
      timeout_seconds: null,
    },
  };
}

function parseTaskInput(raw) {
  if (!raw) return {};
  if (typeof raw === "string") {
    try {
      return JSON.parse(raw);
    } catch {
      return { text: raw };
    }
  }
  return raw;
}

function flattenUpstream(artifacts) {
  if (!artifacts || typeof artifacts !== "object") return null;
  // Strip metadata (artifact_id, revision), keep only content
  const result = {};
  for (const [key, val] of Object.entries(artifacts)) {
    result[key] = val?.content ?? val;
  }
  return Object.keys(result).length > 0 ? result : null;
}
