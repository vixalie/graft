package graft

import (
	"fmt"
	"strings"
)

// QueryBuilder 是 SQL 查询构建器的核心结构。
// 所有链式方法返回 *QueryBuilder，指针接收者，无 clone 开销。
type QueryBuilder struct {
	// SELECT
	selectMode bool
	columns    []string
	selectSubs []selectSubquery // 标量子查询列
	from       string
	fromAlias  string
	fromSub    *QueryBuilder // FROM 子查询
	joins      []joinClause
	wheres     []whereGroup
	orderBy    []orderByClause
	groupBy    []string
	having     []whereGroup
	limitVal   *int
	offsetVal  *int

	// INSERT
	insertMode  bool
	insertTable string
	insertCols  []string
	insertRows  [][]any
	insertFrom  *QueryBuilder // INSERT ... SELECT
	returning   []string
	conflict    *conflictClause

	// UPDATE
	updateMode  bool
	updateTable string
	setClauses  []setClause

	// DELETE
	deleteMode  bool
	deleteTable string

	// CTE
	ctes []cteNode

	// 列引用控制（Phase 2）
	quoteColumns bool // true = SELECT 列做智能引用（SelectIdent 启用）
	quoteGroupBy bool // true = GROUP BY 列做智能引用（GroupByIdent 启用）

	// 安全开关
	allowUnsafeUpdate bool
	allowUnsafeDelete bool
}

type conflictClause struct {
	columns []string
	action  ConflictAction
	do      *DoUpdate
}

// ═══════════════════════════════════════════
// 工厂方法
// ═══════════════════════════════════════════

// Select 创建一个 SELECT 查询。
func Select(columns ...string) *QueryBuilder {
	return &QueryBuilder{selectMode: true, columns: columns}
}

// SelectRaw 创建一个 SELECT 查询，列作为原始表达式。
//
// 与 Select 的关系：
//   - 当前版本下，SelectRaw 与 Select 完全等价（均不自动加引号包裹列名）。
//   - 未来若 Select 增加自动引号逻辑，SelectRaw 将保留为"原始表达式"语义。
//
// 当前用法建议：
//   - 若列名是简单标识符（如 "id", "name"），用 Select。
//   - 若列名是表达式（如 "COUNT(*)"），仍用 Select 或 SelectRaw 均可。
func SelectRaw(columns ...string) *QueryBuilder {
	return &QueryBuilder{selectMode: true, columns: columns}
}

// SelectIdent 创建一个 SELECT 查询，对列名做智能引用。
//
// 引用规则：
//   - 简单标识符（如 "id"）→ `id`
//   - 合格标识符（如 "d.name"）→ `d`.`name`
//   - "expr AS alias" → expr 保持原样 + alias 引用
//   - 纯表达式 → 保持原样
//
// 与 Select 的关系：
//   - Select() 列字符串原样输出（graft 7 号方案决策）
//   - SelectIdent() 对列做智能引用，行为可预测
//
// 示例：
//
//	SelectIdent("id", "name")              // SELECT `id`, `name`
//	SelectIdent("d.name AS dept")          // SELECT `d`.`name` AS `dept`
//	SelectIdent("COUNT(*) AS cnt")         // SELECT COUNT(*) AS `cnt`
func SelectIdent(columns ...string) *QueryBuilder {
	return &QueryBuilder{selectMode: true, columns: columns, quoteColumns: true}
}

// InsertInto 创建一个 INSERT 语句。
func InsertInto(table string) *QueryBuilder {
	return &QueryBuilder{insertMode: true, insertTable: table}
}

// Update 创建一个 UPDATE 语句。
func Update(table string) *QueryBuilder {
	return &QueryBuilder{updateMode: true, updateTable: table}
}

// DeleteFrom 创建一个 DELETE 语句。
func DeleteFrom(table string) *QueryBuilder {
	return &QueryBuilder{deleteMode: true, deleteTable: table}
}

// ═══════════════════════════════════════════
// 链式方法
// ═══════════════════════════════════════════

// ─── FROM ───

func (qb *QueryBuilder) From(table string, alias ...string) *QueryBuilder {
	qb.from = table
	if len(alias) > 0 {
		qb.fromAlias = alias[0]
	} else {
		qb.fromAlias = ""
	}
	return qb
}

