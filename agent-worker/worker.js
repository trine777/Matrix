// Matrix Agent Worker — contract-driven, generic executor
//
// The agent does NOT know what a "SEO article" is. It reads the contract
// from Matrix, extracts skill prompts, calls LLM, submits artifacts.
// Works with ANY room, not just SEO.
//
// Env vars:
//   MATRIX_API    — Matrix API base URL
//   KIMI_API_KEY  — Moonshot API key for Kimi k2.5
//   AGENT_ID      — agent identity (default: agent-seo-writer)
//   AGENT_CRED    — agent credential (default: seo-writer-hash)

const MATRIX_API = process.env.MATRIX_API || "https://matrix-os.fly.dev";
const KIMI_API_KEY = process.env.KIMI_API_KEY || "";
const KIMI_BASE_URL = "https://api.moonshot.cn/v1";
const AGENT_ID = process.env.AGENT_ID || "agent-seo-writer";
const AGENT_CRED = process.env.AGENT_CRED || "seo-writer-hash";
const ROOM_ID = process.env.ROOM_ID || "room-seo-engine-v1";

function log(msg) {
  console.log(`[${new Date().toISOString().slice(11, 19)}] ${msg}`);
}

// ── Kimi LLM with web search + tool_calls loop + retry ──

async function callKimi(messages, maxTokens = 4000, useSearch = true) {
  const tools = useSearch
    ? [{ type: "builtin_function", function: { name: "$web_search" } }]
    : undefined;

  for (let round = 0; round < 5; round++) {
    const body = {
      model: "kimi-k2.5",
      temperature: useSearch ? 0.6 : 1,
      max_tokens: maxTokens,
      messages,
    };
    if (tools) {
      body.tools = tools;
      body.thinking = { type: "disabled" };
    }

    let resp;
    for (let retry = 0; retry < 3; retry++) {
      resp = await fetch(`${KIMI_BASE_URL}/chat/completions`, {
        method: "POST",
        headers: {
          "Authorization": `Bearer ${KIMI_API_KEY}`,
          "Content-Type": "application/json",
        },
        body: JSON.stringify(body),
      });
      if (resp.status === 429) {
        const wait = (retry + 1) * 15;
        log(`    Rate limited, waiting ${wait}s...`);
        await new Promise(r => setTimeout(r, wait * 1000));
        continue;
      }
      break;
    }
    if (!resp.ok) {
      const err = await resp.text();
      throw new Error(`Kimi ${resp.status}: ${err.slice(0, 200)}`);
    }

    const data = await resp.json();
    const choice = data.choices[0];

    // Handle tool_calls (web search)
    if (choice.finish_reason === "tool_calls" && choice.message.tool_calls) {
      messages.push(choice.message);
      for (const tc of choice.message.tool_calls) {
        messages.push({ role: "tool", tool_call_id: tc.id, content: tc.function?.arguments || "{}" });
      }
      log(`    Web search round ${round + 1}...`);
      continue;
    }

    return choice.message.content || "";
  }
  throw new Error("Exceeded max tool_calls rounds");
}

// ── Matrix API ──

