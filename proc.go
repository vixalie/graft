package graft

import "strings"

// procArg 表示 ProcBuilder 中的一个参数。
//
// name 为空字符串时表示位置参数，非空时表示命名参数（按各后端能力在 Build() 中转换）。
type procArg struct {
	name  string
	value any
}

// ProcBuilder 构建存储过程调用 SQL。
//
// 不执行 SQL，不涉及连接管理，不处理结果集——仅生成 (string, []any) 给调用方自行执行。
// 跨后端能力差异：
//
//   - PostgreSQL FUNCTION（默认）：SELECT * FROM "name"($1, $2)
//   - PostgreSQL PROCEDURE (AsProcedure)：CALL "name"($1, $2)
//   - MySQL/MariaDB：CALL `name`(?, ?)
//   - MSSQL：EXEC [name] @p1, @p2
//   - SQLite：Build() panic
//
// 命名参数按后端能力适配：PG 生成 `name => $N`，MSSQL 生成 `@name = @pN`，
// MySQL/MariaDB 静默退化为位置参数。
//
// 零侵入：ProcBuilder 是独立类型，不修改 Backend interface、QueryBuilder、
// Statement 等任何现有符号。
type ProcBuilder struct {
	backend Backend
	name    string
	args    []procArg
	asProc  bool
}

// Call 创建一个存储过程调用构建器。
//
// 参数：
//   - name：存储过程名，支持 schema 限定（如 "schema.proc"）。
//   - backend：可选方言后端，缺省时使用 Mysql。
func Call(name string, backend ...Backend) *ProcBuilder {
	var b Backend
	if len(backend) > 0 {
		b = backend[0]
	}
	return &ProcBuilder{backend: b, name: name}
}

// Arg 追加一个位置参数。
func (pb *ProcBuilder) Arg(val any) *ProcBuilder {
	pb.args = append(pb.args, procArg{value: val})
	return pb
}

// Args 追加多个位置参数。
func (pb *ProcBuilder) Args(vals ...any) *ProcBuilder {
	for _, v := range vals {
		pb.args = append(pb.args, procArg{value: v})
	}
	return pb
}

// Param 追加一个命名参数。
//
// name 不应包含 "@" 前缀（内部自动去除）。在 MySQL/MariaDB 上退化为
// 位置参数（名称仅作代码文档用途）。
//
// 若 name 去除 "@" 后为空字符串，调用立即 panic。
func (pb *ProcBuilder) Param(name string, val any) *ProcBuilder {
	if strings.TrimPrefix(name, "@") == "" {
		panic("graft: parameter name must not be empty")
	}
	pb.args = append(pb.args, procArg{name: name, value: val})
	return pb
}

// AsProcedure 切换为 PROCEDURE 风格（仅 PostgreSQL 生效）。
//
// PostgreSQL 默认以 FUNCTION 风格（SELECT * FROM func($1)）生成，
// 调用此方法后改为 CALL 风格（仅 PG14+ PROCEDURE 使用）。
// 在非 PostgreSQL 后端上为 no-op。
func (pb *ProcBuilder) AsProcedure() *ProcBuilder {
	pb.asProc = true
	return pb
}

// Build 生成最终的 SQL 字符串和参数列表。
//
// 返回 (string, []any)，与 QueryBuilder.Build() 签名一致。
//
// 可能 panic 的场景：
//   - 过程名为空："graft: stored procedure name must not be empty"
//   - SQLite 后端："graft: SQLite does not support stored procedures"
//   - Arg/Args 与 Param 混用："graft: cannot mix positional and named parameters"
//   - Param name 去除 @ 前缀后为空："graft: parameter name must not be empty"
func (pb *ProcBuilder) Build() (string, []any) {
	b := resolveBackend([]Backend{pb.backend})

	if pb.name == "" {
		panic("graft: stored procedure name must not be empty")
	}

	if _, isSqlite := b.(*sqliteBackend); isSqlite {
		panic("graft: SQLite does not support stored procedures")
	}

	hasNamed := false
	for _, a := range pb.args {
		if a.name != "" {
			hasNamed = true
		}
	}
	if hasNamed {
		for _, a := range pb.args {
			if a.name == "" {
				panic("graft: cannot mix positional and named parameters")
			}
		}
	}

	values := make([]any, 0, len(pb.args))
	for _, a := range pb.args {
		values = append(values, a.value)
	}

	quotedName := quoteQualifiedColumn(b, pb.name)

	var sb strings.Builder
	switch b.(type) {
	case *postgresBackend:
		if pb.asProc {
			sb.WriteString("CALL ")
		} else {
			sb.WriteString("SELECT * FROM ")
		}
		sb.WriteString(quotedName)
	case *mssqlBackend:
		sb.WriteString("EXEC ")
		sb.WriteString(quotedName)
	default:
		sb.WriteString("CALL ")
		sb.WriteString(quotedName)
	}

	if len(pb.args) == 0 {
		if _, isMssql := b.(*mssqlBackend); !isMssql {
			sb.WriteString("()")
		}
		return sb.String(), values
	}

	_, namedStyle := namedParamSyntax(b)

	// MSSQL 位置参数 / 命名参数都不使用括号：EXEC [name] @p1 或 EXEC [name] @a = @p1
	_, isMssql := b.(*mssqlBackend)
	if isMssql {
		sb.WriteByte(' ')
	} else {
		sb.WriteByte('(')
	}
	for i, a := range pb.args {
		if i > 0 {
			sb.WriteString(", ")
		}
		switch {
		case hasNamed && namedStyle == namedStyleArrow:
			name := strings.TrimPrefix(a.name, "@")
			if name == "" {
				panic("graft: parameter name must not be empty")
			}
			sb.WriteString(name)
			sb.WriteString(" => ")
			sb.WriteString(b.Placeholder(i + 1))
		case hasNamed && namedStyle == namedStyleAt:
			name := strings.TrimPrefix(a.name, "@")
			if name == "" {
				panic("graft: parameter name must not be empty")
			}
			sb.WriteByte('@')
			sb.WriteString(name)
			sb.WriteString(" = ")
			sb.WriteString(b.Placeholder(i + 1))
		default:
			sb.WriteString(b.Placeholder(i + 1))
		}
	}
	if !isMssql {
		sb.WriteByte(')')
	}

	return sb.String(), values
}

// namedParamStyle 标识某个后端命名参数的语法形式。
type namedParamStyle int

const (
	namedStyleNone namedParamStyle = iota // 不支持命名参数
	namedStyleArrow                       // name => $N（PG）
	namedStyleAt                          // @name = @pN（MSSQL）
)

// namedParamSyntax 返回后端是否支持命名参数以及对应的语法形式。
//
// 注：即使当前调用是位置参数模式，此函数也确定后端的能力。
// 是否最终生成命名参数由 Build() 根据 args 中是否存在 name != "" 决定。
func namedParamSyntax(b Backend) (bool, namedParamStyle) {
	switch b.(type) {
	case *postgresBackend:
		return true, namedStyleArrow
	case *mssqlBackend:
		return true, namedStyleAt
	default:
		return false, namedStyleNone
	}
}
