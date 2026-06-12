# 7. SELECT 列引用策略方案

> 范围：解决 `TestInSubquery` / `TestParameterContinuity` 两个残留失败
> 文档日期：2026-06-12
> 前置文档：[`5-逻辑缺陷修复方案.md`](./5-逻辑缺陷修复方案.md)（已修复 16 个缺陷后的残留问题）
> 当前基线：69 通过 / 2 失败（TestInSubquery + TestParameterContinuity）
> 状态：**方案待评审**

---

## 一、背景与目标

### 1.1 问题描述

`TestInSubquery` 和 `TestParameterContinuity` 是自项目启动以来就存在的两个测试失败，贯穿了阶段 1-4 的修复过程。根因一致：

```
// 当前输出（MySQL 子查询）：
... WHERE `user_id` IN (SELECT id FROM `banned_users` ...)
//      子查询中 `id` 未加引号 —— 期望: `id`

// 当前输出（Postgres 子查询）：
... WHERE "user_id" IN (SELECT id FROM "users" ...)
//      子查询中 `id` 未加引号 —— 期望: "id"
```

**关键行**：`builder.go:507`

```go
sb.WriteString(col)  // 直接将列名写入，不经 Backend.QuoteIdent()
```

### 1.2 症状一览

| 测试 | 失败内容 | 影响 |
|:-----|:---------|:-----|
| `TestInSubquery` | 子查询 `SELECT id` 应为 `SELECT \`id\`` | MySQL 默认 |
| `TestParameterContinuity` | 子查询 `SELECT id` 应为 `SELECT "id"` | Postgres |

### 1.3 目标

- 消除 2 个测试失败的目标 **失败数 = 0**
- 保持其他 69 个测试全部通过（无回归）
- 策略应**与 graft 设计哲学一致**

---

## 二、根因分析

### 2.1 代码路径

```
Select("id") → QueryBuilder.columns = ["id"]
    ↓
buildSelectBody() 行 503-508:
    for i, col := range qb.columns {
        sb.WriteString(col)              // ← 直接写字符串
    }
```

对比 WHERE 路径：

```
AndWhere("status").Eq("active")
    ↓
buildSingleWhere 行 454:
    fmt.Sprintf("%s %s %s", b.QuoteIdent(k.column), ...)  // ← 正确引用
```

### 2.2 为什么 WHERE 引用了而 SELECT 没引用？

这是**设计意图**，非疏忽。两个 API 的参数语义不同：

| API | 参数示例 | 语义 |
|-----|---------|------|
| `AndWhere("col")` | `"status"`, `"age"` | **总是列名**，安全引用 |
| `Select("col")` | `"id"`, `"COUNT(*) AS cnt"`, `"d.name AS dept_name"` | **可能是列名或表达式**，无法安全引用 |

`Select()` 的 `columns` 是原始 SQL 片段，不是纯标识符。这是 graft "不搞表达式系统" 哲学的直接体现——用户传什么写什么。

### 2.3 为什么 TestInSubquery / TestParameterContinuity 的期望值错误？

测试断言中，子查询内的 SELECT 列被期望为引用后的形式（如 `` `id` ``、`"id"`），但：

1. **与其他测试不一致**：`TestSelect`、`TestSelectWhere`、`TestSelectWherePostgres` 等 15+ 测试都期望顶层 SELECT 列**不引用**
2. **与 CTE 子查询不一致**：`TestSimpleCTE` 中 `WITH recent_users AS (SELECT id, name FROM ...) SELECT id, name FROM ...` 期望 CTE 内列**不引用**且通过
3. **与 EXISTS 子查询不一致**：`TestExists` 中 `SELECT 1`（字面量）—— 子查询列不引用
4. **与 EqSubquery 子查询不一致**：`TestEqSubquery` 中 `(SELECT MAX(amount) FROM ...)`——子查询列不引用

### 2.4 结论

**这两个测试的期望值是前后不一致的"笔误"**——原始编写者在写 `InSubquery` 测试时，潜意识里期望了"正确的"引用行为，但与其他 15+ 测试的断言矛盾。

