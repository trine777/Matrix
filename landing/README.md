# Landing Page — SEO 文章生成服务（受控试点）

## 1. 定位

**外部输入验证入口 / 受控试点页**，不是正式产品上线。

目的：
- 验证外部用户是否真的有 SEO 文章生成需求
- 收集真实输入，测试 Matrix SEO Room 的产出质量
- MVP 免费 100 次使用，收集反馈后收费

## 2. 核心链路

```
用户填写表单 → hook 拉取新订单 → 我操作 Claude Code 执行 → 人工审核 → 我编辑邮件发送成品
```

**当前全人工环节**：Agent 执行（Claude Code）、审核（我）、邮件（我编辑发送）。
落地页和后端自动化的部分只有：表单收集 + 创建 Matrix task + hook 通知。

## 3. 落地页要求

### 3.1 页面结构

- 中英双语切换
- 品牌：WindborneOS 风隐
- 移动端适配

### 3.2 必须在页面上明确告知

| 项 | 内容 |
|----|------|
| 支持的类型 | SEO 长文（行业分析、产品介绍、技术解读、指南类） |
| 不支持 | 新闻稿、社交媒体短文、广告文案、学术论文 |
| 语言 | 中文、英文 |
| 交付物 | Markdown 格式的 SEO 文章（3000-5000 字） |
| 交付时间 | 24-48 小时（非即时生成） |
| 流程 | 提交 → AI 生产 → 人工审核 → 邮件发送 |
| 免费额度 | MVP 阶段前 100 次免费 |

### 3.3 表单字段

| 字段 | 必填 | 说明 |
|------|------|------|
| 文章主题 | 是 | 你想写什么？一句话描述 |
| 目标关键词 | 否 | 希望排名的关键词（可留空，系统自动研究） |
| 目标受众 | 是 | 谁会读这篇文章？ |
| 语言 | 是 | 中文 / English |
| 文章风格 | 否 | 专业严谨 / 轻松易懂 / 品牌调性（默认：专业） |
| 字数偏好 | 否 | 3000 / 4000 / 5000（默认 3000） |
| 联系邮箱 | 是 | 成品发送到这个邮箱 |
| 公司/品牌名 | 否 | 用于文章中的品牌植入 |
| 补充说明 | 否 | 其他要求 |

### 3.4 提交后页面

- 显示"已收到，我们将在 24-48 小时内通过邮件发送成品"
- 显示订单编号（= task_id）
- 不显示进度追踪（MVP 不做）

## 4. 后端

### 4.1 接单 API

```
POST /api/landing/submit
```

接收表单 → 校验 → 创建 Matrix task → 存储订单 → 返回确认。

```json
// 请求
{
  "topic": "跨境电商独立站SEO指南",
  "keywords": "跨境电商 SEO",
  "audience": "跨境卖家",
  "language": "zh",
  "style": "professional",
  "word_count": 3000,
  "email": "user@example.com",
  "company": "Example Inc",
  "notes": ""
}

// 响应
{
  "order_id": "order-xxx",
  "task_id": "task-landing-xxx",
  "message": "已收到，我们将在 24-48 小时内通过邮件发送成品",
  "estimated_delivery": "2026-03-22T12:00:00Z"
}
```

### 4.2 订单存储

新建 `landing_orders` 表（和 Matrix tasks 分开）：

```sql
CREATE TABLE landing_orders (
    order_id    TEXT PRIMARY KEY,
    task_id     TEXT NOT NULL,
    email       TEXT NOT NULL,
    topic       TEXT NOT NULL,
    language    TEXT NOT NULL DEFAULT 'zh',
    form_data   JSONB NOT NULL,
    status      TEXT NOT NULL DEFAULT 'pending',  -- pending / in_progress / completed / sent
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    completed_at TIMESTAMPTZ,
    sent_at     TIMESTAMPTZ
);
```

### 4.3 Hook 通知

新订单创建后，通过 hook 通知我（Slack / 邮件 / CLI 轮询）拉取并执行。

## 5. 运营流程（MVP 全人工）

```
1. 用户提交表单
2. 后端创建 Matrix task + 存储订单
3. Hook 通知我有新订单
4. 我用 Claude Code 执行：
   - accept-task
   - enter-room
   - 按 Skill 链执行 4 节点
   - 提交 execution_summary
5. 我审核（review/submit approve）
6. 我下载成品（review/deliverable/download）
7. 我编辑邮件，发送给用户
8. 更新订单状态为 sent
```

## 6. 技术实现

| 组件 | 方案 |
|------|------|
| 落地页 | 静态 HTML + CSS + JS，中英双语，部署到 Fly.io 或 Vercel |
| 后端 API | Go，和 Matrix 同仓库，新增 `/api/landing/submit` 路由 |
| 订单表 | PostgreSQL，新增 migration |
| Hook | MVP 用 Slack webhook 或简单轮询脚本 |
| 邮件 | MVP 手动发送，后续接 Resend |

## 7. 不做什么（MVP）

- 不做用户注册/登录
- 不做进度追踪页面
- 不做在线预览
- 不做自动执行（Agent 常驻）
- 不做自动审核
- 不做自动邮件发送
- 不做支付
- 不做订单管理后台

## 8. 文件结构

```
landing/
  README.md          — 本文件
  index.html         — 落地页（中英双语）
  style.css          — 样式
  script.js          — 表单提交逻辑
```

后端代码在 Matrix 仓库内：
```
internal/api/http/landing.go    — 接单路由
internal/service/landing.go     — 接单逻辑
db/migrations/003_landing.up.sql — 订单表
```
