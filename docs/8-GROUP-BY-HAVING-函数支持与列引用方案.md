# 8. GROUP BY / HAVING / 函数支持与列引用方案

> 范围：修复函数表达式引用 Bug + 统一列名引用策略 + 增强聚合操作体验
> 文档日期：2026-06-12
> 前置文档：[`7-SELECT-列引用策略方案.md`](./7-SELECT-列引用策略方案.md)
> 状态：**方案待评审**

---

## 一、背景与目标

### 1.1 问题全景

当前 graft 在聚合操作和函数支持方面存在三个层次的问题：

| 层次 | 问题 | 严重性 | 影响范围 |
|:-----|:-----|:-------|:---------|
| 🐛 **Bug** | 函数表达式在 WHERE/HAVING 列位被 `QuoteIdent` 错误引用 | **高** | 生成语法错误的 SQL |
| ⚠️ **不一致** | SELECT/GROUP BY 不引用列名，WHERE/ORDER BY 引用列名 | **中** | 跨 API 行为不统一 |
| 💡 **缺失** | 无聚合函数辅助 API，HAVING 条件中函数表达式使用不便 | **低** | 开发体验 |

### 1.2 Bug 根因（来自调研）

```go
// 当前代码中的问题路径：
AndWhere("YEAR(created_at)").Eq(2024)
// → whereKindColumn{column: "YEAR(created_at)", ...}
// → buildSingleWhere: b.QuoteIdent("YEAR(created_at)")
// → Postgres: "YEAR(created_at)" = $1    ← 错误！应为 YEAR(created_at) = $1

// HAVING 同理：
Having(func(g) { g.AndWhere("SUM(amount)").Gt(1000) })
// → HAVING "SUM(amount)" > $1              ← 错误！
```

**根因**：`WhereAdder` 的 `column` 参数承担了双重语义——既是"简单列名"（应引用），又是"函数表达式"（不应引用）。当前框架未做区分。

### 1.3 列引用现状（来自 7 号方案）

| API | 当前行为 | 示例输出 (MySQL) |
|:----|:---------|:-----------------|
| `Select("id")` | ❌ 不引用 | `SELECT id` |
| `GroupBy("dept")` | ❌ 不引用 | `GROUP BY dept` |
| `AndWhere("status")` | ✅ 引用 | `` WHERE `status` `` |
| `OrWhere("age")` | ✅ 引用 | `` OR `age` `` |
| `OrderBy("id", SortAsc)` | ✅ 引用 | `` ORDER BY `id` `` |
| `Join().On("a.id", "b.id")` | ✅ 引用 | `` ON `a`.`id` = `b`.`id` `` |

7 号方案的结论：SELECT 列保持原始字符串语义（方案 A），不自动引用。

### 1.4 目标

1. **修复 Bug**：函数表达式在条件列位不被错误引用
2. **统一策略**：确定列名引用的整体策略，消除跨 API 不一致
3. **增强 HAVING**：提升聚合函数在 HAVING 中的使用体验
4. **保持哲学**：不与 graft "不搞表达式系统" 的设计原则冲突
5. **零回归**：现有 71/71 测试全部通过

---

## 二、可选方案分析

### 方案 A：引入列角色类型（推荐）

在 `WhereAdder` / `GroupBuilder` 中区分"列名"和"表达式"两种角色，新增 `AndWhereExpr()` / `OrWhereExpr()` API。

#### 2.1 核心设计

```go
// op.go — 新增列角色标记
type columnRole int

const (
    colRoleIdent columnRole = iota // 标识符，应引用
    colRoleExpr                    // 表达式，不引用
)

// where.go — WhereAdder 增加 role 字段
type WhereAdder struct {
    collector whereCollector
    parent    *QueryBuilder
    column    string
    logic     LogicOp
    role      columnRole  // 新增
}
```

#### 2.2 API 变更

```go
// 现有 API —— 行为不变：column 被引用
AndWhere("status").Eq("active")  // → WHERE `status` = ?   ✅
OrWhere("age").Gt(18)            // → WHERE ... OR `age` > ? ✅

// 新增 API —— column 被视为表达式，不引用
AndWhereExpr("YEAR(created_at)").Eq(2024)
// → WHERE YEAR(created_at) = ?    ✅

AndWhereExpr("UPPER(name)").Eq("ALICE")
// → WHERE UPPER(name) = ?         ✅

// HAVING 中：
Having(func(g *GroupBuilder) {
    g.AndWhereExpr("SUM(amount)").Gt(1000)
})
// → HAVING SUM(amount) > ?        ✅
```

#### 2.3 GroupBuilder 同步