func (qb *QueryBuilder) FromAs(table, alias string) *QueryBuilder {
	qb.from = table
	qb.fromAlias = alias
	return qb
}

// FromSubquery 使用子查询作为 FROM 源。
func (qb *QueryBuilder) FromSubquery(sub *QueryBuilder, alias string) *QueryBuilder {
	qb.fromSub = sub
	qb.fromAlias = alias
	return qb
}

// ─── WHERE ───

func (qb *QueryBuilder) AndWhere(column string) *WhereAdder {
	return &WhereAdder{
		collector: qb,
		parent:    qb,
		column:    column,
		logic:     LogicAnd,
		role:      colRoleIdent,
	}
}

func (qb *QueryBuilder) OrWhere(column string) *WhereAdder {
	return &WhereAdder{
		collector: qb,
		parent:    qb,
		column:    column,
		logic:     LogicOr,
		role:      colRoleIdent,
	}
}

// AndWhereExpr 添加一个表达式条件（不引用列名）。
// 适用于函数表达式如 YEAR(created_at)、SUM(amount) 等。
func (qb *QueryBuilder) AndWhereExpr(column string) *WhereAdder {
	return &WhereAdder{
		collector: qb,
		parent:    qb,
		column:    column,
		logic:     LogicAnd,
		role:      colRoleExpr,
	}
}

// OrWhereExpr 添加一个 OR 表达式条件（不引用列名）。
func (qb *QueryBuilder) OrWhereExpr(column string) *WhereAdder {
	return &WhereAdder{
		collector: qb,
		parent:    qb,
		column:    column,
		logic:     LogicOr,
		role:      colRoleExpr,
	}
}

func (qb *QueryBuilder) AndGroup(fn func(*GroupBuilder)) *QueryBuilder {
	g := &GroupBuilder{}
	fn(g)
	qb.wheres = append(qb.wheres, whereGroup{
		logic: LogicAnd,
		kind:  whereKindGroup{g.groups},
	})
	return qb
}

func (qb *QueryBuilder) OrGroup(fn func(*GroupBuilder)) *QueryBuilder {
	g := &GroupBuilder{}
	fn(g)
	qb.wheres = append(qb.wheres, whereGroup{
		logic: LogicOr,
		kind:  whereKindGroup{g.groups},
	})
	return qb
}

// AndExists 添加 EXISTS 子查询（AND）。
func (qb *QueryBuilder) AndExists(sub *QueryBuilder) *QueryBuilder {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: LogicAnd,
		kind:  whereKindExists{sub, false},
	})
	return qb
}

// AndNotExists 添加 NOT EXISTS 子查询（AND）。
func (qb *QueryBuilder) AndNotExists(sub *QueryBuilder) *QueryBuilder {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: LogicAnd,
		kind:  whereKindExists{sub, true},
	})
	return qb
}

// When 仅在 cond 为 true 时执行闭包。
func (qb *QueryBuilder) When(cond bool, fn func(*QueryBuilder) *QueryBuilder) *QueryBuilder {
	if cond {
		return fn(qb)
	}
	return qb
}

// ─── JOIN ───

func (qb *QueryBuilder) Join(table, alias string) *JoinOnBuilder {
	qb.joins = append(qb.joins, joinClause{joinType: joinInner, table: table, alias: alias})
	return &JoinOnBuilder{builder: qb, joinIdx: len(qb.joins) - 1}
}

func (qb *QueryBuilder) LeftJoin(table, alias string) *JoinOnBuilder {
	qb.joins = append(qb.joins, joinClause{joinType: joinLeft, table: table, alias: alias})
	return &JoinOnBuilder{builder: qb, joinIdx: len(qb.joins) - 1}
}

func (qb *QueryBuilder) RightJoin(table, alias string) *JoinOnBuilder {
	qb.joins = append(qb.joins, joinClause{joinType: joinRight, table: table, alias: alias})
	return &JoinOnBuilder{builder: qb, joinIdx: len(qb.joins) - 1}
}

func (qb *QueryBuilder) FullJoin(table, alias string) *JoinOnBuilder {
	qb.joins = append(qb.joins, joinClause{joinType: joinFull, table: table, alias: alias})
	return &JoinOnBuilder{builder: qb, joinIdx: len(qb.joins) - 1}
}

