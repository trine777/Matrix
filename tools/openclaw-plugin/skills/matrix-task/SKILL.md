---
name: matrix-task-executor
description: "Execute tasks received from Matrix Agent Mesh. When a Matrix task arrives, analyze the input, follow the execution steps, and return structured JSON output."
tools: []
---

# Matrix Task Executor

When you receive a message starting with "## Matrix Task:", follow these instructions:

## How to Process

1. **Read the task type and goal** — understand what is being asked
2. **Review the input data** — file paths, intent text, upstream data from previous steps
3. **Follow the execution steps** listed in the message (if provided)
4. **Produce structured output** — you MUST respond with a JSON code block containing all required fields

## Output Format

Always respond with a JSON code block:

```json
{
  "field1": "value1",
  "field2": "value2"
}
```

The required fields are listed in the "Required Output" section of each task message.

## Important Rules

- If the task mentions "upstream data", use it as context for your analysis
- If the task mentions a file path, describe what you would do with that file (you may not have actual file access)
- Be thorough but concise — quality matters more than length
- If you're unsure about something, include a "confidence" field in your output
- Always include ALL required fields — missing fields will cause the task to fail quality gates

## Example

Input: A Matrix task asking to analyze sales data trends

Output:
```json
{
  "findings": "Sales in Eastern region declined 15% QoQ...",
  "key_metrics": {"total_revenue": 1250000, "growth_rate": -0.05},
  "anomalies": ["Eastern region Q1 drop exceeds 2σ from historical mean"]
}
```