```go
func (g *GroupBuilder) AndWhereExpr(column string) *WhereAdder {
    return &WhereAdder{
        collector: &groupAdapter{g},
        column:    column,
        logic:     LogicAnd,
        role:      colRoleExpr,
    }
}

func (g *GroupBuilder) OrWhereExpr(column string) *WhereAdder {
    return &WhereAdder{
        collector: &groupAdapter{g},
        column:    column,
        logic:     LogicOr,
        role:      colRoleExpr,
    }
}
```

#### 2.4 WhereAdder 终端方法改动（关键实现细节）

每个终端方法（`.Eq()`、`.Gt()`、`.In()` 等）内部根据 `role` 选择调用 `addWhere` 或 `addWhereExpr`：

```go
// whereCollector 接口新增一个方法
type whereCollector interface {
    addWhere(col string, op Op, val any, logic LogicOp)
    addWhereExpr(col string, op Op, val any, logic LogicOp) // 新增
    // ... 其余方法不变
}

// WhereAdder 内部统一转发
func (w *WhereAdder) Eq(val any) *QueryBuilder {
    if w.role == colRoleExpr {
        w.collector.addWhereExpr(w.column, OpEq, val, w.logic)
    } else {
        w.collector.addWhere(w.column, OpEq, val, w.logic)
    }
    return w.parent
}
```

`whereKindColumn` 增加 `expr bool` 字段：

```go
type whereKindColumn struct {
    column string
    op     Op
    val    any
    expr   bool // true = 表达式，不引用
}
```

`buildSingleWhere` 根据 `expr` 决定是否引用：

```go
case whereKindColumn:
    if k.expr {
        sql := fmt.Sprintf("%s %s %s", k.column, k.op, b.Placeholder(*idx))
    } else {
        sql := fmt.Sprintf("%s %s %s", b.QuoteIdent(k.column), k.op, b.Placeholder(*idx))
    }
    *idx++
    return sql, []any{k.val}
```

#### 2.5 覆盖的条件类型

函数表达式同样需要覆盖以下条件类型：

| 条件 | 标识符 API | 表达式 API |
|:-----|:-----------|:-----------|
| `col = ?` | `AndWhere("col").Eq(v)` | `AndWhereExpr("col").Eq(v)` |
| `col > ?` | `AndWhere("col").Gt(v)` | `AndWhereExpr("col").Gt(v)` |
| `col IN (?, ?)` | `AndWhere("col").In(v...)` | `AndWhereExpr("col").In(v...)` |
| `col IS NULL` | `AndWhere("col").IsNull()` | `AndWhereExpr("col").IsNull()` |
| `col BETWEEN ? AND ?` | `AndWhere("col").Between(l,h)` | `AndWhereExpr("col").Between(l,h)` |
| `col = (SELECT ...)` | `AndWhere("col").EqSubquery(s)` | `AndWhereExpr("col").EqSubquery(s)` |
| `col IN (SELECT ...)` | `AndWhere("col").InSubquery(s)` | `AndWhereExpr("col").InSubquery(s)` |
| 列引用 `col = other.col` | `AndWhere("col").EqCol(c)` | `AndWhereExpr("col").EqCol(c)` |

每个终端方法加 `role` 判断分支（约 30 个终端方法 × 2 行 = 60 行增量）。

#### 2.6 优点

| 维度 | 评价 |
|:-----|:-----|
| **Bug 修复** | ✅ 精准修复函数表达式引用问题 |
| **哲学一致** | ✅ 符合 graft "不搞表达式系统"——没有引入表达式 DSL |
| **直观性** | ✅ `AndWhereExpr` 语义清晰：`Expr` = 原始表达式 |
| **向后兼容** | ✅ 现有 `AndWhere` / `OrWhere` 行为不变 |
| **测试影响** | ✅ 仅新增测试，现有测试无需修改 |
| **GroupBuilder** | ✅ 同步新增，HAVING 场景一并覆盖 |

#### 2.7 缺点

| 维度 | 评价 |
|:-----|:-----|
| **API 面** | 新增 4 个工厂方法（AndWhereExpr/OrWhereExpr × QueryBuilder/GroupBuilder） |
| **终端方法** | 每个终端方法需加 `role` 判断分支 |
| **接口扩展** | `whereCollector` 需要新增 `addWhereExpr` 方法 |

---

### 方案 B：自动检测启发式

在 `buildSingleWhere` 中检测 `column` 字符串是否包含 `()`，若是则不引用。

```go
func isFunctionExpr(s string) bool {
    return strings.ContainsAny(s, "()")
}
```

#### 影响面

