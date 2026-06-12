# 未完成事项清单

> 记录初始构建完成后遗留的未修复问题、设计缺口和未实现特性。
> 创建日期：2026-06-12 | 来源：`SQLQueryBuilder-Go-Design-Memo.md` 构建过程

---

## 一、测试编译失败（阻断项）

### 1.1 `AndOn` / `OrOn` 在 `*QueryBuilder` 上未定义

**位置**: `graft_test.go:352`

```
Select("*").From("users").Join("orders", "o").On("users.id", "o.user_id").AndOn("o.status").Eq("active")
```

**原因**: `On()` 返回 `*QueryBuilder`（见 design memo Section 7），但 `AndOn`/`OrOn` 只定义在 `*JoinOnBuilder` 上。

**修复方案**: 给 `*QueryBuilder` 追加 `AndOn(column string) *OnCondBuilder` 和 `OrOn(column string) *OnCondBuilder`，自动定位到最后一个 JOIN：

```go
func (qb *QueryBuilder) AndOn(column string) *OnCondBuilder {
    if len(qb.joins) == 0 {
        panic("graft: AndOn called without a preceding Join")
    }
    return &OnCondBuilder{
        builder: qb,
        joinIdx: len(qb.joins) - 1,
        column:  column,
        logic:   LogicAnd,
    }
}
```

---

### 1.2 `TestSimpleCTE` 中 `eq()` 调用缺少参数

**位置**: `graft_test.go:516`

```go
eq(t, "simple cte", sql, args, "SELECT id, name FROM `users`")
//                                         缺少 wantArgs ↓
eq(t, "simple cte", sql, args, "SELECT id, name FROM `users`", nil)
```

**修复方案**: 追补第 7 个参数 `nil`。

---

### 1.3 `Tags` 类型需要转换（非编译错误，测试运行时可能 panic）

**位置**: `graft_test.go` `TestSearchUsersExample`

`params.Tags` 是 `[]string`，但 `AndWhere("tag").In(vals...)` 要求 `...any`。当前代码：

```go
return q.AndWhere("tag").In(toAnySlice(params.Tags)...)
```

但 `toAnySlice` 函数不存在。需要逐个元素转换。

---

## 二、设计/实现缺口

### 2.1 `OnCondBuilder` 操作符丢失 ⚠️

**严重性**: 高 — 设计缺陷

`OnCondBuilder.Neq()` / `.Gt()` / `.Gte()` / `.Lt()` / `.Lte()` 全部创建 `onCondValue` kind 的条件，且 `onCondition` struct **不存储操作符**。`buildJoin()` 中 `onCondValue` 分支硬编码 `OpEq`（join.go:261, join.go:271）。

```go
// OnCondBuilder.Gte — 和 Eq 完全一样，操作符丢失
func (o *OnCondBuilder) Gte(val any) *QueryBuilder {
    o.builder.joins[o.joinIdx].conditions = append(
        o.builder.joins[o.joinIdx].conditions,
        onCondition{kind: onCondValue, logic: o.logic, col: o.column, val: val},
        //                                       ↑ 没有 op 字段
    )
}

// buildJoin — 硬编码 OpEq
case onCondValue:
    fmt.Fprintf(&sb, "%s %s %s", b.QuoteIdent(c.col), OpEq, b.Placeholder(*idx))
    //                                              ↑ 固定 =，丢失 != /> />= 等
```

**修复方案**: 
1. 给 `onCondition` struct 添加 `op Op` 字段
2. `OnCondBuilder` 各方法按操作符传入
3. `buildJoin()` 使用 `c.op` 而非 `OpEq`

---

### 2.2 `OnGroupCondBuilder.In()` 使用硬编码占位符

**位置**: `join.go:196`

```go
func (o *OnGroupCondBuilder) In(vals ...any) *OnGroupBuilder {
    return o.Raw(fmt.Sprintf("%s IN (%s)", o.column, placeholders(len(vals))), vals...)
}
```

`placeholders()` 生成固定的 `?`，不感知 Backend（Postgres 需要 `$1, $2`，MSSQL 需要 `@p1, @p2`）。

**修复方案**: 将 RAW 改用更通用的条件存储方式，或让 `placeholders` 接受 Backend 参数。

---

### 2.3 `buildJoin` 子查询参数被丢弃

**位置**: `join.go:226-229`

```go
if j.subquery != nil {
    subSQL, subArgs := j.subquery.buildWithOffset(b, idx)
    sb.WriteString("(")
    sb.WriteString(subSQL)
    sb.WriteString(")")
    _ = subArgs  // ← 参数被丢弃！
}
```

子查询的参数已通过 `buildWithOffset` 累加到 `idx`，但 `subArgs` 内的值未被收集到 Builder 的 `args []any` 中。

注意：`buildJoin` 当前返回 `string` 而非 `(string, []any)`，因此子查询参数无法外传。

**修复方案**: 将 `buildJoin` 改为返回 `(string, []any)`，调用方（`buildSelectBody`）收集参数。

---

### 2.4 `SelectSubquery` 方法为无效存根

**位置**: `builder.go:330-334`

```go
func (qb *QueryBuilder) SelectSubquery(sub *QueryBuilder, alias string) *QueryBuilder {
    qb.columns = append(qb.columns, "")  // ← 无效存根
    return qb
}
```

只是追加空字符串到 `columns`，没有实际的子查询 SQL 生成逻辑。

