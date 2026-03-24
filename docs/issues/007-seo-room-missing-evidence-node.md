# ISSUE-007: seo_engine room 缺少证据证明节点，正文缺少论点到证据的显式链路

Created: 2026-03-21T16:54+08:00
Status: open
Severity: High
Component: seo_engine room / article_path / evidence chain

---

## 现象

当前 `seo_engine_room` 的 `article_path` 主链路是：

```text
node-keyword-research -> node-article-write -> node-content-optimize -> node-deliver
```

房间里没有独立的“证据/证明节点”去把：

- 关键论点
- 数据来源
- 引用映射
- 可信度说明

组装成结构化中间产物，再交给 `node-article-write` 消费。

结果是：

- 正文可以写出来，但很多判断和结论没有显式证据包支撑
- reviewer 能看到成文，不能同时看到“这篇文章凭什么这么写”
- 即使 landing 已把部分 `reference_files` 透传进 room，也没有专门节点负责把参考资料沉淀成可验证证据

## 影响

- SEO 长文的 E-E-A-T 和说服力不足，容易停留在“结构完整但论证偏弱”
- 论点、证据、引用之间没有显式 artifact 链路，后续很难做 evidence coverage / citation quality 校验
- reviewer 只能看结果稿，缺少“证明层”资产，审核成本高
- deliverable 读接口只能返回正文和元信息，不能返回一份独立的 proof/evidence 包

## 根因

当前 room 设计里：

- `node-keyword-research` 负责关键词与策略
- `node-article-write` 直接负责正文生产
- 中间缺少一个专门的 evidence/proof 节点

也就是说，房间里有“研究”和“写作”，但没有“把可引用证据整理成中间资产”这一层。

这条能力其实在历史设计里已经出现过：archive v0.3 曾讨论过 `data_evidence_node` / `evidence_pack` 路径，但当前线上 `seo_engine` bundle 没有把它落回主 `article_path`。

## 修复方向

1. 在 `article_path` 中新增独立的 evidence/proof 节点，位置应在 `node-keyword-research` 与 `node-article-write` 之间
2. 该节点至少产出：
   - `claim_map`
   - `evidence_pack`
   - `citation_map`
   - `proof_summary` 或等价摘要
3. `node-article-write` 升级为显式消费 evidence artifact，而不是只消费关键词研究结果
4. 质量门补充 evidence coverage / citation presence 相关检查
5. review / deliverable 读链路后续可按需暴露 proof 摘要，降低 reviewer 追溯成本

## 不在本 issue 范围

- 外部搜索 API 接入（见 ISSUE-002）
- 通用 cross-artifact 语义评定引擎
- 多 Room 通用 evidence DSL
- 最终对外 proof 包下载协议