```sql
AndWhere("status").Eq("active")           -- `status` = ?       ✅ 不变
AndWhere("YEAR(created_at)").Eq(2024)     -- YEAR(created_at) = ? ✅ 修复
AndWhere("SUM(amount)").Gt(1000)          -- SUM(amount) > ?    ✅ 修复
AndWhere("users.id").Eq(1)                -- users.id = ?       ❌ 不再引用
```

最后一个用例是**退化**：`users.id` 不含 `()`，但它是嵌套标识符而非简单列名。

#### 不推荐理由

| 问题 | 说明 |
|:-----|:-----|
| **启发式不可靠** | `users.id` 等合格列名、预引用列名 `"col"` 等边缘情况 |
| **用户不可控** | 列名是否引用取决于字符串内容，用户无法显式控制 |
| **调试困难** | 同样的输入格式在不同场景下行为不同 |

---

### 方案 C：统一列引用 + Raw 逃生舱

在所有位置统一引用列名，新增 `*Raw` 方法用于传递表达式。

```go
Select("id", "name")             // → SELECT `id`, `name`  (改为引用)
SelectRaw("COUNT(*) AS cnt")     // → SELECT COUNT(*) AS cnt (已有)
GroupBy("dept")                  // → GROUP BY `dept`       (改为引用)
GroupByRaw("YEAR(created_at)")   // → GROUP BY YEAR(created_at) (新增)
```

#### 不推荐理由

| 维度 | 评价 |
|:-----|:-----|
| **破坏性** | 💥 `Select()` / `GroupBy()` 行为变更，~15 个测试需更新 |
| **哲学冲突** | graft 明确 `Select()` 参数是"原始 SQL 片段"——这是设计，不是疏忽 |
| **已否决** | 7 号方案已分析并否决了此方案 |

---

### 方案 D（推荐）：混合方案 — 分阶段实施

汲取各方案的优点，分阶段实施，最小破坏性。

```
Phase 1 (优先 — 修复 Bug)
  引入 AndWhereExpr / OrWhereExpr
  修复函数表达式引用 Bug，不破坏任何现有行为

Phase 2 (可选 — 统一列引用)
  为 Select / GroupBy 新增 *Ident() 引用版本
  让有引用需求的用户可以选择引用列名

Phase 3 (不做 — HAVING 增强)
  Phase 1 的 AndWhereExpr 已覆盖 HAVING 场景
```

---

## 三、Phase 1 详细设计（修复 Bug）

### 3.1 涉及文件

| 文件 | 改动 |
|:-----|:-----|
| `op.go` | 新增 `columnRole` 类型 |
| `where.go` | WhereAdder + GroupBuilder 新增 `*Expr` 方法，`buildSingleWhere` 判断 `expr` |
| `builder.go` | QueryBuilder 新增 `addWhereExpr` 方法，QueryBuilder/groupAdapter 实现接口扩展 |
| `graft_test.go` | 新增测试验证 `AndWhereExpr` + HAVING 函数表达式 |

### 3.2 具体实现

#### op.go

```go
// columnRole 标记列名的语义类型。
type columnRole int

const (
    colRoleIdent columnRole = iota // 标识符 — 需 QuoteIdent 引用
    colRoleExpr                    // 表达式 — 不引用，原样输出
)
```

#### where.go — WhereAdder 扩展

```go
// WhereAdder 增加 role 字段
type WhereAdder struct {
    collector whereCollector
    parent    *QueryBuilder
    column    string
    logic     LogicOp
    role      columnRole  // 新增
}

// QueryBuilder 入口
func (qb *QueryBuilder) AndWhereExpr(column string) *WhereAdder {
    return &WhereAdder{
        collector: qb, parent: qb,
        column: column, logic: LogicAnd, role: colRoleExpr,
    }
}

func (qb *QueryBuilder) OrWhereExpr(column string) *WhereAdder {
    return &WhereAdder{
        collector: qb, parent: qb,
        column: column, logic: LogicOr, role: colRoleExpr,
    }
}
```

#### where.go — whereKindColumn 扩展 + buildSingleWhere

```go
// whereKindColumn 增加 expr 字段
type whereKindColumn struct {
    column string
    op     Op
    val    any
    expr   bool // true = 表达式，不引用
}

// buildSingleWhere 中
case whereKindColumn:
    if k.expr {
        sql = fmt.Sprintf("%s %s %s", k.column, k.op, b.Placeholder(*idx))
    } else {
        sql = fmt.Sprintf("%s %s %s", b.QuoteIdent(k.column), k.op, b.Placeholder(*idx))
    }
    *idx++
    return sql, []any{k.val}
```