**修复方案**: 需要存储子查询引用，在 `buildSelectBody` 中展开为 `(SELECT ...) AS alias`。

---

### 2.5 `WithCTE` 方法生成不正确

CTE 构建逻辑在 `buildSelectBody` 前通过 `buildCTEs` 写入 `sb`，但 `buildCTEs` 只在 `build()` 主入口调用。当不调用 `Build()`（如 `WithCTE` 单独出现）时行为未定义。

此外，CTE 构建时子查询会收集参数到局部变量 `args`，但这些参数不会合并到主查询的 `args`（取决于具体调用栈）。

目前的 `TestSimpleCTE` 只测试了主查询不受影响的场景（CTE 被加到了 `Select()` 上但主查询无外部引用）。

---

### 2.6 `BuildResult` 多语句降级未实现

**位置**: `builder.go:348-351`

```go
func (qb *QueryBuilder) BuildResult(backend ...Backend) *QueryResult {
    b := resolveBackend(backend)
    sql, args := qb.build(b)
    return &QueryResult{SQL: sql, Args: args, Statements: []Statement{{SQL: sql, Args: args}}}
}
```

设计文档要求：
- MySQL/SQLite 不支持 `RETURNING` 时的批量插入应降级为逐条 INSERT + `SELECT LAST_INSERT_ID()`
- 当前的 `Statements` 仅返回单语句副本，未做降级

---

### 2.7 `InsertSelect` 未通过 `buildInsertBody` 完整支持

`INSERT ... SELECT ...` 路径在 `buildInsertBody` 中有 `insertFrom` 分支，但 `InsertSelect` 方法不在测试覆盖中。

---

## 三、测试覆盖率缺口

| 特性 | 有无测试 | 备注 |
|------|---------|------|
| SELECT 基本 | ✅ | 含 Postgres/MySQL/MSSQL/SQLite |
| WHERE 条件 | ✅ | Eq/Neq/Gt/Gte/Lt/Lte |
| 可选条件 | ✅ | EqOpt/LikeOpt/GteOpt |
| IS NULL | ✅ | |
| IN/NOT IN | ✅ | |
| BETWEEN | ✅ | |
| GROUP BY/ORDER BY/LIMIT/OFFSET | ✅ | |
| 分组 | ✅ | `AndGroup`/`OrGroup` + 嵌套三层 |
| WHERE 子查询 | ✅ | InSubquery/EqSubquery/Exists |
| 列引用 | ✅ | EqCol |
| Raw SQL | ✅ | |
| INSERT 单行 | ✅ | |
| INSERT 批量 | ✅ | |
| INSERT RETURNING | ✅ | Postgres/MSSQL |
| DELETE RETURNING | ✅ | Postgres |
| UPDATE | ✅ | + SetOpt |
| ON CONFLICT | ✅ | Postgres DO NOTHING |
| JOIN | ✅ | `On()` 列条件 |
| JOIN 参数化条件 | ❌ | 阻塞于 `AndOn` |
| LEFT JOIN | ❌ | 阻塞于 `From()` 签名，已修复但未验证 |
| CROSS JOIN | ❌ | |
| JOIN 子分组 | ❌ | |
| 子查询 JOIN | ❌ | |
| CTE JOIN | ❌ | |
| CTE 简单 | ⚠️ | 测试编译失败 |
| CTE 递归 | ❌ | |
| FromSubquery | ❌ | |
| OrderBySafe | ✅ | |
| MariaDB backend | ❌ | |
| 安全 panic | ✅ | no SET / no WHERE / OrderBySafe |
| HAVING | ✅ | |
| InsertSelect | ❌ | |
| SelectSubquery | ❌ | |
| BuildResult | ❌ | |
| 批量 RETURNING（MySQL 降级） | ❌ | |

---

## 四、已知但低优先级

### 4.1 `onCondition` struct 字段膨胀

`onCondition` 包含 `left`/`right`/`col`/`val`/`sub`/`rawSQL`/`rawVal` 等多个字段，每种 kind 只用其中一部分。重构为按 kind 分结构体可读性更好，但非当前必要。

### 4.2 `joinStrings` 作为包级辅助函数

`backend.go` 中 `joinStrings` 用 `+` 拼接字符串，大量调用时性能不如 `strings.Builder`。当前实用场景中调用次数极少（ON CONFLICT 子句），无性能影响。

### 4.3 `having` 字段存储为 `[]whereGroup` 但 API 只提供闭包入口

`Having(fn func(*GroupBuilder))` 没有提供 `AndHaving("col").Gt(val)` 的链式入口，但设计文档也未要求。

---

## 五、修复优先级排序

```
优先级 1（阻断测试编译）:
  ├── AndOn/OrOn 追加到 *QueryBuilder
  ├── eq() 参数补全
  └── toAnySlice 实现

优先级 2（操作符正确性）:
  └── onCondition + buildJoin 操作符传递

优先级 3（参数完整性）:
  ├── buildJoin 子查询参数收集
  └── OnGroupCondBuilder.In() 后端感知

优先级 4（功能补全）:
  ├── SelectSubquery
  ├── BuildResult 多语句降级
  ├── CTE 完整测试
  └── 子查询 JOIN / CTE JOIN 测试

优先级 5（质量提升）:
  └── MariaDB 测试、JOIN 分组测试、InsertSelect 测试
```

---

> **原则**：优先级 1-2 是正确性问题，应在使用前修复。
> 优先级 3-5 是功能缺口，按需逐步补全。
