# 5c-阶段3-API一致性修复

> 子文档：[`5-逻辑缺陷修复方案.md`](./5-逻辑缺陷修复方案.md)
> 范围：M1 / M5 / M6 / M8 四个 🟠 中风险缺陷
> 原则：**API 应保持对称、行为可预期**；不增加复杂度

---

## 阶段 3 总览

| 编号 | 缺陷 | 主改文件 | 估时 | 依赖 |
|:---:|:-----|:---------|:----:|:----:|
| M6 | `Having` 赋值而非追加 | `builder.go` | 短 | 无 |
| M8 | `OnCondBuilder` 缺 `In()` 方法 | `join.go` | 短 | M7 的 onCondIn 复用 |
| M1 | `SetClause.Value` / `DoUpdate.Excluded` 失效 | `op.go` | 极短 | 无 |
| M5 | `BuildResult` 未实现降级 | `result.go` | 极短 | 无 |

> M6 先于 M8，因为 M6 行为变更可能影响测试 fixture。

---

## M6. `Having` 改为追加语义

**位置**: `builder.go:321-326`

**问题**:
```go
// 当前
func (qb *QueryBuilder) Having(fn func(*GroupBuilder)) *QueryBuilder {
    g := &GroupBuilder{}
    fn(g)
    qb.having = g.groups  // ← 赋值（覆盖）
    return qb
}
```

连续调用两次 `Having()`，第一次的条件丢失。

### 修复方案

```go
// builder.go
func (qb *Having) Having(fn func(*GroupBuilder)) *QueryBuilder {
    g := &GroupBuilder{}
    fn(g)
    qb.having = append(qb.having, g.groups...)  // 改为追加
    return qb
}
```

### 兼容性影响分析

- 现有 `TestHaving` 仅有一次 `Having` 调用，行为不变
- 是否有用户代码依赖"后调用覆盖前调用"？
  - **几乎不可能**：该语义与 `AndWhere`/`OrWhere` 显式相反
  - **没有**测试覆盖多次 `Having()`，说明作者预期为追加
- 改追加后 `buildWhereGroups` 的 logic 跳过行为（first element）自动适配

### 验收标准

- 新增测试 `TestMultipleHavingAppends`：
  ```go
  sql, args := Select("dept", "COUNT(*) AS cnt").From("users").
      GroupBy("dept").
      Having(func(g *GroupBuilder) { g.AndWhere("cnt").Gt(5) }).
      Having(func(g *GroupBuilder) { g.AndWhere("dept").Eq("eng") }).
      Build()
  // 期望: SELECT dept, COUNT(*) AS cnt FROM `users` GROUP BY dept HAVING `cnt` > ? AND `dept` = ?
  // args: [5, "eng"]
  ```
- 现有 `TestHaving` 仍通过（单次调用）

### 风险评估

**低**。语义与 WHERE 对齐，单次调用行为完全不变。

---

## M8. `OnCondBuilder.In()` 方法

**位置**: `join.go:120-176`

**问题**: `OnCondBuilder` 有 `Eq/Neq/Gt/Gte/Lt/Lte` 6 个方法，**无 `In()`**。`OnGroupCondBuilder` 有 `In()` 而顶层无，API 不对称。

### 修复方案

复用阶段 2 中 M7 新增的 `onCondIn` kind。

```go
// join.go: OnCondBuilder 追加方法（与 OnGroupCondBuilder.In 平行）
func (o *OnCondBuilder) In(vals ...any) *QueryBuilder {
    if len(vals) == 0 {
        return o.builder
    }
    o.builder.joins[o.joinIdx].conditions = append(
        o.builder.joins[o.joinIdx].conditions,
        onCondition{kind: onCondIn, logic: o.logic, col: o.column, inVals: vals},
    )
    return o.builder
}

func (o *OnCondBuilder) NotIn(vals ...any) *QueryBuilder {
    if len(vals) == 0 {
        return o.builder
    }
    o.builder.joins[o.joinIdx].conditions = append(
        o.builder.joins[o.joinIdx].conditions,
        onCondition{kind: onCondIn, logic: o.logic, col: o.column, inVals: vals, inNeg: true},
    )
    return o.builder
}
```

### 验收标准

- 新增测试 `TestOnCondBuilderIn`：
  ```go
  sql, args := Select("*").From("a").
      Join("b", "b").On("a.id", "b.a_id").
      AndOn("b.status").In("active", "pending").
      Build(Postgres)
  // 期望: ... AND "b"."status" IN ($1, $2)
  // args: ["active", "pending"]
  ```
- 新增测试 `TestOnCondBuilderNotIn`（同样结构 + NotIn）
- 现有 `TestJoinWithParamCondition` 不回归

### 风险评估