#### where.go — GroupBuilder 入口

```go
func (g *GroupBuilder) AndWhereExpr(column string) *WhereAdder {
    return &WhereAdder{
        collector: &groupAdapter{g}, column: column,
        logic: LogicAnd, role: colRoleExpr,
    }
}

func (g *GroupBuilder) OrWhereExpr(column string) *WhereAdder {
    return &WhereAdder{
        collector: &groupAdapter{g}, column: column,
        logic: LogicOr, role: colRoleExpr,
    }
}
```

#### whereCollector 接口 + 实现

```go
// whereCollector 增加 addWhereExpr
type whereCollector interface {
    addWhere(col string, op Op, val any, logic LogicOp)
    addWhereExpr(col string, op Op, val any, logic LogicOp) // 新增
    // ... 其余方法不变
}

// QueryBuilder 实现
func (qb *QueryBuilder) addWhere(col string, op Op, val any, logic LogicOp) {
    qb.wheres = append(qb.wheres, whereGroup{
        logic: logic,
        kind:  whereKindColumn{col, op, val, false},
    })
}

func (qb *QueryBuilder) addWhereExpr(col string, op Op, val any, logic LogicOp) {
    qb.wheres = append(qb.wheres, whereGroup{
        logic: logic,
        kind:  whereKindColumn{col, op, val, true},
    })
}

// groupAdapter 实现
func (a *groupAdapter) addWhere(col string, op Op, val any, logic LogicOp) {
    a.group.groups = append(a.group.groups, whereGroup{
        logic: logic, kind: whereKindColumn{col, op, val, false},
    })
}

func (a *groupAdapter) addWhereExpr(col string, op Op, val any, logic LogicOp) {
    a.group.groups = append(a.group.groups, whereGroup{
        logic: logic, kind: whereKindColumn{col, op, val, true},
    })
}
```

#### WhereAdder 终端方法

每个方法增加 role 判断。以 Eq/Gt/In 为例：

```go
func (w *WhereAdder) Eq(val any) *QueryBuilder {
    if w.role == colRoleExpr {
        w.collector.addWhereExpr(w.column, OpEq, val, w.logic)
    } else {
        w.collector.addWhere(w.column, OpEq, val, w.logic)
    }
    return w.parent
}

func (w *WhereAdder) In(vals ...any) *QueryBuilder {
    if len(vals) == 0 {
        return w.parent
    }
    if w.role == colRoleExpr {
        w.collector.addWhereInExpr(w.column, vals, false, w.logic)
    } else {
        w.collector.addWhereIn(w.column, vals, false, w.logic)
    }
    return w.parent
}
```

**注意**：此方案要求 `whereCollector` 接口为每种条件类型都增加对应的 `addWhere*Expr` 变体（In, IsNull, Between, Subquery, InSubquery, ColumnRef）。理由是 `Expr` 修饰的列也可能用于 IN、BETWEEN 等条件。

完整新增接口方法列表（whereCollector + 2 个实现 × 6 个条件类型）：

| 方法 | 用途 |
|:-----|:-----|
| `addWhereExpr(col, op, val, logic)` | 值条件 `col = ?` |
| `addWhereExprIn(col, vals, negated, logic)` | `col IN (?,?)` |
| `addWhereExprIsNull(col, negated, logic)` | `col IS NULL` |
| `addWhereExprBetween(col, low, high, logic)` | `col BETWEEN ? AND ?` |
| `addWhereExprSubquery(col, sub, op, logic)` | `col = (SELECT ...)` |
| `addWhereExprInSubquery(col, sub, logic)` | `col IN (SELECT ...)` |
| `addWhereExprColumnRef(col, op, refCol, logic)` | `col = other.col` |

总计 **7 个接口方法 × 3（接口 + QueryBuilder + groupAdapter）= 21 个方法定义**。

### 3.3 测试验证

新增测试用例（约 12 个）：

| 测试 | 场景 |
|:-----|:-----|
| `TestAndWhereExpr` | 基本 expr 条件 (MySQL) |
| `TestAndWhereExprPostgres` | Postgres expr 条件 |
| `TestAndWhereExprMssql` | MSSQL expr 条件 |
| `TestHavingExpr` | HAVING 中函数表达式 |
| `TestWhereExprWithIn` | IN 条件 + 表达式列 |
| `TestWhereExprWithBetween` | BETWEEN + 表达式列 |
| `TestWhereExprWithIsNull` | IS NULL + 表达式列 |
| `TestWhereExprWithSubquery` | 子查询 + 表达式列 |
| `TestWhereExprMixed` | 标识符+表达式混用 |
| `TestGroupBuilderExpr` | GroupBuilder 中 expr |
| `TestHavingMultipleExpr` | 多个 Having + 表达式混用 |
| `TestExprInSubquery` | 表达式列 IN 子查询 |