func (qb *QueryBuilder) CrossJoin(table string) *QueryBuilder {
	qb.joins = append(qb.joins, joinClause{joinType: joinCross, table: table})
	return qb
}

// CrossJoinAs 带别名的 CROSS JOIN。
func (qb *QueryBuilder) CrossJoinAs(table, alias string) *QueryBuilder {
	qb.joins = append(qb.joins, joinClause{joinType: joinCross, table: table, alias: alias})
	return qb
}

// JoinSubquery 子查询 JOIN。
func (qb *QueryBuilder) JoinSubquery(sub *QueryBuilder, alias string) *JoinOnBuilder {
	if alias == "" {
		panic("graft: JoinSubquery requires a non-empty alias")
	}
	qb.joins = append(qb.joins, joinClause{joinType: joinInner, subquery: sub, alias: alias})
	return &JoinOnBuilder{builder: qb, joinIdx: len(qb.joins) - 1}
}

// JoinCTE 使用 CTE 进行 JOIN。
func (qb *QueryBuilder) JoinCTE(cteName, alias string) *JoinOnBuilder {
	if alias == "" {
		panic("graft: JoinCTE requires a non-empty alias")
	}
	qb.joins = append(qb.joins, joinClause{joinType: joinInner, cteName: cteName, alias: alias})
	return &JoinOnBuilder{builder: qb, joinIdx: len(qb.joins) - 1}
}

// ─── INSERT ───

func (qb *QueryBuilder) Columns(cols ...string) *QueryBuilder {
	qb.insertCols = cols
	return qb
}

func (qb *QueryBuilder) Values(vals ...any) *QueryBuilder {
	if len(vals) > 0 {
		qb.insertRows = append(qb.insertRows, vals)
	}
	return qb
}

// Rows 设置 INSERT 的多行数据（替换语义）。
//
// 与 Values() 的关系：
//   - Values(vals...) → 追加单行到现有行列表
//   - Rows(rows...)   → 替换全部行（丢弃之前通过 Values() 添加的行）
//
// 若需保留之前通过 Values() 添加的行，请改用 Values() 而非 Rows()。
//
// Rows 同时会校验每行列数与 Columns() 一致，不一致时 panic。
func (qb *QueryBuilder) Rows(rows ...[]any) *QueryBuilder {
	if len(rows) == 0 {
		return qb
	}
	cols := len(qb.insertCols)
	for i, row := range rows {
		if len(row) != cols {
			panic(fmt.Sprintf("graft: row %d has %d values, expected %d", i, len(row), cols))
		}
	}
	qb.insertRows = rows
	return qb
}

// InsertSelect 设置 INSERT ... SELECT。
func (qb *QueryBuilder) InsertSelect(sub *QueryBuilder) *QueryBuilder {
	qb.insertFrom = sub
	return qb
}

func (qb *QueryBuilder) Returning(cols ...string) *QueryBuilder {
	qb.returning = cols
	return qb
}

// OnConflict 设置 ON CONFLICT DO NOTHING。
func (qb *QueryBuilder) OnConflict(columns []string, action ConflictAction) *QueryBuilder {
	qb.conflict = &conflictClause{columns: columns, action: action}
	return qb
}

// OnConflictDo 设置 ON CONFLICT DO UPDATE。
func (qb *QueryBuilder) OnConflictDo(columns []string, do DoUpdate) *QueryBuilder {
	qb.conflict = &conflictClause{columns: columns, action: ConflictDoUpdate, do: &do}
	return qb
}

// ─── UPDATE ───

func (qb *QueryBuilder) Set(column string, val any) *QueryBuilder {
	qb.setClauses = append(qb.setClauses, setClause{column: column, val: val})
	return qb
}

// SetOpt 设置 SET 列，零值/nil 自动跳过。
func (qb *QueryBuilder) SetOpt(column string, val any) *QueryBuilder {
	if isZero(val) {
		return qb
	}
	return qb.Set(column, val)
}

// SetSubquery 设置 SET 列为子查询结果。
func (qb *QueryBuilder) SetSubquery(column string, sub *QueryBuilder) *QueryBuilder {
	qb.setClauses = append(qb.setClauses, setClause{column: column, isSubquery: true, sub: sub})
	return qb
}

