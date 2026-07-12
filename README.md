# graft

轻量多后端动态 SQL 查询构建器，Go 语言版本。

## 设计哲学

- **"SQL 字符串骨架 + 参数填充"**：所有用户输入走 `[]any`，SQL 字符串只含关键字、标识符、占位符
- **直觉式链式调用**：直接 `AndWhere("col").Eq(val)` 写 SQL 的直觉
- **列角色二元化**：标识符（`AndWhere`）vs 表达式（`AndWhereExpr`）—— 用户明确意图，零歧义
- **可选条件原生支持**：`EqOpt` / `LikeOpt` / `SetOpt` / `When` —— 零值或 nil 自动跳过
- **闭包即括号**：`AndGroup(func(g){...})` 直接对应 `AND (...)`
- **多后端抽象**：`Backend` interface 封装方言差异，`Build(backend)` 时选择
- **默认极简，可选增强**：`Select` / `GroupBy` 透传原始 SQL 片段；需要列引用时显式使用 `SelectIdent` / `GroupByIdent`

## 特性

- [x] CRUD 全覆盖：SELECT / INSERT / UPDATE / DELETE
- [x] 5 种后端方言：Postgres / MySQL / MariaDB / MSSQL / SQLite
- [x] 丰富的 WHERE 条件：`=`, `<>`, `>`, `>=`, `<`, `<=`, `LIKE`, `IN`, `NOT IN`, `BETWEEN`, `IS NULL`, `EXISTS`
- [x] 可选条件自动跳过：`EqOpt`, `LikeOpt`, `SetOpt`, `GteOpt` ...
- [x] WHERE 分组嵌套：`AndGroup` / `OrGroup` 无限嵌套
- [x] JOIN 支持：`INNER`, `LEFT`, `RIGHT`, `FULL OUTER`, `CROSS`，含参数化 ON 条件
- [x] CROSS JOIN 别名：`CrossJoinAs(table, alias)` 提供别名能力
- [x] 子查询：FROM 子查询、WHERE 子查询、JOIN 子查询
- [x] CTE：简单 CTE 与递归 CTE（`WITH RECURSIVE`）
- [x] RETURNING / OUTPUT：Postgres / SQLite / MSSQL
- [x] UPSERT：ON CONFLICT (Postgres / SQLite) / ON DUPLICATE KEY (MySQL)
- [x] 存储过程调用：独立 `ProcBuilder`，支持 PG FUNCTION / PROCEDURE / SCALAR、MySQL/MariaDB `CALL`、MSSQL `EXEC`，含命名参数与 OUT/INOUT 方向标记
- [x] GROUP BY / HAVING / ORDER BY / LIMIT / OFFSET
- [x] 函数表达式条件：`AndWhereExpr` / `OrWhereExpr`，适用于 HAVING 等聚合场景
- [x] 可选列引用：`SelectIdent` / `GroupByIdent`，智能处理 `AS` 别名
- [x] 列引用比较：`col1 = col2`
- [x] 原始 SQL 逃生舱：`Raw(sql, args...)`
- [x] 安全防护：UPDATE/DELETE 无 WHERE 默认 panic，可显式放行
- [x] 白名单 ORDER BY：`OrderBySafe` 防止 SQL 注入
- [x] ORDER BY 列引用：智能处理点分列名（`u.id`）与表达式
- [x] 零外部依赖

## 安装

```bash
go get github.com/vixalie/graft
```

## 快速开始

### SELECT

```go
import "github.com/vixalie/graft"

sql, args := graft.Select("id", "name").
    From("users").
    AndWhere("status").Eq("active").
    Build(graft.Postgres)

// sql:  SELECT "id", "name" FROM "users" WHERE "status" = $1
// args: ["active"]
```

### INSERT

```go
sql, args := graft.InsertInto("users").
    Columns("name", "age", "dept").
    Values("alice", 30, "eng").
    Build()

// sql:  INSERT INTO `users` (`name`, `age`, `dept`) VALUES (?, ?, ?)
// args: ["alice", 30, "eng"]
```

### UPDATE

```go
sql, args := graft.Update("users").
    Set("name", "bob").
    Set("age", 25).
    AndWhere("id").Eq(42).
    Build()

// sql:  UPDATE `users` SET `name` = ?, `age` = ? WHERE `id` = ?
// args: ["bob", 25, 42]
```

### DELETE

```go
sql, args := graft.DeleteFrom("users").
    AndWhere("id").Eq(42).
    Build()

// sql:  DELETE FROM `users` WHERE `id` = ?
// args: [42]
```

## 后端支持