### 3.4 风险分析

| 风险 | 级别 | 缓解措施 |
|:-----|:-----|:---------|
| whereCollector 接口扩展破坏外部实现 | **低** | whereCollector 是内部接口（小写），外部无法实现 |
| 终端方法遗漏 role 判断 | **中** | 代码审查 + 测试覆盖所有条件类型 |
| REGRESSION：现有 AndWhere 行为改变 | **低** | `colRoleIdent` 是默认值，现有路径不变 |

---

## 四、Phase 2 详细设计（统一列引用 — 可选）

### 4.1 背景说明

Phase 2 解决"不一致"问题。当前 SELECT / GROUP BY 不引用列名，WHERE / ORDER BY 引用列名。Phase 2 新增引用版本 API，让有引用需求的用户可以选择。

**核心约束**：不改变现有 API 的默认行为，新增 `SelectIdent()` / `GroupByIdent()`。

### 4.2 SELECT 列的 `AS` 别名问题

`SelectIdent()` 的列参数字符串包含三种形态：

| 形态 | 示例 | 期望引用行为 |
|:-----|:-----|:------------|
| **简单标识符** | `"id"`, `"name"`, `"dept"` | ✅ 应引用为 `` `id` `` |
| **合格标识符** | `"d.name"`, `"users.id"` | ✅ 应引用为 `` `d`.`name` `` |
| **表达式** | `"COUNT(*) AS cnt"` | ✅ 表达式部分不引用，AS 后别名可引用 |
| **表达式别名** | `"name AS username"` | ✅ 左列引用 + 右别名引用 |
| **合格标识符别名** | `"d.name AS dept_name"` | ✅ 左合格引用 + 右别名引用 |

关键在于 **`AS` 后的别名也是标识符**，理论上也需要引用保护。

### 4.3 `quoteColumnExpr` 引用规则

#### 4.1 引入 `quoteColumnExpr` 统一函数

```go
// builder.go — 新增统一的列引用函数

// quoteColumnExpr 对 SELECT 列做智能引用。
// 处理规则：
//   1. 若含 " AS " 关键字 → 分别处理左右两侧
//   2. 若含 "." → 用 quoteQualifiedColumn 分段引用
//   3. 若为简单标识符 → 用 QuoteIdent 引用
//   4. 否则 → 原样输出（表达式）
func quoteColumnExpr(b Backend, col string) string {
    col = strings.TrimSpace(col)

    // 规则 1: 处理 "expr AS alias"
    if asIdx := findASKeyword(col); asIdx >= 0 {
        left := strings.TrimSpace(col[:asIdx])
        right := strings.TrimSpace(col[asIdx+4:]) // 跳过 " AS "
        return quoteIdentPart(b, left) + " AS " + quoteIdentPart(b, right)
    }

    return quoteIdentPart(b, col)
}

// quoteIdentPart 引用单个列元素（或保持表达式原样）
func quoteIdentPart(b Backend, s string) string {
    // 规则 2: 合格标识符 "t.col"
    if strings.Contains(s, ".") {
        return quoteQualifiedColumn(b, s) // 现有函数，逐段引用
    }
    // 规则 3: 简单标识符
    if isSimpleIdent(s) {
        return b.QuoteIdent(s)
    }
    // 规则 4: 表达式，原样输出
    return s
}

// findASKeyword 查找 " AS " 关键字（大小写不敏感，空格分隔）。
// 要求 " AS " 两端都有空格或字符串边界，避免误匹配列名中的 "as"。
func findASKeyword(s string) int {
    upper := strings.ToUpper(s)
    // 精确匹配 " AS "（空格 + AS + 空格），保证关键字语义
    for i := 0; i <= len(upper)-4; i++ {
        if upper[i:i+4] == " AS " {
            return i
        }
    }
    return -1
}
```

#### 4.2 引用行为预览

| 输入 | `isSimpleIdent` | `Contains(".")` | `findASKeyword` | 输出 (MySQL) |
|:-----|:----------------|:----------------|:----------------|:-------------|
| `"id"` | true | false | -1 | `` `id` `` |
| `"d.name"` | false | true | -1 | `` `d`.`name` `` |
| `"COUNT(*)"` | false | false | -1 | `COUNT(*)` |
| `"COUNT(*) AS cnt"` | false | false | 9 | `COUNT(*) AS cnt` |
| `"name AS username"` | — | — | 4 | `` `name` AS `username` `` |
| `"d.name AS dept_name"` | — | — | 6 | `` `d`.`name` AS `dept_name` `` |
| `"MAX(amount) AS max"` | — | — | 11 | `MAX(amount) AS max` |
| `"uid"` | true | false | -1 | `` `uid` `` |

