# graft 测试 bug 修复方案

> 范围：修复 `graft` 项目 5 个测试 bug，使 28 个测试用例全部通过
> 文档日期：2026-06-12
> 关联文档：`docs/SQLQueryBuilder-Go-Design-Memo.md`、[`docs/6-测试覆盖与遗留改进方案.md`](./6-测试覆盖与遗留改进方案.md)（原 `unfinished-items.md` 已归档）

---

## 一、背景与问题清单

`graft` 是 Go 语言多后端动态 SQL 查询构建器（`SELECT` / `INSERT` / `UPDATE` / `DELETE` + JOIN + CTE + 子查询）。当前 `graft_test.go` 共 28 个测试用例，本次定位的 5 个 bug 共导致 **9+ 个测试失败**。修复完成后，预期所有 28 个测试通过。

### 1.1 当前测试失败概览

| 失败测试 | 关联 Bug | 现象 |
|---------|---------|------|
| `TestSelectMultipleWhere` | Bug 1 | `?AND` 缺前导空格 |
| `TestSelectOrWhere` | Bug 1 | `?OR` 缺前导空格 |
| `TestSearchUsersExample` | Bug 1 | 同上（Postgres 变体） |
| `TestComplexGroupQuery` | Bug 1 | 同上（MSSQL 变体 + 分组内） |
| `TestExists` | Bug 1 + Bug 4 | 缺前导空格 + `users.id` 未拆加引号 |
| `TestParameterContinuity` | Bug 1 | 缺前导空格 |
| `TestJoinWithParamCondition` | Bug 2 + Bug 3 + Bug 4 | 子查询参数丢 + `>=` 退化为 `=` + JOIN 列未拆加引号 |
| `TestLeftJoin` | Bug 4 | `u.id` 未拆加引号 |
| `TestEqCol` | Bug 4 | `orders.user_id` 未拆加引号 |
| `TestEqSubquery` | Bug 4 | 嵌套 `users.id` 未拆加引号 |
| `TestSimpleCTE` | Bug 5 | 测试期望与实际行为不一致 |

### 1.2 当前**未在本方案范围**的失败测试

为避免 scope creep，以下 2 个测试失败由**本次方案范围之外**的 bug 引起，需在后续独立修复：

| 失败测试 | 真实根因 | 备注 |
|---------|---------|------|
| `TestInSubquery` | `buildSelectBody`（`builder.go:465-477`）写 `SELECT` 列时直接 `sb.WriteString(col)`，未对列名调用 `b.QuoteIdent` | 子查询 SELECT 列未加引号 |
| `TestRawWhere` | `addWhereRaw`（`where.go:797-801`）的 `whereKindRaw` 存储未保留 column，导致输出 `WHERE >= ...` 而非 `WHERE \`col\` >= ...` | `Raw` 路径丢 column |

> 上述两个 bug 与原 `unfinished-items.md` §四（已知但低优先级）相关，已在 [`docs/6-测试覆盖与遗留改进方案.md`](./6-测试覆盖与遗留改进方案.md) 6a 子文档 §五的 L1-L3 中决策为 YAGNI 跳过。本次方案**仅修复以下 5 个 bug**。

---

## 二、修复策略

### Bug 1：LogicOp 常量缺前导空格

**现象**：`WHERE \`status\` = ?AND \`age\` > ?`（`?` 与 `AND` 之间缺空格）

**根因分析**：

- **位置**：`op.go:25-26`
- 现状（实测十六进制 `xxd`）：
  ```go
  LogicAnd LogicOp = "AND "   // 字符序列：A, N, D, SP（仅末尾有 1 空格）
  LogicOr  LogicOp = "OR "    // 字符序列：O, R, SP（仅末尾有 1 空格）
  ```
- 调用链：`buildWhereGroups`（`where.go:434-449`）与 `buildJoin` 条件循环内：
  ```go
  if i > 0 {
      sb.WriteString(g.logic.String())  // 写入 "AND "（仅末尾空格）
  }
  ```
- 拼接结果：`prev_sql + "AND " + next_sql`，得到 `= ?AND \`age\``。`?` 紧贴 `A`，缺少前导空格。

**修复方案**：

- 改 `op.go:25-26` 为：
  ```go
  LogicAnd LogicOp = " AND "   // 前后均带空格
  LogicOr  LogicOp = " OR "    // 前后均带空格
  ```