---

## 三、可选方案

### 方案 A（推荐）：修正测试期望——与当前行为对齐

**零代码改动**，仅修正 2 个测试断言的期望值。

```diff
// TestInSubquery 行 485
- "SELECT * FROM `orders` WHERE `user_id` IN (SELECT `id` FROM `banned_users` WHERE `status` = ?)"
+ "SELECT * FROM `orders` WHERE `user_id` IN (SELECT id FROM `banned_users` WHERE `status` = ?)"

// TestParameterContinuity 行 666
- `SELECT * FROM "orders" WHERE "status" = $1 AND "user_id" IN (SELECT "id" FROM "users" WHERE "age" > $2) AND "amount" > $3`
+ `SELECT * FROM "orders" WHERE "status" = $1 AND "user_id" IN (SELECT id FROM "users" WHERE "age" > $2) AND "amount" > $3`
```

#### 验证

```bash
go test -count=1 ./...
# 期望: ALL PASS (71/71)
```

#### 理由

| 维度 | 分析 |
|:-----|:------|
| **一致性** | 与现有 15+ 顶层/子查询 Select 行为完全一致 |
| **哲学** | "SELECT 列是原始 SQL 片段"——贯穿整个 graft 设计 |
| **成本** | 零代码变更，完全无回归风险 |
| **风险** | 无可感知风险 |

#### 缺点

- SELECT 列名遇到 SQL 保留字（如 `SELECT order, group FROM ...`）会语法错误
- 用户需自行处理列名引用（但这与 `GroupBy`、`OrderBySafe` 等 API 一致——都不自动引用）

#### 置信度：[高] 代码直接证实

---

### 方案 B（备选）：自动检测并引用简单标识符

在 `buildSelectBody` 中，对 `columns` 逐个判断：如果是**简单标识符**（纯字母数字下划线、数字不开头），则调用 `b.QuoteIdent()` 引用；否则保持原始字符串。

#### 新增函数

```go
// where.go 或 builder.go（包内私有）
func isSimpleIdent(s string) bool {
    if s == "" {
        return false
    }
    for i, c := range s {
        switch {
        case c >= 'a' && c <= 'z':
        case c >= 'A' && c <= 'Z':
        case c >= '0' && c <= '9':
            if i == 0 {
                return false  // 数字不能开头
            }
        case c == '_':
        default:
            return false  // 含非法字符（点、括号、空格等）
        }
    }
    return true
}
```

#### buildSelectBody 改动

```go
// builder.go 行 503-508
for i, col := range qb.columns {
    if i > 0 {
        sb.WriteString(", ")
    }
    if isSimpleIdent(col) {
        sb.WriteString(b.QuoteIdent(col))
    } else {
        sb.WriteString(col)
    }
}
```

#### 影响的标识符

| 输入 | isSimpleIdent | 引用后 |
|:-----|:-------------|:-------|
| `id` | true | `"id"` / `` `id` `` / `[id]` |
| `name` | true | `"name"` |
| `COUNT(*)` | false（`*`, `(`） | `COUNT(*)`（不变） |
| `d.name` | false（`.`） | `d.name`（不变） |
| `COUNT(*) AS cnt` | false（空格） | `COUNT(*) AS cnt`（不变） |
| `1` | false（数字开头） | `1`（不变） |
| `MAX(age)` | false（`(`, `)`） | `MAX(age)`（不变） |

#### 需要更新的测试

约 **15 个**测试断言的期望值（所有 `Select("id", "name")` 类调用），SQL 部分变化如下：

```
// 前: SELECT id, name FROM `users`
// 后: SELECT `id`, `name` FROM `users`

// 前: SELECT dept, COUNT(*) AS cnt FROM `users`
// 后: SELECT `dept`, COUNT(*) AS cnt FROM `users`
```

完整清单见附录一。

#### 理由

