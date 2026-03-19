// HTTP wrapper for quality-gate scorer.
// Runs alongside the MCP server for Go runtime integration.
// Usage: node http-server.js [port]
// Default port: 9100

import http from "http";

// Rubric version — increment when scoring logic changes.
const RUBRIC_VERSION = "0.1.0";

const PORT = parseInt(process.argv[2] || "9100", 10);

function evaluateDimension(dimId, content, upstreamSummary) {
  switch (dimId) {
    case "content_completeness": return scoreCompleteness(content);
    case "keyword_relevance": return scoreKeywordRelevance(content);
    case "readability": return scoreReadability(content);
    case "originality": return scoreOriginality(content);
    case "upstream_consistency": return scoreUpstreamConsistency(content, upstreamSummary);
    default: return 50;
  }
}

function scoreCompleteness(content) {
  const lines = content.split("\n");
  const h2Count = lines.filter(l => l.trim().startsWith("## ") && !l.trim().startsWith("### ")).length;
  let score = 50;
  if (h2Count >= 5) score += 20; else if (h2Count >= 3) score += 10; else score -= 20;
  if (content.length >= 3000) score += 20; else if (content.length >= 1500) score += 10; else if (content.length < 500) score -= 30;
  if (content.startsWith("---")) score += 5;
  return Math.max(0, Math.min(100, score));
}

function scoreKeywordRelevance(content) {
  let score = 60;
  if (content.includes("# ")) score += 10;
  if ((content.match(/## /g) || []).length >= 3) score += 10;
  if (content.length < 1000) score -= 20;
  return Math.max(0, Math.min(100, score));
}

function scoreReadability(content) {
  const lines = content.split("\n").filter(l => l.trim());
  const avgLen = lines.reduce((s, l) => s + l.length, 0) / (lines.length || 1);
  let score = 70;
  if (avgLen > 200) score -= 15; else if (avgLen < 80) score += 10;
  if (content.includes("- ") || content.includes("* ")) score += 5;
  if (content.includes("|")) score += 5;
  const blankRatio = content.split("\n").filter(l => l.trim() === "").length / (lines.length || 1);
  if (blankRatio < 0.1) score -= 10;
  return Math.max(0, Math.min(100, score));
}

function scoreOriginality(content) {
  const templates = ["in this article", "本文将从以下", "let's dive in", "without further ado", "in conclusion"];
  let score = 75;
  const lower = content.toLowerCase();
  for (const t of templates) { if (lower.includes(t)) score -= 5; }
  if (content.includes("> ")) score += 5;
  if (content.includes("```")) score += 5;
  if ((content.match(/\*\*/g) || []).length > 3) score += 5;
  return Math.max(0, Math.min(100, score));
}

function scoreUpstreamConsistency(content, summary) {
  if (!summary) return 70;
  const words = summary.split(/\s+/).filter(w => w.length > 3);
  const lower = content.toLowerCase();
  let matches = 0;
  for (const w of words) { if (lower.includes(w.toLowerCase())) matches++; }
  return Math.round(50 + (words.length > 0 ? matches / words.length : 0) * 50);
}

function getDimensionFeedback(dimId) {
  const fb = {
    content_completeness: "文章结构不够完整，缺少足够的章节或内容量",
    keyword_relevance: "内容与主题关键词的相关度偏低",
    readability: "可读性不足，段落过长或格式不够清晰",
    originality: "内容原创度偏低，存在模板化痕迹",
    upstream_consistency: "与上游产物的数据一致性不足",
  };
  return fb[dimId] || "分数偏低";
}

const server = http.createServer((req, res) => {
  if (req.method === "POST" && req.url === "/evaluate") {
    let body = "";
    req.on("data", chunk => body += chunk);
    req.on("end", () => {
      try {
        const { content, dimensions, upstream_summary } = JSON.parse(body);
        const scores = {};
        let totalScore = 0, totalWeight = 0;
        const feedbackParts = [];

        for (const dim of dimensions) {
          const score = evaluateDimension(dim.id, content, upstream_summary || "");
          scores[dim.id] = score;
          totalScore += score * dim.weight;
          totalWeight += dim.weight;
          if (score < 60) feedbackParts.push(`${dim.id}: ${score}/100 — ${getDimensionFeedback(dim.id)}`);
        }

        const finalScore = totalWeight > 0 ? Math.round(totalScore / totalWeight) : 0;
        res.writeHead(200, { "Content-Type": "application/json" });
        res.end(JSON.stringify({
          score: finalScore,
          dimension_scores: scores,
          feedback: feedbackParts.length > 0 ? feedbackParts.join("; ") : "All dimensions meet threshold.",
          rubric_version: RUBRIC_VERSION,
        }));
      } catch (e) {
        res.writeHead(400, { "Content-Type": "application/json" });
        res.end(JSON.stringify({ error: e.message }));
      }
    });
  } else if (req.method === "GET" && req.url === "/health") {
    res.writeHead(200, { "Content-Type": "application/json" });
    res.end(JSON.stringify({ status: "ok", rubric_version: RUBRIC_VERSION }));
  } else {
    res.writeHead(404);
    res.end("Not Found");
  }
});

server.listen(PORT, () => {
  console.log(`quality-gate HTTP server on :${PORT} (rubric ${RUBRIC_VERSION})`);
});
