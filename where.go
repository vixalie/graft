package graft

import (
	"fmt"
	"reflect"
	"strings"
)

// ─── whereKind 接口 ───

type whereKind interface {
	isWhereKind()
}

type whereKindColumn struct {
	column string
	op     Op
	val    any
	expr   bool // true = 表达式，不引用；false = 标识符，引用
}

func (k whereKindColumn) isWhereKind() {}

type whereKindIn struct {
	column  string
	vals    []any
	negated bool
	expr    bool // true = 表达式，不引用
}

func (k whereKindIn) isWhereKind() {}

type whereKindIsNull struct {
	column  string
	negated bool
	expr    bool // true = 表达式，不引用
}

func (k whereKindIsNull) isWhereKind() {}

type whereKindBetween struct {
	column string
	low    any
	high   any
	expr   bool // true = 表达式，不引用
}

func (k whereKindBetween) isWhereKind() {}

type whereKindInSubquery struct {
	column string
	sub    *QueryBuilder
	expr   bool // true = 表达式，不引用
}

func (k whereKindInSubquery) isWhereKind() {}

type whereKindSubquery struct {
	column string
	op     Op
	sub    *QueryBuilder
	expr   bool // true = 表达式，不引用
}

func (k whereKindSubquery) isWhereKind() {}

type whereKindExists struct {
	sub     *QueryBuilder
	negated bool
}

func (k whereKindExists) isWhereKind() {}

type whereKindGroup struct {
	groups []whereGroup
}

func (k whereKindGroup) isWhereKind() {}

type whereKindColumnRef struct {
	column    string
	op        Op
	refColumn string
	expr      bool // true = 表达式，不引用
}

func (k whereKindColumnRef) isWhereKind() {}

type whereKindRaw struct {
	column string
	sql    string
	args   []any
}

func (k whereKindRaw) isWhereKind() {}

// ─── whereCollector 接口 ───
// QueryBuilder 和 groupAdapter 都实现这个接口。

type whereCollector interface {
	addWhere(col string, op Op, val any, logic LogicOp)
	addWhereIn(col string, vals []any, negated bool, logic LogicOp)
	addWhereIsNull(col string, negated bool, logic LogicOp)
	addWhereBetween(col string, low, high any, logic LogicOp)
	addWhereSubquery(col string, sub *QueryBuilder, op Op, logic LogicOp)
	addWhereInSubquery(col string, sub *QueryBuilder, logic LogicOp)
	addWhereExists(sub *QueryBuilder, negated bool, logic LogicOp)
	addWhereGroup(groups []whereGroup, logic LogicOp)
	addWhereColumnRef(col string, op Op, refCol string, logic LogicOp)
	addWhereRaw(column string, sql string, args []any, logic LogicOp)

	// Expr 版本：列名是表达式，不引用
	addWhereExpr(col string, op Op, val any, logic LogicOp)
	addWhereExprIn(col string, vals []any, negated bool, logic LogicOp)
	addWhereExprIsNull(col string, negated bool, logic LogicOp)
	addWhereExprBetween(col string, low, high any, logic LogicOp)
	addWhereExprSubquery(col string, sub *QueryBuilder, op Op, logic LogicOp)
	addWhereExprInSubquery(col string, sub *QueryBuilder, logic LogicOp)
	addWhereExprColumnRef(col string, op Op, refCol string, logic LogicOp)
}

// ─── WhereAdder ───
// AndWhere("col") / OrWhere("col") 返回的中间态。
// 内部用 collector 添加条件，parent 用于链式返回。
type WhereAdder struct {
	collector whereCollector
	parent    *QueryBuilder // nil 时表示在 GroupBuilder 上下文中，返回值被丢弃
	column    string
	logic     LogicOp
	role      columnRole // 标识符 (默认) 或 表达式
}

// isExpr 返回当前 WhereAdder 是否处于表达式模式。
func (w *WhereAdder) isExpr() bool {
	return w.role == colRoleExpr
}