// ─── ORDER BY ───

func (qb *QueryBuilder) OrderBy(column string, dir SortOrder) *QueryBuilder {
	qb.orderBy = append(qb.orderBy, orderByClause{column: column, dir: dir})
	return qb
}

// OrderBySafe 带列名白名单校验的 ORDER BY。
func (qb *QueryBuilder) OrderBySafe(column string, dir SortOrder, allowed []string) *QueryBuilder {
	valid := false
	for _, a := range allowed {
		if a == column {
			valid = true
			break
		}
	}
	if !valid {
		panic(fmt.Sprintf("graft: column %q not in allowed sort columns", column))
	}
	return qb.OrderBy(column, dir)
}

// ─── GROUP BY / HAVING ───

func (qb *QueryBuilder) GroupBy(columns ...string) *QueryBuilder {
	qb.groupBy = columns
	qb.quoteGroupBy = false
	return qb
}

// GroupByIdent 设置 GROUP BY 子句，对列名做智能引用。
//
// 引用规则：
//   - 简单标识符（如 "dept"）→ `dept`
//   - 合格标识符（如 "d.name"）→ `d`.`name`
//   - 其他 → 原样输出
//
// 与 GroupBy 的关系：
//   - GroupBy() 列字符串原样输出（graft 7 号方案决策）
//   - GroupByIdent() 对列做智能引用
//
// 示例：
//
//	GroupByIdent("dept")        // GROUP BY `dept`
//	GroupByIdent("d.name")      // GROUP BY `d`.`name`
//	GroupByIdent("YEAR(date)")  // GROUP BY YEAR(date)
func (qb *QueryBuilder) GroupByIdent(columns ...string) *QueryBuilder {
	qb.groupBy = columns
	qb.quoteGroupBy = true
	return qb
}

func (qb *QueryBuilder) Having(fn func(*GroupBuilder)) *QueryBuilder {
	g := &GroupBuilder{}
	fn(g)
	qb.having = append(qb.having, g.groups...)
	return qb
}

// ─── LIMIT / OFFSET ───

func (qb *QueryBuilder) Limit(n int) *QueryBuilder {
	qb.limitVal = &n
	return qb
}

func (qb *QueryBuilder) Offset(n int) *QueryBuilder {
	qb.offsetVal = &n
	return qb
}

// ─── CTE ───

// WithCTE 添加一个简单 CTE。
func (qb *QueryBuilder) WithCTE(name string, sub *QueryBuilder) *QueryBuilder {
	qb.ctes = append(qb.ctes, cteNode{
		name:   name,
		anchor: sub,
	})
	return qb
}

// WithRecursive 添加一个递归 CTE。
func (qb *QueryBuilder) WithRecursive(name string, columns []string, anchor, recursive *QueryBuilder, union UnionType) *QueryBuilder {
	qb.ctes = append(qb.ctes, cteNode{
		name:      name,
		columns:   columns,
		anchor:    anchor,
		recursive: recursive,
		unionType: union,
		isRec:     true,
	})
	return qb
}

// ─── 安全开关 ───

// AllowUnsafeUpdate 允许无 WHERE 的 UPDATE。
func (qb *QueryBuilder) AllowUnsafeUpdate() *QueryBuilder {
	qb.allowUnsafeUpdate = true
	return qb
}

// AllowUnsafeDelete 允许无 WHERE 的 DELETE。
func (qb *QueryBuilder) AllowUnsafeDelete() *QueryBuilder {
	qb.allowUnsafeDelete = true
	return qb
}

// ─── SELECT 字段修饰方法 ───

// SelectSubquery 在 SELECT 列表中添加标量子查询。
func (qb *QueryBuilder) SelectSubquery(sub *QueryBuilder, alias string) *QueryBuilder {
	qb.selectSubs = append(qb.selectSubs, selectSubquery{sub: sub, alias: alias})
	return qb
}

// ═══════════════════════════════════════════
// Build 方法
// ═══════════════════════════════════════════

// Build 生成 SQL 字符串和参数。
// 默认 MySQL（? 占位符），可传 backend 覆盖。
func (qb *QueryBuilder) Build(backend ...Backend) (string, []any) {
	b := resolveBackend(backend)
	return qb.build(b)
}