- 不需要修改任何调用方代码（循环处 `if i > 0 { sb.WriteString(g.logic.String()) }` 的语义保持不变）。

**验收标准**：

- `TestSelectMultipleWhere` 期望 `WHERE \`status\` = ? AND \`age\` > ?` 通过
- `TestSelectOrWhere` 期望 `? OR \`status\` = ?` 通过
- `TestComplexGroupQuery`（MSSQL 分组内）期望 `[status] = @p1 OR [status] = @p2` 通过
- `TestSearchUsersExample`（Postgres）期望 `LIKE $1 AND "tag"` 通过
- `TestParameterContinuity`（Postgres）期望 `$1 AND "user_id" IN ... AND "amount" > $3` 通过
- `TestExists` 中 `$1 AND EXISTS` 通过（此测试同时依赖 Bug 4 修复）

**风险评估**：极低。`LogicAnd` / `LogicOr` 仅在条件分隔处使用，改常量后所有 `WHERE` / `ON` 拼接都得到正确空格。**注意**：所有 `On` 子条件、`AndGroup` / `OrGroup` 嵌套、`Having` 内部循环都走相同路径，将同时受益。

---

### Bug 2：buildJoin 子查询参数被丢弃

**现象**：`TestJoinWithParamCondition` 期望 `args: [active 1000]`，实际 `args: []`

**根因分析**：

- **位置 1**：`join.go:249` `buildJoin` 签名仅返回 `string`：
  ```go
  func buildJoin(b Backend, j joinClause, idx *int) string
  ```
- **位置 2**：`join.go:259-264` 子查询分支丢弃参数：
  ```go
  if j.subquery != nil {
      subSQL, subArgs := j.subquery.buildWithOffset(b, idx)
      sb.WriteString("(")
      sb.WriteString(subSQL)
      sb.WriteString(")")
      _ = subArgs // 参数被丢弃
  }
  ```
- **位置 3**：`builder.go:496-500` 调用方也无法收集：
  ```go
  for _, j := range qb.joins {
      joinSQL := buildJoin(b, j, idx)  // 拿不到 join 自身产生的 args
      sb.WriteString(joinSQL)
  }
  ```
- 子查询的 `buildWithOffset` 已把 `subArgs` 中的参数值通过 `idx` 正确推进，但**值本身未上浮到外层 `args`**。同样，`onCondValue` 的 `c.val`（`join.go:286-288`）、`onCondRaw` 的 `c.rawVal`（缺失分支）也只在 `idx` 推进而**未写入 `args`**。

**修复方案**：

1. **改 `buildJoin` 签名**（`join.go:249`）：增加 `args *[]any` 参数，并返回 `(string, []any)`（可选：保持单返回，由 `*[]any` 写入）：
   ```go
   func buildJoin(b Backend, j joinClause, idx *int, args *[]any) string
   ```
   推荐采用 `*[]any` 写入模式，与 `buildWhereGroups` / `buildCTEs` 保持一致，避免返回值链式改动扩散。

2. **子查询分支**（`join.go:257-264`）：在 `sb.WriteString(")")` 之后追加：
   ```go
   *args = append(*args, subArgs...)
   ```

3. **`onCondValue` 分支**（`join.go:286-288`）：在 `*idx++` 之后追加：
   ```go
   *args = append(*args, c.val)
   ```

4. **`onCondGroup` 内嵌的 `onCondValue`**（`join.go:296-298`）：同理追加 `*args = append(*args, gc.val)`。

5. **`onCondRaw` 分支**（`join.go:304-305`）：补全 `*args = append(*args, c.rawVal...)` 与 `*idx += len(c.rawVal)`（原 `unfinished-items.md` §2.3 隐含提示）。

6. **改调用方**（`builder.go:498`）：
   ```go
   joinSQL := buildJoin(b, j, idx, args)  // 增加 args 参数
   ```

**验收标准**：

- `TestJoinWithParamCondition` 期望 `args: [active 1000]` 通过
- 子查询 JOIN（如 `JoinSubquery`）的参数正确合并到外层 `args`
- 参数索引在 `WHERE` / `JOIN` / 子查询 / CTE 间仍然连续（`idx` 共享）

