package graft

import (
	"fmt"
	"strings"
)

// Backend 封装 SQL 方言差异。
type Backend interface {
	// Placeholder 返回第 i 个参数的占位符（1-indexed）。
	Placeholder(i int) string

	// QuoteIdent 引用标识符。
	QuoteIdent(name string) string

	// LimitOffset 返回 LIMIT / OFFSET 子句。
	// limit 或 offset 为 nil 表示未设置。
	LimitOffset(limit, offset *int) string

	// Returning 返回 RETURNING 子句。
	// 返回 nil 表示不支持（MySQL/SQLite），build 时会拆成多语句。
	Returning(columns []string) *string

	// OnConflict 返回 ON CONFLICT 子句。
	OnConflict(columns []string, action ConflictAction, set []SetClause) string

	// SupportsJoinType 返回是否支持指定 JOIN 类型。
	SupportsJoinType(jt joinType) bool

	// SupportsUpsertSyntax 返回是否支持指定 ON CONFLICT 动作。
	SupportsUpsertSyntax(action ConflictAction) bool
}

// ─── 全局 Backend 单例 ───

var (
	Postgres Backend = &postgresBackend{}
	Mysql    Backend = &mysqlBackend{}
	MariaDB  Backend = &mariaDBBackend{}
	Mssql    Backend = &mssqlBackend{}
	Sqlite   Backend = &sqliteBackend{}
)

// ─── Postgres ───

type postgresBackend struct{}

func (b *postgresBackend) Placeholder(i int) string {
	return fmt.Sprintf("$%d", i)
}

func (b *postgresBackend) QuoteIdent(name string) string {
	return `"` + name + `"`
}

func (b *postgresBackend) LimitOffset(limit, offset *int) string {
	if limit == nil && offset == nil {
		return ""
	}
	var lim, off int
	if limit != nil {
		lim = *limit
	}
	if offset != nil {
		off = *offset
	}
	switch {
	case limit != nil && offset != nil:
		return fmt.Sprintf("LIMIT %d OFFSET %d", lim, off)
	case limit != nil:
		return fmt.Sprintf("LIMIT %d", lim)
	default:
		return fmt.Sprintf("OFFSET %d", off)
	}
}

func (b *postgresBackend) Returning(columns []string) *string {
	s := "RETURNING " + joinStrings(columns, ", ")
	return &s
}

func (b *postgresBackend) OnConflict(columns []string, action ConflictAction, set []SetClause) string {
	if action == ConflictDoNothing {
		return fmt.Sprintf("ON CONFLICT (%s) DO NOTHING", joinStrings(columns, ", "))
	}
	if len(set) == 0 {
		return ""
	}
	assigns := make([]string, 0, len(set))
	for _, s := range set {
		assigns = append(assigns, fmt.Sprintf("%s = EXCLUDED.%s", s.Column, s.Column))
	}
	return fmt.Sprintf("ON CONFLICT (%s) DO UPDATE SET %s", joinStrings(columns, ", "), joinStrings(assigns, ", "))
}

func (b *postgresBackend) SupportsJoinType(jt joinType) bool         { return true }
func (b *postgresBackend) SupportsUpsertSyntax(a ConflictAction) bool { return true }

// ─── MySQL ───

type mysqlBackend struct{}

func (b *mysqlBackend) Placeholder(i int) string {
	return "?"
}

func (b *mysqlBackend) QuoteIdent(name string) string {
	return "`" + name + "`"
}

func (b *mysqlBackend) LimitOffset(limit, offset *int) string {
	if limit == nil && offset == nil {
		return ""
	}
	var lim, off int
	if limit != nil {
		lim = *limit
	}
	if offset != nil {
		off = *offset
	}
	switch {
	case limit != nil && offset != nil:
		return fmt.Sprintf("LIMIT %d OFFSET %d", lim, off)
	case limit != nil:
		return fmt.Sprintf("LIMIT %d", lim)
	default:
		return fmt.Sprintf("OFFSET %d", off)
	}
}

func (b *mysqlBackend) Returning(columns []string) *string {
	return nil
}

func (b *mysqlBackend) OnConflict(columns []string, action ConflictAction, set []SetClause) string {
	if action == ConflictDoNothing {
		return ""
	}
	// MySQL: ON DUPLICATE KEY UPDATE
	if len(set) == 0 {
		return ""
	}
	assigns := make([]string, 0, len(set))
	for _, s := range set {
		assigns = append(assigns, fmt.Sprintf("%s = VALUES(%s)", s.Column, s.Column))
	}
	return fmt.Sprintf("ON DUPLICATE KEY UPDATE %s", joinStrings(assigns, ", "))
}

func (b *mysqlBackend) SupportsJoinType(jt joinType) bool { return true }
func (b *mysqlBackend) SupportsUpsertSyntax(a ConflictAction) bool {
	return a != ConflictDoNothing
}

// ─── MSSQL ───

type mssqlBackend struct{}

func (b *mssqlBackend) Placeholder(i int) string {
	return fmt.Sprintf("@p%d", i)
}

func (b *mssqlBackend) QuoteIdent(name string) string {
	return "[" + name + "]"
}

func (b *mssqlBackend) LimitOffset(limit, offset *int) string {
	if limit == nil && offset == nil {
		return ""
	}
	var lim, off int
	if limit != nil {
		lim = *limit
	}
	if offset != nil {
		off = *offset
	}
	switch {
	case offset != nil:
		return fmt.Sprintf("OFFSET %d ROWS FETCH NEXT %d ROWS ONLY", off, lim)
	default:
		return fmt.Sprintf("OFFSET 0 ROWS FETCH NEXT %d ROWS ONLY", lim)
	}
}