// BuildResult 返回 QueryResult（含多语句支持）。
func (qb *QueryBuilder) BuildResult(backend ...Backend) *QueryResult {
	b := resolveBackend(backend)
	sql, args := qb.build(b)
	return &QueryResult{SQL: sql, Args: args, Statements: []Statement{{SQL: sql, Args: args}}}
}

func (qb *QueryBuilder) build(b Backend) (string, []any) {
	// 安全校验
	qb.checkSafety(b)

	var sb strings.Builder
	var args []any
	idx := 1

	// CTE（优先）
	if len(qb.ctes) > 0 {
		cteSQL, cteArgs := qb.buildCTEs(b, &idx)
		sb.WriteString(cteSQL)
		sb.WriteString(" ")
		args = append(args, cteArgs...)
	}

	// SELECT / INSERT / UPDATE / DELETE
	switch {
	case qb.selectMode:
		qb.buildSelectBody(&sb, b, &idx, &args)
	case qb.insertMode:
		qb.buildInsertBody(&sb, b, &idx, &args)
	case qb.updateMode:
		qb.buildUpdateBody(&sb, b, &idx, &args)
	case qb.deleteMode:
		qb.buildDeleteBody(&sb, b, &idx, &args)
	}

	return sb.String(), args
}

// buildWithOffset 为子查询/CTE 构建，共享外部 idx。
func (qb *QueryBuilder) buildWithOffset(b Backend, idx *int) (string, []any) {
	var sb strings.Builder
	var args []any
	qb.buildSelectBody(&sb, b, idx, &args)
	return sb.String(), args
}

// ═══════════════════════════════════════════
// 安全检查
// ═══════════════════════════════════════════

func (qb *QueryBuilder) checkSafety(b Backend) {
	if qb.updateMode && len(qb.setClauses) == 0 {
		panic("graft: UPDATE with no SET clauses (all values were zero/nil)")
	}
	if qb.updateMode && len(qb.wheres) == 0 && !qb.allowUnsafeUpdate {
		panic("graft: UPDATE without WHERE (call AllowUnsafeUpdate() to bypass)")
	}
	if qb.deleteMode && len(qb.wheres) == 0 && !qb.allowUnsafeDelete {
		panic("graft: DELETE without WHERE (call AllowUnsafeDelete() to bypass)")
	}
}

// ═══════════════════════════════════════════
// SELECT 构建
// ═══════════════════════════════════════════