**风险评估**：中。改动 `buildJoin` 签名会触及所有 JOIN 路径。需同步检查：

- `buildSelectBody` 调用（已修复，见步骤 6）
- `buildCTEs` 不依赖 `buildJoin`（CTE 内容是 SELECT 主体而非 JOIN）—— 无影响
- 多重 JOIN 累积：`for _, j := range qb.joins` 循环逐个调用，每次通过共享的 `*args` 累加，**保证顺序与 SQL 顺序一致**

---

### Bug 3：onCondValue 操作符丢失

**现象**：`TestJoinWithParamCondition` 期望 `AND \`o\`.\`amount\` >= ?`，实际 `AND \`o\`.\`amount\` = ?`

**根因分析**：

- **位置 1**：`op.go`（`onCondition` 实际定义在 `join.go:20-30`）`onCondition` struct **无 `op` 字段**：
  ```go
  type onCondition struct {
      kind   onConditionKind
      logic  LogicOp
      left   string  // onCondEq
      right  string  // onCondEq
      col    string  // onCondValue/onCondRaw
      val    any     // onCondValue
      sub    []onCondition
      rawSQL string
      rawVal []any
  }
  ```
- **位置 2**：`OnCondBuilder` 6 个方法（`join.go:129-175`）`Eq/Neq/Gt/Gte/Lt/Lte` 全部 append：
  ```go
  onCondition{kind: onCondValue, logic: o.logic, col: o.column, val: val}
  //                                                              ↑ 没有 op
  ```
  6 个方法完全等价，只看 val，操作符在源头丢失。
- **位置 3**：`OnGroupCondBuilder`（`join.go:207-217`）同理：`Eq`/`Neq` 也没存 op。
- **位置 4**：`buildJoin` 硬编码 `OpEq`（`join.go:288` 和 `join.go:298`）：
  ```go
  case onCondValue:
      *idx++
      fmt.Fprintf(&sb, "%s %s %s", b.QuoteIdent(c.col), OpEq, b.Placeholder(*idx))
      //                                              ↑ 固定 OpEq
  ```

**修复方案**：

1. **加 `op` 字段**（`join.go:20-30`）：
   ```go
   type onCondition struct {
       kind   onConditionKind
       logic  LogicOp
       op     Op            // 新增：onCondValue 用
       left   string
       right  string
       col    string
       val    any
       sub    []onCondition
       rawSQL string
       rawVal []any
   }
   ```
   **填充策略**：在 struct 字面量新增字段时，其他已有字面量（如 `onCondEq` 的 `{kind: onCondEq, left: left, right: right}`）需补零值（Go 允许显式不写 `op:`，默认零值；无需改动）。

2. **改 `OnCondBuilder` 6 个方法**（`join.go:129-175`）：每个方法传递对应 `op`：
   ```go
   func (o *OnCondBuilder) Eq(val any)   { append onCondValue with op: OpEq   }
   func (o *OnCondBuilder) Neq(val any)  { append onCondValue with op: OpNeq  }
   func (o *OnCondBuilder) Gt(val any)   { append onCondValue with op: OpGt   }
   func (o *OnCondBuilder) Gte(val any)  { append onCondValue with op: OpGte  }
   func (o *OnCondBuilder) Lt(val any)   { append onCondValue with op: OpLt   }
   func (o *OnCondBuilder) Lte(val any)  { append onCondValue with op: OpLte  }
   ```
   6 处均改为：
   ```go
   onCondition{kind: onCondValue, logic: o.logic, op: OpXxx, col: o.column, val: val}
   ```

3. **改 `OnGroupCondBuilder` 2 个方法**（`join.go:207-217`）：
   ```go
   func (o *OnGroupCondBuilder) Eq(val any) { ... op: OpEq ... }
   func (o *OnGroupCondBuilder) Neq(val any) { ... op: OpNeq ... }
   ```

4. **改 `buildJoin`**（`join.go:288` 顶层 `onCondValue` 与 `join.go:298` `onCondGroup` 内嵌 `onCondValue`）：
   ```go
   fmt.Fprintf(&sb, "%s %s %s", b.QuoteIdent(c.col), c.op, b.Placeholder(*idx))
   //                                              ↑ 改为 c.op
   ```
   `onCondGroup` 内嵌分支同步改为 `gc.op`。

**验收标准**：