**注意**：

1. `"COUNT(*) AS cnt"` — 左侧 `isSimpleIdent("COUNT(*)")` = false → 原样；右侧 `isSimpleIdent("cnt")` = true → `` `cnt` ``。结果 `COUNT(*) AS \`cnt\``。但实际 SQL 中别名极少需要引用（开发者自定义），所以这也正确。

2. `"name AS username"` — 两侧都引用，结果 `` `name` AS `username` ``。这是最安全的做法。

### 4.4 API 设计

#### 路径 A（推荐）：工厂函数变体

```go
Select("id", "name")              // SELECT id, name  (原始语义，不变)
SelectIdent("id", "name")         // SELECT `id`, `name`  (引用列名)
SelectIdent("d.name AS dept")     // SELECT `d`.`name` AS `dept`  (合格标识符 + 别名)
SelectIdent("COUNT(*) AS cnt")    // SELECT COUNT(*) AS `cnt`  (表达式 + 引用别名)
SelectRaw("COUNT(*) AS cnt")      // SELECT COUNT(*) AS cnt  (已有，全原始)

GroupBy("dept")                   // GROUP BY dept  (原始语义，不变)
GroupByIdent("dept")              // GROUP BY `dept`  (引用列名)
GroupByIdent("d.name")            // GROUP BY `d`.`name`  (合格标识符引用)
```

#### 路径 B：链式方法（备选）

```go
Select("id", "name").From("users").QuoteColumns()
```

### 4.5 推荐：路径 A

理由：
- 意图在构建链起点就明确
- 与 `SelectRaw` 模式一致（不同的工厂方法 = 不同的语义）
- 不影响链式中间过程

```go
// QueryBuilder 新增字段
quoteColumns bool
quoteGroupBy bool

// 构建 SELECT 列
if qb.quoteColumns {
    for i, col := range qb.columns {
        if i > 0 { sb.WriteString(", ") }
        sb.WriteString(quoteColumnExpr(b, col))
    }
} else {
    // 当前行为：透传
    for i, col := range qb.columns {
        if i > 0 { sb.WriteString(", ") }
        sb.WriteString(col)
    }
}
```

### 4.6 `isSimpleIdent` 定义

与 7 号方案一致：

```go
func isSimpleIdent(s string) bool {
    if s == "" { return false }
    for i, c := range s {
        switch {
        case c >= 'a' && c <= 'z':
        case c >= 'A' && c <= 'Z':
        case c >= '0' && c <= '9':
            if i == 0 { return false }
        case c == '_':
        default:
            return false
        }
    }
    return true
}
```

### 4.7 GROUP BY 列引用

`GroupByIdent` 不需要 `AS` 处理（GROUP BY 语法不支持 `AS`），但需要支持合格标识符：

```go
func (qb *QueryBuilder) GroupByIdent(columns ...string) *QueryBuilder {
    qb.groupBy = columns
    qb.groupByQuote = true
    return qb
}

// 构建时
if len(qb.groupBy) > 0 {
    sb.WriteString(" GROUP BY ")
    for i, col := range qb.groupBy {
        if i > 0 { sb.WriteString(", ") }
        if qb.groupByQuote {
            sb.WriteString(quoteIdentPart(b, col))
        } else {
            sb.WriteString(col)
        }
    }
}
```

### 4.8 测试变更

| 测试 | 验证内容 |
|:-----|:---------|
| `TestSelectIdent` | 简单列名引用 (MySQL/Postgres/MSSQL) |
| `TestSelectIdentQualified` | 合格标识符 `` `d`.`name` `` |
| `TestSelectIdentWithAlias` | 别名引用 `` `name` AS `username` `` |
| `TestSelectIdentQualifiedAlias` | 合格+别名 `` `d`.`name` AS `dept` `` |
| `TestSelectIdentExprAlias` | 表达式+别名 `COUNT(*) AS \`cnt\`` |
| `TestSelectIdentExpr` | 纯表达式不引用 `MAX(amount)` |
| `TestGroupByIdent` | GROUP BY 列引用 |
| `TestGroupByIdentQualified` | GROUP BY 合格标识符 |
| 现有测试 | **不修改** — `Select()` / `GroupBy()` 行为不变 |

---

## 五、关于 AS 别名交叉验证的讨论

### 5.1 问题的本质

