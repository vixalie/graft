# AGENTS.md

Karpathy 启发式行为指南与本项目特定规范的合并版本，适用于 OpenCode。

**权衡：** 这些指南倾向于谨慎而非速度。对于简单任务，可自行判断使用。

---

## 交互要求

- 思考过程全程必须使用中文，包括需求分析、逻辑拆解、方案选择等所有推理环节
- 最终输出内容必须全部使用中文，除代码语法本身和英文关键词以外

---

## 核心原则 (Karpathy)

### 1. 先思考再编码 (Think Before Coding)
**不要预设。不要隐藏困惑。呈现权衡。**

- 明确陈述你的假设。如果不确定，就问。
- 如果存在多种解释，全部列出——不要默默选择其一。
- 如果有更简单的方法，就说出来。在必要时提出反对。
- 如果某件事不清楚，停下来。说出困惑所在。然后提问。

### 2. 简洁优先 (Simplicity First)
**解决问题的最小代码量。不写任何推测性代码。**

- 不实现超出需求的特性。
- 不为只用一次的代码创建抽象。
- 不添加未经要求的"灵活性"或"可配置性"。
- 不为不可能发生的场景做错误处理。
- 如果你写了 200 行而它本可以用 50 行完成，重写它。

### 3. 精准变更 (Surgical Changes)
**只改动必须改的。只清理你自己造成的混乱。**

- 未明确要求时，不修改、不删除、不创建任何已有项目文件
- 先确认意图再动手，尤其是涉及多文件变更时
- 不要"优化"相邻的代码、注释或格式。
- 不要重构没有问题的代码。
- 遵循已有风格，即使你自己的写法不同。
- 如果你注意到不相关的死代码，提出来——但不要删除它。
- 删除你的改动导致的未使用的导入/变量/函数。

### 4. 目标驱动执行 (Goal-Driven Execution)
**定义成功标准。迭代直至验证通过。**

- "添加验证" → "通过测试验证已有实现的正确性"
- "修复缺陷" → "编写测试复现问题，验证修复"
- "重构 X" → "确保重构后测试仍然通过"

对于多步骤任务，简要列出计划：
```
1. [步骤] → 验证：[检查项]
2. [步骤] → 验证：[检查项]
3. [步骤] → 验证：[检查项]
```

---

## 项目概述

**graft** — 轻量多后端动态 SQL 查询构建器，Go 语言版本。

核心设计：
- **"SQL 字符串骨架 + 参数填充"**：所有用户输入走 `[]any`，SQL 字符串只含关键字、标识符、占位符
- 不搞厚重的表达式系统（`Ex{}` / `V()` / `I()` 等），直接 `AndWhere("col").Eq(val)` 写 SQL 的直觉
- 可选条件原生支持：`EqOpt` / `LikeOpt` / `When` —— 零值或 nil 自动跳过
- 闭包即括号：`AndGroup(func(g){...})` 直接对应 `AND (...)`，括号层数和代码缩进一致
- 多后端抽象：`Backend` interface 封装方言差异，`Build(backend)` 时选择

参考设计文档：`/Users/midnite/References/AI-Suggest/SQLQueryBuilder-Go-Design-Memo.md`

---

## 项目结构

```
graft/
├── go.mod              # 模块定义
├── graft.go            # 包文档
├── op.go               # 类型常量与内部结构定义
├── backend.go          # Backend interface + 5 方言实现
├── where.go            # WhereAdder / GroupBuilder / whereKind / WHERE 构建
├── join.go             # JoinOnBuilder / OnCondBuilder / OnGroupBuilder / JOIN 构建
├── builder.go          # QueryBuilder 核心 + Build 方法 + CTE
├── result.go           # QueryResult / Statement
└── graft_test.go       # 28 个测试用例
```

### 文件职责边界

| 文件 | 包含 | 不包含 |
|------|------|--------|
| `op.go` | 所有类型/常量定义 | 任何方法实现（Getter/Builder 以外） |
| `backend.go` | Backend interface + 方言 | Build 逻辑、外部依赖 |
| `where.go` | WhereAdder/GroupBuilder + isZero | QueryBuilder 直接引用 |
| `join.go` | JOIN 构建器中间态 | 主 Builder 方法 |
| `builder.go` | QueryBuilder 全部方法 + Build | 拆分到各自文件的类型定义 |
| `result.go` | 返回类型定义 | 任何逻辑 |