| 维度 | 分析 |
|:-----|:------|
| **SQL 正确性** | 标识符被正确引用，杜绝保留字冲突 |
| **一致性** | `AndWhere("status")` 引用列名 → `Select("id")` 也引用列名 |
| **向后兼容** | 所有表达式类型列不受影响 |

#### 缺点

| 维度 | 分析 |
|:-----|:------|
| **破坏性** | 现有用户如果期望 `SELECT id` 且依赖这个 string 做精确匹配（很少见，但有风险） |
| **实现复杂度** | isSimpleIdent 启发式检测——`utf-8` 多字节字符、带引号标识符的边缘情况 |
| **测试工作量** | 约 15 个测试期望值需同步更新 |
| **groupBy 不匹配** | `GroupBy("dept")` 也不引用，SELECT 引用了但 GROUP BY 没引用——产生新的不一致 |

#### 置信度：[中] 实现思路清晰，但 scope 大

---

### 方案 C（备选）：新增 SafeList 引用白名单

不在 `Select()` 层做自动检测。新增一个独立 API：

```go
// 在顶层对列名做引用
func (qb *QueryBuilder) QuoteSelectCols(idents ...string) *QueryBuilder
```

或在构建链中添加：

```go
Select("id", "name").From("users")  // id, name 仍是原始字符串
```

**不推荐理由**：增加了 API 面，但没有解决根本问题——两个测试仍需要手动调整。

---

## 四、推荐方案与决策树

### 决策原则

1. **最小变更**：破坏现有代码的行为变更需要充分理由
2. **哲学一致**：`Select()` 的参数语义是"原始 SQL 片段"，这一设计贯穿整个 graft
3. **渐进增强**：未来需要列引用时可独立引入 `SelectIdent()` 或 `I()` 函数

### 推荐路径

```
         短期（本次）               中长期（可选）
    ┌─────────────────┐       ┌──────────────────────────┐
    │  方案 A: 修正测  │       │  方案 B: 自动检测+引用   │
    │  试期望（零代码  │  ──→  │  或新增 SelectIdent()    │
    │  变更）          │       │  需独立 release note     │
    └────────┬────────┘       └──────────────────────────┘
             │
             ▼
    71/71 测试全 PASS
    失败数 = 0 🎯
```

**推荐选择：方案 A**

理由：
- graft 的 `Select()` 是原始 SQL 片段，这是设计
- 当前唯一的不一致在测试断言的期望值，不在代码实现
- 零回归风险，立即可用
- 方案 B 可在后续版本独立引入，不互相排斥

---

## 五、实施建议

### 实施步骤

```diff
文件: graft_test.go

--- TestInSubquery（行 484-486）
- eq(t, "in subquery", sql, args,
-     "SELECT * FROM `orders` WHERE `user_id` IN (SELECT `id` FROM `banned_users` WHERE `status` = ?)",
+ eq(t, "in subquery", sql, args,
+     "SELECT * FROM `orders` WHERE `user_id` IN (SELECT id FROM `banned_users` WHERE `status` = ?)",

--- TestParameterContinuity（行 665-667）
- eq(t, "parameter continuity", sql, args,
-     `SELECT * FROM "orders" WHERE "status" = $1 AND "user_id" IN (SELECT "id" FROM "users" WHERE "age" > $2) AND "amount" > $3`,
+ eq(t, "parameter continuity", sql, args,
+     `SELECT * FROM "orders" WHERE "status" = $1 AND "user_id" IN (SELECT id FROM "users" WHERE "age" > $2) AND "amount" > $3`,
```

### 验证

```bash
go test -v -count=1 ./...   # 71/71 ALL PASS
go test -race -count=1 ./...
go vet ./...
```

### 提交粒度

```
1 个 commit:
  fix(test): 修正 InSubquery/ParameterContinuity 测试期望与行为对齐
  改动: graft_test.go（仅 2 行断言）
```

### 影响范围

| 范围 | 影响 |
|:-----|:-----|
| 现有测试 | 2 行改动，从"错期望"变"对期望" |
| 用户代码 | 零影响（代码行为不变） |
| API 兼容性 | 不变 |
| 文档 | 无需更新（设计哲学已描述） |

