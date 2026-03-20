// Quality Gate HTTP Server — LLM evaluation + rule-based fallback.
// Usage: node http-server.js [port]
// Default port: 9100
//
// LLM priority:
//   1. ANTHROPIC_API_KEY → Claude API
//   2. KIMI_API_KEY → Kimi (OpenAI-compatible)
//   3. No key → rule-based fallback

import http from "http";

const RUBRIC_VERSION = "0.2.0";
const PORT = parseInt(process.argv[2] || "9100", 10);

const ANTHROPIC_API_KEY = process.env.ANTHROPIC_API_KEY || "";
const KIMI_API_KEY = process.env.KIMI_API_KEY || "";
const ANTHROPIC_MODEL = process.env.QUALITY_GATE_MODEL || "claude-sonnet-4-20250514";
const KIMI_MODEL = process.env.KIMI_MODEL || "kimi-k2.5";

function getLLMConfig() {
  if (ANTHROPIC_API_KEY) return { provider: "anthropic", key: ANTHROPIC_API_KEY, model: ANTHROPIC_MODEL };
  if (KIMI_API_KEY) return { provider: "kimi", key: KIMI_API_KEY, model: KIMI_MODEL };
  return null;
}

// --- LLM evaluation ---

function buildPrompt(content, dimensions, upstreamSummary) {
  const dimList = dimensions.map(d => `- ${d.id} (weight ${d.weight}): 0-100 分`).join("\n");
  return `你是一个内容质量评审官。请对以下文章进行质量评定。

评定维度（每项 0-100 分）：
${dimList}

评定原则：
- 只看内容质量，不管作者用了什么工具或流程
- 50 分 = 勉强及格，70 分 = 合格，90 分 = 优秀
- 空洞、泛化、模板化的内容应低分
- 有独特观点、数据支撑、结构清晰的内容应高分
- 如果有上游摘要，检查文章是否与上游数据一致

${upstreamSummary ? `上游产物摘要：\n${upstreamSummary}\n` : ""}

文章内容：
${content.substring(0, 8000)}

请严格按以下 JSON 格式输出，不要输出其他内容：
{
  "scores": {${dimensions.map(d => `"${d.id}": <0-100整数>`).join(", ")}},
  "feedback": "<一句话总结主要问题或优点>"
}`;
}

async function callAnthropic(prompt, model, apiKey) {
  const resp = await fetch("https://api.anthropic.com/v1/messages", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "x-api-key": apiKey,
      "anthropic-version": "2023-06-01",
    },
    body: JSON.stringify({
      model,
      max_tokens: 300,
      messages: [{ role: "user", content: prompt }],
    }),
  });
  if (!resp.ok) throw new Error(`Anthropic API ${resp.status}`);
  const data = await resp.json();
  return data.content?.[0]?.text || "";
}

async function callKimi(prompt, model, apiKey) {
  const resp = await fetch("https://api.moonshot.cn/v1/chat/completions", {
    method: "POST",
    headers: {
      "Content-Type": "application/json",
      "Authorization": `Bearer ${apiKey}`,
    },
    body: JSON.stringify({
      model,
      messages: [
        { role: "system", content: "你是一个严格的内容质量评审官。只输出 JSON，不要输出其他内容。" },
        {
          role: "user",
          content: [{ type: "text", text: prompt }],
        },
      ],
      temperature: 1,
    }),
  });
  if (!resp.ok) {
    const errBody = await resp.text().catch(() => "");
    throw new Error(`Kimi API ${resp.status}: ${errBody.substring(0, 200)}`);
  }
  const data = await resp.json();
  return data.choices?.[0]?.message?.content || "";
}

async function evaluateWithLLM(content, dimensions, upstreamSummary) {
  const config = getLLMConfig();
  if (!config) return null;

  const prompt = buildPrompt(content, dimensions, upstreamSummary);

  try {
    let text;
    if (config.provider === "anthropic") {
      text = await callAnthropic(prompt, config.model, config.key);
    } else {
      text = await callKimi(prompt, config.model, config.key);
    }

    const jsonMatch = text.match(/\{[\s\S]*\}/);
    if (!jsonMatch) return null;

    const parsed = JSON.parse(jsonMatch[0]);
    return {
      scores: parsed.scores || {},
      feedback: parsed.feedback || "",
    };
  } catch (e) {
    console.error(`LLM call failed (${config.provider}): ${e.message}`);
    return null;
  }
}

