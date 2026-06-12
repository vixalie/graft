package graft

// Statement 表示一条 SQL 及其参数。
type Statement struct {
	SQL  string
	Args []any
}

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