// addColumn 转发到 addWhere 或 addWhereExpr。
func (w *WhereAdder) addColumn(op Op, val any) {
	if w.isExpr() {
		w.collector.addWhereExpr(w.column, op, val, w.logic)
	} else {
		w.collector.addWhere(w.column, op, val, w.logic)
	}
}

// addIn 转发到 addWhereIn 或 addWhereExprIn。
func (w *WhereAdder) addIn(vals []any, negated bool) {
	if w.isExpr() {
		w.collector.addWhereExprIn(w.column, vals, negated, w.logic)
	} else {
		w.collector.addWhereIn(w.column, vals, negated, w.logic)
	}
}

// addIsNull 转发到 addWhereIsNull 或 addWhereExprIsNull。
func (w *WhereAdder) addIsNull(negated bool) {
	if w.isExpr() {
		w.collector.addWhereExprIsNull(w.column, negated, w.logic)
	} else {
		w.collector.addWhereIsNull(w.column, negated, w.logic)
	}
}

// addBetween 转发到 addWhereBetween 或 addWhereExprBetween。
func (w *WhereAdder) addBetween(low, high any) {
	if w.isExpr() {
		w.collector.addWhereExprBetween(w.column, low, high, w.logic)
	} else {
		w.collector.addWhereBetween(w.column, low, high, w.logic)
	}
}

// addSubquery 转发到 addWhereSubquery 或 addWhereExprSubquery。
func (w *WhereAdder) addSubquery(sub *QueryBuilder, op Op) {
	if w.isExpr() {
		w.collector.addWhereExprSubquery(w.column, sub, op, w.logic)
	} else {
		w.collector.addWhereSubquery(w.column, sub, op, w.logic)
	}
}

// addInSubquery 转发到 addWhereInSubquery 或 addWhereExprInSubquery。
func (w *WhereAdder) addInSubquery(sub *QueryBuilder) {
	if w.isExpr() {
		w.collector.addWhereExprInSubquery(w.column, sub, w.logic)
	} else {
		w.collector.addWhereInSubquery(w.column, sub, w.logic)
	}
}

// addColumnRef 转发到 addWhereColumnRef 或 addWhereExprColumnRef。
func (w *WhereAdder) addColumnRef(refCol string, op Op) {
	if w.isExpr() {
		w.collector.addWhereExprColumnRef(w.column, op, refCol, w.logic)
	} else {
		w.collector.addWhereColumnRef(w.column, op, refCol, w.logic)
	}
}

// ─── 值条件 ───

func (w *WhereAdder) Eq(val any) *QueryBuilder {
	w.addColumn(OpEq, val)
	return w.parent
}

func (w *WhereAdder) Neq(val any) *QueryBuilder {
	w.addColumn(OpNeq, val)
	return w.parent
}

func (w *WhereAdder) Gt(val any) *QueryBuilder {
	w.addColumn(OpGt, val)
	return w.parent
}

func (w *WhereAdder) Gte(val any) *QueryBuilder {
	w.addColumn(OpGte, val)
	return w.parent
}

func (w *WhereAdder) Lt(val any) *QueryBuilder {
	w.addColumn(OpLt, val)
	return w.parent
}

func (w *WhereAdder) Lte(val any) *QueryBuilder {
	w.addColumn(OpLte, val)
	return w.parent
}

func (w *WhereAdder) Like(val string) *QueryBuilder {
	w.addColumn(OpLike, val)
	return w.parent
}

// ─── 可选条件（零值/nil 自动跳过） ───

func (w *WhereAdder) EqOpt(val any) *QueryBuilder {
	if isZero(val) {
		return w.parent
	}
	return w.Eq(val)
}

func (w *WhereAdder) NeqOpt(val any) *QueryBuilder {
	if isZero(val) {
		return w.parent
	}
	return w.Neq(val)
}