引入 `SelectIdent` 和 `AS` 别名支持后，用户可能写出以下代码：

```go
// 有隐患的写法
SelectIdent("id AS user_id").From("users").
    AndWhere("user_id").Eq(1)  // ← WHERE 中使用了 SELECT 别名
    Build()
```

问题是：**graft 是否有责任在 build 时检测这类"SELECT 别名在 WHERE 中误用"的问题？**

### 5.2 SQL 求值顺序与别名可见性

SQL 的**逻辑求值顺序**是：

```
FROM / JOIN  →  WHERE  →  GROUP BY  →  HAVING  →  SELECT  →  ORDER BY
                  ↑                                         ↑
            别名不可见                                 别名可见（仅 HAVING/ORDER BY）
```

核心事实：
| 子句 | SELECT 别名可见？ | 说明 |
|:-----|:-----------------|:-----|
| WHERE | ❌ 标准 SQL 不可见 | WHERE 在 SELECT 之前执行 |
| JOIN ON | ❌ 不可见 | ON 在 WHERE 之前 |
| GROUP BY | ❌ 不可见 | GROUP BY 在 SELECT 之前 |
| HAVING | ✅ 标准 SQL 可见 | HAVING 在 SELECT 之后求值 |
| ORDER BY | ✅ 标准 SQL 可见 | ORDER BY 在 SELECT 之后求值 |
| 子查询/CTE | ❌ 不可见 | 独立的 SELECT 作用域 |

但**数据库实现有差异**：

```sql
-- MySQL: ✅ 允许 WHERE 引用 SELECT 别名（非标准扩展）
SELECT id AS user_id FROM users WHERE user_id = 1;

-- Postgres: ❌ 拒绝（标准行为）
SELECT id AS user_id FROM users WHERE user_id = 1;
-- ERROR: column "user_id" does not exist

-- HAVING/ORDER BY: 所有主流数据库都允许
SELECT id AS user_id FROM users ORDER BY user_id;       -- ✅
SELECT COUNT(*) AS cnt FROM users GROUP BY dept HAVING cnt > 5;  -- ✅
```

### 5.3 方案评估

#### 方案 A：不做验证（推荐）

graft 保持轻量，**不追踪 SELECT 别名，不做交叉验证**。

```go
// 用户写什么，graft 就生成什么
SelectIdent("id AS user_id").From("users").
    AndWhere("user_id").Eq(1)
// 生成: SELECT `id` AS `user_id` FROM `users` WHERE `user_id` = ?
// 这个 SQL 在 MySQL 中能执行，在 Postgres 中会报错 —— 这是数据库的行为，不是 graft 的责任
```

| 维度 | 评价 |
|:-----|:-----|
| **哲学一致** | ✅ graft 是 SQL 字符串构建器，不是 SQL 校验器 |
| **实现复杂度** | ✅ 零额外代码 |
| **维护成本** | ✅ 无 |
| **误报风险** | ✅ 无（不做就不出错） |
| **用户教育** | ⚠️ 用户需了解 SQL 别名可见性规则 |

#### 方案 B：Build 时 panic 验证

在 `buildSelectBody` 中，收集 SELECT 别名列表，然后在 build WHERE/GROUP BY/JOIN 时检查引用的列名是否与别名冲突。

```go
// QueryBuilder 新增字段
selectAliases map[string]string // alias → original column name

// 构建 SELECT 时填充
// 构建 WHERE 时校验
```

**不推荐理由**：

| 维度 | 评价 |
|:-----|:-----|
| **破坏性扩展** | 💥 现有合法代码可能 panic（如 MySQL 用户依赖别名在 WHERE 中可用） |
| **跨数据库不可靠** | MySQL 允许 WHERE 别名，Postgres 不允许 — graft 以哪个为准？ |
| **误报 1** | `SELECT id AS user_id FROM users u JOIN orders ON u.id = orders.user_id` — `user_id` 是 `orders` 表的真列名，不是别名引用 |
| **误报 2** | `SELECT id AS status FROM users WHERE status = 'active'` — `status` 可能是表的真实列名 |
| **解析不准** | WHERE 中的列名可能是函数参数、子查询、字符串字面量等，无法可靠区分 |
| **性能开销** | 每个 Build 都做别名收集 + 交叉匹配 |
| **scope 爆炸** | 子查询的别名不对外层可见，CTE 的别名对本查询可见，作用域规则复杂 |

#### 方案 C：WithIdent 持久化列映射（放弃）

```go
// 用户主动告知列的真实名称
SelectIdent("id AS user_id").WithIdent("id", "user_id")
```

