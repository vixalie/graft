# 9. JOIN 别名与 ORDER BY 列引用修复方案

> 范围：JOIN/FROM 别名声明处引用、ORDER BY 点分列名分段引用、CROSS JOIN 别名支持
> 文档日期：2026-06-12
> 前置调研：[Proposal Agent 调研分析输出]
> 状态：**方案待实施**

---

## 一、背景与目标

### 1.1 问题清单

| 优先级 | 问题 | 严重性 | 影响范围 |
|--------|------|--------|---------|
| 🔴 P0 | ORDER BY 点分列名不分段引用 | 生成错误 SQL | ORDER BY 中引用表别名的用户 |
| 🟡 P1 | JOIN/FROM 别名声明处不引用 | 保留字作别名时语法错误 | 使用保留字作别名的用户 |
| 🟡 P2 | CROSS JOIN 不支持别名 | API 不一致 | 需 CROSS JOIN 别名的用户 |

### 1.2 目标

- P0：ORDER BY 中 `"t.col"` 正确分段引用，`"expr"` 保持原样
- P1：JOIN/FROM/子查询别名经过 `b.QuoteIdent()` 输出，杜绝保留字风险
- P2：CROSS JOIN 提供别名 API，与其他 JOIN 方法一致
- 所有修复不影响 graft 的设计哲学（不搞表达式系统）
- 全量测试通过

---

## 二、根因分析

### P0: ORDER BY 点分列名不分段

**代码位置：** `builder.go:657`

```go
sb.WriteString(b.QuoteIdent(o.column))
```

`b.QuoteIdent()` 将整个字符串视为**一个**标识符加引号：

| 输入 | 当前输出 | 期望输出 |
|------|---------|---------|
| `"cnt"` | `` `cnt` `` | `` `cnt` `` ✅ |
| `"u.id"` | `` `u.id` `` ❌（语法错误） | `` `u`.`id` `` ✅ |

所有 WHERE/ON 子句中的列引用已使用 `quoteQualifiedColumn(b, col)` 正确分段，ORDER BY 是唯一遗漏处。

### P1: 别名声明处不引用

**代码位置：** `join.go:313`、`builder.go:609`、`builder.go:601`

```go
// join.go:313 — JOIN 别名
sb.WriteString(j.alias)

// builder.go:609 — FROM 别名
sb.WriteString(qb.fromAlias)

// builder.go:601 — FROM 子查询别名
sb.WriteString(qb.fromAlias)
```

均直接使用字符串，未经过 `b.QuoteIdent()`。简单别名（`d`、`o`、`b`）无问题，但若别名为 SQL 保留字（`group`、`order`、`user` 等）则生成非法 SQL。

列引用处（`"t.col"` 中的 `t`）已通过 `quoteQualifiedColumn` 正确引用，与声明处行为不一致。

### P2: CROSS JOIN 缺别名

```go
func (qb *QueryBuilder) CrossJoin(table string) *QueryBuilder
// 对比其他 JOIN：
func (qb *QueryBuilder) Join(table, alias string) *JoinOnBuilder
```

CROSS JOIN 是唯一不支持别名参数的 JOIN 方法，API 表面不一致。

---

## 三、方案设计

### 3.1 P0: ORDER BY 使用 `quoteIdentPart`

**改动文件：** `builder.go`

```diff
// buildSelectBody 中 ORDER BY 段 (line ~657)
- sb.WriteString(b.QuoteIdent(o.column))
+ sb.WriteString(quoteIdentPart(b, o.column))
```

**复用现有函数 `quoteIdentPart`**（位于 `builder.go:1008-1019`）：

```go
func quoteIdentPart(b Backend, s string) string {
    if strings.Contains(s, ".") {
        return quoteQualifiedColumn(b, s)  // 分段引用
    }
    if isSimpleIdent(s) {
        return b.QuoteIdent(s)             // 简单标识符引用
    }
    return s                                // 表达式原样输出
}
```

三种场景覆盖验证：

| 输入 | 处理路径 | 输出示例 (MySQL) |
|------|---------|-----------------|
| `"cnt"` | `isSimpleIdent` → `QuoteIdent` | `` `cnt` `` |
| `"u.created_at"` | 含 `.` → `quoteQualifiedColumn` | `` `u`.`created_at` `` |
| `"RAND()"` | 非简单标识符 → 原样 | `RAND()` |

**测试影响：零。** 现有所有 ORDER BY 测试的列均为简单标识符（`"cnt"`、`"id"`），行为不变。

