# Go SQLQueryBuilder 设计备忘

> 轻量多后端动态 SQL 查询构建器，Go 语言版本
> 设计日期：2026-06-11
> 对应 Rust 版：`SQLQueryBuilder-Design-Memo.md`

---

## 目录

1. [设计哲学](#1-设计哲学)
2. [整体架构](#2-整体架构)
3. [Backend 接口](#3-backend-接口)
4. [Builder 核心](#4-builder-核心)
5. [WhereAdder（条件构建器）](#5-whereadder条件构建器)
6. [GroupBuilder（括号分组）](#6-groupbuilder括号分组)
7. [JOIN](#7-join)
8. [INSERT / BULK INSERT](#8-insert--bulk-insert)
9. [UPDATE](#9-update)
10. [DELETE](#10-delete)
11. [子查询](#11-子查询)
12. [Build 内部实现（参数索引递推）](#12-build-内部实现参数索引递推)
13. [实际完整示例](#13-实际完整示例)
14. [vs goqu 的对比](#14-vs-goqu-的对比)
15. [安全底线](#15-安全底线)
16. ["没做" 的深思](#16-没做-的深思)
17. [API 速查表](#17-api-速查表)

---

## 1. 设计哲学

### 核心理念

- **"SQL 字符串骨架 + 参数填充"**：所有用户输入走 `[]any`，SQL 字符串只含关键字、标识符、占位符
- 不搞厚重的表达式系统（`Ex{}` / `V()` / `I()` 等），直接 column + value 写 SQL 的直觉
- 可选条件原生支持：`EqOpt` / `LikeOpt` / `When` —— 零值或 nil 自动跳过
- 闭包即括号：`AndGroup(func(g){...})` 直接对应 `AND (...)`，括号层数和代码缩进一致
- 多后端抽象：Backend interface 封装方言差异，`Build(backend)` 时选择

### 设计原则 vs Rust 版

| 维度 | Rust | Go |
|------|------|----|
| 参数类型 | `Param` enum + From trait，编译期强类型 | `any`（`interface{}`），运行时检查 |
| 方言抽象 | `Backend trait`（静态派发） | `Backend` interface（动态派发） |
| 链式调用 | 值传递 consume-and-return | 指针接收者 `*QueryBuilder` |
| 闭包分组 | `\|g\| g.or_where(...)` move 语义 | `func(*GroupBuilder)` 引用传递 |
| 类型安全 | enum + From 转化 | any + build 时类型断言检查 |
| 学习成本 | 中（Rust 自身复杂度） | 低（看 SQL 就能猜到 API） |

**核心不变**：参数全部独立收集，不拼进 SQL 字符串。

---

## 2. 整体架构

```
┌──────────────────────────────────┐
│          QueryBuilder            │  ← 核心，与后端无关
│  columns / from / wheres / joins │
│  setClauses / insertRows / ctes  │
│  args: []any（参数收集）         │
└───────────┬──────────────────────┘
            │ .Build(backend)
            ▼
┌──────────────────────────────────┐
│         Backend (interface)      │  ← 各方言实现
│  Placeholder(i int) string       │
│  QuoteIdent(name) string         │
│  LimitOffset(limit, offset)      │
│  Returning(columns) *string      │
│  OnConflict(...) string          │
└───────────┬──────────────────────┘
            │
 ┌──────────┼──────────┬───────────┐
 ▼          ▼          ▼           ▼
Postgres   MySQL     MSSQL      SQLite
($1, $2)   (?, ?)   (@p1)       (?, ?)
```

### 使用方式

```go
import "github.com/xxx/graft"

// 传 backend
sql, args := graft.Select("id", "name").
    From("users").
    AndWhere("status").Eq("active").
    Build(graft.Postgres)

// 默认 MySQL（? 占位符）
sql, args := graft.Select("*").
    From("orders").
    Build()

// 传 MSSQL
sql, args := graft.Select("*").
    From("users").
    Limit(10).Offset(20).
    Build(graft.Mssql)
```

---

## 3. Backend 接口

```go
type Backend interface {
    // 第 i 个参数的占位符（1-indexed）
    // Postgres: "$1"，MySQL: "?"，MSSQL: "@p1"，SQLite: "?"
    Placeholder(i int) string

    // 引用标识符
    // Postgres/SQLite: `"name"`，MySQL: "`name`"，MSSQL: "[name]"
    QuoteIdent(name string) string

    // LIMIT / OFFSET 子句
    // Postgres/MySQL/SQLite: "LIMIT x OFFSET y"
    // MSSQL: "OFFSET x ROWS FETCH NEXT y ROWS ONLY"
    LimitOffset(limit, offset *int) string

    // RETURNING 子句
    // 返回 nil 表示不支持（MySQL/SQLite），build 时会拆成多语句
    Returning(columns []string) *string
    // Postgres: "RETURNING col1, col2"
    // MSSQL:    "OUTPUT INSERTED.col1, INSERTED.col2"

    // ON CONFLICT / UPSERT
    // Postgres: "ON CONFLICT (col) DO UPDATE SET ..."
    // MySQL:    "ON DUPLICATE KEY UPDATE ..."
    // MSSQL:    返回空字符串，builder 转为 MERGE
    OnConflict(columns []string, action ConflictAction, set []SetClause) string
}

// 内置 Backend 实（全局单例）
var (
    Postgres Backend = &postgresBackend{}
    Mysql    Backend = &mysqlBackend{}
    MariaDB  Backend = &mysqlBackend{}     // 基本复用 MySQL
    Mssql    Backend = &mssqlBackend{}
    Sqlite   Backend = &sqliteBackend{}
)
```

### Backend 选择逻辑

```go
func (qb *QueryBuilder) Build(backend ...Backend) (string, []any) {
    b := Mysql // 默认：MySQL/?
    if len(backend) > 0 {
        b = backend[0]
    }
    // ...构建...
}
```

---

## 4. Builder 核心

### QueryBuilder 结构体

```go
type QueryBuilder struct {
    backend Backend // 不存储，Build 时传入

    // SELECT
    selectMode bool
    columns    []string
    from       string
    fromAlias  string
    joins      []joinClause
    wheres     []whereGroup
    orderBy    []orderByClause
    groupBy    []string
    having     []whereGroup
    limitVal   *int
    offsetVal  *int

    // INSERT
    insertMode  bool
    insertTable string
    insertCols  []string
    insertRows  [][]any
    returning   []string
    conflict    *conflictClause

    // UPDATE
    updateMode bool
    updateTable string
    setClauses  []setClause

    // DELETE
    deleteMode  bool
    deleteTable string

    // CTE
    ctes []cteNode
}

// ─── 工厂方法 ───

func Select(columns ...string) *QueryBuilder {
    return &QueryBuilder{selectMode: true, columns: columns}
}

func InsertInto(table string) *QueryBuilder {
    return &QueryBuilder{insertMode: true, insertTable: table}
}

func Update(table string) *QueryBuilder {
    return &QueryBuilder{updateMode: true, updateTable: table}
}

func DeleteFrom(table string) *QueryBuilder {
    return &QueryBuilder{deleteMode: true, deleteTable: table}
}
```

### 链式调用约定

所有方法返回 `*QueryBuilder`，指针接收者，无 clone 开销：

```go
func (qb *QueryBuilder) From(table string) *QueryBuilder {
    qb.from = table
    return qb
}

func (qb *QueryBuilder) Limit(n int) *QueryBuilder {
    qb.limitVal = &n
    return qb
}

// ...
```

### 条件守卫

```go
// When 仅在 cond 为 true 时执行闭包
func (qb *QueryBuilder) When(cond bool, fn func(*QueryBuilder) *QueryBuilder) *QueryBuilder {
    if cond {
        return fn(qb)
    }
    return qb
}

// 使用
q := Select("*").From("users").
    When(name != "", func(q *QueryBuilder) *QueryBuilder {
        return q.AndWhere("name").Like(name)
    }).
    When(len(tags) > 0, func(q *QueryBuilder) *QueryBuilder {
        return q.AndWhere("tag").In(toAnySlice(tags)...)
    })
```

---

## 5. WhereAdder（条件构建器）

这是 `AndWhere("col").Eq(42)` 的中间态——Rust 里 `WhereAdder<T>` 持有 T 所有权，Go 里 `*WhereAdder` 持有 `*QueryBuilder` 引用。

```go
type WhereAdder struct {
    builder *QueryBuilder
    column  string
    logic   LogicOp      // And / Or
}

// ─── 值条件 ───

func (w *WhereAdder) Eq(val any) *QueryBuilder {
    w.builder.wheres = append(w.builder.wheres, whereGroup{
        logic: w.logic,
        kind:  whereKindColumn{w.column, OpEq, val},
    })
    return w.builder
}

func (w *WhereAdder) Neq(val any) *QueryBuilder { ... }
func (w *WhereAdder) Gt(val any) *QueryBuilder  { ... }
func (w *WhereAdder) Gte(val any) *QueryBuilder { ... }
func (w *WhereAdder) Lt(val any) *QueryBuilder  { ... }
func (w *WhereAdder) Lte(val any) *QueryBuilder { ... }
func (w *WhereAdder) Like(val string) *QueryBuilder {
    return w.eqLike(OpLike, val)
}

// ❤️ 动态核心：可选条件，零值/nil 自动跳过

func (w *WhereAdder) EqOpt(val any) *QueryBuilder {
    if isZero(val) { return w.builder }
    return w.Eq(val)
}

func (w *WhereAdder) GteOpt(val any) *QueryBuilder {
    if isZero(val) { return w.builder }
    return w.Gte(val)
}

func (w *WhereAdder) LikeOpt(val *string) *QueryBuilder {
    if val == nil || *val == "" { return w.builder }
    return w.Like(*val)
}

// ─── 辅助：零值判断 ───

func isZero(v any) bool {
    if v == nil { return true }
    switch val := reflect.ValueOf(v); val.Kind() {
    case reflect.String:
        return val.Len() == 0
    case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
        return val.Int() == 0
    case reflect.Float32, reflect.Float64:
        return val.Float() == 0
    case reflect.Slice, reflect.Map:
        return val.Len() == 0
    case reflect.Ptr, reflect.Interface:
        return val.IsNil()
    case reflect.Struct:
        return false // struct 零值不能简单跳过
    }
    return false
}

// ─── IS NULL ───

func (w *WhereAdder) IsNull() *QueryBuilder {
    w.builder.wheres = append(w.builder.wheres, whereGroup{
        logic: w.logic, kind: whereKindIsNull{w.column, false},
    })
    return w.builder
}

func (w *WhereAdder) IsNotNull() *QueryBuilder {
    w.builder.wheres = append(w.builder.wheres, whereGroup{
        logic: w.logic, kind: whereKindIsNull{w.column, true},
    })
    return w.builder
}

// ─── IN ───

func (w *WhereAdder) In(vals ...any) *QueryBuilder {
    if len(vals) == 0 { return w.builder } // ❤️ 跳过空 IN
    w.builder.wheres = append(w.builder.wheres, whereGroup{
        logic: w.logic, kind: whereKindIn{w.column, vals, false},
    })
    return w.builder
}

func (w *WhereAdder) NotIn(vals ...any) *QueryBuilder { ... }

// ─── BETWEEN ───

func (w *WhereAdder) Between(low, high any) *QueryBuilder {
    w.builder.wheres = append(w.builder.wheres, whereGroup{
        logic: w.logic, kind: whereKindBetween{w.column, low, high},
    })
    return w.builder
}

// ─── 子查询 ───

func (w *WhereAdder) InSubquery(sub *QueryBuilder) *QueryBuilder {
    w.builder.wheres = append(w.builder.wheres, whereGroup{
        logic: w.logic, kind: whereKindInSubquery{w.column, sub},
    })
    return w.builder
}

func (w *WhereAdder) EqSubquery(sub *QueryBuilder) *QueryBuilder { ... }

// ─── 列引用（关联子查询）───

func (w *WhereAdder) EqCol(col string) *QueryBuilder {
    w.builder.wheres = append(w.builder.wheres, whereGroup{
        logic: w.logic, kind: whereKindColumnRef{w.column, OpEq, col},
    })
    return w.builder
}

// ─── 原始 SQL 逃生舱 ───

func (w *WhereAdder) Raw(sql string, args ...any) *QueryBuilder {
    w.builder.wheres = append(w.builder.wheres, whereGroup{
        logic: w.logic, kind: whereKindRaw{sql, args},
    })
    return w.builder
}
```

---

## 6. GroupBuilder（括号分组）

```go
type GroupBuilder struct {
    groups []whereGroup
}

// 组内方法，和 QueryBuilder 同样的 API

func (g *GroupBuilder) AndWhere(column string) *WhereAdder {
    return &WhereAdder{builder: groupAdapter{g}, column: column, logic: LogicAnd}
}

func (g *GroupBuilder) OrWhere(column string) *WhereAdder {
    return &WhereAdder{builder: groupAdapter{g}, column: column, logic: LogicOr}
}

func (g *GroupBuilder) AndGroup(fn func(*GroupBuilder)) *GroupBuilder {
    sub := &GroupBuilder{defaultLogic: LogicOr}
    fn(sub)
    g.groups = append(g.groups, whereGroup{
        logic: LogicAnd,
        kind:  whereKindGroup{sub.groups},
    })
    return g
}

func (g *GroupBuilder) OrGroup(fn func(*GroupBuilder)) *GroupBuilder { ... }

// groupAdapter 适配 GroupBuilder 到统一的 whereCollector 接口
type groupAdapter struct {
    group *GroupBuilder
}

func (a groupAdapter) addWhere(col string, op Op, val any, logic LogicOp) {
    a.group.groups = append(a.group.groups, whereGroup{
        logic: logic,
        kind:  whereKindColumn{col, op, val},
    })
}

// 同样实现 inWhere / betweenWhere / ...
```

`WhereAdder` 内部统一调用 `whereCollector` 接口，QueryBuilder 和 GroupBuilder 各自实现：

```go
// Builder 和 GroupBuilder 都实现这个接口
type whereCollector interface {
    addWhere(col string, op Op, val any, logic LogicOp)
    addWhereIn(col string, vals []any, negated bool, logic LogicOp)
    addWhereIsNull(col string, negated bool, logic LogicOp)
    addWhereBetween(col string, low, high any, logic LogicOp)
    addWhereSubquery(col string, sub *QueryBuilder, op SubqueryOp, logic LogicOp)
    addWhereGroup(groups []whereGroup, logic LogicOp)
    addWhereRaw(sql string, args []any, logic LogicOp)
}

func (qb *QueryBuilder) addWhere(col string, op Op, val any, logic LogicOp) {
    qb.wheres = append(qb.wheres, whereGroup{
        logic: logic,
        kind:  whereKindColumn{col, op, val},
    })
}
// ... 其他方法
```

---

## 7. JOIN

### 数据结构

```go
type joinType int

const (
    JoinInner joinType = iota
    JoinLeft
    JoinRight
    JoinFull
    JoinCross
)

type joinClause struct {
    joinType   joinType
    table      string
    alias      string
    conditions []onCondition
}

type onConditionKind int

const (
    onCondEq onConditionKind = iota    // col1 = col2（列引用）
    onCondValue                         // col = ?（值参数化）
    onCondGroup                         // (sub-conditions)
    onCondRaw                           // 原始 SQL 片段
)

type onCondition struct {
    kind   onConditionKind
    logic  LogicOp            // And / Or
    left   string             // 左列名
    right  string             // 右列名（onCondEq 用）
    col    string             // 列名（onCondValue 用）
    val    any                // 参数值（onCondValue 用）
    sub    []onCondition      // 子分组（onCondGroup 用）
    rawSQL string             // 原始 SQL（onCondRaw 用）
    rawVal []any              // 原始参数（onCondRaw 用）
}
```

### Fluent API

基础 JOIN（占 ~85% 的 JOIN 使用）：

```go
graft.Select("id", "name", "d.name AS dept_name").
    From("users").
    Join("departments", "d").                 // INNER JOIN departments AS d
        On("users.dept_id", "d.id").          //   ON users.dept_id = d.id
    LeftJoin("orders", "o").                  // LEFT JOIN orders AS o
        On("users.id", "o.user_id").           //   ON users.id = o.user_id
    Build(Mssql)

// SELECT id, name, d.name AS dept_name
// FROM users
// INNER JOIN departments AS d ON users.dept_id = d.id
// LEFT JOIN orders AS o ON users.id = o.user_id
```

JOIN 类型：

```go
.Join("table", "t")     // → INNER JOIN
.LeftJoin("table", "t") // → LEFT JOIN
.RightJoin("table", "t")// → RIGHT JOIN
.FullJoin("table", "t") // → FULL OUTER JOIN
.CrossJoin("table")     // → CROSS JOIN（无 ON，返回 *QueryBuilder）
```

### JoinOnBuilder（中间态）

所有 JOIN 方法（除 `CrossJoin`）返回 `*JoinOnBuilder`，通过 `On()` 完成第一个条件后返回 `*QueryBuilder`。

```go
type JoinOnBuilder struct {
    builder *QueryBuilder
    joinIdx int
}

func (j *JoinOnBuilder) On(left, right string) *QueryBuilder {
    j.builder.joins[j.joinIdx].conditions = append(
        j.builder.joins[j.joinIdx].conditions,
        onCondition{kind: onCondEq, left: left, right: right},
    )
    return j.builder
}

// AndOn / OrOn 返回 OnCondBuilder 用于参数化条件
func (j *JoinOnBuilder) AndOn(column string) *OnCondBuilder {
    return &OnCondBuilder{
        builder: j.builder,
        joinIdx: j.joinIdx,
        column:  column,
        logic:   LogicAnd,
    }
}

func (j *JoinOnBuilder) OrOn(column string) *OnCondBuilder { ... }

// AndGroup / OrGroup 用于 ON 条件子分组
func (j *JoinOnBuilder) AndGroup(fn func(*OnGroupBuilder)) *QueryBuilder { ... }
func (j *JoinOnBuilder) OrGroup(fn func(*OnGroupBuilder)) *QueryBuilder { ... }
```

`OnCondBuilder`（类似 WhereAdder，结束时返回 `*QueryBuilder`）：

```go
type OnCondBuilder struct {
    builder *QueryBuilder
    joinIdx int
    column  string
    logic   LogicOp
}

func (o *OnCondBuilder) Eq(val any) *QueryBuilder {
    o.builder.joins[o.joinIdx].conditions = append(
        o.builder.joins[o.joinIdx].conditions,
        onCondition{kind: onCondValue, logic: o.logic, col: o.column, val: val},
    )
    return o.builder
}

func (o *OnCondBuilder) Gte(val any) *QueryBuilder { ... }
func (o *OnCondBuilder) Lt(val any) *QueryBuilder  { ... }
// ...更多运算符
```

### 多条件 ON

```go
graft.Select("*").From("users").
    Join("orders", "o").
        On("users.id", "o.user_id").               // 列 = 列
        AndOn("o.status").Eq("active").             // 参数化条件
        AndOn("o.amount").Gte(1000).                // 参数化条件
    Build()

// SELECT * FROM users
// INNER JOIN orders AS o
//   ON users.id = o.user_id AND o.status = ? AND o.amount >= ?
// args: ["active", 1000]
```

### 子查询 JOIN

```go
recent := graft.Select("user_id", "MAX(amount) AS top_amt").
    From("orders").
    GroupBy("user_id")

graft.Select("u.name", "r.top_amt").
    From("users", "u").
    JoinSubquery(recent, "r").
        On("u.id", "r.user_id").
    Build(Postgres)

// SELECT u.name, r.top_amt
// FROM users AS u
// INNER JOIN (SELECT user_id, MAX(amount) AS top_amt FROM orders GROUP BY user_id) AS r
//   ON u.id = r.user_id
```

### CTE JOIN

```go
graft.Select("e.id", "e.name", "t.max_sal").
    From("employees", "e").
    JoinCTE("top_salaries", "t").
        On("e.dept_id", "t.dept_id").
    Build(Mssql)

// SELECT e.id, e.name, t.max_sal
// FROM employees AS e
// INNER JOIN top_salaries AS t ON e.dept_id = t.dept_id
```

### ON 条件分组

```go
graft.Select("*").From("users").
    Join("orders", "o").
        On("users.id", "o.user_id").
        AndGroup(func(og *OnGroupBuilder) {
            og.OrOn("o.status").Eq("pending").
               OrOn("o.status").Eq("active")
        }).
    Build()

// INNER JOIN orders AS o
//   ON users.id = o.user_id
//   AND (o.status = ? OR o.status = ?)
```

### build 中的 JOIN 处理

```go
func (qb *QueryBuilder) buildJoins(b Backend, idx *int, args *[]any) string {
    var sb strings.Builder
    for _, j := range qb.joins {
        // JOIN 类型关键字
        sb.WriteString(" ")
        sb.WriteString(j.joinType.String())
        sb.WriteString(" JOIN ")
        sb.WriteString(b.QuoteIdent(j.table))
        if j.alias != "" {
            sb.WriteString(" AS ")
            sb.WriteString(j.alias)
        }

        // ON 条件
        if len(j.conditions) > 0 {
            sb.WriteString(" ON ")
            for i, c := range j.conditions {
                if i > 0 {
                    sb.WriteString(c.logic.String()) // AND / OR
                }
                switch c.kind {
                case onCondEq:
                    fmt.Fprintf(&sb, "%s = %s",
                        b.QuoteIdent(c.left), b.QuoteIdent(c.right))
                case onCondValue:
                    *idx++
                    fmt.Fprintf(&sb, "%s = %s",
                        b.QuoteIdent(c.col), b.Placeholder(*idx))
                    *args = append(*args, c.val)
                case onCondGroup:
                    sb.WriteString("(")
                    // 递归子条件
                    sb.WriteString(")")
                case onCondRaw:
                    sb.WriteString(c.rawSQL)
                    *args = append(*args, c.rawVal...)
                    *idx += len(c.rawVal)
                }
            }
        }
    }
    return sb.String()
}
```

**参数索引连续性**：ON 条件中的参数化值（`onCondValue`）和 WHERE / 子查询共享同一个 `*int idx`，展开后连续。

| 条件类型 | 参数行为 | 示例 |
|---------|---------|------|
| `onCondEq` | 无参数，纯列引用 | `users.id = o.user_id` |
| `onCondValue` | 1 个参数，idx++ | `o.status = ?` |
| `onCondRaw(sql, vals)` | vals 展开 | `o.date >= DATEADD(day, ?, GETDATE())` |

### 后端差异

| 特性 | Postgres | MySQL | MSSQL | SQLite |
|------|----------|-------|-------|--------|
| INNER JOIN | ✅ | ✅ | ✅ | ✅ |
| LEFT JOIN | ✅ | ✅ | ✅ | ✅ |
| RIGHT JOIN | ✅ | ✅ | ✅ | ⚠️ 3.35.0+ |
| FULL JOIN | ✅ | ❌ | ✅ | ⚠️ 3.35.0+ |
| CROSS JOIN | ✅ | ✅ | ✅ | ✅ |
| 子查询 JOIN | ✅ | ✅ | ✅ | ✅ |
| CTE JOIN | ✅ | ✅ | ✅ | ✅ |
| ON 条件参数化 | ✅ | ✅ | ✅ | ✅ |

策略：Builder 不做自动降级。不支持的 JOIN 类型在 build 时 panic。

---

## 8. INSERT / BULK INSERT

### 单行插入

```go
sql, args := InsertInto("users").
    Columns("name", "age", "dept").
    Values("alice", 30, "eng").
    Build()

// INSERT INTO users (name, age, dept) VALUES (?, ?, ?)
// args: ["alice", 30, "eng"]
```

### RETURNING（获取自增 ID）

```go
sql, args := InsertInto("users").
    Columns("name", "age").
    Values("alice", 30).
    Returning("id").
    Build(Postgres)

// Postgres: INSERT INTO users (name, age) VALUES ($1, $2) RETURNING id
// args: ["alice", 30]

// MSSQL: INSERT INTO users (name, age) OUTPUT INSERTED.id VALUES (@p1, @p2)
// args: ["alice", 30]

// MySQL/SQLite:
//   Build 返回 QueryResult{ statements: [
//     ("INSERT INTO users (name, age) VALUES (?, ?)", ["alice", 30]),
//     ("SELECT LAST_INSERT_ID()", []),
//   ]}
```

### ON CONFLICT / UPSERT

```go
// Postgres / SQLite 用标准 ON CONFLICT
sql, args := InsertInto("users").
    Columns("id", "name", "age").
    Values(1, "alice", 30).
    OnConflict("id", DoNothing).
    Build(Postgres)

// Postgres: INSERT INTO users (id, name, age) VALUES ($1, $2, $3)
//           ON CONFLICT (id) DO NOTHING

// DoUpdate 版本
sql, args := InsertInto("users").
    Columns("id", "name", "age").
    Values(1, "alice", 30).
    OnConflictDo("id", DoUpdate{
        Set:   Set("name", "bob", "age", 31),
        Excluded: []string{"name", "age"},
    }).
    Build(Postgres)

// Postgres: ... ON CONFLICT (id) DO UPDATE SET name = EXCLUDED.name, age = EXCLUDED.age
// MySQL:    ... ON DUPLICATE KEY UPDATE name = VALUES(name), age = VALUES(age)
```

**MSSQL 处理**：`OnConflict` 在 `MssqlBackend` 下检测到时会走特殊路径——Build 生成完整 `MERGE` 语句。

### BULK INSERT（多行）

```go
sql, args := InsertInto("users").
    Columns("name", "age", "dept").
    Rows(
        []any{"alice", 30, "eng"},
        []any{"bob", 25, "sales"},
        []any{"carol", 28, "eng"},
    ).
    Build()

// INSERT INTO users (name, age, dept) VALUES (?, ?, ?), (?, ?, ?), (?, ?, ?)
// args: ["alice", 30, "eng", "bob", 25, "sales", "carol", 28, "eng"]
```

**Rows 实现**：

```go
func (qb *QueryBuilder) Rows(rows ...[]any) *QueryBuilder {
    if len(rows) == 0 {
        return qb
    }
    // 校验所有行列数一致
    cols := len(qb.insertCols)
    for i, row := range rows {
        if len(row) != cols {
            panic(fmt.Sprintf("graft: row %d has %d values, expected %d",
                i, len(row), cols))
        }
    }
    qb.insertRows = rows
    return qb
}
```

**批量 RETURNING 在 MySQL/SQLite 的降级**：

```go
// MySQLBackend.supportsBulkReturning() = false
// Build 返回 QueryResult.statements:
// [
//   ("INSERT INTO users (name) VALUES (?)", ["alice"]),
//   ("SELECT LAST_INSERT_ID()", []),
//   ("INSERT INTO users (name) VALUES (?)", ["bob"]),
//   ("SELECT LAST_INSERT_ID()", []),
//   ("INSERT INTO users (name) VALUES (?)", ["carol"]),
//   ("SELECT LAST_INSERT_ID()", []),
// ]
```

### QueryResult 结构

```go
type QueryResult struct {
    SQL    string     // 主 SQL（单语句快捷方式）
    Args   []any      // 对应 SQL 的参数
    Statements []Statement  // 多语句（RETURNING 降级时使用）
}

type Statement struct {
    SQL  string
    Args []any
}
```

---

## 9. UPDATE

### 标准 UPDATE

```go
sql, args := Update("users").
    Set("name", "bob").
    Set("age", 25).
    AndWhere("id").Eq(42).
    Build()

// UPDATE users SET name = ?, age = ? WHERE id = ?
// args: ["bob", 25, 42]
```

### 动态 SET（❤️ 核心动态能力）

```go
func UpdateUser(id int, name *string, age *int, dept *string) (string, []any) {
    q := Update("users").
        SetOpt("name", name).   // nil → 跳过
        SetOpt("age", age).
        SetOpt("dept", dept).
        AndWhere("id").Eq(id)

    return q.Build()
}

// Set/SetOpt 实现
func (qb *QueryBuilder) Set(column string, val any) *QueryBuilder {
    qb.setClauses = append(qb.setClauses, setClause{column: column, val: val})
    return qb
}

func (qb *QueryBuilder) SetOpt(column string, val any) *QueryBuilder {
    if isZero(val) { return qb }   // nil 或零值跳过
    return qb.Set(column, val)
}
```

### 安全校验

```go
func (qb *QueryBuilder) Build(backend ...Backend) (string, []any) {
    // ...
    if qb.updateMode && len(qb.setClauses) == 0 {
        panic("graft: UPDATE with no SET clauses (all values were zero/nil)")
    }
    if len(qb.wheres) == 0 && (qb.updateMode || qb.deleteMode) {
        // 可选：默认禁止无 WHERE 的 UPDATE/DELETE
        panic("graft: UPDATE/DELETE without WHERE")
    }
    // ...
}
```

---

## 10. DELETE

```go
sql, args := DeleteFrom("users").
    AndWhere("id").Eq(42).
    Build()

// DELETE FROM users WHERE id = ?
```

### DELETE RETURNING

```go
sql, args := DeleteFrom("users").
    Returning("id").
    AndWhere("age").Lt(18).
    Build(Postgres)

// DELETE FROM users WHERE age < $1 RETURNING id

// MSSQL: DELETE FROM users OUTPUT DELETED.id WHERE age < @p1
```

---

## 11. 子查询

### 参数连续性

和 Rust 版一样——子查询的 `[]any` 展开到外层，参数索引连续排布。

```go
func (qb *QueryBuilder) buildWhere(w whereGroup, b Backend, idx *int) (string, []any) {
    switch k := w.kind.(type) {
    case whereKindColumn:
        sql := fmt.Sprintf("%s %s %s",
            b.QuoteIdent(k.column), k.op, b.Placeholder(*idx))
        *idx++
        return sql, []any{k.val}

    case whereKindIn:
        var sb strings.Builder
        sb.WriteString(b.QuoteIdent(k.column))
        sb.WriteString(" IN (")
        for i, v := range k.vals {
            if i > 0 { sb.WriteString(", ") }
            sb.WriteString(b.Placeholder(*idx + i))
        }
        sb.WriteString(")")
        *idx += len(k.vals)
        return sb.String(), k.vals

    case whereKindInSubquery:
        // 子查询递归，idx 继续递增
        subSQL, subArgs := k.sub.buildWithOffset(b, idx)
        return fmt.Sprintf("%s IN (%s)", b.QuoteIdent(k.column), subSQL), subArgs

    case whereKindExists:
        subSQL, subArgs := k.sub.buildWithOffset(b, idx)
        return fmt.Sprintf("EXISTS (%s)", subSQL), subArgs

    case whereKindGroup:
        return buildWhereGroup(k.groups, b, idx)

    // ...
    }
}

// buildWithOffset 为子查询/CTE 构建，共享外部 idx
func (qb *QueryBuilder) buildWithOffset(b Backend, idx *int) (string, []any) {
    // 复用 Build 内部逻辑，但使用外部的 idx
}
```

### IN 子查询

```go
inner := Select("id").From("banned_users").
    AndWhere("status").Eq("active")

sql, args := Select("*").From("orders").
    AndWhere("user_id").InSubquery(inner).
    Build()

// SELECT * FROM orders
// WHERE user_id IN (SELECT id FROM banned_users WHERE status = ?)
// args: ["active"]
```

### EXISTS

```go
sql, args := Select("id", "name").From("users").
    AndWhere("age").Gt(18).
    AndExists(
        Select("1").From("orders").
            AndWhere("orders.user_id").EqCol("users.id"),  // 关联引用
    ).
    Build(Postgres)

// SELECT id, name FROM users
// WHERE age > $1
//   AND EXISTS (SELECT 1 FROM orders WHERE orders.user_id = users.id)
// args: [18]
```

### FROM 子查询（派生表）

```go
recent := Select("user_id", "MAX(created_at) AS last_order").
    From("orders").
    AndWhere("status").Eq("completed").
    GroupBy("user_id")

sql, args := Select("u.name", "r.last_order").
    FromSubquery(recent, "r").
    Join("users", "u").On("u.id", "r.user_id").
    Build()

// SELECT u.name, r.last_order
// FROM (SELECT user_id, MAX(created_at) AS last_order
//       FROM orders WHERE status = ? GROUP BY user_id) AS r
// JOIN users AS u ON u.id = r.user_id
```

### 标量子查询

```go
deptName := Select("name").From("departments").
    AndWhere("departments.id").EqCol("users.dept_id")

sql, args := Select("id", "name").
    SelectSubquery(deptName, "dept_name").
    From("users").
    Build()

// SELECT id, name, (SELECT name FROM departments
//     WHERE departments.id = users.dept_id) AS dept_name
// FROM users
```

---

## 12. Build 内部实现（参数索引递推）

```go
func (qb *QueryBuilder) Build(backend ...Backend) (string, []any) {
    return qb.build(resolveBackend(backend))
}

func (qb *QueryBuilder) build(b Backend) (string, []any) {
    var sb strings.Builder
    var args []any
    idx := 1  // 参数索引从 1 开始

    // ─── CTE（优先） ───
    if len(qb.ctes) > 0 {
        cteSQL, cteArgs := qb.buildCTEs(b, &idx)
        sb.WriteString(cteSQL)
        sb.WriteString(" ")
        args = append(args, cteArgs...)
    }

    // ─── SELECT / INSERT / UPDATE / DELETE ───
    switch {
    case qb.selectMode:
        qb.buildSelect(&sb, b, &idx, &args)
    case qb.insertMode:
        qb.buildInsert(&sb, b, &idx, &args)
    case qb.updateMode:
        qb.buildUpdate(&sb, b, &idx, &args)
    case qb.deleteMode:
        qb.buildDelete(&sb, b, &idx, &args)
    }

    return sb.String(), args
}

func (qb *QueryBuilder) buildSelect(sb *strings.Builder, b Backend, idx *int, args *[]any) {
    // SELECT columns...
    sb.WriteString("SELECT ")
    for i, col := range qb.columns {
        if i > 0 { sb.WriteString(", ") }
        sb.WriteString(col)
    }

    // FROM ...
    if qb.from != "" {
        sb.WriteString(" FROM ")
        sb.WriteString(b.QuoteIdent(qb.from))
        if qb.fromAlias != "" {
            sb.WriteString(" AS ")
            sb.WriteString(qb.fromAlias)
        }
    }

    // JOIN ...
    for _, j := range qb.joins {
        sb.WriteString(" ")
        sb.WriteString(j.String())  // JOIN + ON 中不含参数
    }

    // WHERE ...
    if len(qb.wheres) > 0 {
        sb.WriteString(" WHERE")
        for i, w := range qb.wheres {
            if i > 0 {
                sb.WriteString(w.logic.String()) // AND / OR
            }
            sb.WriteString(" ")
            partSQL, partArgs := qb.buildWhere(w, b, idx)
            sb.WriteString(partSQL)
            *args = append(*args, partArgs...)
        }
    }

    // GROUP BY / HAVING / ORDER BY / LIMIT OFFSET ...
}

// buildWhere 递归处理单个条件
func (qb *QueryBuilder) buildWhere(w whereGroup, b Backend, idx *int) (string, []any) {
    switch k := w.kind.(type) {
    case whereKindColumn:
        return fmt.Sprintf("%s %s %s",
            b.QuoteIdent(k.column), k.op, b.Placeholder(*idx)), []any{k.val}
            // idx++ 在调用方执行，或在这里：

    case whereKindIn:
        var partSb strings.Builder
        partSb.WriteString(b.QuoteIdent(k.column))
        if k.negated { partSb.WriteString(" NOT") }
        partSb.WriteString(" IN (")
        for i, v := range k.vals {
            if i > 0 { partSb.WriteString(", ") }
            partSb.WriteString(b.Placeholder(*idx + i))
        }
        partSb.WriteString(")")
        *idx += len(k.vals)
        return partSb.String(), k.vals

    case whereKindGroup:
        // 子分组递归
        subSQL, subArgs := buildWhereGroups(k.groups, b, idx)
        return fmt.Sprintf("(%s)", subSQL), subArgs

    case whereKindInSubquery:
        subSQL, subArgs := k.sub.buildWithOffset(b, idx)
        return fmt.Sprintf("%s IN (%s)", b.QuoteIdent(k.column), subSQL), subArgs

    case whereKindExists:
        subSQL, subArgs := k.sub.buildWithOffset(b, idx)
        return fmt.Sprintf("EXISTS (%s)", subSQL), subArgs

    case whereKindColumnRef:
        // 列引用，不生成占位符
        return fmt.Sprintf("%s %s %s",
            b.QuoteIdent(k.column), k.op, k.refColumn), nil

    case whereKindIsNull:
        if k.negated {
            return fmt.Sprintf("%s IS NOT NULL", b.QuoteIdent(k.column)), nil
        }
        return fmt.Sprintf("%s IS NULL", b.QuoteIdent(k.column)), nil

    case whereKindRaw:
        *idx += len(k.args)
        return k.sql, k.args
    }
    panic("graft: unknown where kind")
}
```

**buildWithOffset** 是子查询递归入口：

```go
func (qb *QueryBuilder) buildWithOffset(b Backend, idx *int) (string, []any) {
    // 复用 buildSelect 内部逻辑，但传入外部 idx
    // 实际上是 buildSelect 的内部版本，可提取为 buildSelectFrom
    var sb strings.Builder
    var args []any
    qb.buildSelectBody(&sb, b, idx, &args)
    return sb.String(), args
}
```

### INSERT 构建

```go
func (qb *QueryBuilder) buildInsert(sb *strings.Builder, b Backend, idx *int, args *[]any) {
    fmt.Fprintf(sb, "INSERT INTO %s", b.QuoteIdent(qb.insertTable))

    // (col1, col2, ...)
    sb.WriteString(" (")
    for i, col := range qb.insertCols {
        if i > 0 { sb.WriteString(", ") }
        sb.WriteString(b.QuoteIdent(col))
    }
    sb.WriteString(")")

    if len(qb.insertRows) > 0 {
        // VALUES (?, ?), (?, ?), ...
        sb.WriteString(" VALUES ")
        for ri, row := range qb.insertRows {
            if ri > 0 { sb.WriteString(", ") }
            sb.WriteString("(")
            for vi := range row {
                if vi > 0 { sb.WriteString(", ") }
                sb.WriteString(b.Placeholder(*idx))
                *idx++
            }
            sb.WriteString(")")
            *args = append(*args, row...)
        }
    } else if qb.insertFromSelect != nil {
        // INSERT ... SELECT ...
        sb.WriteString(" ")
        subSQL, subArgs := qb.insertFromSelect.buildWithOffset(b, idx)
        sb.WriteString(subSQL)
        *args = append(*args, subArgs...)
    }

    // RETURNING / OUTPUT INSERTED
    if len(qb.returning) > 0 {
        if ret := b.Returning(qb.returning); ret != nil {
            sb.WriteString(" ")
            sb.WriteString(*ret)
        }
        // 不支持则拆多语句
    }
}
```

---

## 13. 实际完整示例

### 12.1 动态多字段检索

```go
package main

import (
    "database/sql"
    "fmt"
    "log"

    "github.com/xxx/graft"
)

type User struct {
    ID   int
    Name string
    Age  int
    Dept string
}

func SearchUsers(ctx context.Context, db *sql.DB, params SearchParams) ([]User, error) {
    sql, args := graft.Select("id", "name", "age", "dept").
        From("users").
        AndWhere("name").LikeOpt(params.Name).        // nil → 跳过
        AndWhere("dept").EqOpt(params.Dept).           // "" → 跳过
        AndWhere("age").GteOpt(params.MinAge).         // 0 → 跳过
        AndWhere("dept").EqOpt(params.Dept).
        When(len(params.Tags) > 0, func(q *graft.QueryBuilder) *graft.QueryBuilder {
            return q.AndWhere("tag").In(toAnySlice(params.Tags)...)
        }).
        OrderBy("id", graft.SortAsc).
        Limit(params.PageSize).
        Offset(params.Page * params.PageSize).
        Build(graft.Postgres)

    rows, err := db.QueryContext(ctx, sql, args...)
    if err != nil {
        return nil, fmt.Errorf("query users: %w", err)
    }
    defer rows.Close()

    var users []User
    for rows.Next() {
        var u User
        if err := rows.Scan(&u.ID, &u.Name, &u.Age, &u.Dept); err != nil {
            return nil, err
        }
        users = append(users, u)
    }
    return users, rows.Err()
}

type SearchParams struct {
    Name     *string
    Dept     string
    MinAge   int
    Tags     []string
    Page     int
    PageSize int
}
```

### 12.2 复杂分组查询

```go
sql, args := graft.Select("*").From("orders").
    AndGroup(func(g *graft.GroupBuilder) {
        g.OrWhere("status").Eq("active").
          OrWhere("status").Eq("pending")
    }).
    AndGroup(func(g *graft.GroupBuilder) {
        g.OrWhere("dept").Eq("eng").
          OrWhere("role").In("dev", "qa", "ops")
    }).
    AndWhere("amount").Gt(1000).
    Build(graft.Mssql)

fmt.Println(sql)
// SELECT * FROM orders
// WHERE (status = @p1 OR status = @p2)
//   AND (dept = @p3 OR role IN (@p4, @p5, @p6))
//   AND amount > @p7
```

### 12.3 带子查询的 UPDATE

```go
sub := graft.Select("name").
    From("departments").
    AndWhere("departments.id").EqCol("users.dept_id")

sql, args := graft.Update("users").
    SetSubquery("dept_name", sub).
    AndWhere("dept_id").Eq(1).
    Build(Postgres)

// UPDATE users SET dept_name = (SELECT name FROM departments
//     WHERE departments.id = users.dept_id) WHERE dept_id = $1
```

### 12.4 嵌套三层括号

```go
sql, args := graft.Select("*").From("users").
    OrGroup(func(g1 *graft.GroupBuilder) {
        g1.AndWhere("a").Eq(1).
          OrGroup(func(g2 *graft.GroupBuilder) {
              g2.AndWhere("b").Eq(2).
                AndGroup(func(g3 *graft.GroupBuilder) {
                    g3.OrWhere("c").In(3, 4, 5).
                       OrWhere("d").Eq(6)
                })
          })
    }).
    Build()

// WHERE (a = ? OR (b = ? AND (c IN (?, ?, ?) OR d = ?)))
// args: [1, 2, 3, 4, 5, 6]
```

### 12.5 CTE 递归查询

```go
anchor := graft.Select("id", "parent_id", "name", "1 AS level").
    From("employees").
    AndWhere("id").Eq(1)

recursive := graft.Select("e.id", "e.parent_id", "e.name", "org_tree.level + 1").
    From("employees", "e").
    Join("org_tree").On("e.parent_id", "org_tree.id")

sql, args := graft.Select("id", "name", "level").
    WithRecursive("org_tree", []string{"id", "parent_id", "name", "level"},
        anchor, recursive, graft.UnionAll).
    From("org_tree").
    Build(Postgres)

// WITH RECURSIVE org_tree (id, parent_id, name, level) AS (
//   SELECT id, parent_id, name, 1 AS level FROM employees WHERE id = $1
//   UNION ALL
//   SELECT e.id, e.parent_id, e.name, org_tree.level + 1
//   FROM employees e JOIN org_tree ON e.parent_id = org_tree.id
// )
// SELECT id, name, level FROM org_tree
// args: [1]
```

### 12.6 批量 INSERT + RETURNING

```go
// Postgres/MSSQL：单语句批量 RETURNING
sql, args := graft.InsertInto("users").
    Columns("name", "age").
    Rows(
        []any{"alice", 30},
        []any{"bob", 25},
    ).
    Returning("id").
    Build(Postgres)

// INSERT INTO users (name, age) VALUES ($1, $2), ($3, $4) RETURNING id
// 执行后得到多行结果

// MySQL/SQLite：降级为逐条
result := graft.InsertInto("users").
    Columns("name", "age").
    Rows(
        []any{"alice", 30},
        []any{"bob", 25},
    ).
    Returning("id").
    Build(Mysql)

for _, stmt := range result.Statements {
    db.ExecContext(ctx, stmt.SQL, stmt.Args...)
    // 然后 db.QueryRow("SELECT LAST_INSERT_ID()")
}
```

---

## 14. vs goqu 的对比

| 维度 | goqu | 本设计 |
|------|------|--------|
| 表达式系统 | 📦 厚重（`Ex`、`I`、`V`、`L`、`S`…） | ❌ 无，直接 `AndWhere("col").Eq(val)` |
| 可选条件 | 手写 `if` + `Ex{...}` 判断 + 零值歧义 | ✅ `EqOpt` / `LikeOpt` / `When` 原生跳过 |
| 分组括号 | `Ex{}.Or()` 涉及表达式组合 | ✅ `AndGroup(func(g){...})` 闭包即括号 |
| 子查询 | `From().As("t")` 链条长 | ✅ `.InSubquery(sub)` `.FromSubquery(sub, "t")` |
| INSERT | `From().Insert().Valuess()` 需要切换 | ✅ `InsertInto().Rows()` 统一 |
| 多后端 | 支持但需额外配置 dialect | ✅ `Build(Postgres)` 传 backend 参数 |
| 学习曲线 | 中高（学习表达式 DSL） | 低（`AndWhere("col").Eq(val)` 直译 SQL） |
| 类型安全 | `any`（和本设计相同） | `any`（Go 的局限） |
| CTE | 支持 | ✅ 支持递归 CTE |
| 包大小 | 较大 + N 多依赖 | 零依赖（只依赖 stdlib） |
| SQL 注入防御 | 参数化 | ✅ 参数化，`Raw()` 逃生舱也强制传 args |

**goqu 让你觉得重的原因**：

1. **DSL 过度设计**：`Ex{"a": 1, "b": Ex{"c": 2}}`——读代码时脑子里要做一次转换才能对应回 SQL 形状
2. **Builder 构造复杂**：`From("table").Where(...)` 后要切换 `From().Insert()` 模式，语法上不一致
3. **可选条件不原生**：写 `if v != "" { q = q.Where(Ex{"col": v}) }` —— 每加一个条件多三行
4. **子查询链条长**：`Select().From(Select().From().Where()).As("t")`——括号卡在中间

**本设计对应处理**：

- 不用表达式 DSL：`AndWhere("status").Eq("active")`——和 SQL 形状几乎一致
- 可选条件用 `EqOpt(v)`：零值自动跳过，一行一个条件
- 子查询本身就是 `*QueryBuilder`：传进去就行，不需要特殊包裹
- 闭包即括号：代码缩进 = SQL 括号层级

---

## 15. 安全底线

### 硬规则

1. **参数全部走 `[]any`，不拼进 SQL 字符串**
   - `Raw(sql, args...)` 逃生舱也强制传 args
   - SQL 片段里只出现占位符，禁止值

2. **`IN ()` 空子句 跳过或报错**
   - `In()` 无参数 → 不生成条件
   - `IN` 在 build 时检查 `len(vals) == 0`

3. **UPDATE 无 SET 子句报错**
   - 所有 `SetOpt` 都跳过时 → `panic("no set clauses")`

4. **无 WHERE 的 UPDATE / DELETE 默认拦截**
   - 可选开关（`AllowUnsafeUpdate()` / `AllowUnsafeDelete()`）

5. **ORDER BY 列名白名单**
   - `OrderBySafe(col string, allowed []string)` 检查列名

### 安全分层

```
用户输入
    │
    ▼
函数参数（string / int / []string ...）
    │
    ▼
WhereAdder.Eq(val any)       ← val 无条件进入 []any
    │
    ▼
whereKindColumn{col, op, val} ← 列名与值分离
    │
    ▼
Backend.Placeholder(i)       ← 按后端生成占位符
    │
    ▼
(string, []any)              ← 交给 database/sql 执行
```

**任何时候值都不会进入 SQL 字符串**。

---

## 16. "没做" 的深思

### 16.1 Param 枚举

Rust 有 sum type 可以设计 `Param` enum + `From` trait。Go 没有——硬造一个 `Param` 接口只增加 `interface{}` → 类型断言 → 拆箱的开销，不如直接用 `any`。`Build()` 执行时如果需要（如驱动要求特定位模式），可以做一次类型映射。

### 16.2 编译期安全检查

Go 无法在编译期验证 SQL 正确性。方案：

- `Build()` 做运行时断言：SET 空、IN 空、UPDATE/DELETE 无 WHERE
- 可选 `Verify()` 调用 `database/sql` 的 `Prepare` 做语法校验（性能不敏感场景）
- 单元测试阶段做 SQL 快照测试（`sqllogictest` 风格）

### 16.3 FromRow / Scan

需要代码生成（`go generate`）或反射，超出 builder 的范围。建议配合 `sqlx` 的 `StructScan` 使用：

```go
// builder 只负责生成 SQL 和参数
sql, args := Select("id", "name").From("users").Where("id").Eq(1).Build()

// sqlx 负责 Scan
var u User
db.GetContext(ctx, &u, sql, args...)
```

### 16.4 Async Executor

`database/sql` 已经提供了 `QueryContext` / `ExecContext`。builder 只生成 `(string, []any)`，不包装数据库操作——这是 Go 的标准惯用法，不需要额外抽象。

### 16.5 完整的 AST 类型

不像 Rust 需要复杂的 enum 系统，Go 用 `interface{}` + type switch 实现等价的分发：

```go
type whereKind interface {
    isWhereKind()
}

type whereKindColumn struct { column string; op Op; val any }
type whereKindIn struct { column string; vals []any; negated bool }
type whereKindGroup struct { groups []whereGroup }
// ...
```

---

## 17. API 速查表

### 创建

| API | 说明 |
|-----|------|
| `Select("col1", "col2")` | SELECT 查询 |
| `SelectRaw("COUNT(*) AS cnt")` | 原始 SELECT 表达式 |
| `InsertInto("table")` | INSERT |
| `Update("table")` | UPDATE |
| `DeleteFrom("table")` | DELETE |

### WHERE

| API | 生成 | 动态跳过 |
|-----|------|---------|
| `AndWhere("col").Eq(v)` | `col = ?` | — |
| `AndWhere("col").EqOpt(v)` | `col = ?` | ✅ 零值跳过 |
| `AndWhere("col").Like(v)` | `col LIKE ?` | — |
| `AndWhere("col").LikeOpt(v)` | `col LIKE ?` | ✅ nil/空跳过 |
| `AndWhere("col").Gte(v)` | `col >= ?` | — |
| `AndWhere("col").GteOpt(v)` | `col >= ?` | ✅ 零值跳过 |
| `AndWhere("col").In(vals...)` | `col IN (?, ?)` | ✅ 空 vals 跳过 |
| `AndWhere("col").IsNull()` | `col IS NULL` | — |
| `AndWhere("col").Between(low, high)` | `col BETWEEN ? AND ?` | — |
| `AndWhere("col").EqSubquery(sub)` | `col = (SELECT ...)` | — |
| `AndWhere("col").InSubquery(sub)` | `col IN (SELECT ...)` | — |
| `AndWhere("col").EqCol("other.col")` | `col = other.col` | — |
| `AndWhere("col").Raw("expr", args...)` | `col expr` | — |
| `OrWhere("col").Eq(v)` | `OR col = ?` | — |

### 分组

| API | 生成 | 嵌套支持 |
|-----|------|---------|
| `AndGroup(func(g){...})` | `AND (...)` | ✅ |
| `OrGroup(func(g){...})` | `OR (...)` | ✅ |
| `When(cond, func(q){...})` | 条件守卫 | ✅ |

### INSERT

| API | 说明 |
|-----|------|
| `Columns("col1", "col2")` | 插入列 |
| `Values(v1, v2)` | 单行值 |
| `Rows([]any{v1,v2}, []any{v3,v4})` | 多行 |
| `Returning("id")` | 返回值（方言自适应） |
| `OnConflict("col", DoNothing)` | UPSERT 不做 |
| `OnConflictDo("col", DoUpdate{...})` | UPSERT 做更新 |

### UPDATE

| API | 说明 |
|-----|------|
| `Set("col", val)` | SET 列 |
| `SetOpt("col", val)` | ✅ nil/零值跳过 |
| `SetSubquery("col", sub)` | SET 为子查询结果 |

### ORDER / LIMIT

| API | 说明 |
|-----|------|
| `OrderBy("col", SortAsc)` | 排序 |
| `OrderBySafe("col", SortAsc, allowed)` | ✅ 白名单校验 |
| `Limit(n)` | LIMIT |
| `Offset(n)` | OFFSET |

### CTE

| API | 说明 |
|-----|------|
| `WithCTE("name", sub)` | 简单 CTE |
| `WithRecursive("name", cols, anchor, rec, UnionAll)` | 递归 CTE |

### 输出

| API | 说明 |
|-----|------|
| `Build()` | 默认 MySQL (`?`) |
| `Build(Postgres)` | Postgres (`$1`) |
| `Build(Mssql)` | MSSQL (`@p1`) |
| `BuildResult` | 返回 `QueryResult`（含多语句） |

---

> **核心原则回顾**：
> 1. 所有值进 `[]any`，SQL 字符串只含关键字、标识符、占位符
> 2. 不搞表达式 DSL，`AndWhere("col").Eq(val)` 直译 SQL
> 3. 可选条件原生支持：`EqOpt` / `LikeOpt` / `When`
> 4. 闭包即括号：缩进层级对应括号层级
> 5. 方言差异隔离：Backend interface，`Build(backend)` 时选择
> 6. 安全底线：无 SET 报错、空 IN 跳过、列名白名单可选
