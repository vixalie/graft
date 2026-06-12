// graft — 轻量多后端动态 SQL 查询构建器
//
// 所有用户输入走 []any，SQL 字符串只含关键字、标识符、占位符。
package graft

// Op 表示 SQL 比较运算符。
type Op string

const (
	OpEq   Op = "="
	OpNeq  Op = "<>"
	OpGt   Op = ">"
	OpGte  Op = ">="
	OpLt   Op = "<"
	OpLte  Op = "<="
	OpLike Op = "LIKE"
)

func (o Op) String() string { return string(o) }

// LogicOp 表示条件之间的逻辑连接词。
type LogicOp string

const (
	LogicAnd LogicOp = " AND "
	LogicOr  LogicOp = " OR "
)

func (l LogicOp) String() string { return string(l) }

// SortOrder 表示排序方向。
type SortOrder string

const (
	SortAsc  SortOrder = "ASC"
	SortDesc SortOrder = "DESC"
)

func (s SortOrder) String() string { return string(s) }

// UnionType 表示 CTE 中 UNION 的类型。
type UnionType string

const (
	UnionAll      UnionType = "UNION ALL"
	UnionDistinct UnionType = "UNION"
)

func (u UnionType) String() string { return string(u) }

// joinType 表示 JOIN 类型。
type joinType int

const (
	joinInner joinType = iota
	joinLeft
	joinRight
	joinFull
	joinCross
)

func (j joinType) String() string {
	switch j {
	case joinInner:
		return "INNER"
	case joinLeft:
		return "LEFT"
	case joinRight:
		return "RIGHT"
	case joinFull:
		return "FULL OUTER"
	case joinCross:
		return "CROSS"
	default:
		return "INNER"
	}
}

// onConditionKind 表示 ON 条件的类型。
type onConditionKind int

const (
	onCondEq onConditionKind = iota
	onCondValue
	onCondGroup
	onCondRaw
	onCondIn
)

// ConflictAction 表示 ON CONFLICT 的动作。
type ConflictAction string

const (
	ConflictDoNothing ConflictAction = "DO NOTHING"
	ConflictDoUpdate  ConflictAction = "DO UPDATE"
)

// columnRole 标记列名的语义类型。
type columnRole int

const (
	colRoleIdent columnRole = iota // 标识符 — 需 QuoteIdent 引用
	colRoleExpr                    // 表达式 — 不引用，原样输出
)

// setClause 表示 SET 子句的一列。
type setClause struct {
	column     string
	val        any
	isSubquery bool
	sub        *QueryBuilder
}

// SetClause 描述 ON CONFLICT DO UPDATE 中的一列赋值。
//
// 注意：当前所有 Backend 实现（Postgres / MySQL / SQLite / MSSQL / MariaDB）
// 均使用 EXCLUDED.column / VALUES(column) 语法引用冲突行值，Value 字段被忽略。
// 如需赋值字面值，请使用 Raw 路径或等待后续版本实现。
type SetClause struct {
	Column string

	// Deprecated: 当前所有 Backend 均忽略此字段。
	// 语义在当前版本未定义，将在未来版本中实现或移除。
	Value any
}

// DoUpdate 描述 ON CONFLICT DO UPDATE 的配置。
type DoUpdate struct {
	Set []SetClause

	// Deprecated: 当前所有 Backend 均忽略此字段。
	Excluded []string
}

// whereGroup 表示 WHERE 条件组。
type whereGroup struct {
	logic LogicOp
	kind  whereKind
}

// orderByClause 表示 ORDER BY 子句。
type orderByClause struct {
	column string
	dir    SortOrder
	safe   bool
}

// cteNode 表示 CTE 节点。
type cteNode struct {
	name      string
	columns   []string
	anchor    *QueryBuilder
	recursive *QueryBuilder
	unionType UnionType
	isRec     bool
}

// selectSubquery 表示 SELECT 列表中的标量子查询列。
type selectSubquery struct {
	sub   *QueryBuilder
	alias string
}
