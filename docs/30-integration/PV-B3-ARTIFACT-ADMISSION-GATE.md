---
title: PV-B3 — Artifact Admission Gate (Matrix × NailForge × FYD)
status: planning · pre-implementation
date: 2026-05-02
owners:
  matrix: trine (this repo)
  nailforge: NailForge_main
  fyd: FYD backend
source_of_truth: /Users/trine/windborneos/NailForge/warehouse/deliverable_forge/prompt_to_validated_artifact/
---

# PV-B3 · Artifact Admission Gate · 三方分工

## 0. 一段话讲清楚

NailForge 第 10 元家族 `prompt_to_validated_artifact` 给"LLM 出结构化产物"
的所有业务（FYD 议会综合、未来 landing copywriter / email drafter / report
generator）提供一个**共用治理基底**：

```
bundle = prompt.md + types.go + parser.go + parser_validate.go + report.go
       + 10 fixtures + audit_report.md + ARTIFACT_AGENT_CONTRACT.yaml
       + 4 hook files (pre-{prompt,schema,validator-rule,rerun}-change)
       + checkArtifactAdmissionGate stub  ← Matrix 这边
```

**第一个消费方就是 FYD**（fyd_council 议会综合 = stoa render package
的现有逻辑反向重锻）。所以 Matrix 这边要做的是：**给 NailForge 的治理
契约提供一个 runtime 钩子**。三方分工见下。

---

## 1. 现状（NailForge family map 摘录）

| 项 | 状态 |
|---|---|
| Internal QC | ✅ 10/10 |
| L2 audit | ✅ 平均 65 / CONDITIONAL_GO |
| 9 atoms 同构于 8 已有元家族 | ✅ |
| 870+ 行 stoa 真原料粉碎 | ✅ |
| **PV-B1**: dogfood 9/9 atom on stoa | ⏳ NailForge owns, target 2026-05-09 |
| **PV-B2**: emit_artifact_hooks.py 真生成 4 hook 文件 | ⏳ NailForge owns, target 2026-05-09 |
| **PV-B3**: Matrix `checkArtifactAdmissionGate` stub | ⏳ **Matrix owns, target 2026-05-09** |
| `governance_profile_actual` | `schema_only_with_anchor`(pilot 期), 目标 `admission_runtime_full` |

`approved_to_ship` 之前必须 3 个 blockers 全关。

---

## 2. 三方分工总表

| 阶段 | NailForge | FYD | Matrix |
|---|---|---|---|
| **A. 构 (forge bundle)** | 跑 dogfood (PV-B1) + emit hooks (PV-B2) → 出 bundle | — | — |
| **B. 接 (consume bundle)** | 提供 caller_handoff doc | 把 bundle 接到 fyd_council 代码 | — |
| **C. 治 (governance)** | 维护 ARTIFACT_AGENT_CONTRACT schema | 签 contract 作为 `artifact_consumer` | **挂 stub (PV-B3)** |
| **D. 运 (runtime)** | 监控 fixture pass rate | 议会触发 → Matrix discussion API | 接 admission 事件 / 拒未签改动 |
| **E. 升 (evolve)** | v0.2 schema validator post-processor | v0.2 升 contract sign_off | v0.2 stub `pass_through` → `real_block` |

下面每方展开。

---

## 3. NailForge 这边 (3 件事)

### 3.1 PV-B1 — 跑通 dogfood

`scripts/run_prompt_to_validated_artifact.py` 拿 stoa render package 自身
做 target，9/9 atom 逐个跑：

- a1 accept → 输入 stoa 的"议会综合 LLM 出 5-section markdown"意图
- a2 scan → 扫 stoa 现有 prompts/internal/render/testdata/
- a3-a6 4 维并设 → LLM 重设计 prompt + schema + validator + renderer
- a7 audit → 对比 stoa 现有实现, 出 verdict
- a8 assemble → 出 bundle (要跟 stoa 现有 870 行高度兼容)
- a9 forge contract → 出 ARTIFACT_AGENT_CONTRACT 给 fyd_council

**验收**: 10/10 stoa run-{01..10}.md fixtures 用新生成的 validator 跑通,
violations 数与 stoa 现有 parser_validate.go 完全一致。

### 3.2 PV-B2 — emit hooks

`scripts/emit_artifact_hooks.py` 真写出 4 个文件:

```
.artifact-harness/hooks/pre-prompt-change.py
.artifact-harness/hooks/pre-schema-change.py
.artifact-harness/hooks/pre-validator-rule-add.py
.artifact-harness/hooks/pre-rerun.py
```

每个 ≥30 行, 带 shebang + 真检查逻辑 + exit code (0=pass, 1=block, 2=warn)。