**不推荐理由**：
- 用户使用 `SelectIdent` 就是图方便，再加 `WithIdent` 违背直觉
- 引入"元数据"概念，膨胀 API 面

### 5.4 最终决策：不做验证

| 决策 | 选择 | 理由 |
|:-----|:-----|:------|
| AS 别名交叉验证 | **不做** | 哲学冲突、实现复杂、误报风险高、数据库语义差异 |
| 与 plan 的关系 | `SelectIdent` 只是引用增强，不引入列元数据 | 保持 graft "SQL 字符串骨架" 的纯粹性 |

**用户教育预期**：
1. WHERE 中始终使用表的原始列名（SQL 标准行为）
2. HAVING/ORDER BY 中可以使用 SELECT 别名（标准允许）
3. 如果跨数据库，避免在 WHERE 中使用 SELECT 别名

graft 的角色是**忠实地构建 SQL 字符串**，而不是替用户判断 SQL 语义是否正确。用户写的 `AndWhere("user_id")`，graft 就生成 `` WHERE `user_id` ``。

---

## 七、Phase 3 评估（HAVING 增强 — 不做）

### 7.1 Phase 1 后 HAVING 的场景覆盖

```go
// 以下写法在 Phase 1 后都能正常工作：
Having(func(g *GroupBuilder) {
    g.AndWhereExpr("SUM(amount)").Gt(1000)
    g.AndWhereExpr("COUNT(DISTINCT o.id)").Gt(5)
    g.OrWhereExpr("AVG(o.score)").Gte(90)
    g.AndWhereExpr("MIN(o.date)").Between(start, end)
})
// 所有函数表达式通过 Expr 变体处理 ✅
```

### 7.2 不做聚合函数辅助 API

不推荐引入 `HavingSum("amount").Gt(1000)` 这类辅助方法：

| 理由 | 说明 |
|:-----|:-----|
| **哲学冲突** | graft 明确"不搞表达式系统" |
| **收益有限** | 只是把 `"SUM(amount)"` 换成 `HavingSum("amount")` |
| **组合爆炸** | COUNT/SUM/AVG/MIN/MAX + DISTINCT + 嵌套，辅助方法覆盖不全 |
| **与 Expr 一致** | `AndWhereExpr` 已提供统一的入口 |

---

## 八、实施路径与工作量

### 6.1 阶段依赖图

```
Phase 1 (Bug 修复)
  │  独立可发布，无外部依赖
  │
  ├──► 发布 v0.5.0
  │
  └──► Phase 2 (统一列引用)
       可选，独立于 Phase 1
       └──► 发布 v0.6.0 (可选)

Phase 3 (HAVING 增强)
  不做 — Phase 1 已覆盖
```

### 6.2 工作量评估

| 阶段 | 文件改动 | 新增代码 | 新增测试 | 预计工时 |
|:-----|:---------|:---------|:---------|:---------|
| Phase 1 | `op.go`, `where.go`, `builder.go`, `graft_test.go` | ~150 行 | ~12 个 | 2-3 小时 |
| Phase 2 | `builder.go`, `graft_test.go` | ~80 行 | ~3 个 | 1 小时 |

---

## 九、参考来源

- `where.go:15-19` — whereKindColumn 定义 [高]
- `where.go:452-458` — buildSingleWhere 中 whereKindColumn 引用逻辑 [高]
- `builder.go:340-343` — GroupBy 方法 [高]
- `builder.go:345-350` — Having 方法 [高]
- `builder.go:551-562` — GROUP BY / HAVING 构建 [高]
- `where.go:93-104` — whereCollector 接口 [高]
- `docs/7-SELECT-列引用策略方案.md` — 列引用分析 [中]
- `graft_test.go:524-535` — TestHaving [高]
- `graft_test.go:821-830` — TestMultipleHavingAppends [高]

---

## 十、决策清单

| 决策 | 选择 | 理由 |
|:-----|:-----|:------|
| 如何修复函数表达式 Bug？ | **Phase 1: 引入列角色类型** | 精准修复、零回归、哲学一致 |
| 自动检测 vs 显式 API？ | **显式 API (AndWhereExpr)** | 用户可控，无启发式不可靠问题 |
| SELECT 列是否改为默认引用？ | **不改** (7 号方案已决策) | 保持原始 SQL 片段的语义 |
| 是否需要 `SelectIdent`？ | **Phase 2 可选** | 有引用需求的用户可选择使用 |
| 是否需要聚合函数辅助方法？ | **不做 (Phase 3 放弃)** | Phase 1 Expr 已覆盖，哲学冲突 |
| 是否需要 `ROLLUP`/`CUBE`？ | **不做** | 可通过透传字符串实现 |