func (w *WhereAdder) GteOpt(val any) *QueryBuilder {
	if isZero(val) {
		return w.parent
	}
	return w.Gte(val)
}

func (w *WhereAdder) GtOpt(val any) *QueryBuilder {
	if isZero(val) {
		return w.parent
	}
	return w.Gt(val)
}

func (w *WhereAdder) LtOpt(val any) *QueryBuilder {
	if isZero(val) {
		return w.parent
	}
	return w.Lt(val)
}

func (w *WhereAdder) LteOpt(val any) *QueryBuilder {
	if isZero(val) {
		return w.parent
	}
	return w.Lte(val)
}

func (w *WhereAdder) LikeOpt(val *string) *QueryBuilder {
	if val == nil || *val == "" {
		return w.parent
	}
	return w.Like(*val)
}

// ─── IS NULL ───

func (w *WhereAdder) IsNull() *QueryBuilder {
	w.addIsNull(false)
	return w.parent
}

func (w *WhereAdder) IsNotNull() *QueryBuilder {
	w.addIsNull(true)
	return w.parent
}

// ─── IN/NOT IN ───

func (w *WhereAdder) In(vals ...any) *QueryBuilder {
	if len(vals) == 0 {
		return w.parent
	}
	w.addIn(vals, false)
	return w.parent
}

func (w *WhereAdder) NotIn(vals ...any) *QueryBuilder {
	if len(vals) == 0 {
		return w.parent
	}
	w.addIn(vals, true)
	return w.parent
}

// ─── BETWEEN ───

func (w *WhereAdder) Between(low, high any) *QueryBuilder {
	w.addBetween(low, high)
	return w.parent
}

// ─── 子查询 ───

func (w *WhereAdder) InSubquery(sub *QueryBuilder) *QueryBuilder {
	w.addInSubquery(sub)
	return w.parent
}

func (w *WhereAdder) EqSubquery(sub *QueryBuilder) *QueryBuilder {
	w.addSubquery(sub, OpEq)
	return w.parent
}

func (w *WhereAdder) GtSubquery(sub *QueryBuilder) *QueryBuilder {
	w.addSubquery(sub, OpGt)
	return w.parent
}

func (w *WhereAdder) GeSubquery(sub *QueryBuilder) *QueryBuilder {
	w.addSubquery(sub, OpGte)
	return w.parent
}

func (w *WhereAdder) LtSubquery(sub *QueryBuilder) *QueryBuilder {
	w.addSubquery(sub, OpLt)
	return w.parent
}

func (w *WhereAdder) LeSubquery(sub *QueryBuilder) *QueryBuilder {
	w.addSubquery(sub, OpLte)
	return w.parent
}

// ─── 列引用 ───

func (w *WhereAdder) EqCol(col string) *QueryBuilder {
	w.addColumnRef(col, OpEq)
	return w.parent
}

func (w *WhereAdder) GtCol(col string) *QueryBuilder {
	w.addColumnRef(col, OpGt)
	return w.parent
}

func (w *WhereAdder) LtCol(col string) *QueryBuilder {
	w.addColumnRef(col, OpLt)
	return w.parent
}

// ─── 原始 SQL 逃生舱 ───

func (w *WhereAdder) Raw(sql string, args ...any) *QueryBuilder {
	w.collector.addWhereRaw(w.column, sql, args, w.logic)
	return w.parent
}

// ─── GroupBuilder ───

// GroupBuilder 用于构建括号分组的条件。
type GroupBuilder struct {
	groups []whereGroup
}

func (g *GroupBuilder) AndWhere(column string) *WhereAdder {
	return &WhereAdder{collector: &groupAdapter{g}, column: column, logic: LogicAnd, role: colRoleIdent}
}

func (g *GroupBuilder) OrWhere(column string) *WhereAdder {
	return &WhereAdder{collector: &groupAdapter{g}, column: column, logic: LogicOr, role: colRoleIdent}
}

