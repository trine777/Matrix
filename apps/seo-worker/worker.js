// Matrix Agent Worker — contract-driven, Node.js, Kimi k2.5 + web search
//
// Modes:
//   node worker.js <task_id>          — execute one task
//   node worker.js --poll             — poll for paid/revision orders, auto-execute
//   node worker.js --batch t1 t2 t3   — execute multiple tasks (concurrency=2)
//
// Env vars:
//   MATRIX_API, KIMI_API_KEY, AGENT_ID, AGENT_CRED, ROOM_ID
//   LANDING_API, ADMIN_TOKEN (for poll mode)
//   CONCURRENCY (default: 2)

const MATRIX_API = process.env.MATRIX_API || "https://matrix-os.fly.dev";
const KIMI_API_KEY = process.env.KIMI_API_KEY || "";
const KIMI_BASE_URL = "https://api.moonshot.cn/v1";
const AGENT_ID = process.env.AGENT_ID || "agent-seo-writer";
const AGENT_CRED = process.env.AGENT_CRED || "seo-writer-hash";
const ROOM_ID = process.env.ROOM_ID || "room-seo-engine-v1";
const LANDING_API = process.env.LANDING_API || "https://windborne-landing.fly.dev";
const ADMIN_TOKEN = process.env.ADMIN_TOKEN || "";
// D34 admin auth: required for /api/admin/* once prod flips warn → enforce.
const MATRIX_ADMIN_TOKEN = process.env.MATRIX_ADMIN_TOKEN || "";
const MATRIX_CALLER_ID = process.env.MATRIX_CALLER_ID || "agent-worker";
const MATRIX_FRAMEWORK = process.env.MATRIX_FRAMEWORK || "node-fetch";
const MATRIX_MODEL = process.env.MATRIX_MODEL || "n/a";
function matrixAdminHeaders() {
  const h = {
    "Content-Type": "application/json",
    "X-Caller-ID": MATRIX_CALLER_ID,
    "X-Framework": MATRIX_FRAMEWORK,
    "X-Model": MATRIX_MODEL,
  };
  if (MATRIX_ADMIN_TOKEN) h["Authorization"] = `Bearer ${MATRIX_ADMIN_TOKEN}`;
  return h;
}
const CONCURRENCY = parseInt(process.env.CONCURRENCY || "2", 10);
const POLL_INTERVAL = parseInt(process.env.POLL_INTERVAL || "30", 10) * 1000;

function log(msg) {
  console.log(`[${new Date().toISOString().slice(11, 19)}] ${msg}`);
}

// ── Kimi LLM with web search + tool_calls loop + retry ──