**验收**: 4 个文件 +x 跑得起来; 故意制造一个 forbidden_phrases 不一致
的 PR, hook 输出 exit 1。

### 3.3 v0.2 — FM-PV-07 patch (跨 task #71)

a9 LLM JSON 出口加 schema validator post-processor。等 task #71 落地后
打 patch。本 PR 不涉。

---

## 4. FYD 这边 (5 件事)

FYD 是 **pilot 消费方**。bundle 拿到后:

### 4.1 接 5 个源码文件

```
prompts/sage_synthesis.md           ← 拷自 bundle.artifacts[prompt_md]
internal/render/types.go            ← bundle.artifacts[types_source]
internal/render/parser.go           ← bundle.artifacts[parser_source]
internal/render/parser_validate.go  ← bundle.artifacts[validator_source]
internal/render/report.go           ← bundle.artifacts[renderer_source]
```

(注: stoa 已有这 5 个文件, FYD 接的是 NailForge 重锻版, 实际是 verbatim
兼容的; 第一次 pilot 是无操作 / 验证型接入)

### 4.2 接 10 fixtures

```
internal/render/testdata/synthesis_runs/run-{01..10}.md
```

加 CI: `go test ./internal/render/... -run TestParserValidate` 强制过。

### 4.3 签 ARTIFACT_AGENT_CONTRACT

FYD 作为 `artifact_consumer` 签约:

```yaml
# fyd-council/.artifact-harness/ARTIFACT_AGENT_CONTRACT.yaml
contract_version: S0.1-E0-A0-L1
artifact_family: prompt_to_validated_artifact
caller_family: fyd_council
identity:
  agent_id: fyd-council-artifact-consumer-001
  agent_role: artifact_consumer
  signed_at: 2026-05-XX
  signed_by: trine
  pubkey_fingerprint: <sha256 of pubkey>
  contract_hash: <sha256 of contract verbatim>
scope_grants:
  - consume_bundle
  - run_validator_in_ci
scope_denials:
  - bypass_validator
  - silent_fallback
  - hardcode_secrets
principles_bound: [PR-PV-01..09]   # 9 条全数引用
sign_off_matrix:
  modify_forbidden_phrases:    [artifact_forger, artifact_consumer]   # 双签
  modify_required_sections:    [artifact_forger, artifact_consumer]   # 双签
  bump_renderer_version:       [artifact_forger]                      # 单签
  add_validator_rule:          [artifact_forger]                      # 单签
chain_to_downstream:
  - downstream_family: fyd_council_runtime
    notification_channel: matrix_room
admission_doc_summary: |
  fyd_council 作为第 1 pilot 消费 prompt_to_validated_artifact bundle...
  (≤300 字纯文本)
```

### 4.4 接 4 个 hook 到 CI

`.artifact-harness/hooks/` 4 个 py 跑在 PR 提交时:

```yaml
# .github/workflows/artifact-harness.yml
on: [pull_request]
jobs:
  pre-prompt-change:
    if: contains(github.event.pull_request.changed_files, 'prompts/sage_synthesis.md')
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - run: python .artifact-harness/hooks/pre-prompt-change.py
```

类似挂 4 个。任何 hook exit 1 → block PR merge。

### 4.5 监控 fixture pass rate

定期跑 (CI / cron) 全 10 fixture, 任何一条失败上报 trine。

---

## 5. Matrix 这边 (1 件事 + 2 件配套)

### 5.1 PV-B3 主交付物 — `checkArtifactAdmissionGate` stub

文件: `internal/service/artifact_admission_gate.go`

