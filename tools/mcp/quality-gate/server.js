import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import { StdioServerTransport } from "@modelcontextprotocol/sdk/server/stdio.js";
import { z } from "zod";

// Rubric version — increment when prompt/scoring logic changes.
const RUBRIC_VERSION = "0.1.0";

const server = new McpServer({
  name: "quality-gate",
  version: "0.1.0",
});

server.tool(
  "evaluate_quality",
  "Evaluate artifact content quality against specified dimensions",
  {
    content: z.string().describe("Artifact content text (article body)"),
    dimensions: z.array(z.object({
      id: z.string().describe("Dimension ID"),
      weight: z.number().describe("Weight 0-1"),
    })).describe("Quality dimensions to evaluate"),
    upstream_summary: z.string().optional().describe("Summary of upstream artifacts for consistency check"),
    node_id: z.string().optional().describe("Node ID for context"),
  },
  async ({ content, dimensions, upstream_summary, node_id }) => {
    try {
      const scores = {};
      let totalScore = 0;
      let totalWeight = 0;
      const feedbackParts = [];

      for (const dim of dimensions) {
        const score = evaluateDimension(dim.id, content, upstream_summary || "");
        scores[dim.id] = score;
        totalScore += score * dim.weight;
        totalWeight += dim.weight;

        if (score < 60) {
          feedbackParts.push(`${dim.id}: ${score}/100 — ${getDimensionFeedback(dim.id, score)}`);
        }
      }

      const finalScore = totalWeight > 0 ? Math.round(totalScore / totalWeight) : 0;
      const feedback = feedbackParts.length > 0
        ? feedbackParts.join("; ")
        : "All dimensions meet minimum threshold.";

      const result = {
        score: finalScore,
        dimension_scores: scores,
        feedback,
        rubric_version: RUBRIC_VERSION,
      };

      return {
        content: [{ type: "text", text: JSON.stringify(result) }],
      };
    } catch (e) {
      return {
        content: [{ type: "text", text: JSON.stringify({ error: e.message }) }],
        isError: true,
      };
    }
  }
);

// --- Dimension evaluators (rule-based Phase 1, LLM Phase 2) ---

function evaluateDimension(dimId, content, upstreamSummary) {
  switch (dimId) {
    case "content_completeness":
      return scoreCompleteness(content);
    case "keyword_relevance":
      return scoreKeywordRelevance(content);
    case "readability":
      return scoreReadability(content);
    case "originality":
      return scoreOriginality(content);
    case "upstream_consistency":
      return scoreUpstreamConsistency(content, upstreamSummary);
    default:
      return 50; // unknown dimension → neutral score
  }
}

function scoreCompleteness(content) {
  const lines = content.split("\n");
  const h2Count = lines.filter(l => l.trim().startsWith("## ") && !l.trim().startsWith("### ")).length;
  const wordCount = content.length; // rough char count for Chinese

  let score = 50;
  if (h2Count >= 5) score += 20;
  else if (h2Count >= 3) score += 10;
  else score -= 20;

  if (wordCount >= 3000) score += 20;
  else if (wordCount >= 1500) score += 10;
  else if (wordCount < 500) score -= 30;

  // Check for frontmatter
  if (content.startsWith("---")) score += 5;

  return Math.max(0, Math.min(100, score));
}

function scoreKeywordRelevance(content) {
  // Simple heuristic: check if content has reasonable keyword density
  // Phase 2: compare against upstream keyword_research artifact
  const lower = content.toLowerCase();
  const hasTitle = content.includes("# ");
  const hasMultipleSections = (content.match(/## /g) || []).length >= 3;

  let score = 60;
  if (hasTitle) score += 10;
  if (hasMultipleSections) score += 10;
  // Penalize very short or very generic content
  if (content.length < 1000) score -= 20;

  return Math.max(0, Math.min(100, score));
}

function scoreReadability(content) {
  const lines = content.split("\n").filter(l => l.trim());
  const avgLineLength = lines.reduce((sum, l) => sum + l.length, 0) / (lines.length || 1);

  let score = 70;
  // Prefer shorter paragraphs
  if (avgLineLength > 200) score -= 15;
  else if (avgLineLength < 80) score += 10;

  // Check for lists and formatting
  const hasList = content.includes("- ") || content.includes("* ");
  const hasTable = content.includes("|");
  if (hasList) score += 5;
  if (hasTable) score += 5;

  // Penalize wall of text (no blank lines)
  const blankLineRatio = content.split("\n").filter(l => l.trim() === "").length / (lines.length || 1);
  if (blankLineRatio < 0.1) score -= 10;

  return Math.max(0, Math.min(100, score));
}

function scoreOriginality(content) {
  // Heuristic: check for common template/boilerplate signals
  const templatePhrases = [
    "in this article we will",
    "本文将从以下几个方面",
    "let's dive in",
    "without further ado",
    "in conclusion",
  ];

  let score = 75;
  const lower = content.toLowerCase();
  for (const phrase of templatePhrases) {
    if (lower.includes(phrase)) score -= 5;
  }

  // Reward unique structure signals
  if (content.includes("> ")) score += 5; // blockquotes
  if (content.includes("```")) score += 5; // code blocks
  if ((content.match(/\*\*/g) || []).length > 3) score += 5; // bold emphasis

  return Math.max(0, Math.min(100, score));
}

function scoreUpstreamConsistency(content, upstreamSummary) {
  if (!upstreamSummary) return 70; // no upstream → neutral

  // Simple: check if any upstream keywords appear in content
  const upstreamWords = upstreamSummary.split(/\s+/).filter(w => w.length > 3);
  const lower = content.toLowerCase();
  let matches = 0;
  for (const word of upstreamWords) {
    if (lower.includes(word.toLowerCase())) matches++;
  }

  const matchRate = upstreamWords.length > 0 ? matches / upstreamWords.length : 0;
  return Math.round(50 + matchRate * 50);
}

function getDimensionFeedback(dimId, score) {
  const feedback = {
    content_completeness: "文章结构不够完整，缺少足够的章节或内容量",
    keyword_relevance: "内容与主题关键词的相关度偏低",
    readability: "可读性不足，段落过长或格式不够清晰",
    originality: "内容原创度偏低，存在模板化痕迹",
    upstream_consistency: "与上游产物的数据一致性不足",
  };
  return feedback[dimId] || "分数偏低";
}

const transport = new StdioServerTransport();
await server.connect(transport);