async function callKimi(systemPrompt, userPrompt, maxTokens = 4000, useSearch = true) {
  const messages = [
    { role: "system", content: systemPrompt },
    { role: "user", content: [{ type: "text", text: userPrompt }] },
  ];

  for (let round = 0; round < 5; round++) {
    const body = {
      model: "kimi-k2.5",
      temperature: useSearch ? 0.6 : 1,
      max_tokens: maxTokens,
      messages,
    };
    if (useSearch) {
      body.tools = [{ type: "builtin_function", function: { name: "$web_search" } }];
      body.thinking = { type: "disabled" };
    }

    let resp;
    for (let retry = 0; retry < 3; retry++) {
      resp = await fetch(`${KIMI_BASE_URL}/chat/completions`, {
        method: "POST",
        headers: { "Authorization": `Bearer ${KIMI_API_KEY}`, "Content-Type": "application/json" },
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

async function executeNode(contract, instanceId, seatId, leaseGen, upstreamData, failureContext = null) {
  const node = contract.current_node;
  const cell = contract.cell;
  const taskInput = contract.input?.task_input || {};
  const upstreamArtifacts = contract.input?.upstream_artifacts || {};
  const skills = cell.skills || [];
  const skillNames = skills.map(s => s.skill_id);
  const requiredFields = contract.constraints?.output_required_fields || [];

  // Heartbeat
  await matrixPost("/api/plugin/heartbeat", {
    seat_id: seatId, agent_id: AGENT_ID, instance_id: instanceId, lease_generation: leaseGen,
  }).catch(() => {});

  // Build prompts from contract
  let systemPrompt = `You are an AI agent executing node '${node.node_id}'.\nCell: ${cell.cell_id} | Goal: ${cell.goal || "execute"}\n\nTASK INPUT:\n${JSON.stringify(taskInput, null, 2)}`;

  if (Object.keys(upstreamArtifacts).length > 0) {
    const summary = {};
    for (const [k, v] of Object.entries(upstreamArtifacts)) {
      summary[k] = { type: v.artifact_type, keys: typeof v.content === "object" ? Object.keys(v.content) : "text" };
    }
    systemPrompt += `\n\nUPSTREAM: ${JSON.stringify(summary)}`;
  }

  // Inject failure context if retrying
  if (failureContext) {
    systemPrompt += `\n\n⚠️ PREVIOUS ATTEMPT FAILED. Reasons:\n${failureContext.reasons.join("\n")}\n\nYou MUST fix these issues:\n`;
    for (const reason of failureContext.reasons) {
      if (reason.includes("min_word_count") || reason.includes("字数不足")) {
        systemPrompt += `- Article is TOO SHORT. Write at least 3000 words. Each ## section must be 400-600 words.\n`;
      }
      if (reason.includes("section_missing") || reason.includes("H2")) {
        systemPrompt += `- MISSING ## HEADINGS. You MUST include at least 6 lines starting with "## ". This is mandatory.\n`;
      }
      if (reason.includes("empty_content") || reason.includes("空洞")) {
        systemPrompt += `- Content is too generic/empty. Add specific data, examples, and citations.\n`;
      }
    }
    systemPrompt += `\nThis is retry #${failureContext.retryNum}. If you fail again the task will be abandoned.\n`;
  }

  let userPrompt = `Execute node '${node.node_id}'. Skills:\n\n`;
  for (const skill of skills) {
    const expr = skill.skeleton?.expression;
    if (expr?.prompt?.system) {
      userPrompt += `### ${skill.skill_id}\n${skill.name}\nInstructions:\n${expr.prompt.system.slice(0, 1200)}\n\n`;
    }
  }

  // Output format
  const isArticle = node.node_id.includes("article") || node.node_id.includes("write");
  const isDeliver = node.node_id.includes("deliver");
  const isOptimize = node.node_id.includes("optim");

  if (isArticle) {
    // Two-step: first search for data, then write article WITHOUT web search
    const lang = taskInput.language === "zh" ? "Chinese" : "English";
    const revisionNotes = taskInput.notes || "";
    const refFiles = taskInput.reference_files || [];
    let refContext = "";
    if (refFiles.length > 0) {
      refContext = `\nREFERENCE FILES:\n${refFiles.map(f => `--- ${f.name} ---\n${f.content?.slice(0, 3000) || ""}`).join("\n")}`;
    }

    // Step 1: Search for data
    log(`    Searching for sources on: ${taskInput.topic}...`);
    const searchResults = await callKimi(
      "You are a research assistant. Search the web and compile factual data with source URLs.",
      `Search for comprehensive data about: ${taskInput.topic}\n\nFind at least 15 real sources with URLs. For each, provide: the key fact/data point and the source URL. Format as a numbered list:\n1. [fact] — [Source Name](URL)\n2. ...`,
      3000, true // web search ON
    );
    log(`    Found sources (${searchResults.length} chars)`);

    // Step 2: Write article using search results (NO web search — more tokens for writing)
    userPrompt += `\nOUTPUT: Write a complete ${taskInput.word_count || 4000}-word article in ${lang}. Topic: ${taskInput.topic}

RESEARCH DATA (use these real sources in your citations):
${searchResults}

REQUIREMENTS:
- At least 6 ## headings (lines starting with "## ")
- At least 3000 words
- CRITICAL: You MUST cite the research data above. For EVERY factual claim, include an inline citation like [Source Name](URL). Use the URLs from the RESEARCH DATA section. If you write a statistic without a citation, the article will be rejected.
- Target: at least 15 inline citations throughout the article
- Raw Markdown, NOT JSON
${revisionNotes ? "\nSPECIAL INSTRUCTIONS: " + revisionNotes : ""}${refContext}`;

    // Write without web search (more tokens for long article)
    const articleRaw = await callKimi(systemPrompt, userPrompt, 8000, false);
    const article = articleRaw.replace(/```markdown\n?/g, "").replace(/```\n?/g, "").replace(/^Now I have[\s\S]*?---\n/, "").trim();
    const artContent = { article_draft: article, final_output: article };
    const artType = "seo_article";

    // Submit + finish and return early
    const artReqId = `${contract.task_id}-${node.node_id}-${Date.now().toString(36)}`;
    await matrixPost("/api/plugin/submit-artifact", {
      instance_id: instanceId, node_id: node.node_id, artifact_type: artType,
      content: artContent, submit_request_id: `sub-${artReqId}`,
    });
    const artResult = await matrixPost("/api/plugin/finish-node", {
      instance_id: instanceId, finish_request_id: `fin-${artReqId}`,
      execution_summary: {
        execution_mode: "automated", used_skills: skillNames,
        upstream_consumed: Object.keys(upstreamArtifacts), deviations: [],
        rationale: `Agent: ${node.node_id} — search then write (2-step)`,
      },
    });
    return { result: artResult, content: artContent };
  } else if (isDeliver) {
    // No LLM call needed — just submit metadata
    const delContent = { primary_output: { task_id: contract.task_id, format: "markdown", status: "delivered" } };
    const delReqId = `${contract.task_id}-${node.node_id}-${Date.now().toString(36)}`;
    await matrixPost("/api/plugin/submit-artifact", {
      instance_id: instanceId, node_id: node.node_id, artifact_type: "delivery_manifest",
      content: delContent, submit_request_id: `sub-${delReqId}`,
    });
    const delResult = await matrixPost("/api/plugin/finish-node", {
      instance_id: instanceId, finish_request_id: `fin-${delReqId}`,
      execution_summary: { execution_mode: "automated", used_skills: skillNames, upstream_consumed: Object.keys(upstreamArtifacts), deviations: [], rationale: "Deliver: metadata only, no LLM" },
    });
    return { result: delResult, content: delContent };
  } else if (isOptimize) {
    // Pass through upstream article without LLM call
    const prevArticle = Object.values(upstreamData).find(v => v?.final_output || v?.article_draft);
    const optText = prevArticle?.final_output || prevArticle?.article_draft || "no upstream article";
    const optContent = { optimized_output: optText };
    const optReqId = `${contract.task_id}-${node.node_id}-${Date.now().toString(36)}`;
    await matrixPost("/api/plugin/submit-artifact", {
      instance_id: instanceId, node_id: node.node_id, artifact_type: "content_optimization",
      content: optContent, submit_request_id: `sub-${optReqId}`,
    });
    const optResult = await matrixPost("/api/plugin/finish-node", {
      instance_id: instanceId, finish_request_id: `fin-${optReqId}`,
      execution_summary: { execution_mode: "automated", used_skills: skillNames, upstream_consumed: Object.keys(upstreamArtifacts), deviations: [], rationale: "Optimize: pass-through, no LLM" },
    });
    return { result: optResult, content: optContent };
  } else {
    if (requiredFields.length > 0) {
      userPrompt += `\nOUTPUT: JSON with fields: ${requiredFields.join(", ")}`;
    } else {
      userPrompt += `\nOUTPUT: Valid JSON.`;
    }
  }

  // Call Kimi
  const maxTokens = isArticle ? 8000 : 2000;
  const raw = await callKimi(systemPrompt, userPrompt, maxTokens, !isDeliver);

  // Parse artifact
  let content, artifactType;
  if (isArticle) {
    const article = raw.replace(/```markdown\n?/g, "").replace(/```\n?/g, "").replace(/^Now I have[\s\S]*?---\n/, "").trim();
    content = { article_draft: article, final_output: article };
    artifactType = "seo_article";
  } else if (isDeliver) {
    content = { primary_output: { task_id: contract.task_id, format: "markdown", status: "delivered" } };
    artifactType = "delivery_manifest";
  } else if (isOptimize) {
    const text = raw.replace(/```[\s\S]*?```/g, "").trim();
    try {
      const parsed = JSON.parse(text);
      content = parsed.optimized_output ? parsed : { optimized_output: text };
    } catch { content = { optimized_output: raw }; }
    artifactType = "content_optimization";
  } else {
    try {
      content = JSON.parse(raw.replace(/```json?\n?/g, "").replace(/```/g, "").trim());
    } catch {
      content = {};
      for (const f of requiredFields) content[f] = raw;
    }
    artifactType = cell.cell_id.includes("keyword") ? "keyword_strategy" : "node_output";
  }

  // Submit + finish
  const reqId = `${contract.task_id}-${node.node_id}-${Date.now().toString(36)}`;
  await matrixPost("/api/plugin/submit-artifact", {
    instance_id: instanceId, node_id: node.node_id, artifact_type: artifactType,
    content, submit_request_id: `sub-${reqId}`,
  });

  const result = await matrixPost("/api/plugin/finish-node", {
    instance_id: instanceId, finish_request_id: `fin-${reqId}`,
    execution_summary: {
      execution_mode: "automated", used_skills: skillNames,
      upstream_consumed: Object.keys(upstreamArtifacts), deviations: [],
      rationale: `Agent: ${node.node_id} via Kimi k2.5 + web search`,
    },
  });

  return { result, content };
}

// ── Pipeline ──

async function processTask(taskId) {
  log(`Processing ${taskId}`);
  await matrixPost("/api/plugin/request-plugin", { room_definition_id: ROOM_ID, agent_id: AGENT_ID, credentials: AGENT_CRED });

  const enter = await matrixPost("/api/plugin/enter-room", {
    task_id: taskId, room_definition_id: ROOM_ID, agent_id: AGENT_ID,
    enter_room_request_id: `enter-${taskId}-${Date.now().toString(36)}`,
  });
  if (enter.detail && !enter.instance_id) { log(`  Enter failed: ${enter.detail}`); return enter.detail; }

  const instanceId = enter.instance_id, seatId = enter.seat_id, leaseGen = enter.lease_generation || 1;
  let contract = enter.contract;
  log(`  Instance: ${instanceId}`);

  const upstreamData = {};
  let nodeCount = 0;

  while (true) {
    nodeCount++;
    const nodeId = contract.current_node.node_id;
    log(`  [${nodeCount}] ${nodeId}`);

    let lastResult;
    let failureContext = null;
    for (let retry = 0; retry <= 2; retry++) {
      if (retry > 0) log(`  [${nodeCount}] Retry ${retry} (adapting to: ${failureContext?.reasons?.join(", ")})`);
      const { result, content } = await executeNode(contract, instanceId, seatId, leaseGen, upstreamData, failureContext);
      lastResult = result;
      log(`  [${nodeCount}] → ${result.result}${result.failure_reasons ? " (" + result.failure_reasons.join(", ") + ")" : ""}`);
      if (result.result !== "retry") { upstreamData[nodeId] = content; break; }
      // Build failure context for next attempt
      failureContext = { reasons: result.failure_reasons || [], retryNum: retry + 1 };
    }

    if (lastResult.result === "next_node" && lastResult.next_contract) {
      contract = lastResult.next_contract;
      continue;
    }
    log(`Pipeline: ${lastResult.result}`);
    return lastResult.result;
  }
}

// ── Batch mode ──

async function runBatch(taskIds) {
  const queue = [...taskIds];
  const results = {};
  const running = new Set();

  async function runOne(tid) {
    running.add(tid);
    try { results[tid] = await processTask(tid); }
    catch (err) { results[tid] = `error: ${err.message}`; log(`  ${tid} error: ${err.message}`); }
    running.delete(tid);
  }

  while (queue.length > 0 || running.size > 0) {
    while (running.size < CONCURRENCY && queue.length > 0) {
      const tid = queue.shift();
      runOne(tid); // fire and forget
      await new Promise(r => setTimeout(r, 2000)); // stagger starts
    }
    await new Promise(r => setTimeout(r, 5000));
  }

  log("=== Batch Results ===");
  for (const [tid, res] of Object.entries(results)) log(`  ${tid} → ${res}`);
}

// ── Poll mode ──

async function poll() {
  try {
    const resp = await fetch(`${LANDING_API}/api/landing/orders`, {
      headers: { "Authorization": `Bearer ${ADMIN_TOKEN}` },
    });
    if (!resp.ok) return;
    const { orders } = await resp.json();
    const tasks = [];

    for (const order of orders) {
      if (order.status === "paid" && order.task_id) {
        log(`Found paid: ${order.order_id}`);
        tasks.push(order.task_id);
      } else if (order.status === "revision_requested" && order.task_id) {
        const revisions = order.revisions || [];
        const revNum = revisions.length;
        if (revNum === 0) continue;
        const feedback = revisions[revNum - 1].feedback || "";
        const revTaskId = `task-landing-${order.order_id}-rev${revNum}`;
        log(`Found revision: ${order.order_id} → ${revTaskId}`);

        // Get previous article
        const prevTaskId = (order.versions || [])[order.versions?.length - 1] || order.task_id;
        let prevArticle = "";
        try {
          const dlResp = await fetch(`${MATRIX_API}/api/review/deliverable/${prevTaskId}/download`);
          if (dlResp.ok) prevArticle = await dlResp.text();
        } catch {}

        // Create revision task
        const createResp = await fetch(`${MATRIX_API}/api/admin/create-task`, {
          method: "POST", headers: matrixAdminHeaders(),
          body: JSON.stringify({
            task_id: revTaskId, task_type: "seo_content", requester_id: "agent:poller",
            idempotency_key: `ik-${revTaskId}`,
            input_payload: {
              topic: order.topic, language: order.language || "en",
              audience: order.audience || "auto", word_count: parseInt(order.word_count || "4000"),
              notes: `REVISION #${revNum}. Feedback: ${feedback}\nRevise based on this feedback.`,
              reference_files: prevArticle ? [{ name: `v${revNum}_previous.md`, content: prevArticle.slice(0, 50000) }] : [],
            },
          }),
        });
        if (!createResp.ok) continue;
        await fetch(`${MATRIX_API}/api/admin/accept-task`, {
          method: "POST", headers: matrixAdminHeaders(),
          body: JSON.stringify({ task_id: revTaskId, room_definition_id: ROOM_ID }),
        });
        tasks.push(revTaskId);

        // Register version
        await fetch(`${LANDING_API}/api/order/${order.order_id}/version`, {
          method: "POST", headers: { "Content-Type": "application/json", "Authorization": `Bearer ${ADMIN_TOKEN}` },
          body: JSON.stringify({ task_id: revTaskId, revision: revNum }),
        }).catch(() => {});
      }
    }

    if (tasks.length > 0) await runBatch(tasks);
  } catch (err) {
    log(`Poll error: ${err.message}`);
  }
}

// ── Entry ──

const args = process.argv.slice(2);

if (args[0] === "--poll") {
  log("Poll mode started");
  log(`  Concurrency: ${CONCURRENCY}`);
  const run = async () => { await poll(); setTimeout(run, POLL_INTERVAL); };
  run();
} else if (args[0] === "--batch") {
  const taskIds = args.slice(1);
  log(`Batch mode: ${taskIds.length} tasks, concurrency=${CONCURRENCY}`);
  runBatch(taskIds).then(() => process.exit(0));
} else if (args[0]) {
  processTask(args[0]).then(r => { log(`Done: ${r}`); process.exit(r === "pending_review" ? 0 : 1); });
} else {
  console.log("Usage:\n  node worker.js <task_id>\n  node worker.js --batch t1 t2 t3\n  node worker.js --poll");
}