- `TestJoinWithParamCondition` 期望 `>=` 通过
- 现有 6 个 `OnCondBuilder` 公共方法在测试覆盖中至少 1 个（`Gte`）被验证
- `OnCondBuilder` 其他 5 个方法（`Neq/Gt/Lt/Lte/Eq` 默认行为不变）零回归

**风险评估**：中。`op` 字段是 `onCondition` struct 必填字段的扩展，**对未使用 `op` 的 kind（`onCondEq` / `onCondGroup` / `onCondRaw`）零影响**（零值无副作用）。但需注意：

- `OnGroupCondBuilder` 当前**只有 `Eq/Neq/In/Raw` 4 个方法**（`join.go:207-230`）。**只**修改 `Eq` 与 `Neq` 即可，`In` 与 `Raw` 不走 `onCondValue`。
- `onCondGroup` 内嵌的 `gc.kind` 类型断言需要保留（仍支持 `onCondValue` + `onCondRaw` 两种），不可省略 `onCondRaw` 分支。

---

### Bug 4：JOIN 列标识符未正确引号包裹（ColumnRef 路径同样问题）

**现象**：

- `TestJoinWithParamCondition` 期望 `\`users\`.\`id\` = \`o\`.\`user_id\``，实际 `\`users.id\` = \`o.user_id\``
- `TestLeftJoin` 期望 `\`u\`.\`id\` = \`o\`.\`user_id\``，实际 `\`u.id\` = \`o.user_id\``
- `TestEqCol` 期望 `\`orders\`.\`user_id\` = \`users\`.\`id\``，实际 `\`orders.user_id\` = users.id`（右侧更严重——`users.id` 完全没引号）
- `TestEqSubquery` 期望 `\`users\`.\`id\``，实际 `users.id`

**根因分析**：

- **位置 1**：`join.go:285` `onCondEq` 分支：
  ```go
  case onCondEq:
      fmt.Fprintf(&sb, "%s = %s", b.QuoteIdent(c.left), b.QuoteIdent(c.right))
  ```
  `b.QuoteIdent("users.id")` 直接把整段包成 `` `users.id` ``（MySQL）/ `"users.id"`（Postgres/SQLite）/ `[users.dept_id]`（MSSQL）—— **点号未拆分**。
- **位置 2**：`where.go:510` `whereKindColumnRef` 分支：
  ```go
  case whereKindColumnRef:
      return fmt.Sprintf("%s %s %s", b.QuoteIdent(k.column), k.op, k.refColumn), nil
  //                                                                              ↑ 右侧未加引号
  ```
  `column` 加了引号但 `refColumn` 完全裸输出（这解释了 `users.id` 出现在裸形式）。

**修复方案**：

1. **新增辅助函数**（建议放在 `backend.go` 末尾的 helper 区域，或新建 `quote.go`，与现有 `joinStrings` 同级）：

   ```go
   // quoteQualifiedColumn 将点分列名（如 "users.id"）拆分为各段分别引号包裹。
   // 单段（无点）也正确处理。
   func quoteQualifiedColumn(b Backend, col string) string {
       parts := strings.Split(col, ".")
       for i, p := range parts {
           parts[i] = b.QuoteIdent(p)
       }
       return strings.Join(parts, ".")
   }
   ```

2. **`join.go` 引入 `strings` 包**（已导入，见 `join.go:5`），无需新增 import。

3. **改 `buildJoin` `onCondEq` 分支**（`join.go:285`）：
   ```go
   case onCondEq:
       fmt.Fprintf(&sb, "%s = %s", quoteQualifiedColumn(b, c.left), quoteQualifiedColumn(b, c.right))
   ```

4. **改 `buildSingleWhere` `whereKindColumnRef` 分支**（`where.go:510`）：
   ```go
   case whereKindColumnRef:
       return fmt.Sprintf("%s %s %s",
           quoteQualifiedColumn(b, k.column), k.op, quoteQualifiedColumn(b, k.refColumn)), nil
   ```

**验收标准**：

- `TestJoinWithParamCondition` 期望 `` `users`.`id` = `o`.`user_id` AND `o`.`status` = ? AND `o`.`amount` >= ? `` 通过
- `TestLeftJoin` 期望 `` `u`.`id` = `o`.`user_id` `` 通过
- `TestEqCol` 期望 `` `orders`.`user_id` = `users`.`id` `` 通过
- `TestEqSubquery` 中嵌套 `` `users`.`id` `` 通过
- `TestExists` 中嵌套 `` "orders"."user_id" = "users"."id" `` 通过（同时依赖 Bug 1）