func (b *mssqlBackend) Returning(columns []string) *string {
	cols := make([]string, len(columns))
	for i, c := range columns {
		cols[i] = "INSERTED." + c
	}
	s := "OUTPUT " + joinStrings(cols, ", ")
	return &s
}

func (b *mssqlBackend) OnConflict(columns []string, action ConflictAction, set []SetClause) string {
	// MSSQL 不支持 ON CONFLICT，需用 MERGE
	return ""
}

func (b *mssqlBackend) SupportsJoinType(jt joinType) bool          { return true }
func (b *mssqlBackend) SupportsUpsertSyntax(a ConflictAction) bool { return false }

// ─── SQLite ───

type sqliteBackend struct{}

func (b *sqliteBackend) Placeholder(i int) string {
	return "?"
}

func (b *sqliteBackend) QuoteIdent(name string) string {
	return `"` + name + `"`
}

func (b *sqliteBackend) LimitOffset(limit, offset *int) string {
	if limit == nil && offset == nil {
		return ""
	}
	var lim, off int
	if limit != nil {
		lim = *limit
	}
	if offset != nil {
		off = *offset
	}
	switch {
	case limit != nil && offset != nil:
		return fmt.Sprintf("LIMIT %d OFFSET %d", lim, off)
	case limit != nil:
		return fmt.Sprintf("LIMIT %d", lim)
	default:
		return fmt.Sprintf("OFFSET %d", off)
	}
}

func (b *sqliteBackend) Returning(columns []string) *string {
	// SQLite 3.35+ supports RETURNING
	s := "RETURNING " + joinStrings(columns, ", ")
	return &s
}

func (b *sqliteBackend) OnConflict(columns []string, action ConflictAction, set []SetClause) string {
	if action == ConflictDoNothing {
		return fmt.Sprintf("ON CONFLICT (%s) DO NOTHING", joinStrings(columns, ", "))
	}
	if len(set) == 0 {
		return ""
	}
	assigns := make([]string, 0, len(set))
	for _, s := range set {
		assigns = append(assigns, fmt.Sprintf("%s = EXCLUDED.%s", s.Column, s.Column))
	}
	return fmt.Sprintf("ON CONFLICT (%s) DO UPDATE SET %s", joinStrings(columns, ", "), joinStrings(assigns, ", "))
}

func (b *sqliteBackend) SupportsJoinType(jt joinType) bool {
	return jt != joinRight && jt != joinFull
}
func (b *sqliteBackend) SupportsUpsertSyntax(a ConflictAction) bool { return true }

// ─── MariaDB ───
//
// MariaDB 10.11+ 支持 PostgreSQL 风格的 ON CONFLICT DO NOTHING。
// 其余语义（占位符、引号、LIMIT/OFFSET、ON DUPLICATE KEY UPDATE）继承自 MySQL。
// 早期版本（< 10.11）的 DO NOTHING 请改用 INSERT IGNORE 走 Raw 路径。

type mariaDBBackend struct{}

func (b *mariaDBBackend) Placeholder(i int) string { return "?" }

func (b *mariaDBBackend) QuoteIdent(name string) string { return "`" + name + "`" }

func (b *mariaDBBackend) LimitOffset(limit, offset *int) string {
	if limit == nil && offset == nil {
		return ""
	}
	var lim, off int
	if limit != nil {
		lim = *limit
	}
	if offset != nil {
		off = *offset
	}
	switch {
	case limit != nil && offset != nil:
		return fmt.Sprintf("LIMIT %d OFFSET %d", lim, off)
	case limit != nil:
		return fmt.Sprintf("LIMIT %d", lim)
	default:
		return fmt.Sprintf("OFFSET %d", off)
	}
}

func (b *mariaDBBackend) Returning(columns []string) *string { return nil }

func (b *mariaDBBackend) OnConflict(columns []string, action ConflictAction, set []SetClause) string {
	if action == ConflictDoNothing {
		return fmt.Sprintf("ON CONFLICT (%s) DO NOTHING", joinStrings(columns, ", "))
	}
	// DO UPDATE 走 MySQL 的 ON DUPLICATE KEY UPDATE
	return (&mysqlBackend{}).OnConflict(columns, action, set)
}

func (b *mariaDBBackend) SupportsJoinType(jt joinType) bool          { return true }
func (b *mariaDBBackend) SupportsUpsertSyntax(a ConflictAction) bool { return true }

// ─── helper ───

// quoteQualifiedColumn 将点分列名（如 "users.id"）拆分为各段分别引号包裹。
// 单段（无点）也正确处理。
func quoteQualifiedColumn(b Backend, col string) string {
	parts := strings.Split(col, ".")
	for i, p := range parts {
		parts[i] = b.QuoteIdent(p)
	}
	return strings.Join(parts, ".")
}

func joinStrings(elems []string, sep string) string {
	if len(elems) == 0 {
		return ""
	}
	var result string
	for i, e := range elems {
		if i > 0 {
			result += sep
		}
		result += e
	}
	return result
}

// resolveBackend 解析 Build 参数中的 Backend。
func resolveBackend(backend []Backend) Backend {
	if len(backend) > 0 && backend[0] != nil {
		return backend[0]
	}
	return Mysql
}
