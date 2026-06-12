package graft

// Statement 表示一条 SQL 及其参数。
type Statement struct {
	SQL  string
	Args []any
}

// QueryResult 是 BuildResult 的返回值，支持多语句场景。
type QueryResult struct {
	SQL        string      // 主 SQL（单语句快捷方式）
	Args       []any       // 对应 SQL 的参数
	Statements []Statement // 多语句（RETURNING 降级时使用）
}