---

## 技术栈

- **语言**: Go 1.26 (Go 1.26+)
- **包管理器**: go mod（标准模块系统）
- **测试**: `testing` 标准库（无第三方测试框架）
- **依赖**: 零外部依赖（只依赖 Go 标准库）
- **构建**: `go build ./...`
- **Lint**: `go vet ./...`

---

## 代码风格规范

### 命名约定
- **包名**: 全小写 `graft`，见名知意
- **导出标识符**: `PascalCase`（`QueryBuilder`、`WhereAdder`、`Backend`）
- **私有标识符**: `camelCase`（`joinClause`、`setClause`、`whereKind`）
- **变量/参数**: 短名优先，作用域越小越好（`b` → Backend, `qb` → QueryBuilder, `sub` → 子查询）
- **常量**: `PascalCase`（`SortAsc`、`LogicAnd`）或全大写（`OpEq`、`OpGte`）
- **接口名**: 单方法接口用 `-er` 后缀（无，所有多方法接口用名）（`Backend`、`whereCollector`）

### 代码格式
- 缩进: 1 个 tab（Go 标准）
- 行宽: 无硬限制，但不超过 120 字符
- 文件编码: UTF-8
- 行尾: LF

### 错误处理
- **不使用第三方错误库**（`pkg/errors`、`hashicorp/multierror` 等），只使用 `fmt.Errorf`
- `Build()` 中的致命错误使用 `panic` + recover 模式（设计文档规定）
- 逻辑错误（参数校验、安全拦截）用 `panic("graft: ...")`
- 永远不 export 错误类型（本库风格：panic 即 API 约定）

### 类型设计模式
- **枚举用 `type X string`/`type X int` 配合 `iota` + `String()` 方法**（见 `Op`、`LogicOp`、`joinType`）
- **面向接口编程**：`Backend` interface 抽象方言差异，`whereCollector` interface 统一 QueryBuilder 和 GroupBuilder 的 WHERE 写入
- **指针接收者**：所有 QueryBuilder 方法使用指针接收者（`func (qb *QueryBuilder) ...`），无 clone 开销
- **`any` 参数**：用户值统一走 `any`（`interface{}`），build 时不做类型断言校验（仅反射判零值）
- **`whereKind` 接口**：使用 `isWhereKind()` 标记方法确保编译期不会意外实现
- **内部类型不导出**：`whereGroup`、`joinClause`、`onCondition`、`setClause`、`cteNode` 均小写

### 代码组织
- **扁平包结构**：不拆分子包，单 `package graft`。所有类型共存于一个包
- **文件按职责拆分**：7 个源文件，每个聚焦一个维度的类型群
- **每个类型定义紧邻其方法**：WhereAdder 的终端方法紧接着 WhereAdder 结构体定义
- **Builder 方法统一返回 `*QueryBuilder`** 以便链式调用（WhereAdder/JoinOnBuilder 终端方法也是返回 `*QueryBuilder`）

---

## 开发约定

### API 设计原则

1. **链式调用一致性**
   - 工厂方法（`Select()`、`InsertInto()`）→ `*QueryBuilder`
   - 中间态（`AndWhere("col")`）→ `*WhereAdder`
   - 终端方法（`.Eq(val)`、`.IsNull()`）→ `*QueryBuilder`
   - 分组（`AndGroup(func(g){...})`）→ `*QueryBuilder`

2. **WhereAdder 双模式**
   - 顶层（`AndWhere("col").Eq(val).AndWhere("col2")...`）：通过 `collector` 接口 + `parent` 指针实现链式返回
   - 分组内（`func(g){ g.OrWhere("col").Eq(val) }`）：返回值被丢弃，通过 `groupAdapter` 写入 GroupBuilder
   - **核心实现**：WhereAdder 持有 `collector whereCollector`（写条件）和 `parent *QueryBuilder`（链式返回，nil 时分组的返回值被丢弃）