---

## 六、方案 B 的附录：完整改动清单

> 如未来选择实施方案 B，以下为全量影响预估。

### builder.go 改动

```diff
+ func isSimpleIdent(s string) bool
  // buildSelectBody 中 columns 循环：
- sb.WriteString(col)
+ if isSimpleIdent(col) {
+     sb.WriteString(b.QuoteIdent(col))
+ } else {
+     sb.WriteString(col)
+ }
```

### 需要更新的测试（约 15 个断言行）

| 测试名 | 行号 | 变化 |
|:-------|:-----|:-----|
| TestSelect | 28 | `SELECT id, name` → `SELECT \`id\`, \`name\`` |
| TestSelectWhere | 45 | `SELECT id, name` → `SELECT \`id\`, \`name\`` |
| TestSelectWherePostgres | 54 | `SELECT id, name` → `SELECT "id", "name"` |
| TestSelectWhereMssql | 63 | `SELECT id, name` → `SELECT [id], [name]` |
| TestSelectWhereSqlite | 72 | `SELECT id, name` → `SELECT "id", "name"` |
| TestGroupByOrderByLimit | 220 | `SELECT dept, COUNT(*) AS cnt`→ `SELECT \`dept\`, COUNT(*) AS cnt` |
| TestExists | 472 | `SELECT id, name` → `SELECT "id", "name"` |
| TestSimpleCTE | 517 | CTE 内 `SELECT id, name` → 引用 |
| TestHaving | 532 | `SELECT dept, COUNT(*) AS cnt`→ `SELECT \`dept\`, COUNT(*) AS cnt` |
| TestSearchUsersExample | 620 | `SELECT id, name, age, dept` → 全引用 |
| TestEqSubquery | 652 | `SELECT id, name` → 引用 |
| TestInSubquery | 486 | 子查询内 `SELECT \`id\`` → 自动引用（测试期望不变） |
| TestParameterContinuity | 667 | 子查询内 `SELECT "id"` → 自动引用（测试期望不变） |
| TestSelectSubquery | 679 | `SELECT id` + 标量子查询 → `SELECT "id"` |
| TestSelectSubqueryOnly | 690 | `SELECT name` → `SELECT [name]` |
| TestMixedCTERequiresRecursive | 704 | CTE 内 `SELECT 1` → 不变（数字） |
| TestMultipleHavingAppends | 827 | `SELECT dept, COUNT(*) AS cnt`→ `SELECT \`dept\`, COUNT(*) AS cnt` |

### 同时需对齐 groupBy

若 SELECT 列引用、GROUP BY 列也应引用，否则产生新的不一致：

```go
// builder.go 行 553
- sb.WriteString(strings.Join(qb.groupBy, ", "))
+ for i, col := range qb.groupBy {
+     if i > 0 { sb.WriteString(", ") }
+     if isSimpleIdent(col) {
+         sb.WriteString(b.QuoteIdent(col))
+     } else {
+         sb.WriteString(col)
+     }
+ }
```

---

## 七、参考来源

- `builder.go:503-508` — SELECT 列当前输出 [高]
- `builder.go:553` — GROUP BY 列当前输出 [高]
- `where.go:454` — WHERE 列引用输出 [高]
- `graft_test.go:480-487` — TestInSubquery [高]
- `graft_test.go:657-668` — TestParameterContinuity [高]
- `docs/SQLQueryBuilder-Go-Design-Memo.md` — 设计哲学："不搞表达式系统" [中]

---

## 八、下一步

> **评审通过后**：
> 1. 直接实施方案 A（2 行断言修正）
> 2. 全量测试验证 71/71 PASS
> 3. 完成全部 18 个缺陷 + 2 个残留修复，所有测试绿色
>
> **评审关注点**：
> - 方案 A vs 方案 B 的选择是否合理
> - 是否应立即实施方案 B，而非"留到以后"
> - GROUP BY 对齐是否应纳入方案 B 范围