| 后端       | 占位符    | 标识符引用 | RETURNING | ON CONFLICT / UPSERT        |
| ---------- | --------- | ---------- | --------- | --------------------------- |
| Postgres   | `$1`      | `"col"`    | RETURNING | ON CONFLICT DO …            |
| MySQL      | `?`       | `` `col` `` | 不支持     | ON DUPLICATE KEY UPDATE     |
| MariaDB    | `?`       | `` `col` `` | 不支持     | ON DUPLICATE KEY UPDATE     |
| MSSQL      | `@p1`     | `[col]`    | OUTPUT    | 不支持（需用 MERGE）        |
| SQLite     | `?`       | `"col"`    | RETURNING | ON CONFLICT DO …            |

默认无参数时使用 MySQL 风格。通过 `Build(backend)` 选择后端：

```go
graft.Select("*").From("users").Build()               // 默认 MySQL
graft.Select("*").From("users").Build(graft.Postgres)  // Postgres $1, $2...
graft.Select("*").From("users").Build(graft.Mssql)     // MSSQL @p1, @p2...
graft.Select("*").From("users").Build(graft.Sqlite)    // SQLite "col"
graft.Select("*").From("users").Build(graft.MariaDB)   // MariaDB（同 MySQL）
```

## 高级用法

### 可选条件（自动跳过零值）

```go
sql, args := graft.Select("*").From("users").
    AndWhere("name").LikeOpt(params.Name).   // *string, nil 或 "" → 跳过
    AndWhere("dept").EqOpt(params.Dept).     // string, "" → 跳过
    AndWhere("age").GteOpt(params.MinAge).   // int, 0 → 跳过
    Build()
```

### WHERE 分组

```go
sql, args := graft.Select("*").From("orders").
    AndGroup(func(g *graft.GroupBuilder) {
        g.OrWhere("status").Eq("active")
        g.OrWhere("status").Eq("pending")
    }).
    AndWhere("amount").Gt(1000).
    Build()

// WHERE (`status` = ? OR `status` = ?) AND `amount` > ?
```

### JOIN

```go
sql, args := graft.Select("*").From("users").
    Join("orders", "o").
    On("users.id", "o.user_id").
    AndOn("o.status").Eq("active").
    Build()

// INNER JOIN `orders` AS `o` ON `users`.`id` = `o`.`user_id` AND `o`.`status` = ?
```

`CROSS JOIN` 支持带别名版本 `CrossJoinAs`：

```go
sql, args := graft.Select("a.id", "b.name").
    From("users", "a").
    CrossJoinAs("departments", "b").
    Build()

// SELECT a.id, b.name FROM `users` AS `a` CROSS JOIN `departments` AS `b`
```

### CTE 与递归 CTE

```go
sql, args := graft.Select("id", "name").
    From("users").
    WithCTE("recent_users",
        graft.Select("id", "name").From("users").AndWhere("status").Eq("active"),
    ).
    Build()
```

### RETURNING

```go
sql, args := graft.InsertInto("users").
    Columns("name", "age").
    Values("alice", 30).
    Returning("id").
    Build(graft.Postgres)

// INSERT INTO "users" ("name", "age") VALUES ($1, $2) RETURNING id
```

### UPSERT

```go
sql, args := graft.InsertInto("users").
    Columns("id", "name", "age").
    Values(1, "alice", 30).
    OnConflictDo([]string{"id"}, graft.DoUpdate{
        Set: []graft.SetClause{{Column: "name", Value: "alice"}},
    }).
    Build(graft.Postgres)
```

### 存储过程调用

`ProcBuilder` 与 `QueryBuilder` 完全解耦，专门构建跨后端的存储过程/函数调用 SQL。仅生成 `(string, []any)`，不执行、不连接数据库。

```go
// PG 默认（FUNCTION）：SELECT * FROM "get_user"($1, $2)
sql, args := graft.Call("get_user", graft.Postgres).
    Args(42, "active").
    Build()
// sql:  SELECT * FROM "get_user"($1, $2)
// args: [42, "active"]

// MySQL / MariaDB：CALL `proc`(?, ?)
sql, args = graft.Call("proc", graft.Mysql).
    Arg(1).
    Build()
// sql:  CALL `proc`(?)
// args: [1]

// MSSQL：EXEC [proc] @p1, @p2
sql, args = graft.Call("proc", graft.Mssql).
    Args(1, "active").
    Build()
// sql:  EXEC [proc] @p1, @p2
```

后端语法差异：