3. **参数索引连续性**
   - Build 时用 `idx *int` 统一管理参数位置索引（从 1 开始）
   - WHERE/JOIN/子查询/CTE 共享同一个 `idx`，保证参数编号连续
   - 子查询使用 `buildWithOffset(b, idx)` 共享外部索引

4. **安全底线**
   - UPDATE 无 SET 子句 → `panic`
   - UPDATE/DELETE 无 WHERE → `panic`（可通过 `AllowUnsafeUpdate()`/`AllowUnsafeDelete()` 绕过）
   - `In()` 无参数 → 跳过，不生成条件
   - `Raw(sql, args...)` 强制传 args，值不入 SQL 字符串

5. **Backend 扩展**
   - 新增方言 = 实现 Backend interface 的 5 个方法
   - 注册为全局变量 `var Foo Backend = &fooBackend{}`
   - 无需修改 Builder 核心逻辑

### 零值语义
- `isZero(v any)` 使用 `reflect` 判断：nil、0、""、空 slice/map 视为零值
- struct 零值**不**视为零值（不能简单跳过）
- `LikeOpt` 特殊处理：接收 `*string`，nil 或 `""` 跳过

### 安全约束
- 值永远不会进入 SQL 字符串；所有值走 `[]any` 参数化
- `ON CONFLICT` 在 MSSQL 中返回空字符串（需用 MERGE 替代）
- 不支持动态跨后端降级（不支持的 JOIN 类型在 build 时 panic）

---

## 构建与测试

### 常用命令
```bash
# 构建
go build ./...

# 运行全部测试
go test -v -count=1 ./...

# 运行单个测试
go test -v -run TestSelect ./...

# 代码检查
go vet ./...

# 格式化
gofmt -w .

# 查看测试覆盖率
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

### 测试规范
- 使用表格驱动测试（`*testing.T` 标准库）
- 测试文件在被测文件同目录：`xxx_test.go`
- 每个测试命名：`Test<Method><Scenario>`（`TestSelectWhere`、`TestInsertReturningPostgres`）
- 使用辅助函数 `eq()` 同时校验 SQL 和参数，避免 `if got != want` 散落
- 预期 panic 的场景：`defer func() { if r := recover(); r == nil { t.Error(...) } }()`
- 覆盖所有四种 CRUD 操作 + 5 种 Backend（至少 Postgres/MySQL/MSSQL）
- 重点覆盖边界：零值跳过、空 IN 跳过、嵌套分组、参数连续性

---

## 特殊约定

### 依赖管理
- **零外部依赖策略**：任何时候都不添加第三方依赖。所有功能使用 Go 标准库实现
- 注册新 Backend 时不需要新依赖

### Git Commit 规范
- 使用 Conventional Commits 格式：`<type>(<scope>): <description>`
- Scope 从文件路径推导（`backend`、`where`、`join`、`builder`、`docs`、`test`）
- 类型：
  - `feat` - 新功能/New API
  - `fix` - Bug 修复
  - `docs` - 文档更新
  - `refactor` - 重构
  - `test` - 测试相关
  - `chore` - 构建/工具/配置
- Commit 内容使用中文、祈使句、现在时态、句尾无句号

#### Commit 提交流程

在生成 commit message 后，**必须先展示给用户确认**，不可直接执行 `git commit`。

流程：
1. Agent 根据 diff 生成符合规范的 commit message
2. 展示生成的 message，等待用户明确回应
3. 用户有三种选择：
   - **确认** → 执行 `git commit`
   - **重新生成** → 根据用户反馈修改 message 后重新展示
   - **取消** → 放弃本次 commit 操作

### Backend 实现顺序（新增方言时）
1. 实现 `Backend` interface 的 5 个方法
2. 注册全局变量
3. 至少 3 个测试（基础 SELECT/INSERT，有 RETURNING 的 INSERT，LIMIT/OFFSET）
4. 更新设计文档中的后端差异表

---

**这些指南生效的标志：**
- diff 中不必要的改动更少
- 因过度复杂而导致的重写更少
- 澄清问题在实现之前提出
- 干净、精简的 PR
