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
}

func (k whereKindColumn) isWhereKind() {}

type whereKindIn struct {
	column  string
	vals    []any
	negated bool
}

func (k whereKindIn) isWhereKind() {}

type whereKindIsNull struct {
	column  string
	negated bool
}

func (k whereKindIsNull) isWhereKind() {}

type whereKindBetween struct {
	column string
	low    any
	high   any
}

func (k whereKindBetween) isWhereKind() {}

type whereKindInSubquery struct {
	column string
	sub    *QueryBuilder
}

func (k whereKindInSubquery) isWhereKind() {}

type whereKindSubquery struct {
	column string
	op     Op
	sub    *QueryBuilder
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
}

// ─── WhereAdder ───
// AndWhere("col") / OrWhere("col") 返回的中间态。
// 内部用 collector 添加条件，parent 用于链式返回。
type WhereAdder struct {
	collector whereCollector
	parent    *QueryBuilder // nil 时表示在 GroupBuilder 上下文中，返回值被丢弃
	column    string
	logic     LogicOp
}

// ─── 值条件 ───

func (w *WhereAdder) Eq(val any) *QueryBuilder {
	w.collector.addWhere(w.column, OpEq, val, w.logic)
	return w.parent
}

func (w *WhereAdder) Neq(val any) *QueryBuilder {
	w.collector.addWhere(w.column, OpNeq, val, w.logic)
	return w.parent
}

func (w *WhereAdder) Gt(val any) *QueryBuilder {
	w.collector.addWhere(w.column, OpGt, val, w.logic)
	return w.parent
}

func (w *WhereAdder) Gte(val any) *QueryBuilder {
	w.collector.addWhere(w.column, OpGte, val, w.logic)
	return w.parent
}

func (w *WhereAdder) Lt(val any) *QueryBuilder {
	w.collector.addWhere(w.column, OpLt, val, w.logic)
	return w.parent
}

func (w *WhereAdder) Lte(val any) *QueryBuilder {
	w.collector.addWhere(w.column, OpLte, val, w.logic)
	return w.parent
}

func (w *WhereAdder) Like(val string) *QueryBuilder {
	w.collector.addWhere(w.column, OpLike, val, w.logic)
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
	w.collector.addWhereIsNull(w.column, false, w.logic)
	return w.parent
}

func (w *WhereAdder) IsNotNull() *QueryBuilder {
	w.collector.addWhereIsNull(w.column, true, w.logic)
	return w.parent
}

// ─── IN/NOT IN ───

func (w *WhereAdder) In(vals ...any) *QueryBuilder {
	if len(vals) == 0 {
		return w.parent
	}
	w.collector.addWhereIn(w.column, vals, false, w.logic)
	return w.parent
}

func (w *WhereAdder) NotIn(vals ...any) *QueryBuilder {
	if len(vals) == 0 {
		return w.parent
	}
	w.collector.addWhereIn(w.column, vals, true, w.logic)
	return w.parent
}

// ─── BETWEEN ───

func (w *WhereAdder) Between(low, high any) *QueryBuilder {
	w.collector.addWhereBetween(w.column, low, high, w.logic)
	return w.parent
}

// ─── 子查询 ───

func (w *WhereAdder) InSubquery(sub *QueryBuilder) *QueryBuilder {
	w.collector.addWhereInSubquery(w.column, sub, w.logic)
	return w.parent
}

func (w *WhereAdder) EqSubquery(sub *QueryBuilder) *QueryBuilder {
	w.collector.addWhereSubquery(w.column, sub, OpEq, w.logic)
	return w.parent
}

func (w *WhereAdder) GtSubquery(sub *QueryBuilder) *QueryBuilder {
	w.collector.addWhereSubquery(w.column, sub, OpGt, w.logic)
	return w.parent
}

func (w *WhereAdder) GeSubquery(sub *QueryBuilder) *QueryBuilder {
	w.collector.addWhereSubquery(w.column, sub, OpGte, w.logic)
	return w.parent
}

func (w *WhereAdder) LtSubquery(sub *QueryBuilder) *QueryBuilder {
	w.collector.addWhereSubquery(w.column, sub, OpLt, w.logic)
	return w.parent
}

func (w *WhereAdder) LeSubquery(sub *QueryBuilder) *QueryBuilder {
	w.collector.addWhereSubquery(w.column, sub, OpLte, w.logic)
	return w.parent
}

// ─── 列引用 ───

func (w *WhereAdder) EqCol(col string) *QueryBuilder {
	w.collector.addWhereColumnRef(w.column, OpEq, col, w.logic)
	return w.parent
}

func (w *WhereAdder) GtCol(col string) *QueryBuilder {
	w.collector.addWhereColumnRef(w.column, OpGt, col, w.logic)
	return w.parent
}

func (w *WhereAdder) LtCol(col string) *QueryBuilder {
	w.collector.addWhereColumnRef(w.column, OpLt, col, w.logic)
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
	return &WhereAdder{collector: &groupAdapter{g}, column: column, logic: LogicAnd}
}

func (g *GroupBuilder) OrWhere(column string) *WhereAdder {
	return &WhereAdder{collector: &groupAdapter{g}, column: column, logic: LogicOr}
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
		kind:  whereKindColumn{col, op, val},
	})
}

func (a *groupAdapter) addWhereIn(col string, vals []any, negated bool, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindIn{col, vals, negated},
	})
}

func (a *groupAdapter) addWhereIsNull(col string, negated bool, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindIsNull{col, negated},
	})
}

func (a *groupAdapter) addWhereBetween(col string, low, high any, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindBetween{col, low, high},
	})
}

func (a *groupAdapter) addWhereSubquery(col string, sub *QueryBuilder, op Op, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindSubquery{col, op, sub},
	})
}

func (a *groupAdapter) addWhereInSubquery(col string, sub *QueryBuilder, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindInSubquery{col, sub},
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
		kind:  whereKindColumnRef{col, op, refCol},
	})
}

func (a *groupAdapter) addWhereRaw(column string, sql string, args []any, logic LogicOp) {
	a.group.groups = append(a.group.groups, whereGroup{
		logic: logic,
		kind:  whereKindRaw{column: column, sql: sql, args: args},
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

func buildSingleWhere(w whereGroup, b Backend, idx *int) (string, []any) {
	switch k := w.kind.(type) {
	case whereKindColumn:
		sql := fmt.Sprintf("%s %s %s", b.QuoteIdent(k.column), k.op, b.Placeholder(*idx))
		*idx++
		return sql, []any{k.val}

	case whereKindIn:
		var sb strings.Builder
		sb.WriteString(b.QuoteIdent(k.column))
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
		if k.negated {
			return fmt.Sprintf("%s IS NOT NULL", b.QuoteIdent(k.column)), nil
		}
		return fmt.Sprintf("%s IS NULL", b.QuoteIdent(k.column)), nil

	case whereKindBetween:
		sql := fmt.Sprintf("%s BETWEEN %s AND %s",
			b.QuoteIdent(k.column),
			b.Placeholder(*idx),
			b.Placeholder(*idx+1))
		*idx += 2
		return sql, []any{k.low, k.high}

	case whereKindInSubquery:
		subSQL, subArgs := k.sub.buildWithOffset(b, idx)
		return fmt.Sprintf("%s IN (%s)", b.QuoteIdent(k.column), subSQL), subArgs

	case whereKindSubquery:
		subSQL, subArgs := k.sub.buildWithOffset(b, idx)
		return fmt.Sprintf("%s %s (%s)", b.QuoteIdent(k.column), k.op, subSQL), subArgs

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