**风险评估**：高。**这是本次方案唯一有副作用的修复**，因为：

- **副作用 1**：`TestJoin`（MSSQL 路径）当前**通过**，其期望为：
  ```
  ON [users.dept_id] = [d.id]
  ```
  修复后变为：
  ```
  ON [users].[dept_id] = [d].[id]
  ```
  这是更标准的 T-SQL 写法，但测试期望会因此**转失败**。**处理方式**：将 `graft_test.go:345` 的期望从 `"[users.dept_id] = [d.id]"` 更新为 `"[users].[dept_id] = [d].[id]"`。这是 Bug 4 修复的必要跟进，不算 scope creep。
- **副作用 2**：当前所有 `QuoteIdent` 调用均假设**单段**名。引入 `quoteQualifiedColumn` 后，调用方需要明确区分：
  - **单标识符**（如表名、别名、列名）：继续用 `b.QuoteIdent(...)`
  - **点分限定列**（如 `users.id`、`o.user_id`）：改用 `quoteQualifiedColumn(b, ...)`
  - **本方案只触碰 2 处**（`onCondEq` 与 `whereKindColumnRef`），不波及 `From(table)`、`OrderBy(col)` 等单段路径
- **空白处理**：`strings.Split("users.id", ".")` 在空串/连续点上的行为不在本方案范围（用户输入保证为合法点分名）

---

### Bug 5：TestSimpleCTE 测试代码本身错误

**现象**：
```
got:  WITH recent_users AS (SELECT id, name FROM `users` WHERE `status` = ?) SELECT id, name FROM `users`
want: SELECT id, name FROM `users`
```

**根因分析**：

- **位置**：`graft_test.go:510-517`
- 测试创建了 CTE（`WithCTE("recent_users", ...)`），却期望输出**不包含** CTE。
- 实际 `buildCTEs`（`builder.go:676-728`）正常工作，会在 `build()` 主入口（`builder.go:415-420`）判断 `len(qb.ctes) > 0` 后正确写入 `WITH ... AS (...)` 前缀。
- 文档 原 `unfinished-items.md` §1.2 误标为"缺 `nil` 参数"（实为第 7 个 `nil` 已在 `eq` 调用中正确传入），真实问题是**测试期望写反**。

**修复方案**：

**唯一改动：`graft_test.go:515-516`**，将期望改为正确反映 CTE 行为：

```go
// 修复前
eq(t, "simple cte", sql, args,
    "SELECT id, name FROM `users`", nil)

// 修复后
eq(t, "simple cte", sql, args,
    "WITH recent_users AS (SELECT id, name FROM `users` WHERE `status` = ?) SELECT id, name FROM `users`",
    []any{"active"})
```

**验收标准**：

- `TestSimpleCTE` 通过
- `WithCTE` API 的现有行为**不修改**——CTE 实际**应该**出现在输出中

**风险评估**：极低。**仅修改测试期望**，不动实现代码。但**附加建议**（用户可选）：在测试名上增加一个 `TestSimpleCTE_NotUsed` 变体（创建 CTE 但 `Build` 多次 / 或子查询中消费），验证 CTE 在主 SELECT 中不被引用时 CTE 仍然存在的语义——**本方案不包含此扩展**。

---

## 三、修复顺序

按依赖关系，**推荐按以下顺序修复**：

```
1. Bug 1 (op.go)         ← 改常量，无依赖，1 分钟
2. Bug 3 (join.go op)    ← onCondition 加 op 字段，依赖 type 改动
3. Bug 2 (join.go args)  ← buildJoin 签名 + args 收集，可与 Bug 3 同批
4. Bug 4 (quoteQualified) ← 新增 helper + 改 2 处，依赖 backend.go
5. Bug 5 (graft_test.go) ← 改测试期望，依赖上述 4 个修复
```

**理由**：