| 后端       | 默认形态                       | 备选形态                          |
| ---------- | ------------------------------ | --------------------------------- |
| Postgres   | `SELECT * FROM "f"($1, $2)`    | `CALL "p"($1, $2)` (`AsProcedure`) / `SELECT "f"($1)` (`AsScalar`) |
| MySQL      | `CALL \`p\`(?, ?)`             | —                                 |
| MariaDB    | `CALL \`p\`(?, ?)`             | —                                 |
| MSSQL      | `EXEC [p] @p1, @p2`            | —                                 |
| SQLite     | panic（不支持存储过程）        | —                                 |

支持 schema 限定名（`"myschema"."proc"` / `[dbo].[proc]`），通过 `quoteQualifiedColumn` 自动分段引用。

**位置参数 / 命名参数：**

```go
// 位置参数（Arg 单值 / Args 多值可链式混用）
graft.Call("proc", graft.Postgres).Arg(1).Args(2, 3).Build()
// SELECT * FROM "proc"($1, $2, $3)

// 命名参数——按后端能力生成不同语法
graft.Call("create_user", graft.Postgres).
    Param("name", "Alice").Param("age", 30).
    Build()
// SELECT * FROM "create_user"(name => $1, age => $2)

graft.Call("create_user", graft.Mssql).
    Param("name", "Alice").Param("age", 30).
    Build()
// EXEC [create_user] @name = @p1, @age = @p2

// MySQL / MariaDB 静默退化为位置参数（名称仅作文档）
graft.Call("create_user", graft.Mysql).Param("name", "Alice").Build()
// CALL `create_user`(?)
```

参数名支持 `@` 前缀（自动去除）；空名或仅 `"@"` 立即 panic。位置参数与命名参数不能混用（`Build()` 时 panic）。

**PG PROCEDURE 与标量函数：**

```go
// PROCEDURE 风格（PG14+）：CALL "p"($1, $2)
graft.Call("update_inventory", graft.Postgres).
    AsProcedure().
    Args(1001, 5).
    Build()
// CALL "update_inventory"($1, $2)

// 标量函数：SELECT "f"($1)
graft.Call("count_users", graft.Postgres).
    AsScalar().
    Args(1).
    Build()
// SELECT "count_users"($1)
```

`AsProcedure()` / `AsScalar()` 仅在 PG 上生效（其他后端 no-op），两者互斥（同时设置时 `Build()` panic）。

**参数方向（OUT / INOUT）：**

```go
// MSSQL：生成 @pN OUTPUT，搭配 sql.Out{} 读取返回值
var outVal int
graft.Call("usp_GetOrder", graft.Mssql).
    Arg(1001).
    ArgOut(&outVal).
    Build()
// EXEC [usp_GetOrder] @p1, @p2 OUTPUT
// args: [1001, &outVal]
```

| 后端       | `ArgOut` / `ArgInOut` 行为                                                     |
| ---------- | ------------------------------------------------------------------------------ |
| MSSQL      | 生成 `OUTPUT` 关键字，`sql.Out{Dest: &var}` 由驱动填充                          |
| PostgreSQL | 调用侧无关键字，值仍出现在参数列表（CALL 模式下通过结果集行返回）               |
| MySQL      | panic（OUT 需用户变量，走 `Raw()` 逃生舱）                                     |
| MariaDB    | panic（同 MySQL）                                                              |

`ArgOut` 与 `ArgInOut` 在 SQL 上生成相同的 `OUTPUT`，差异仅由过程定义与 `sql.Out{}` 体现。

### 条件执行

```go
sql, args := graft.Select("*").From("users").
    When(params.Dept != "", func(q *graft.QueryBuilder) *graft.QueryBuilder {
        return q.AndWhere("dept").Eq(params.Dept)
    }).
    Build()
```

### 列引用比较

```go
sql, args := graft.Select("*").From("orders").
    AndWhere("orders.user_id").EqCol("users.id").
    Build()
```

### 子查询

```go
inner := graft.Select("id").From("banned_users").
    AndWhere("status").Eq("active")

sql, args := graft.Select("*").From("orders").
    AndWhere("user_id").InSubquery(inner).
    Build()
```

### 白名单 ORDER BY

```go
sql, args := graft.Select("*").From("users").
    OrderBySafe(params.SortBy, graft.SortAsc, []string{"id", "name", "created_at"}).
    Build()
// 传入不在白名单的列名 → panic

// 点分列名同样支持（白名单与 ORDER BY 列表用相同字符串）
sql, args := graft.Select("*").From("users", "u").
    OrderBySafe("u.id", graft.SortAsc, []string{"u.id", "u.name"}).
    Build()
// SQL:  SELECT * FROM `users` AS `u` ORDER BY `u`.`id` ASC
```