// AndWhereExpr 添加一个 AND 表达式条件（不引用列名）。
// 适用于 HAVING 中聚合函数等函数表达式。
func (g *GroupBuilder) AndWhereExpr(column string) *WhereAdder {
	return &WhereAdder{collector: &groupAdapter{g}, column: column, logic: LogicAnd, role: colRoleExpr}
}

// OrWhereExpr 添加一个 OR 表达式条件（不引用列名）。
func (g *GroupBuilder) OrWhereExpr(column string) *WhereAdder {
	return &WhereAdder{collector: &groupAdapter{g}, column: column, logic: LogicOr, role: colRoleExpr}
}

func (g *GroupBuilder) AndGroup(fn func(*GroupBuilder)) *GroupBuilder {
	sub := &GroupBuilder{}
	fn(sub)
	g.groups = append(g.groups, whereGroup{
		logic: LogicAnd,
		kind:  whereKindGroup{sub.groups},
	})
	return g
}

func (g *GroupBuilder) OrGroup(fn func(*GroupBuilder)) *GroupBuilder {
	sub := &GroupBuilder{}
	fn(sub)
	g.groups = append(g.groups, whereGroup{
		logic: LogicOr,
		kind:  whereKindGroup{sub.groups},
	})
	return g
}

// groupAdapter 适配 GroupBuilder 到 whereCollector 接口。
type groupAdapter struct {
	group *GroupBuilder
}

func (a *groupAdapter) addWhere(col string, op Op, val any, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindColumn{col, op, val, false},
	})
}

func (a *groupAdapter) addWhereIn(col string, vals []any, negated bool, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindIn{col, vals, negated, false},
	})
}

func (a *groupAdapter) addWhereIsNull(col string, negated bool, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindIsNull{col, negated, false},
	})
}

func (a *groupAdapter) addWhereBetween(col string, low, high any, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindBetween{col, low, high, false},
	})
}

func (a *groupAdapter) addWhereSubquery(col string, sub *QueryBuilder, op Op, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindSubquery{col, op, sub, false},
	})
}

func (a *groupAdapter) addWhereInSubquery(col string, sub *QueryBuilder, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindInSubquery{col, sub, false},
	})
}

func (a *groupAdapter) addWhereExists(sub *QueryBuilder, negated bool, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindExists{sub, negated},
	})
}

func (a *groupAdapter) addWhereGroup(groups []whereGroup, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindGroup{groups},
	})
}

func (a *groupAdapter) addWhereColumnRef(col string, op Op, refCol string, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindColumnRef{col, op, refCol, false},
	})
}

func (a *groupAdapter) addWhereRaw(column string, sql string, args []any, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindRaw{column: column, sql: sql, args: args},
	})
}

// ─── Expr 版本（列名是表达式，不引用） ───

func (a *groupAdapter) addWhereExpr(col string, op Op, val any, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindColumn{col, op, val, true},
	})
}

func (a *groupAdapter) addWhereExprIn(col string, vals []any, negated bool, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindIn{col, vals, negated, true},
	})
}

func (a *groupAdapter) addWhereExprIsNull(col string, negated bool, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindIsNull{col, negated, true},
	})
}

func (a *groupAdapter) addWhereExprBetween(col string, low, high any, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindBetween{col, low, high, true},
	})
}

func (a *groupAdapter) addWhereExprSubquery(col string, sub *QueryBuilder, op Op, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindSubquery{col, op, sub, true},
	})
}

func (a *groupAdapter) addWhereExprInSubquery(col string, sub *QueryBuilder, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindInSubquery{col, sub, true},
	})
}

func (a *groupAdapter) addWhereExprColumnRef(col string, op Op, refCol string, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindColumnRef{col, op, refCol, true},
	})
}

// ─── isZero：零值判断 ───