func (qb *QueryBuilder) buildSelectBody(sb *strings.Builder, b Backend, idx *int, args *[]any) {
	// MSSQL OFFSET/FETCH 强制要求前置 ORDER BY
	if (qb.limitVal != nil || qb.offsetVal != nil) && len(qb.orderBy) == 0 {
		if _, ok := b.(*mssqlBackend); ok {
			panic("graft: MSSQL OFFSET/FETCH requires ORDER BY clause")
		}
	}

	sb.WriteString("SELECT ")

	hasCols := len(qb.columns) > 0
	hasSubs := len(qb.selectSubs) > 0

	if !hasCols && !hasSubs {
		sb.WriteString("*")
	} else {
		for i, col := range qb.columns {
			if i > 0 {
				sb.WriteString(", ")
			}
			if qb.quoteColumns {
				sb.WriteString(quoteColumnExpr(b, col))
			} else {
				sb.WriteString(col)
			}
		}
		for i, ss := range qb.selectSubs {
			if hasCols || i > 0 {
				sb.WriteString(", ")
			}
			subSQL, subArgs := ss.sub.buildWithOffset(b, idx)
			fmt.Fprintf(sb, "(%s) AS %s", subSQL, b.QuoteIdent(ss.alias))
			*args = append(*args, subArgs...)
		}
	}

	// FROM
	if qb.fromSub != nil {
		sb.WriteString(" FROM (")
		subSQL, subArgs := qb.fromSub.buildWithOffset(b, idx)
		sb.WriteString(subSQL)
		sb.WriteString(") AS ")
		sb.WriteString(b.QuoteIdent(qb.fromAlias))
		*args = append(*args, subArgs...)
	} else if qb.from != "" {
		sb.WriteString(" FROM ")
		sb.WriteString(b.QuoteIdent(qb.from))
		if qb.fromAlias != "" {
			sb.WriteString(" AS ")
			sb.WriteString(b.QuoteIdent(qb.fromAlias))
		}
	}

	// JOIN
	for _, j := range qb.joins {
		joinSQL := buildJoin(b, j, idx, args)
		sb.WriteString(joinSQL)
	}

	// WHERE
	if len(qb.wheres) > 0 {
		sb.WriteString(" WHERE ")
		whereSQL, whereArgs := buildWhereGroups(qb.wheres, b, idx)
		sb.WriteString(whereSQL)
		*args = append(*args, whereArgs...)
	}

	// GROUP BY
	if len(qb.groupBy) > 0 {
		sb.WriteString(" GROUP BY ")
		for i, col := range qb.groupBy {
			if i > 0 {
				sb.WriteString(", ")
			}
			if qb.quoteGroupBy {
				sb.WriteString(quoteIdentPart(b, col))
			} else {
				sb.WriteString(col)
			}
		}
	}

	// HAVING
	if len(qb.having) > 0 {
		sb.WriteString(" HAVING ")
		havingSQL, havingArgs := buildWhereGroups(qb.having, b, idx)
		sb.WriteString(havingSQL)
		*args = append(*args, havingArgs...)
	}

	// ORDER BY
	if len(qb.orderBy) > 0 {
		sb.WriteString(" ORDER BY ")
		for i, o := range qb.orderBy {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(quoteIdentPart(b, o.column))
			sb.WriteString(" ")
			sb.WriteString(o.dir.String())
		}
	}

	// LIMIT / OFFSET
	if lim := b.LimitOffset(qb.limitVal, qb.offsetVal); lim != "" {
		sb.WriteString(" ")
		sb.WriteString(lim)
	}
}

// ═══════════════════════════════════════════
// INSERT 构建
// ═══════════════════════════════════════════

func (qb *QueryBuilder) buildInsertBody(sb *strings.Builder, b Backend, idx *int, args *[]any) {
	fmt.Fprintf(sb, "INSERT INTO %s", b.QuoteIdent(qb.insertTable))

	// (col1, col2, ...)
	sb.WriteString(" (")
	for i, col := range qb.insertCols {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(b.QuoteIdent(col))
	}
	sb.WriteString(")")

	// VALUES
	if len(qb.insertRows) > 0 {
		sb.WriteString(" VALUES ")
		for ri, row := range qb.insertRows {
			if ri > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString("(")
			for vi := range row {
				if vi > 0 {
					sb.WriteString(", ")
				}
				sb.WriteString(b.Placeholder(*idx))
				*idx++
			}
			sb.WriteString(")")
			*args = append(*args, row...)
		}
	} else if qb.insertFrom != nil {
		sb.WriteString(" ")
		subSQL, subArgs := qb.insertFrom.buildWithOffset(b, idx)
		sb.WriteString(subSQL)
		*args = append(*args, subArgs...)
	}

	// ON CONFLICT / UPSERT
	if qb.conflict != nil {
		if !b.SupportsUpsertSyntax(qb.conflict.action) {
			panic(fmt.Sprintf("graft: ON CONFLICT %s is not supported by this backend", qb.conflict.action))
		}
		setClauses := make([]SetClause, 0)
		if qb.conflict.do != nil {
			setClauses = qb.conflict.do.Set
		}
		if conflictSQL := b.OnConflict(qb.conflict.columns, qb.conflict.action, setClauses); conflictSQL != "" {
			sb.WriteString(" ")
			sb.WriteString(conflictSQL)
		}
	}

	// RETURNING
	if len(qb.returning) > 0 {
		if ret := b.Returning(qb.returning); ret != nil {
			sb.WriteString(" ")
			sb.WriteString(*ret)
		}
	}
}

// ═══════════════════════════════════════════
// UPDATE 构建
// ═══════════════════════════════════════════

