# ISSUE-002: SEO 文章生成缺少搜索工具，Agent 无法获取外部信息

Created: 2026-03-17T21:10+08:00
Status: partially addressed — tool_bindings design proposed (PPT Room), MCP servers verified locally. Full integration pending Phase 2 (Skill YAML tool_bindings + Contract transparency)
Severity: Medium
Component: seo_engine room / Skill 定义 / Agent 工具链

---

## 现象

task-seo-002 的文章内容完全基于 input_payload 提供的项目信息生成，Agent 无法：
- 搜索竞品文章（LangChain/CrewAI/AutoGen 等）做差异化定位
- 查询目标关键词的真实搜索量和竞争度
- 获取行业最新动态补充时效性内容
- 验证技术细节的准确性

导致 E-E-A-T 中 experience (72) 和 authoritativeness (78) 偏低。

## 影响

- 文章缺乏外部数据支撑，说服力不足
- 关键词研究节点只能基于 input 猜测，无真实搜索量
- 内容优化节点无法对标竞品做差异化调整

## 根因

当前 seo_engine room 的 Skill 定义中未包含搜索类工具（web search、SEO API 等）。TaskContract 的 allowed_tools 为空，Agent 只能用 LLM 内部知识 + input_payload。

## 修复方向

1. **Skill 层**：新增搜索类 Skill（web_search、serp_query、keyword_volume_check）
2. **Cell 层**：keyword-research Cell 的 skill_refs 引入搜索 Skill
3. **TaskContract**：allowed_tools 填充可用的搜索工具端点
4. **基础设施**：接入搜索 API（SerpAPI / Google Custom Search / Bing Search）
