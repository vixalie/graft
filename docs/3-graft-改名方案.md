# 方案：`sqlbuilder` → `graft` 包名迁移

## 背景

当前包名 `sqlbuilder` 在 Go 生态中辨识度低，同名项目多。经讨论决定重命名为 `graft`（嫁接/移植），寓意"将参数值嫁接到 SQL 骨架上"。

## 改动范围

共 **9 个源文件 + 2 个文档** 需要修改，所有改动为**机械替换**，无逻辑变更。

---

### 1. Go 源文件（8 个）

#### 1.1 `go.mod`（1 行）
```
module sqlbuilder  →  module graft
```

#### 1.2 包声明（7 个文件的第 1 行）
| 文件 | 改动 |
|------|------|
| `sqlbuilder.go` | `package sqlbuilder` → `package graft` |
| `op.go` | `package sqlbuilder` → `package graft` |
| `builder.go` | `package sqlbuilder` → `package graft` |
| `where.go` | `package sqlbuilder` → `package graft` |
| `join.go` | `package sqlbuilder` → `package graft` |
| `result.go` | `package sqlbuilder` → `package graft` |
| `backend.go` | `package sqlbuilder` → `package graft` |

#### 1.3 `sqlbuilder_test.go`（1 行）
```
package sqlbuilder  →  package graft
```

#### 1.4 panic 前缀（6 处）
| 文件:行 | 原文 | 改动 |
|---------|------|------|
| `builder.go:241` | `panic(fmt.Sprintf("sqlbuilder: row %d has...` | → `graft:` |
| `builder.go:309` | `panic(fmt.Sprintf("sqlbuilder: column %q not...` | → `graft:` |
| `builder.go:451` | `panic("sqlbuilder: UPDATE with no SET...` | → `graft:` |
| `builder.go:454` | `panic("sqlbuilder: UPDATE without WHERE...` | → `graft:` |
| `builder.go:457` | `panic("sqlbuilder: DELETE without WHERE...` | → `graft:` |
| `where.go:517` | `panic(fmt.Sprintf("sqlbuilder: unknown where kind...` | → `graft:` |

#### 1.5 `sqlbuilder.go` 注释文档（4 处）
```
// Package sqlbuilder 轻量多后端动态 SQL 查询构建器
→
// Package graft 轻量多后端动态 SQL 查询构建器

//	sql, args := sqlbuilder.Select("id", "name").
→
//	sql, args := graft.Select("id", "name").

//	    Build(sqlbuilder.Postgres)
→
//	    Build(graft.Postgres)
```

#### 1.6 `op.go` 注释头（1 处）
```
// sqlbuilder — 轻量多后端动态 SQL 查询构建器
→
// graft — 轻量多后端动态 SQL 查询构建器
```

---

### 2. 文档文件

#### 2.1 `AGENTS.md`（7 处引用）
- 项目概述中的包名
- 项目结构树中的文件名
- 代码风格中的包名引用
- 所有 `sqlbuilder` 引用 → `graft`

#### 2.2 `docs/SQLQueryBuilder-Go-Design-Memo.md`（约 30 处）
- 所有代码示例中的 `sqlbuilder.` → `graft.`
- 所有 `import "github.com/xxx/sqlbuilder"` → `graft`（或保持 `github.com/xxx/graft`）
- 所有 `panic("sqlbuilder: ...")` → `graft:`

#### 2.3 `docs/unfinished-items.md`（4 处，已归档到 [`docs/6-测试覆盖与遗留改进方案.md`](./6-测试覆盖与遗留改进方案.md)）
- `sqlbuilder_test.go` → `graft_test.go` 的引用

---

## 改动顺序

```
1. go.mod           → module graft
2. 所有 .go 文件    → package graft + panic 前缀 + 注释
3. sqlbuilder_test.go → package graft
4. AGENTS.md        → 更新所有引用
5. docs/*.md        → 更新所有引用
6. git mv sqlbuilder.go graft.go          （可选：重命名主文件）
7. git mv sqlbuilder_test.go graft_test.go（可选：重命名测试文件）
```

> **注意**：`sqlbuilder.go` 和 `sqlbuilder_test.go` 的文件名是否重命名取决于项目偏好。包名必须改（Go 要求），文件名可以保留原样（Go 不强制文件名匹配包名），但改成 `graft.go` / `graft_test.go` 更一致。

## 验证

```bash
# 1. 编译通过
go build ./...

# 2. 测试通过
go test -v -count=1 ./...

# 3. 无残留 sqlbuilder 引用
grep -rn "sqlbuilder" --include="*.go" --include="*.mod" --include="*.md" .
# 期望：无匹配（或仅限于注释中的历史记录说明）

# 4. 代码检查
go vet ./...
```

## 回滚方案

```
git revert HEAD    # 如果已提交
```

或手动将所有 `graft` 替换回 `sqlbuilder`。