func isZero(v any) bool {
	if v == nil {
		return true
	}
	val := reflect.ValueOf(v)
	switch val.Kind() {
	case reflect.String:
		return val.Len() == 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return val.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return val.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return val.Float() == 0
	case reflect.Slice, reflect.Map:
		return val.Len() == 0
	case reflect.Ptr, reflect.Interface:
		return val.IsNil()
	case reflect.Struct:
		return false
	}
	return false
}

// ─── WHERE 构建 ───

func buildWhereGroups(groups []whereGroup, b Backend, idx *int) (string, []any) {
	if len(groups) == 0 {
		return "", nil
	}
	var sb strings.Builder
	var args []any
	for i, g := range groups {
		if i > 0 {
			sb.WriteString(g.logic.String())
		}
		sql, a := buildSingleWhere(g, b, idx)
		sb.WriteString(sql)
		args = append(args, a...)
	}
	return sb.String(), args
}

// renderColumn 渲染列名：expr=true 时原样输出，否则按 Backend 引用。
// 用于 buildSingleWhere 中所有带 column 字段的 whereKind 类型。
func renderColumn(b Backend, expr bool, col string) string {
	if expr {
		return col
	}
	return b.QuoteIdent(col)
}

func buildSingleWhere(w whereGroup, b Backend, idx *int) (string, []any) {
	switch k := w.kind.(type) {
	case whereKindColumn:
		col := renderColumn(b, k.expr, k.column)
		sql := fmt.Sprintf("%s %s %s", col, k.op, b.Placeholder(*idx))
		*idx++
		return sql, []any{k.val}

	case whereKindIn:
		var sb strings.Builder
		sb.WriteString(renderColumn(b, k.expr, k.column))
		if k.negated {
			sb.WriteString(" NOT")
		}
		sb.WriteString(" IN (")
		for i := range k.vals {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(b.Placeholder(*idx + i))
		}
		sb.WriteString(")")
		*idx += len(k.vals)
		return sb.String(), k.vals

	case whereKindIsNull:
		col := renderColumn(b, k.expr, k.column)
		if k.negated {
			return fmt.Sprintf("%s IS NOT NULL", col), nil
		}
		return fmt.Sprintf("%s IS NULL", col), nil

	case whereKindBetween:
		col := renderColumn(b, k.expr, k.column)
		sql := fmt.Sprintf("%s BETWEEN %s AND %s",
			col,
			b.Placeholder(*idx),
			b.Placeholder(*idx+1))
		*idx += 2
		return sql, []any{k.low, k.high}

	case whereKindInSubquery:
		col := renderColumn(b, k.expr, k.column)
		subSQL, subArgs := k.sub.buildWithOffset(b, idx)
		return fmt.Sprintf("%s IN (%s)", col, subSQL), subArgs

	case whereKindSubquery:
		col := renderColumn(b, k.expr, k.column)
		subSQL, subArgs := k.sub.buildWithOffset(b, idx)
		return fmt.Sprintf("%s %s (%s)", col, k.op, subSQL), subArgs

	case whereKindExists:
		subSQL, subArgs := k.sub.buildWithOffset(b, idx)
		neg := ""
		if k.negated {
			neg = " NOT"
		}
		return fmt.Sprintf("EXISTS%s (%s)", neg, subSQL), subArgs

	case whereKindGroup:
		subSQL, subArgs := buildWhereGroups(k.groups, b, idx)
		return fmt.Sprintf("(%s)", subSQL), subArgs

	case whereKindColumnRef:
		// ColumnRef 始终用 quoteQualifiedColumn，因为两边都是标识符
		// expr 字段目前不影响此路径
		return fmt.Sprintf("%s %s %s",
			quoteQualifiedColumn(b, k.column), k.op, quoteQualifiedColumn(b, k.refColumn)), nil

	case whereKindRaw:
		*idx += len(k.args)
		if k.column != "" {
			return fmt.Sprintf("%s %s", quoteQualifiedColumn(b, k.column), k.sql), k.args
		}
		return k.sql, k.args

	default:
		panic(fmt.Sprintf("graft: unknown where kind %T", w.kind))
	}
}
