package graft

import (
	"fmt"
	"strings"
)

// ParamDir 表示存储过程参数的方向。
//
// 使用 int 底层类型以保持 DirIn 的零值语义——procArg{value: v} 结构体
// 字面量的 dir 字段自动为 DirIn，现有代码零改动即可获得正确的向后兼容行为。
type ParamDir int

const (
	DirIn    ParamDir = iota // 输入参数（默认，零值）
	DirOut                   // 输出参数
	DirInOut                 // 输入输出参数
)

func (d ParamDir) String() string {
	switch d {
	case DirIn:
		return "IN"
	case DirOut:
		return "OUT"
	case DirInOut:
		return "INOUT"
	default:
		return fmt.Sprintf("ParamDir(%d)", int(d))
	}
}

// procArg 表示 ProcBuilder 中的一个参数。
//
// name 为空字符串时表示位置参数，非空时表示命名参数（按各后端能力在 Build() 中转换）。
// dir 表示参数方向，零值 DirIn（输入参数）保证向后兼容。
type procArg struct {
	name  string
	value any
	dir   ParamDir
}

// ProcBuilder 构建存储过程调用 SQL。
//
// 不执行 SQL，不涉及连接管理，不处理结果集——仅生成 (string, []any) 给调用方自行执行。
// 跨后端能力差异：
//
//   - PostgreSQL FUNCTION（默认）：SELECT * FROM "name"($1, $2)
//   - PostgreSQL PROCEDURE (AsProcedure)：CALL "name"($1, $2)
//   - PostgreSQL SCALAR (AsScalar)：SELECT "name"($1)
//   - MySQL/MariaDB：CALL `name`(?, ?)
//   - MSSQL：EXEC [name] @p1, @p2
//   - SQLite：Build() panic
//
// 命名参数按后端能力适配：PG 生成 `name => $N`，MSSQL 生成 `@name = @pN`，
// MySQL/MariaDB 静默退化为位置参数。
//
// 参数方向：
//
//	ArgOut(val) / ArgInOut(val) 用于标记输出参数。
//
//	MSSQL 上生成 @pN OUTPUT 关键字。注意：当前版本中 DirOut 和 DirInOut
//	在 MSSQL 上均生成 "OUTPUT"，SQL 语法等价；两者的语义差异仅在过程定义
//	和调用者使用 sql.Out{} 时有意义。
//
//	非 MSSQL 后端上，方向标记不产生额外关键字（PG 调用侧不写方向关键字），
//	但值仍会出现在参数列表中。
//
//	在 MySQL/MariaDB 上使用 ArgOut/ArgInOut → Build() 时 panic。
//	MySQL 的 OUT 参数需使用用户变量（CALL proc(?, @out_var)），
//	请走 graft.Raw() 逃生舱自行处理。
//
// 命名参数 + OUTPUT：
//
//	ParamOut/ParamInOut 当前不提供。如需在 MSSQL 上同时使用命名参数
//	和 OUTPUT 标记（如 EXEC [proc] @name = @p1 OUTPUT），有以下选择：
//	- 改用位置参数 + ArgOut：Param("name", v) → Arg(v)
//	- 走 Raw() 逃生舱：Raw("EXEC [proc] @name = ?, @result = ? OUTPUT", ...)
//
// PostgreSQL 返回值：
//
//	FUNCTION 模式（默认）：返回值通过 SELECT * FROM func() 的结果集获取，
//	使用 db.QueryRow().Scan() 读取。OUT 参数作为额外结果列出现在行中。
//
//	PROCEDURE 模式 (AsProcedure)：INOUT 参数值通过 CALL 的结果集行返回，
//	同样使用 db.QueryRow().Scan() 读取。与 MSSQL 不同，PG 不需要 sql.Out{}。
//
//	MSSQL OUTPUT 参数：使用 sql.Out{Dest: &var} 作为值传入 ArgOut()，
//	执行后由 database/sql 驱动填充。
//
// 零侵入：ProcBuilder 是独立类型，不修改 Backend interface、QueryBuilder、
// Statement 等任何现有符号。
type ProcBuilder struct {
	backend  Backend
	name     string
	args     []procArg
	asProc   bool
	asScalar bool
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
//
// 与 AsScalar() 互斥——同时设置时 Build() 时 panic。
func (pb *ProcBuilder) AsProcedure() *ProcBuilder {
	pb.asProc = true
	return pb
}

// ArgOut 追加一个位置参数，标记为 OUT。
//
// MSSQL 上生成 @pN OUTPUT。
// MySQL/MariaDB 上 Build() 时 panic（OUT 参数需用户变量，不在 ProcBuilder 支持范围内）。
// PG 上无额外关键字（调用侧不写方向），值仍出现在参数列表中。
func (pb *ProcBuilder) ArgOut(val any) *ProcBuilder {
	pb.args = append(pb.args, procArg{value: val, dir: DirOut})
	return pb
}

// ArgInOut 追加一个位置参数，标记为 INOUT。
//
// 与 ArgOut 在 MSSQL 上生成相同的 @pN OUTPUT 关键字；两者在 SQL 语法上等价，
// 语义差异由过程定义和 sql.Out{} 处理。
func (pb *ProcBuilder) ArgInOut(val any) *ProcBuilder {
	pb.args = append(pb.args, procArg{value: val, dir: DirInOut})
	return pb
}

// AsScalar 切换为标量函数调用风格（仅 PostgreSQL 生效）。
//
// 默认 PG FUNCTION 模式生成 SELECT * FROM func($1)，
// 调用此方法后改为 SELECT func($1)（去掉 * FROM）。
//
// 与非 PG 后端组合为 no-op。
//
// 与 AsProcedure() 互斥——同时设置时 Build() 时 panic。
func (pb *ProcBuilder) AsScalar() *ProcBuilder {
	pb.asScalar = true
	return pb
}

// Build 生成最终的 SQL 字符串和参数列表。
//
// 返回 (string, []any)，与 QueryBuilder.Build() 签名一致。
//
// 可能 panic 的场景：
//   - 过程名为空："graft: stored procedure name must not be empty"
//   - SQLite 后端："graft: SQLite does not support stored procedures"
//   - AsScalar + AsProcedure 同时设置："graft: AsScalar and AsProcedure cannot be set simultaneously"
//   - MySQL/MariaDB 使用 ArgOut/ArgInOut："graft: MySQL does not support OUT/INOUT parameters ..."
//   - Arg/Args 与 Param 混用："graft: cannot mix positional and named parameters"
//   - Param name 去除 @ 前缀后为空："graft: parameter name must not be empty"
func (pb *ProcBuilder) Build() (string, []any) {
	b := resolveBackend([]Backend{pb.backend})

	if pb.name == "" {
		panic("graft: stored procedure name must not be empty")
	}

	if pb.asScalar && pb.asProc {
		panic("graft: AsScalar and AsProcedure cannot be set simultaneously")
	}

	if _, isSqlite := b.(*sqliteBackend); isSqlite {
		panic("graft: SQLite does not support stored procedures")
	}

	if _, isMysql := b.(*mysqlBackend); isMysql {
		for i, a := range pb.args {
			if a.dir != DirIn {
				panic(fmt.Sprintf("graft: MySQL does not support OUT/INOUT parameters (parameter #%d has %s); use user variables (e.g. CALL proc(?, @out_var) + SELECT @out_var) or graft.Raw()", i+1, a.dir))
			}
		}
	}
	if _, isMariaDB := b.(*mariaDBBackend); isMariaDB {
		for i, a := range pb.args {
			if a.dir != DirIn {
				panic(fmt.Sprintf("graft: MariaDB does not support OUT/INOUT parameters (parameter #%d has %s); use user variables (e.g. CALL proc(?, @out_var) + SELECT @out_var) or graft.Raw()", i+1, a.dir))
			}
		}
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
		switch {
		case pb.asProc:
			sb.WriteString("CALL ")
		case pb.asScalar:
			sb.WriteString("SELECT ")
		default:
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
			sb.WriteString(buildParamWithDir(b, i+1, a.dir))
		case hasNamed && namedStyle == namedStyleAt:
			name := strings.TrimPrefix(a.name, "@")
			if name == "" {
				panic("graft: parameter name must not be empty")
			}
			sb.WriteByte('@')
			sb.WriteString(name)
			sb.WriteString(" = ")
			sb.WriteString(buildParamWithDir(b, i+1, a.dir))
		default:
			sb.WriteString(buildParamWithDir(b, i+1, a.dir))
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
	namedStyleNone  namedParamStyle = iota // 不支持命名参数
	namedStyleArrow                        // name => $N（PG）
	namedStyleAt                           // @name = @pN（MSSQL）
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

// paramDirectionSuffix 返回参数方向的后缀标记。
//
// DirIn 返回空串。非 MSSQL 后端对方向标记不响应，也返回空串。
func paramDirectionSuffix(b Backend, dir ParamDir) string {
	if dir == DirIn {
		return ""
	}
	switch b.(type) {
	case *mssqlBackend:
		return " OUTPUT"
	default:
		return ""
	}
}

// buildParamWithDir 返回第 idx 个参数对应的占位符（含方向后缀）。
//
// DirIn 时等价于 b.Placeholder(idx)；非 DirIn 时追加 paramDirectionSuffix。
func buildParamWithDir(b Backend, idx int, dir ParamDir) string {
	ph := b.Placeholder(idx)
	if dir != DirIn {
		ph += paramDirectionSuffix(b, dir)
	}
	return ph
}