func (qb *QueryBuilder) buildUpdateBody(sb *strings.Builder, b Backend, idx *int, args *[]any) {
	fmt.Fprintf(sb, "UPDATE %s", b.QuoteIdent(qb.updateTable))

	// SET
	sb.WriteString(" SET ")
	for i, sc := range qb.setClauses {
		if i > 0 {
			sb.WriteString(", ")
		}
		if sc.isSubquery {
			subSQL, subArgs := sc.sub.buildWithOffset(b, idx)
			fmt.Fprintf(sb, "%s = (%s)", b.QuoteIdent(sc.column), subSQL)
			*args = append(*args, subArgs...)
		} else {
			fmt.Fprintf(sb, "%s = %s", b.QuoteIdent(sc.column), b.Placeholder(*idx))
			*idx++
			*args = append(*args, sc.val)
		}
	}

	// WHERE
	if len(qb.wheres) > 0 {
		sb.WriteString(" WHERE ")
		whereSQL, whereArgs := buildWhereGroups(qb.wheres, b, idx)
		sb.WriteString(whereSQL)
		*args = append(*args, whereArgs...)
	}

	// RETURNING
	if len(qb.returning) > 0 {
		if ret := b.Returning(qb.returning); ret != nil {
			sb.WriteString(" ")
			sb.WriteString(*ret)
		}
	}
}

// ═══════════════════════════════════════════
// DELETE 构建
// ═══════════════════════════════════════════

func (qb *QueryBuilder) buildDeleteBody(sb *strings.Builder, b Backend, idx *int, args *[]any) {
	fmt.Fprintf(sb, "DELETE FROM %s", b.QuoteIdent(qb.deleteTable))

	// WHERE
	if len(qb.wheres) > 0 {
		sb.WriteString(" WHERE ")
		whereSQL, whereArgs := buildWhereGroups(qb.wheres, b, idx)
		sb.WriteString(whereSQL)
		*args = append(*args, whereArgs...)
	}

	// RETURNING
	if len(qb.returning) > 0 {
		if ret := b.Returning(qb.returning); ret != nil {
			sb.WriteString(" ")
			sb.WriteString(*ret)
		}
	}
}

// ═══════════════════════════════════════════
// CTE 构建
// ═══════════════════════════════════════════

func (qb *QueryBuilder) buildCTEs(b Backend, idx *int) (string, []any) {
	if len(qb.ctes) == 0 {
		return "", nil
	}
	var sb strings.Builder
	var args []any

	sb.WriteString("WITH ")
	needRecursive := false
	for _, cte := range qb.ctes {
		if cte.isRec {
			needRecursive = true
			break
		}
	}
	if needRecursive {
		sb.WriteString("RECURSIVE ")
	}

	for i, cte := range qb.ctes {
		if i > 0 {
			sb.WriteString(", ")
		}
		sb.WriteString(cte.name)

		if len(cte.columns) > 0 {
			sb.WriteString(" (")
			for j, col := range cte.columns {
				if j > 0 {
					sb.WriteString(", ")
				}
				sb.WriteString(col)
			}
			sb.WriteString(")")
		}

		sb.WriteString(" AS (")
		if cte.isRec && cte.recursive != nil {
			// 递归 CTE: anchor UNION [ALL] recursive
			anchorSQL, anchorArgs := cte.anchor.buildWithOffset(b, idx)
			sb.WriteString(anchorSQL)
			args = append(args, anchorArgs...)

			sb.WriteString(" ")
			sb.WriteString(cte.unionType.String())
			sb.WriteString(" ")

			recSQL, recArgs := cte.recursive.buildWithOffset(b, idx)
			sb.WriteString(recSQL)
			args = append(args, recArgs...)
		} else {
			subSQL, subArgs := cte.anchor.buildWithOffset(b, idx)
			sb.WriteString(subSQL)
			args = append(args, subArgs...)
		}
		sb.WriteString(")")
	}

	return sb.String(), args
}

// ═══════════════════════════════════════════
// whereCollector 实现（QueryBuilder 自身）
// ═══════════════════════════════════════════

func (qb *QueryBuilder) addWhere(col string, op Op, val any, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindColumn{col, op, val, false},
	})
}

func (qb *QueryBuilder) addWhereIn(col string, vals []any, negated bool, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindIn{col, vals, negated, false},
	})
}

func (qb *QueryBuilder) addWhereIsNull(col string, negated bool, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindIsNull{col, negated, false},
	})
}

func (qb *QueryBuilder) addWhereBetween(col string, low, high any, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindBetween{col, low, high, false},
	})
}

