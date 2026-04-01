# 3×3 文档约定

## 版本号

- 格式：`v{major}.{minor}`，如 `v0.1`、`v0.5`
- 每次修改必须 bump minor
- 构界列稳定后可标记 `v1.0`

## 文件头

每份文档必须包含：

```
Version: `v0.1`
Date: `YYYY-MM-DD`
Status: `Draft — ...`
Owner: `...`
Layer: `...`
Related: `...`
Relation: `...`
```

## Related 引用

- 同目录文件直接引用：`PRODUCT.md v0.5`
- 跨目录用相对路径：`../construction/KERNEL.md v0.9`
- 每次 bump 版本时同步更新所有 Related 中的版本号

## Review 规则

- 每列完成后跑 Codex review
- review 范围：本列 3 个文件 + 上游列的交叉一致性
- 修到 0 HIGH + 0 MEDIUM-HIGH 才标记完成

## 状态标记

| 标记 | 含义 |
|------|------|
| ○ | 待开 |
| ◐ | 进行中 |
| ✓ | 完成（review 通过） |

## 跨层一致性检查清单

每次 review 应检查：

1. **对象名称**：构界定义的对象在铸形/行世中名称一致
2. **字段名称**：DB 列名、API 字段名、组件 prop 名全链路对齐
3. **状态枚举**：构界定义的状态数量 = 铸形 enum 数量 = 产品层用户状态映射覆盖数量
4. **认证边界**：所有端点的调用者身份来源明确
5. **版本号**：所有 Related 引用指向正确版本
6. **端点数量**：文字描述的数量 = 表格/代码中的实际数量

## 占位符

模板中使用 `{{PLACEHOLDER}}` 格式：

- `{{FEATURE_NAME}}` — 功能英文名
- `{{FEATURE_CHINESE_NAME}}` — 功能中文名
- `{{DATE}}` — 创建日期
- `{{feature-dir}}` — 目录名