---

### 3.2 P1: 别名经过 `b.QuoteIdent()`

**改动 1 — JOIN 别名（`join.go:313`）：**

```diff
if j.alias != "" {
    sb.WriteString(" AS ")
-   sb.WriteString(j.alias)
+   sb.WriteString(b.QuoteIdent(j.alias))
}
```

**改动 2 — FROM 别名（`builder.go:609`）：**

```diff
if qb.fromAlias != "" {
    sb.WriteString(" AS ")
-   sb.WriteString(qb.fromAlias)
+   sb.WriteString(b.QuoteIdent(qb.fromAlias))
}
```

**改动 3 — FROM 子查询别名（`builder.go:601`）：**

```diff
sb.WriteString(") AS ")
- sb.WriteString(qb.fromAlias)
+ sb.WriteString(b.QuoteIdent(qb.fromAlias))
```

输出变化示例（MySQL）：

```
-- 前：INNER JOIN orders AS o ON ...
-- 后：INNER JOIN orders AS `o` ON ...

-- 前：FROM users AS u
-- 后：FROM users AS `u`
```

**测试影响：约 17 处断言需更新。** 所有含别名的 JOIN/FROM 输出的别名字段均被引用符号包裹。

---

### 3.3 P2: CROSS JOIN 别名

**改动文件：** `builder.go`

新增方法：

```go
// CrossJoinAs 带别名的 CROSS JOIN。
func (qb *QueryBuilder) CrossJoinAs(table, alias string) *QueryBuilder {
    qb.joins = append(qb.joins, joinClause{joinType: joinCross, table: table, alias: alias})
    return qb
}
```

**设计决策：**
- 不修改 `CrossJoin` 现有签名（不破坏兼容性）
- 返回 `*QueryBuilder` 而非 `*JoinOnBuilder`（CROSS JOIN 无 ON 条件）
- 复用 `buildJoin` 中已有的别名输出逻辑

**使用示例：**

```go
Select("a.id", "b.name").
    From("users", "a").
    CrossJoinAs("departments", "d").
    Build()

// SELECT a.id, b.name FROM `users` AS `a` CROSS JOIN `departments` AS `d`
```

---

## 四、实施步骤

### Wave 1: ORDER BY 修复（P0）

**改动：** `builder.go` 1 行

| 步骤 | 描述 | 文件 | 行号 |
|------|------|------|------|
| 1.1 | `b.QuoteIdent(o.column)` → `quoteIdentPart(b, o.column)` | `builder.go` | ~657 |

**验证：** `go test -count=1 ./...` → 全部通过（测试无变化）

---

### Wave 2: 别名引用修复（P1）

**改动：** `join.go` 1 行 + `builder.go` 2 行 + `graft_test.go` ~17 处断言

| 步骤 | 描述 | 文件 | 行号 |
|------|------|------|------|
| 2.1 | JOIN 别名加 `b.QuoteIdent()` | `join.go` | 313 |
| 2.2 | FROM 别名加 `b.QuoteIdent()` | `builder.go` | 609 |
| 2.3 | FROM 子查询别名加 `b.QuoteIdent()` | `builder.go` | 601 |
| 2.4 | 更新测试断言（详见附录一） | `graft_test.go` | 多处 |

**验证：** `go test -count=1 ./...` → 全部通过

---

### Wave 3: CROSS JOIN 别名（P2）

**改动：** `builder.go` 新增方法 + `graft_test.go` 新增测试

| 步骤 | 描述 | 文件 |
|------|------|------|
| 3.1 | 新增 `CrossJoinAs(table, alias)` 方法 | `builder.go` |
| 3.2 | 新增 `TestCrossJoinAs` 测试用例 | `graft_test.go` |

**验证：** `go test -v -run TestCrossJoin ./...` → 通过

---

### 全量验证

```bash
go test -v -count=1 ./...
go vet ./...
```

---

## 五、附录

### 附录一：Wave 2 受影响的测试断言清单

按后端分组列出断言期望值变化（仅列别名部分）：

#### MySQL 后端（含默认，`` ` ` `` 引用）

