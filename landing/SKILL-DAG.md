# Landing Page Skill DAG — 执行编排

## 可用 Skill 资产

### landing_forge（saas_builder）— 着陆页锻造
| Step | Skill | 输入 | 输出 |
|------|-------|------|------|
| 1 | `extract_product_proposition` | product_description | proposition（USP、受众、痛点、特性） |
| 2 | `design_landing_strategy` | proposition | strategy（分区编排、文案、视觉层次） |
| 3 | `generate_landing_code` | strategy + proposition | landing_page_code（React+Tailwind） |
| 4 | `validate_conversion_elements` | landing_page_code + strategy | validation_result（CTA/响应式/SEO） |

### style_harmonizer（frontend_forge）— 设计系统
| Step | Skill | 输入 | 输出 |
|------|-------|------|------|
| 1 | `extract_design_spec` | brand_description | design_spec（色彩、字体、间距） |
| 2 | `design_token_system` | design_spec | token_system（primitive/semantic/component tokens） |
| 3 | `generate_design_config` | token_system + validation | tailwind.config + globals.css |

### page_composer（frontend_forge）— 页面组合
| Step | Skill | 输入 | 输出 |
|------|-------|------|------|
| 1 | `extract_page_spec` | page_description | page_spec（路由、分区、数据需求） |
| 2 | `compose_page_layout` | page_spec | page_layout（组件树、数据流） |
| 3 | `generate_page_code` | page_layout | 完整页面代码 |

---

## 执行 DAG

当前落地页需求：静态 HTML（不用 React），中英双语，WindborneOS 品牌，表单 → 后端 API。

按 Skill 能力裁剪后的 DAG：

```
Phase 1: 产品定位 + 设计系统
─────────────────────────────

  [产品描述文本]
       │
       ▼
  ┌─ S1: extract_product_proposition ─┐
  │  输入: product_description         │
  │  输出: proposition                 │
  └───────────────┬───────────────────┘
                  │
  [品牌描述文本]  │
       │          │
       ▼          │
  ┌─ S2: extract_design_spec ────────┐
  │  输入: brand_description          │
  │  输出: design_spec                │
  └───────────────┬──────────────────┘
                  │
                  ▼
  ┌─ S3: design_token_system ────────┐
  │  输入: design_spec                │
  │  输出: token_system               │
  └───────────────┬──────────────────┘
                  │

Phase 2: 策略 + 布局
─────────────────────

                  │
       ┌──────────┴──────────┐
       │                     │
       ▼                     ▼
  ┌─ S4: design_landing_strategy ──┐
  │  输入: proposition              │
  │  输出: strategy（分区+文案）    │
  └───────────────┬────────────────┘
                  │
                  ▼
  ┌─ S5: compose_page_layout ──────┐
  │  输入: strategy (as page_spec)  │
  │  输出: page_layout              │
  └───────────────┬────────────────┘
                  │

Phase 3: 代码生成 + 样式
─────────────────────────

                  │
       ┌──────────┴──────────┐
       │                     │
       ▼                     ▼
  ┌─ S6: generate_landing_code ────┐
  │  输入: strategy + proposition   │
  │  输出: landing_page_code        │
  │  适配: 输出 HTML 而非 React     │
  └───────────────┬────────────────┘
                  │
                  ▼
  ┌─ S7: generate_design_config ───┐
  │  输入: token_system             │
  │  输出: CSS 变量 / 内联样式      │
  │  适配: 输出内联 CSS 而非 Tailwind│
  └───────────────┬────────────────┘
                  │

Phase 4: 校验
──────────────

                  │
                  ▼
  ┌─ S8: validate_conversion_elements ┐
  │  输入: landing_page_code + strategy│
  │  输出: validation_result           │
  │  校验: CTA/响应式/SEO/i18n        │
  └────────────────────────────────────┘
```

## 执行顺序（拓扑排序）

```
S1 (extract_product_proposition)     ← 独立，可先行
S2 (extract_design_spec)             ← 独立，可与 S1 并行
S3 (design_token_system)             ← 依赖 S2
S4 (design_landing_strategy)         ← 依赖 S1
S5 (compose_page_layout)             ← 依赖 S4
S6 (generate_landing_code)           ← 依赖 S4 + S1（主产出）
S7 (generate_design_config)          ← 依赖 S3（样式产出）
S8 (validate_conversion_elements)    ← 依赖 S6 + S4
```

可并行组：
- **Group A**: S1 + S2（无依赖，可并行）
- **Group B**: S3 + S4（S3 依赖 S2，S4 依赖 S1）
- **Group C**: S5 + S6 + S7（S5 依赖 S4，S6 依赖 S4+S1，S7 依赖 S3）
- **Group D**: S8（依赖 S6）

## 适配说明

原始 Skill 定义面向 React + Tailwind 栈。当前落地页需求是静态 HTML。需要在执行时对以下 Skill 做适配：

| Skill | 原始输出 | 适配后输出 |
|-------|---------|-----------|
| `generate_landing_code` | React 组件 | 静态 HTML + 内联 JS |
| `generate_design_config` | tailwind.config.ts | CSS 变量 + 内联 style |
| `compose_page_layout` | 组件树 | HTML section 结构 |

## 输入准备

执行前需要准备两份文本：

### product_description（给 S1）
```
WindborneOS SEO 文章试点生成服务。
AI 驱动的 SEO 长文生成，提交主题后 24-48 小时内收到经过人工审核的高质量文章。
支持中英双语，覆盖行业分析、产品介绍、技术解读、指南类内容。
试点阶段免费，限前 100 次。
目标受众：需要 SEO 内容的创业者、市场团队、内容运营。
```

### brand_description（给 S2）
```
WindborneOS 风隐元枢。
品牌调性：未来感 + 东方意境，克制而精确。
主色：#2D5BA0（深蓝），辅色：#4A90D9（亮蓝），强调：#7BB8F0。
背景：#FAFAF9（暖白），正文：#1A1A2E（深墨）。
字体：系统无衬线（-apple-system, PingFang SC, Noto Sans CJK SC）。
风格关键词：无形而有序、风隐、规则书。
```