### 函数表达式与聚合

`AndWhere` / `OrWhere` 默认把列名作为**标识符**（会被 `QuoteIdent` 引用）。当条件中要使用**函数表达式**（如 `YEAR(created_at)`、`SUM(amount)`）时，使用 `AndWhereExpr` / `OrWhereExpr` 避免被错误引用。

```go
// WHERE 中使用函数表达式
sql, args := graft.Select("*").From("orders").
    AndWhereExpr("YEAR(created_at)").Eq(2024).
    Build(graft.Postgres)

// SQL:  SELECT * FROM "orders" WHERE YEAR(created_at) = $1
// args: [2024]
```

**HAVING 聚合**场景——`GroupBuilder` 同时支持两种入口：

```go
sql, args := graft.Select("dept", "COUNT(*) AS cnt").From("users").
    GroupBy("dept").
    Having(func(g *graft.GroupBuilder) {
        g.AndWhereExpr("SUM(amount)").Gt(1000)  // 函数表达式不引用
        g.AndWhere("dept").Eq("eng")           // 标识符正常引用
    }).
    Build(graft.Postgres)

// SQL:  SELECT dept, COUNT(*) AS cnt FROM "users" GROUP BY dept
//       HAVING SUM(amount) > $1 AND "dept" = $2
// args: [1000, "eng"]
```

完整支持以下条件类型的 Expr 变体：`Eq` / `Neq` / `Gt` / `Gte` / `Lt` / `Lte` / `Like`、所有 `*Opt` 零值跳过、`IsNull` / `IsNotNull`、`In` / `NotIn`、`Between`、`EqSubquery` / `GtSubquery` / `LtSubquery` / `GeSubquery` / `LeSubquery` / `InSubquery`、`EqCol` / `GtCol` / `LtCol`。

### 列引用控制

默认 `Select` / `GroupBy` 列字符串**原样输出**（设计哲学：列是原始 SQL 片段）。当需要**自动智能引用**列名时，使用 `SelectIdent` / `GroupByIdent`：

```go
// 简单列名引用
graft.SelectIdent("id", "name").From("users").Build()
// SQL:  SELECT `id`, `name` FROM `users`

// 合格标识符 + 别名
graft.SelectIdent("d.name AS dept_name").From("users", "d").Build()
// SQL:  SELECT `d`.`name` AS `dept_name` FROM `users` AS d

// 表达式 + 别名：表达式部分保持原样，别名引用
graft.SelectIdent("COUNT(*) AS cnt").From("orders").Build()
// SQL:  SELECT COUNT(*) AS `cnt` FROM `orders`

// GROUP BY 列引用
graft.Select("dept", "COUNT(*) AS cnt").From("users").
    GroupByIdent("dept").Build()
// SQL:  SELECT dept, COUNT(*) AS cnt FROM `users` GROUP BY `dept`
```

`SelectIdent` / `GroupByIdent` 智能规则：

| 输入 | 输出 (MySQL) |
|:-----|:-------------|
| `"id"` | `` `id` `` |
| `"d.name"` | `` `d`.`name` `` |
| `"name AS username"` | `` `name` AS `username` `` |
| `"d.name AS dept"` | `` `d`.`name` AS `dept` `` |
| `"COUNT(*) AS cnt"` | `COUNT(*) AS \`cnt\`` |
| `"MAX(amount)"` | `MAX(amount)`（表达式原样） |

`OrderBy` / `OrderBySafe` 的列参数使用相同的智能规则（点分列名分段引用、表达式原样）：

```go
graft.Select("*").From("users", "u").
    OrderBy("u.id", graft.SortAsc).
    Build()
// SQL:  SELECT * FROM `users` AS `u` ORDER BY `u`.`id` ASC
```

### 原始 SQL

```go
sql, args := graft.Select("*").From("users").
    AndWhere("created_at").Raw(">= DATE_SUB(NOW(), INTERVAL ? DAY)", 7).
    Build()
```

## 安全防护

- **UPDATE 无 SET 子句** → panic
- **UPDATE 无 WHERE** → panic（除非调用 `AllowUnsafeUpdate()`）
- **DELETE 无 WHERE** → panic（除非调用 `AllowUnsafeDelete()`）
- **`OrderBySafe`**：列名白名单校验，非法列名 panic
- **所有值走参数化查询**，永不进入 SQL 字符串

## 测试

```bash
go test -v -count=1 ./...
```

## 许可证

本项目使用 [Apache License 2.0](LICENSE)。你可以自由使用、修改和分发，但必须保留原始版权声明和许可证文本。修改后的文件需标注变更，不承担任何担保责任。