- **Bug 1** 是孤立的常量修复，可单独提交
- **Bug 3 + Bug 2** 都集中在 `join.go` 的 `onCondition` 与 `buildJoin`，**强烈建议同批修改**——`buildJoin` 签名扩展与 `onCondition` struct 字段扩展同时落地，避免二次返工
- **Bug 4** 是新增 helper 触发的多文件改动（`backend.go` 新增 + `join.go` 改 + `where.go` 改），独立成批
- **Bug 5** 是测试期望修复，**必须放最后**——前 4 个 bug 修复后，实际输出才能与新期望对齐

**建议提交粒度**：

- 提交 1：`fix(op): LogicOp 常量前后都补空格`（仅 `op.go`）
- 提交 2：`fix(join): onCondValue 操作符持久化与 JOIN 参数收集`（`join.go`，含 Bug 2 + Bug 3）
- 提交 3：`fix(quote): 点分列名按段分别加引号`（`backend.go` + `join.go` + `where.go`）
- 提交 4：`test: 修正 TestSimpleCTE 期望为含 CTE`（仅 `graft_test.go`，含 TestJoin 期望更新）

---

## 四、风险评估汇总

| Bug | 改动文件 | 风险 | 主要顾虑 | 应对 |
|-----|---------|------|---------|------|
| 1 | `op.go` | 极低 | 唯一一处常量值调整 | 全量测试 |
| 2 | `join.go` + `builder.go` | 中 | `buildJoin` 签名变更触及 JOIN 路径 | 同批改调用方 + 参数顺序不变 |
| 3 | `join.go` | 中 | `onCondition` struct 扩展字段 + 8 个方法 | 已统计 6+2 个方法需改，未覆盖的 kind 走零值 |
| 4 | `backend.go` + `join.go` + `where.go` + `graft_test.go` | 中高 | 破坏 `TestJoin` 期望（TestJoin 期望需跟进） | 同步更新 `TestJoin` 期望（不算 scope creep） |
| 5 | `graft_test.go` | 极低 | 仅改测试期望 | 全量测试 |

### 4.1 Bug 2 + Bug 3 联合改动检查清单

`buildJoin` 修改后，逐行检查以下调用栈是否同步：

- [x] `builder.go:498` `buildSelectBody` 的 `for _, j := range qb.joins` 循环
- [x] `join.go:249` 函数定义本身的 4 个 `case` 分支（`onCondEq` / `onCondValue` / `onCondGroup` / `onCondRaw`）
- [x] `onCondGroup` 内嵌的 `onCondValue` 与 `onCondRaw` 两个嵌套 case
- [x] `onCondition` struct 字段初始化点（`On()`、`AndOn()`、`OrOn()`、`AndGroup()`、`OrGroup()`、各 `OnCondBuilder.X`、各 `OnGroupCondBuilder.X`、6 个 `OnCondBuilder` 方法）

### 4.2 Bug 4 兼容性检查

`quoteQualifiedColumn` 对以下输入应均正确：

- `"id"` → `b.QuoteIdent("id")`（无点）
- `"users.id"` → `b.QuoteIdent("users") + "." + b.QuoteIdent("id")`
- `"db.schema.table.col"` → 4 段分别加引号

不修改以下**已正确**的代码（避免 scope creep）：

- `builder.go:489` `b.QuoteIdent(qb.from)`（表名是单段）
- `builder.go:531` `b.QuoteIdent(o.column)`（`OrderBy` 列名是单段）
- `builder.go:557` `b.QuoteIdent(col)`（`INSERT` 列名是单段）
- `where.go:454, 460, 477, 479, 483, 491, 495` `whereKindColumn`/`whereKindIn` 等的列名（单段）

### 4.3 不在本次范围的相关 bug

修复完成 5 个 bug 后，**仍可能失败**的测试：

| 测试 | 根因 | 后续工单 |
|------|------|---------|
| `TestInSubquery` | `buildSelectBody` 写 SELECT 列未加引号（`builder.go:475`） | 独立修复：将 `sb.WriteString(col)` 改为 `b.QuoteIdent(col)` |
| `TestRawWhere` | `whereKindRaw` 存 SQL 字符串时丢 column（`where.go:797-801`） | 独立修复：`addWhereRaw` 接收 `column` 参数，`whereKindRaw` 加 `column` 字段，`buildSingleWhere` 输出 `column + " " + sql` |
| `TestJoin` | Bug 4 副作用（已计入本方案） | **本方案处理**（更新期望） |