| 测试名 | 行号 | 当前 | 变更后 |
|--------|------|------|--------|
| `TestJoinWithParamCondition` | 357-358 | `` INNER JOIN `orders` AS o `` | `` INNER JOIN `orders` AS `o` `` |
| `TestLeftJoin` | 368-369 | `` FROM `users` AS u `` | `` FROM `users` AS `u` `` |
| | | `` LEFT JOIN `orders` AS o `` | `` LEFT JOIN `orders` AS `o` `` |
| `TestCrossJoin` | 900-901 | `` FROM `users` AS a `` | `` FROM `users` AS `a` `` |
| `TestSelectIdentQualified` | 1164-1165 | `` FROM `users` AS d `` | `` FROM `users` AS `d` `` |
| `TestSelectIdentQualifiedAlias` | 1178-1179 | `` FROM `users` AS d `` | `` FROM `users` AS `d` `` |
| `TestSelectIdentMixed` | 1256-1257 | `` FROM `users` AS d `` | `` FROM `users` AS `d` `` |

#### Postgres 后端（`" "` 引用）

| 测试名 | 行号 | 当前 | 变更后 |
|--------|------|------|--------|
| `TestOnGroupInPostgres` | 791-792 | `"b" AS b` | `"b" AS "b"` |
| `TestOnCondBuilderIn` | 839 | `"b" AS b` | `"b" AS "b"` |
| `TestJoinAndGroup` | 933-934 | `"b" AS b` | `"b" AS "b"` |
| `TestJoinSubquery` | 950-951 | `"users" AS u` | `"users" AS "u"` |
| | | `) AS m` | `) AS "m"` |
| `TestJoinCTE` | 966-967 | `"users" AS u` | `"users" AS "u"` |
| | | `user_totals AS r` | `user_totals AS "r"` |
| `TestRecursiveCTE` | 986-987 | `"employees" AS e` (×2) | `"employees" AS "e"` (×2) |
| | | `"org_tree" AS t` | `"org_tree" AS "t"` |
| `TestGroupByIdentQualified` | 1208 | `"users" AS d` | `"users" AS "d"` |
| `TestFromSubquery` | 915-916 | `) AS m` | `) AS "m"` |

#### MSSQL 后端（`[ ]` 引用）

| 测试名 | 行号 | 当前 | 变更后 |
|--------|------|------|--------|
| `TestJoin` | 346-347 | `[departments] AS d` | `[departments] AS [d]` |
| `TestOnGroupInMssql` | 803-804 | `[b] AS b` | `[b] AS [b]` |
| `TestOnCondBuilderNotIn` | 849 | `[b] AS b` | `[b] AS [b]` |
| `TestSelectSubqueryOnly` | 690-691 | `[users] AS u` | `[users] AS [u]` |

#### 不受影响的测试

以下测试涉及别名但不需要改断言（panic 测试，不检查 SQL 输出）：

| 测试名 | 原因 |
|--------|------|
| `TestSqliteRightJoinPanic` | 仅验证 panic，不检查 SQL |
| `TestSqliteFullJoinPanic` | 仅验证 panic，不检查 SQL |
| `TestJoinSubqueryRequiresAlias` | 仅验证 panic |
| `TestJoinCTERequiresAlias` | 仅验证 panic |

---

### 附录二：回归风险评估

| 风险 | 等级 | 缓解措施 |
|------|------|---------|
| 下游代码依赖未经引用的别名格式（如字符串匹配 SQL） | 低 | 语义等价，引用不影响执行 |
| `quoteIdentPart` 对罕见的 ORDER BY 表达式误判 | 极低 | 与 `SelectIdent`/`GroupByIdent` 复用同一逻辑，已测试覆盖 |
| `isSimpleIdent` 对 UTF-8 多字节字符不支持 | 低 | 与现有行为一致，不作扩展 |

---

### 附录三：不做事项

| 功能 | 决策 | 理由 |
|------|------|------|
| 别名词典校验（验证列引用中的别名是否存在） | ❌ 不做 | 不符合 graft 设计哲学，"不搞表达式系统" |
| 自动列名前缀追加 | ❌ 不做 | 同上，用户手动 `"t.col"` 模式 |
| CTE 名称引用 | ❌ 不做 | CTE 名称在 WITH 定义和引用处均未引用，需整体考虑 |

---

## 六、参考来源

- `builder.go:651-661` — ORDER BY 构建 [高]
- `builder.go:606-610` — FROM 别名输出 [高]
- `builder.go:597-603` — FROM 子查询别名输出 [高]
- `builder.go:1008-1019` — `quoteIdentPart` 函数（复用）[高]
- `join.go:311-314` — JOIN 别名输出 [高]
- `backend.go:312-318` — `quoteQualifiedColumn` 函数 [高]
- `graft_test.go` — 全部测试用例 [高]
- `docs/SQLQueryBuilder-Go-Design-Memo.md` — 设计哲学 [中]