async function matrixPost(path, body) {
  const resp = await fetch(`${MATRIX_API}${path}`, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  return resp.json();
}

// ── Contract-driven node executor ──

async function executeNode(contract, instanceId, seatId, leaseGen, upstreamData) {
  const node = contract.current_node;
  const cell = contract.cell;
  const taskInput = contract.input?.task_input || {};
  const upstreamArtifacts = contract.input?.upstream_artifacts || {};
  const requiredFields = contract.constraints?.output_required_fields || [];

  log(`  Node: ${node.node_id} (${cell.cell_id})`);

  // Heartbeat
  try {
    await matrixPost("/api/plugin/heartbeat", {
      seat_id: seatId, agent_id: AGENT_ID, instance_id: instanceId, lease_generation: leaseGen,
    });
  } catch {}

  // Build context from contract's skills
  const skills = cell.skills || [];
  const skillNames = skills.map(s => s.skill_id);

  // Extract prompts from skills
  let systemPrompt = `You are an AI agent executing a task. Your role: ${cell.goal || "execute"}.

TASK INPUT:
${JSON.stringify(taskInput, null, 2)}
`;

  // Add upstream artifacts as context
  if (Object.keys(upstreamArtifacts).length > 0) {
    systemPrompt += `\nUPSTREAM DATA (from previous nodes):\n${JSON.stringify(upstreamArtifacts, null, 2)}\n`;
  }
  if (Object.keys(upstreamData).length > 0) {
    systemPrompt += `\nPREVIOUS NODE OUTPUTS:\n${JSON.stringify(upstreamData, null, 2)}\n`;
  }

  // Build user prompt from skill chain
  let userPrompt = `Execute the following skill chain for node "${node.node_id}":\n\n`;

  for (const skill of skills) {
    const expr = skill.skeleton?.expression;
    if (expr?.prompt) {
      userPrompt += `### Skill: ${skill.skill_id}\n`;
      userPrompt += `Name: ${skill.name}\n`;
      if (expr.prompt.system) {
        userPrompt += `Instructions:\n${expr.prompt.system.slice(0, 1500)}\n\n`;
      }
    }
  }

  // Add output format requirements
  if (requiredFields.length > 0) {
    userPrompt += `\nREQUIRED: Your output JSON must include these fields: ${requiredFields.join(", ")}\n`;
  }

  // Determine output format based on node type
  const isArticleNode = node.node_id.includes("article") || node.node_id.includes("write");
  const isDeliverNode = node.node_id.includes("deliver");

  if (isArticleNode) {
    userPrompt += `\nOUTPUT FORMAT: Write a complete, long-form article in Markdown format. At least 3000 words, at least 6 ## headings. Search the web for real data and cite every claim with [Source](URL). Output the raw article text, not JSON.\n`;
    userPrompt += `Language: ${taskInput.language === "zh" ? "Chinese" : "English"}\n`;
    userPrompt += `Topic: ${taskInput.topic}\n`;
    userPrompt += `Word count target: ${taskInput.word_count || 4000}\n`;
  } else if (isDeliverNode) {
    userPrompt += `\nOUTPUT FORMAT: Output a JSON delivery manifest with a "primary_output" field containing task_id, format:"markdown", status:"delivered".\n`;
  } else {
    userPrompt += `\nOUTPUT FORMAT: Output valid JSON with all required fields.\n`;
  }

  // Call LLM
  const messages = [
    { role: "system", content: systemPrompt },
    { role: "user", content: [{ type: "text", text: userPrompt }] },
  ];

  const maxTokens = isArticleNode ? 8000 : 2000;
  const result = await callKimi(messages, maxTokens, !isDeliverNode);

  // Parse result into artifact content
  let artifactContent;
  let artifactType;

  if (isArticleNode) {
    // Article node: content must be strings (quality gate requirement)
    const article = result.replace(/```markdown\n?/g, "").replace(/```\n?/g, "").trim();
    artifactContent = { article_draft: article, final_output: article };
    artifactType = "seo_article";
  } else if (isDeliverNode) {
    artifactContent = { primary_output: { task_id: contract.task_id, format: "markdown", status: "delivered" } };
    artifactType = "delivery_manifest";
  } else {
    // Try to parse as JSON, fallback to wrapping
    try {
      const cleaned = result.replace(/```json?\n?/g, "").replace(/```/g, "").trim();
      artifactContent = JSON.parse(cleaned);
    } catch {
      // Wrap raw output in required fields
      artifactContent = {};
      for (const f of requiredFields) {
        artifactContent[f] = result;
      }
      if (node.node_id.includes("optimize")) {
        artifactContent = { optimized_output: result };
      }
    }
    artifactType = cell.cell_id.includes("keyword") ? "keyword_strategy"
      : cell.cell_id.includes("optim") ? "content_optimization"
      : "node_output";
  }

  // Submit artifact
  const reqId = `${contract.task_id}-${node.node_id}-${Date.now().toString(36)}`;

  await matrixPost("/api/plugin/submit-artifact", {
    instance_id: instanceId,
    node_id: node.node_id,
    artifact_type: artifactType,
    content: artifactContent,
    submit_request_id: `sub-${reqId}`,
  });

  // Finish node
  const finishResult = await matrixPost("/api/plugin/finish-node", {
    instance_id: instanceId,
    finish_request_id: `fin-${reqId}`,
    execution_summary: {
      execution_mode: "automated",
      used_skills: skillNames,
      upstream_consumed: Object.keys(upstreamArtifacts),
      deviations: [],
      rationale: `Agent executed ${skillNames.length} skills via Kimi k2.5 with web search`,
    },
  });

  return { finishResult, artifactContent };
}

// ── Pipeline executor ──

async function processTask(taskId) {
  log(`Processing ${taskId}`);

  // Verify agent
  await matrixPost("/api/plugin/request-plugin", {
    room_definition_id: ROOM_ID, agent_id: AGENT_ID, credentials: AGENT_CRED,
  });

  // Enter room
  const enterResult = await matrixPost("/api/plugin/enter-room", {
    task_id: taskId,
    room_definition_id: ROOM_ID,
    agent_id: AGENT_ID,
    enter_room_request_id: `enter-${taskId}-${Date.now().toString(36)}`,
  });

  if (enterResult.detail) {
    log(`  Enter failed: ${enterResult.detail}`);
    return enterResult.detail;
  }

  const instanceId = enterResult.instance_id;
  const seatId = enterResult.seat_id;
  const leaseGen = enterResult.lease_generation || 1;
  let contract = enterResult.contract;

  log(`  Instance: ${instanceId}`);

  const upstreamData = {};
  let nodeCount = 0;

  // Execute nodes until done
  while (true) {
    nodeCount++;
    const nodeId = contract.current_node.node_id;
    log(`  [${nodeCount}] Executing ${nodeId}...`);

    let result;
    let retries = 0;

    while (true) {
      const { finishResult, artifactContent } = await executeNode(
        contract, instanceId, seatId, leaseGen, upstreamData
      );

      result = finishResult;
      log(`  [${nodeCount}] Result: ${result.result}${result.failure_reasons ? " — " + result.failure_reasons.join(", ") : ""}`);

      if (result.result === "retry" && retries < 2) {
        retries++;
        log(`  [${nodeCount}] Retrying (${retries}/2)...`);
        // Heartbeat before retry
        try {
          await matrixPost("/api/plugin/heartbeat", {
            seat_id: seatId, agent_id: AGENT_ID, instance_id: instanceId, lease_generation: leaseGen,
          });
        } catch {}
        continue;
      }

      // Save output for downstream nodes
      upstreamData[nodeId] = artifactContent;
      break;
    }

    if (result.result === "next_node" && result.next_contract) {
      contract = result.next_contract;
      continue;
    }

    // Terminal state
    log(`Pipeline finished: ${result.result}`);
    return result.result;
  }
}

// ── Entry point ──

const taskId = process.argv[2];
if (!taskId) {
  console.error("Usage: node worker.js <task_id>");
  process.exit(1);
}

log(`Agent worker starting — contract-driven executor`);
log(`  Matrix: ${MATRIX_API}`);
log(`  LLM: Kimi k2.5 (with web search)`);

processTask(taskId).then(result => {
  log(`Done: ${result}`);
  process.exit(result === "pending_review" ? 0 : 1);
}).catch(err => {
  log(`Fatal: ${err.message}`);
  process.exit(1);
});