func (qb *QueryBuilder) addWhereSubquery(col string, sub *QueryBuilder, op Op, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindSubquery{col, op, sub, false},
	})
}

func (qb *QueryBuilder) addWhereInSubquery(col string, sub *QueryBuilder, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindInSubquery{col, sub, false},
	})
}

func (qb *QueryBuilder) addWhereExists(sub *QueryBuilder, negated bool, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindExists{sub, negated},
	})
}

func (qb *QueryBuilder) addWhereGroup(groups []whereGroup, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindGroup{groups},
	})
}

func (qb *QueryBuilder) addWhereColumnRef(col string, op Op, refCol string, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindColumnRef{col, op, refCol, false},
	})
}

// ─── Expr 版本（列名是表达式，不引用） ───

func (qb *QueryBuilder) addWhereExpr(col string, op Op, val any, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindColumn{col, op, val, true},
	})
}

func (qb *QueryBuilder) addWhereExprIn(col string, vals []any, negated bool, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindIn{col, vals, negated, true},
	})
}

func (qb *QueryBuilder) addWhereExprIsNull(col string, negated bool, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindIsNull{col, negated, true},
	})
}

func (qb *QueryBuilder) addWhereExprBetween(col string, low, high any, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindBetween{col, low, high, true},
	})
}

func (qb *QueryBuilder) addWhereExprSubquery(col string, sub *QueryBuilder, op Op, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindSubquery{col, op, sub, true},
	})
}

func (qb *QueryBuilder) addWhereExprInSubquery(col string, sub *QueryBuilder, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindInSubquery{col, sub, true},
	})
}

func (qb *QueryBuilder) addWhereExprColumnRef(col string, op Op, refCol string, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindColumnRef{col, op, refCol, true},
	})
}

// ═══════════════════════════════════════════
// Phase 2: 列引用辅助函数
// ═══════════════════════════════════════════

// quoteColumnExpr 对 SELECT/GROUP BY 列做智能引用。
// 处理规则：
//   1. 若含 " AS " 关键字 → 分别处理左右两侧
//   2. 若含 "." → 用 quoteQualifiedColumn 分段引用
//   3. 若为简单标识符 → 用 QuoteIdent 引用
//   4. 否则 → 原样输出（表达式）
func quoteColumnExpr(b Backend, col string) string {
	col = strings.TrimSpace(col)

	// 规则 1: 处理 "expr AS alias"
	if asIdx := findASKeyword(col); asIdx >= 0 {
		left := strings.TrimSpace(col[:asIdx])
		right := strings.TrimSpace(col[asIdx+4:]) // 跳过 " AS "
		return quoteIdentPart(b, left) + " AS " + quoteIdentPart(b, right)
	}

	return quoteIdentPart(b, col)
}

// quoteIdentPart 引用单个列元素（或保持表达式原样）。
func quoteIdentPart(b Backend, s string) string {
	// 规则 2: 合格标识符 "t.col"
	if strings.Contains(s, ".") {
		return quoteQualifiedColumn(b, s)
	}
	// 规则 3: 简单标识符
	if isSimpleIdent(s) {
		return b.QuoteIdent(s)
	}
	// 规则 4: 表达式，原样输出
	return s
}

// findASKeyword 查找 " AS " 关键字（大小写不敏感，空格分隔）。
// 要求 " AS " 两端都有空格，避免误匹配列名中的 "as"。
// 返回索引，-1 表示未找到。
func findASKeyword(s string) int {
	upper := strings.ToUpper(s)
	needle := " AS "
	for i := 0; i <= len(upper)-len(needle); i++ {
		if upper[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}

// isSimpleIdent 判断字符串是否为简单 SQL 标识符。
// 规则：纯字母数字下划线，且首字符不能是数字。
func isSimpleIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		switch {
		case c >= 'a' && c <= 'z':
		case c >= 'A' && c <= 'Z':
		case c == '_':
		case c >= '0' && c <= '9':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func (qb *QueryBuilder) addWhereRaw(column string, sql string, args []any, logic LogicOp) {
	qb.wheres = append(qb.wheres, whereGroup{
		logic: logic,
		kind:  whereKindRaw{column: column, sql: sql, args: args},
	})
}