---

## 五、回归验证

### 5.1 验证步骤

按修复顺序逐步执行：

1. **修复 Bug 1** → 运行：
   ```bash
   go test -run "TestSelectMultipleWhere|TestSelectOrWhere|TestSearchUsersExample|TestComplexGroupQuery|TestParameterContinuity|TestExists" -v
   ```
   预期 6 个测试中前 5 个完全通过，`TestExists` 仍因 Bug 4 失败（合理）。

2. **修复 Bug 2 + Bug 3** → 运行：
   ```bash
   go test -run "TestJoinWithParamCondition" -v
   ```
   预期该测试 SQL 正确（`>=` 出现），但 args 顺序与列引号仍可能错。继续到步骤 3。

3. **修复 Bug 4** → 运行：
   ```bash
   go test -run "TestLeftJoin|TestEqCol|TestEqSubquery|TestExists|TestJoinWithParamCondition" -v
   ```
   预期前 4 个完全通过，`TestJoinWithParamCondition` 仍可能因 `TestJoin` 期望冲突而需更新（见步骤 4）。

4. **修复 Bug 5**（含 `TestJoin` 期望更新）→ 运行：
   ```bash
   go test -v -count=1 ./...
   ```
   预期**仅以下 2 个测试失败**（已知 scope 外）：
   - `TestInSubquery`
   - `TestRawWhere`

5. **确认 Bug 1-5 全部修复**：
   ```bash
   go test -v -count=1 ./... 2>&1 | grep -E "FAIL|PASS" | grep FAIL
   ```
   预期输出 ≤ 2 行（仅 `TestInSubquery` 与 `TestRawWhere`）。

6. **静态检查**：
   ```bash
   go vet ./...
   go build ./...
   ```
   预期均无错误。

### 5.2 验收清单

| 指标 | 目标 |
|------|------|
| 修复前失败数 | 9+ |
| 修复后失败数 | ≤ 2（`TestInSubquery` + `TestRawWhere`，均为本次范围外） |
| `go vet ./...` | 0 警告 |
| `go build ./...` | 成功 |
| 修改源码文件 | `op.go`, `join.go`, `where.go`, `backend.go`（4 个） |
| 修改测试文件 | `graft_test.go`（仅 `TestSimpleCTE` 期望 + `TestJoin` 期望 2 处） |
| 新增导出符号 | 0（`quoteQualifiedColumn` 保持小写包内函数） |
| 新增外部依赖 | 0（仅用标准库 `strings.Split` / `strings.Join`） |
| 行为不兼容变更 | 0（仅修正错误行为） |

### 5.3 性能影响

- Bug 1：常量值字符串变化，零性能影响
- Bug 2：每次 `buildJoin` 增加 `*args` 写入，**可忽略**（O(n) 切片追加）
- Bug 3：`onCondition` struct 增加 1 个 `Op` 字段（string 类型，16 字节），每个 join 条件多 16 字节
- Bug 4：每次列引用多一次 `strings.Split` + `strings.Join`（典型长度 1-3 段），**可忽略**
- Bug 5：仅测试期望，不影响运行时

---

## 六、附录：Bug 1 修复前后 SQL 对照

```
【Bug 1 修复前】
WHERE `status` = ?AND `age` > ?          ← "?" 后无空格
WHERE `status` = ?OR `status` = ?        ← 同上
LIKE $1AND "tag" IN ($2, $3)             ← Postgres 同问题
@p1OR [status] = @p2                     ← MSSQL 分组内

【Bug 1 修复后】
WHERE `status` = ? AND `age` > ?         ✓
WHERE `status` = ? OR `status` = ?       ✓
LIKE $1 AND "tag" IN ($2, $3)            ✓
@p1 OR [status] = @p2                    ✓
```

## 七、附录：Bug 4 修复前后 SQL 对照

```
【Bug 4 修复前】
ON `users.id` = `o.user_id`              ← 整体加引号
ON `u.id` = `o.user_id`                  ← 整体加引号
WHERE `orders.user_id` = users.id        ← 右侧甚至没引号

【Bug 4 修复后】
ON `users`.`id` = `o`.`user_id`          ✓
ON `u`.`id` = `o`.`user_id`              ✓
WHERE `orders`.`user_id` = `users`.`id`  ✓
```