// --- Rule-based fallback ---

function evaluateWithRules(content, dimensions, upstreamSummary) {
  const scores = {};
  for (const dim of dimensions) {
    scores[dim.id] = scoreDimensionRule(dim.id, content, upstreamSummary);
  }
  return { scores, feedback: "rule-based evaluation (LLM unavailable)" };
}

function scoreDimensionRule(dimId, content, upstream) {
  const lines = content.split("\n");
  const h2Count = lines.filter(l => l.trim().startsWith("## ") && !l.trim().startsWith("### ")).length;

  switch (dimId) {
    case "content_completeness": {
      let s = 50;
      if (h2Count >= 5) s += 20; else if (h2Count >= 3) s += 10; else s -= 20;
      if (content.length >= 3000) s += 20; else if (content.length >= 1500) s += 10; else if (content.length < 500) s -= 30;
      if (content.startsWith("---")) s += 5;
      return Math.max(0, Math.min(100, s));
    }
    case "keyword_relevance": {
      let s = 60;
      if (content.includes("# ")) s += 10;
      if (h2Count >= 3) s += 10;
      if (content.length < 1000) s -= 20;
      return Math.max(0, Math.min(100, s));
    }
    case "readability": {
      const nonEmpty = lines.filter(l => l.trim());
      const avg = nonEmpty.reduce((a, l) => a + l.length, 0) / (nonEmpty.length || 1);
      let s = 70;
      if (avg > 200) s -= 15; else if (avg < 80) s += 10;
      if (content.includes("- ") || content.includes("* ")) s += 5;
      if (content.includes("|")) s += 5;
      return Math.max(0, Math.min(100, s));
    }
    case "originality": {
      const templates = ["in this article", "本文将从以下", "let's dive in", "in conclusion"];
      let s = 75;
      const lower = content.toLowerCase();
      for (const t of templates) { if (lower.includes(t)) s -= 5; }
      if (content.includes("> ")) s += 5;
      if (content.includes("**")) s += 5;
      return Math.max(0, Math.min(100, s));
    }
    case "upstream_consistency": {
      if (!upstream) return 70;
      const words = upstream.split(/\s+/).filter(w => w.length > 3);
      const lower = content.toLowerCase();
      let m = 0;
      for (const w of words) { if (lower.includes(w.toLowerCase())) m++; }
      return Math.round(50 + (words.length > 0 ? m / words.length : 0) * 50);
    }
    default: return 50;
  }
}

// --- HTTP server ---

const server = http.createServer(async (req, res) => {
  if (req.method === "POST" && req.url === "/evaluate") {
    let body = "";
    req.on("data", chunk => body += chunk);
    req.on("end", async () => {
      try {
        const { content, dimensions, upstream_summary } = JSON.parse(body);

        let evalResult = await evaluateWithLLM(content, dimensions, upstream_summary || "");
        let source = "llm";
        if (!evalResult) {
          evalResult = evaluateWithRules(content, dimensions, upstream_summary || "");
          source = "rules";
        }

        const scores = evalResult.scores;
        let totalScore = 0, totalWeight = 0;
        const feedbackParts = [];

        for (const dim of dimensions) {
          const score = scores[dim.id] ?? 50;
          totalScore += score * dim.weight;
          totalWeight += dim.weight;
          if (score < 60) feedbackParts.push(`${dim.id}: ${score}/100`);
        }

        const finalScore = totalWeight > 0 ? Math.round(totalScore / totalWeight) : 0;
        const feedback = evalResult.feedback || (feedbackParts.length > 0 ? feedbackParts.join("; ") : "All dimensions meet threshold.");

        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({
          score: finalScore,
          dimension_scores: scores,
          feedback,
          source,
          rubric_version: RUBRIC_VERSION,
        }));
      } catch (e) {
        res.writeHead(400, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ error: e.message }));
      }
    });
  } else if (req.method === "GET" && req.url === "/health") {
    const config = getLLMConfig();
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({
      status: "ok",
      llm_available: !!config,
      provider: config?.provider || "none",
      model: config?.model || "none",
      rubric_version: RUBRIC_VERSION,
    }));
  } else {
    res.writeHead(404);
    res.end("Not Found");
  }
});

server.listen(PORT, () => {
  const config = getLLMConfig();
  console.log(`quality-gate on :${PORT} (rubric ${RUBRIC_VERSION}, llm=${config ? config.provider + "/" + config.model : "off"})`);
});