```go
package service

// AdmissionRequest 描述一次受治理的"改动尝试"。
// 与 NailForge admission gate stub schema 同构 (与 8 个已有元家族 admission
// 同栈: harness PR-09 / experience_forge PR-UX-09 / 等)。
type AdmissionRequest struct {
    AgentID         string   // 改动发起方 (mas_xxx 反查的 agent_id)
    OwnerUserID     string   // agent owner
    ChangeType      string   // modify_forbidden_phrases | modify_required_sections | ...
    BundleID        string   // 哪个 artifact bundle (e.g. fyd_council 的)
    ContractPath    string   // 期望的 .artifact-harness/ARTIFACT_AGENT_CONTRACT.yaml 位置
    ContractHash    string   // 客户端声称的 contract sha256
    SignOffPresent  []string // 已收集的双签角色 (e.g. [artifact_forger, artifact_consumer])
    AttemptedAt     time.Time
}

// CheckArtifactAdmissionGate 是 PV-B3 的占位钩子。
//
// 当前模式: pass_through (governance_profile_actual = schema_only_with_anchor)
//   - 只 log, 不真拒
//   - 让 NailForge / FYD 在 v0.1 阶段先把 bundle 接通跑顺
//
// 升级路径:
//   v0.2: schema_validate
//     - 检查 ContractPath 文件存在且 sha256 == ContractHash
//     - 检查 sign_off_matrix 字段齐
//     - 仍不真拒 (warn-only)
//
//   v1.0: real_block
//     - 检查 SignOffPresent 包含 sign_off_matrix[ChangeType] 全部所需角色
//     - 缺签 → return false, "missing sign_off: artifact_consumer"
//     - 这才是 governance_profile_actual = admission_runtime_full
//
// TODO(matrix): 在 v0.2 之前, 不要在任何业务 path 上当真依赖此函数的返回值。
// TODO(nailforge): 升级 v1.0 前, ARTIFACT_AGENT_CONTRACT.yaml 需 freeze 一版 schema。
func CheckArtifactAdmissionGate(req AdmissionRequest) (bool, string) {
    slog.Info("artifact_admission_gate.invoke",
        "agent_id", req.AgentID,
        "change_type", req.ChangeType,
        "bundle_id", req.BundleID,
        "contract_present", req.ContractPath != "",
        "current_mode", "pass_through",
    )
    // pass_through: 不拒, 只留痕
    return true, "pass_through (governance_profile_actual=schema_only_with_anchor; see PV-B3 doc)"
}
```

约 50 行(含注释)。

### 5.2 配套 — 在 plugin / discussion 流程的 hook 点调用

调用点要在**改动 prompt / schema / validator 类资源的 path 上**。
Matrix 当前没有 "agent 修改 prompt" 这个直接动作 (议会 room 不直接编辑
artifact); 真正的钩子点是:

- 当 plugin daemon 提交一个 speech, 内容含特殊 directive (如
  `[propose-modify-forbidden-phrase: "..."]`) 时
- 或在 future: 议会 resolution 输出包含"建议修改 forbidden_phrases"
  时, 把这条决议送 admission gate 验签

**v0.1 阶段不挂任何调用点**。只把 stub 放进去, 给 NailForge / FYD 一个
锚, 让他们的 hooks 知道"对面 Matrix 端有这个 stub 等着"。

### 5.3 配套 — 文档锚

把本文 (`PV-B3-ARTIFACT-ADMISSION-GATE.md`) 作为 Matrix → NailForge /
FYD 的官方契约引用点, 链入:
- `MATRIX-AS-MICROSERVICE.md` 的 §9 known gaps
- `FYD-HANDOFF.md` 的 §9 (作为治理路径声明)

---

## 6. ARTIFACT_AGENT_CONTRACT 跨方 schema (摘要)

完整 schema 在 NailForge `forge_artifact_contract.S0.1-E0-A0-L1.yaml`,
此处只列 Matrix 实际会读的字段:

```yaml
ARTIFACT_AGENT_CONTRACT:
  contract_version: string
  artifact_family: prompt_to_validated_artifact
  caller_family: fyd_council                       # ← Matrix 用这个 ID 作为 BundleID
  identity:
    agent_id: string                               # ← Matrix 验 AdmissionRequest.AgentID
    agent_role: enum
    contract_hash: string                          # ← Matrix v0.2 起验 sha256
  sign_off_matrix:
    modify_forbidden_phrases:    [list of roles]   # ← Matrix v1.0 起验 SignOffPresent
    modify_required_sections:    [list of roles]
    bump_renderer_version:       [list of roles]
    add_validator_rule:          [list of roles]
  admission_doc_summary: <≤300 字纯文本>
```

---

## 7. 分阶段时间线

| 阶段 | 谁 | 内容 | Target |
|---|---|---|---|
| **W0 (now)** | Matrix | 本 doc + stub 占位 (5.1) | 2026-05-09 |
| W0 | NailForge | dogfood + emit hooks (PV-B1/B2) | 2026-05-09 |
| **W1** | NailForge | bundle 交付给 FYD | 2026-05-12 |
| W1 | FYD | 接 bundle + 签 contract (4.1-4.3) | 2026-05-15 |
| W1 | FYD | 加 CI hooks (4.4) | 2026-05-15 |
| **W2** | All | observation_weeks=2 监控 | 2026-05-29 |
| W2 | Matrix | stub 升级 schema_validate (warn-only) | — |
| **W4 (v0.2)** | NailForge | task #71 (cross-family schema validator) | — |
| W4 | Matrix | stub 升级 real_block | — |
| W4 | FYD | 提交首个 sign_off_matrix 双签 PR | — |
| **W6+ (v1.0)** | All | 公开收第二个 caller (landing_copywriter) | — |

---

## 8. 验收 checklist (PV-B3 关闭条件)

Matrix 这一项 PV-B3 关闭需要全部 ✅:

- [ ] `internal/service/artifact_admission_gate.go` 存在
- [ ] `CheckArtifactAdmissionGate(req AdmissionRequest) (bool, string)` 编译通过
- [ ] 当前 mode = `pass_through` 透明声明 (注释 + 函数返回 reason 都带 `pass_through`)
- [ ] slog log 一行 ("artifact_admission_gate.invoke")
- [ ] 单测 `TestCheckArtifactAdmissionGate_PassThrough` 验返回 `(true, ...)`
- [ ] PR 描述链回本 doc + NailForge family map 路径
- [ ] go vet / go test ./... 全过

NailForge 那侧:
- [ ] `scripts/run_prompt_to_validated_artifact.py` 9/9 atom 跑过 (PV-B1)
- [ ] `scripts/emit_artifact_hooks.py` 真写 4 文件 (PV-B2)
- [ ] family_map.yaml `governance_profile_actual` 改为 `schema_only_with_anchor`
- [ ] family_map.yaml `approved_to_ship` 改为 `true` (3 blockers 全关后)

FYD 那侧 (W1):
- [ ] FYD repo 加 `.artifact-harness/ARTIFACT_AGENT_CONTRACT.yaml`
- [ ] FYD repo 加 `.artifact-harness/hooks/` 4 文件
- [ ] FYD 接 5 源码 + 10 fixtures
- [ ] CI 4 hooks 挂上, 故意 fail 一次验证

---

## 9. FAQ

### Q1. 这跟 Matrix discussion API 有关系吗?

弱关系。议会 room 不直接编辑 prompts/validators。**relationship 通过
fyd_council**: FYD 用议会 room 做产品 (议会综合) 的同时, 议会综合的
prompt + schema 受 prompt_to_validated_artifact 治理。

具体:
- 议会 room 跑 (Matrix discussion API) → 出综合稿 (fyd_council 业务流) →
  综合稿走 prompt → output → parser → validator → renderer
  (← 这条链由 prompt_to_validated_artifact 治理)
- 如果 FYD agent 想改"综合稿 prompt 锁结构"或"forbidden phrases", 必须
  签 ARTIFACT_AGENT_CONTRACT, Matrix 的 CheckArtifactAdmissionGate
  stub 是这一治理的 runtime 端点。

### Q2. v0.1 stub 真有用吗? pass_through 不就是 no-op?

**主要是占位 + 锚**:
- 让 NailForge / FYD 的 4 个 hook 文件知道目标 stub 的签名
- 让 future 升级 (schema_validate / real_block) 是改 1 个函数体的事,
  不是重构整个 plugin pipeline
- log 一行让运营能看到 "改动尝试" 的频次, 决定何时升级 mode

### Q3. Matrix 为什么不真验签?

因为 v0.1 没有签名基础设施 (pubkey 管理 / sign_off_matrix 收集流程).
v0.2 起 NailForge / FYD 跑通签约后 Matrix 才有东西可验。**先后顺序: 先
跑通契约文档 → 再跑通签约工具链 → 再跑通运行时验签**。

### Q4. 8 个已有元家族也有 admission stub, 它们在哪?

历史: 2026-04-25 commit `db28dd3` 加过 `checkRuntimeAdmissionGate` (PR-09)
和 `checkUXAdmissionGate` (PR-UX-09) 在 EnterRoom Step 1.5。但后续 D34
admin auth 重构时被简化掉了 (D21 plugin protocol v2 把 EnterRoom 的
admission 决策上移到 client-side)。

PV-B3 stub 是新一轮: 不挂在 EnterRoom, 挂在 (TBD) 改动 artifact 的
path。等 NailForge bundle 落地后再决定具体 hook 点。

### Q5. 我们能跳过 PV-B3 stub 直接做 v1.0 吗?

不能。NailForge 已经把 stub 写进 contract schema 期望项 (`stub_path:
matrix/checkArtifactAdmissionGate.go` + `stub_signature: func ...`).
不挂 stub → admission_gate_stub.current_mode 字段不能填 → contract 不完整
→ approved_to_ship=false 永远 false。

按顺序: stub (W0) → 跑通契约工具链 (W1-W4) → 升级 mode (W4+)。

---

## 10. 责任人

| 区域 | 主负责 | 附助 |
|---|---|---|
| NailForge family schema | NailForge_main | trine |
| NailForge dogfood + emit hooks | NailForge_main | — |
| FYD bundle 接入 | FYD backend | trine |
| FYD ARTIFACT_AGENT_CONTRACT 签 | trine | — |
| Matrix stub (PV-B3) | trine | — |
| 跨方协调 | trine | — |

PV-B3 关闭后 trine 在 family_map.yaml 把 `blockers_open` 这条拿掉,
推进到 `approved_to_ship: true`。