**低**。直接复用 M7 的 onCondIn。`NotIn` 顺带补全（API 对称）。

---

## M1. `SetClause.Value` / `DoUpdate.Excluded` 文档化

**位置**: `op.go:105-115`

**问题**: 这两个字段是**导出的公共 API**，但**没有任何 Backend 使用**：

- `SetClause.Value` — 所有 Backend 用 `EXCLUDED.column` / `VALUES(column)` 语法
- `DoUpdate.Excluded` — 所有 Backend 实现中**完全未引用**

### 修复方案

**方案 A（推荐）**：保留字段，文档明确 + Deprecated 注释

```go
// op.go:105
// SetClause 描述 ON CONFLICT DO UPDATE 中的一列赋值。
//
// 注意：当前所有 Backend 实现（Postgres / MySQL / SQLite / MSSQL / MariaDB）
// 均使用 EXCLUDED.column / VALUES(column) 语法引用冲突行值，Value 字段被忽略。
// 如需赋值字面值，请使用 Raw 路径或等待后续版本实现。
type SetClause struct {
    Column string

    // Deprecated: 当前所有 Backend 均忽略此字段。
    // 语义在当前版本未定义，将在未来版本中实现或移除。
    Value any
}

// op.go:111
type DoUpdate struct {
    Set []SetClause

    // Deprecated: 当前所有 Backend 均忽略此字段。
    Excluded []string
}
```

**方案 B（备选）**：完整实现 EXCLUDED/VALUES 之外的字面值赋值

- **不推荐**（YAGNI）：用户可通过 Raw 路径实现同样效果
- 库不必承担 Backend × 语法的笛卡尔积复杂度

### 验收标准

- 无功能验证
- `go vet ./...` 不报
- 字段保留（避免破坏 API 兼容）

### 风险评估

**极低**。`// Deprecated:` 注释不影响运行时。

---

## M5. `BuildResult` 文档化限制

**位置**: `builder.go:400-404` / `result.go:10-14`

**问题**: 设计文档和 AGENTS.md 要求 MySQL/SQLite 无 RETURNING 时批量插入降级为逐条 INSERT + `SELECT LAST_INSERT_ID()`。当前 `BuildResult` 仅返回单语句副本。

### 修复方案

**方案 A（推荐，保守）**：文档化当前限制，`BuildResult` 暂不实现降级

```go
// result.go:10
// QueryResult 是 BuildResult 的返回值，支持多语句场景。
//
// 注意：当前版本下，BuildResult 不实现 RETURNING 降级（MySQL/SQLite
// 批量插入的逐条 LAST_INSERT_ID 返回）。如需多语句场景，请使用 Build
// 自行拆分，或等待后续版本实现。
//
// 字段说明：
//   - SQL: 主 SQL（单语句快捷方式）
//   - Args: 对应 SQL 的参数
//   - Statements: 多语句列表（当前版本下仅含一条与 SQL 相同的语句）
type QueryResult struct {
    SQL        string
    Args       []any
    Statements []Statement
}
```

**方案 B（实现）**：完整实现降级

- **不推荐**：范围大，跨 Backend 行为差异复杂，且与"小而精"的设计哲学冲突
- 5 个后端 × 多种降级策略的组合数过多

### 验收标准

- 无功能验证
- 文档注释清晰

### 风险评估

**极低**。文档更新。

---

## 阶段 3 验收清单

| 验证项 | 命令 |
|:-------|:-----|
| M6 Having 追加 | `go test -run "TestHaving\|TestMultipleHavingAppends" -v` |
| M8 OnCondBuilder.In/NotIn | `go test -run "TestOnCondBuilderIn\|TestOnCondBuilderNotIn" -v` |
| M1 Deprecated 注释 | `go vet ./...` |
| M5 BuildResult 文档 | 无 |
| 现有 JOIN/HAVING 不回归 | `go test -run "TestJoin\|TestHaving" -v` |
| **全量回归** | `go test -v -count=1 ./...` |

**目标失败数**: ≤ 2（仅 TestInSubquery / TestParameterContinuity）

---

## 推荐提交粒度

```
Commit 1: fix(builder): Having 改为追加语义（M6）
          改动: builder.go
          测试: TestMultipleHavingAppends

Commit 2: feat(join): OnCondBuilder 新增 In/NotIn 方法（M8）
          改动: join.go
          测试: TestOnCondBuilderIn + TestOnCondBuilderNotIn

Commit 3: docs(op): SetClause.Value / DoUpdate.Excluded 标注 Deprecated（M1）
          改动: op.go（仅注释）
          测试: 无

Commit 4: docs(result): BuildResult 文档化当前限制（M5）
          改动: result.go（仅注释）
          测试: 无
```
