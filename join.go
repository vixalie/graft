package graft

import (
	"fmt"
	"strings"
)

// ─── joinClause ───

type joinClause struct {
	joinType   joinType
	table      string
	alias      string
	subquery   *QueryBuilder // 子查询 JOIN
	cteName    string        // CTE JOIN
	conditions []onCondition
}

// onCondition 表示 ON 条件。
type onCondition struct {
	kind   onConditionKind
	logic  LogicOp
	op     Op                // 比较运算符（onCondValue 用）
	left   string            // 左列名（onCondEq 用）
	right  string            // 右列名（onCondEq 用）
	col    string            // 列名（onCondValue/onCondRaw 用）
	val    any               // 参数值（onCondValue 用）
	inVals []any             // IN 值列表（onCondIn 用）
	inNeg  bool              // NOT IN（onCondIn 用）
	sub    []onCondition     // 子分组（onCondGroup 用）
	rawSQL string            // 原始 SQL（onCondRaw 用）
	rawVal []any             // 原始参数（onCondRaw 用）
}

// ─── JoinOnBuilder ───

// JoinOnBuilder 是 Join/LeftJoin/RightJoin/FullJoin 的中间态。
// 通过 On() 完成第一个条件后返回 *QueryBuilder。
type JoinOnBuilder struct {
	builder *QueryBuilder
	joinIdx int
}

// On 添加 ON 列-列相等条件，返回主 Builder。
func (j *JoinOnBuilder) On(left, right string) *QueryBuilder {
	j.builder.joins[j.joinIdx].conditions = append(
		j.builder.joins[j.joinIdx].conditions,
		onCondition{kind: onCondEq, left: left, right: right},
	)
	return j.builder
}

// AndOn 返回 OnCondBuilder 用于添加 AND 参数化条件。
func (j *JoinOnBuilder) AndOn(column string) *OnCondBuilder {
	return &OnCondBuilder{
		builder: j.builder,
		joinIdx: j.joinIdx,
		column:  column,
		logic:   LogicAnd,
	}
}

// OrOn 返回 OnCondBuilder 用于添加 OR 参数化条件。
func (j *JoinOnBuilder) OrOn(column string) *OnCondBuilder {
	return &OnCondBuilder{
		builder: j.builder,
		joinIdx: j.joinIdx,
		column:  column,
		logic:   LogicOr,
	}
}

// AndGroup 添加 AND 分组条件。
func (j *JoinOnBuilder) AndGroup(fn func(*OnGroupBuilder)) *QueryBuilder {
	sub := &OnGroupBuilder{}
	fn(sub)
	j.builder.joins[j.joinIdx].conditions = append(
		j.builder.joins[j.joinIdx].conditions,
		onCondition{kind: onCondGroup, logic: LogicAnd, sub: sub.conditions},
	)
	return j.builder
}

// OrGroup 添加 OR 分组条件。
func (j *JoinOnBuilder) OrGroup(fn func(*OnGroupBuilder)) *QueryBuilder {
	sub := &OnGroupBuilder{}
	fn(sub)
	j.builder.joins[j.joinIdx].conditions = append(
		j.builder.joins[j.joinIdx].conditions,
		onCondition{kind: onCondGroup, logic: LogicOr, sub: sub.conditions},
	)
	return j.builder
}

// AndOn 返回 OnCondBuilder 用于添加 AND 参数化条件。
// 自动定位到最后一个 JOIN，可在 On() 之后继续链式调用。
func (qb *QueryBuilder) AndOn(column string) *OnCondBuilder {
	if len(qb.joins) == 0 {
		panic("graft: AndOn called without a preceding Join")
	}
	return &OnCondBuilder{
		builder: qb,
		joinIdx: len(qb.joins) - 1,
		column:  column,
		logic:   LogicAnd,
	}
}

// OrOn 返回 OnCondBuilder 用于添加 OR 参数化条件。
func (qb *QueryBuilder) OrOn(column string) *OnCondBuilder {
	if len(qb.joins) == 0 {
		panic("graft: OrOn called without a preceding Join")
	}
	return &OnCondBuilder{
		builder: qb,
		joinIdx: len(qb.joins) - 1,
		column:  column,
		logic:   LogicOr,
	}
}

// AndOnGroup 添加 AND ON 分组条件，自动定位到最后一个 JOIN。
func (qb *QueryBuilder) AndOnGroup(fn func(*OnGroupBuilder)) *QueryBuilder {
	if len(qb.joins) == 0 {
		panic("graft: AndOnGroup called without a preceding Join")
	}
	last := len(qb.joins) - 1
	sub := &OnGroupBuilder{}
	fn(sub)
	qb.joins[last].conditions = append(qb.joins[last].conditions,
		onCondition{kind: onCondGroup, logic: LogicAnd, sub: sub.conditions})
	return qb
}

// OrOnGroup 添加 OR ON 分组条件，自动定位到最后一个 JOIN。
func (qb *QueryBuilder) OrOnGroup(fn func(*OnGroupBuilder)) *QueryBuilder {
	if len(qb.joins) == 0 {
		panic("graft: OrOnGroup called without a preceding Join")
	}
	last := len(qb.joins) - 1
	sub := &OnGroupBuilder{}
	fn(sub)
	qb.joins[last].conditions = append(qb.joins[last].conditions,
		onCondition{kind: onCondGroup, logic: LogicOr, sub: sub.conditions})
	return qb
}

// ─── OnCondBuilder ───

// OnCondBuilder 是 AndOn("col") 的中间态，用于参数化值条件。
type OnCondBuilder struct {
	builder *QueryBuilder
	joinIdx int
	column  string
	logic   LogicOp
}

func (o *OnCondBuilder) Eq(val any) *QueryBuilder {
	o.builder.joins[o.joinIdx].conditions = append(
		o.builder.joins[o.joinIdx].conditions,
		onCondition{kind: onCondValue, logic: o.logic, op: OpEq, col: o.column, val: val},
	)
	return o.builder
}

func (o *OnCondBuilder) Neq(val any) *QueryBuilder {
	o.builder.joins[o.joinIdx].conditions = append(
		o.builder.joins[o.joinIdx].conditions,
		onCondition{kind: onCondValue, logic: o.logic, op: OpNeq, col: o.column, val: val},
	)
	return o.builder
}

func (o *OnCondBuilder) Gt(val any) *QueryBuilder {
	o.builder.joins[o.joinIdx].conditions = append(
		o.builder.joins[o.joinIdx].conditions,
		onCondition{kind: onCondValue, logic: o.logic, op: OpGt, col: o.column, val: val},
	)
	return o.builder
}

func (o *OnCondBuilder) Gte(val any) *QueryBuilder {
	o.builder.joins[o.joinIdx].conditions = append(
		o.builder.joins[o.joinIdx].conditions,
		onCondition{kind: onCondValue, logic: o.logic, op: OpGte, col: o.column, val: val},
	)
	return o.builder
}

func (o *OnCondBuilder) Lt(val any) *QueryBuilder {
	o.builder.joins[o.joinIdx].conditions = append(
		o.builder.joins[o.joinIdx].conditions,
		onCondition{kind: onCondValue, logic: o.logic, op: OpLt, col: o.column, val: val},
	)
	return o.builder
}

func (o *OnCondBuilder) Lte(val any) *QueryBuilder {
	o.builder.joins[o.joinIdx].conditions = append(
		o.builder.joins[o.joinIdx].conditions,
		onCondition{kind: onCondValue, logic: o.logic, op: OpLte, col: o.column, val: val},
	)
	return o.builder
}

func (o *OnCondBuilder) In(vals ...any) *QueryBuilder {
	if len(vals) == 0 {
		return o.builder
	}
	o.builder.joins[o.joinIdx].conditions = append(
		o.builder.joins[o.joinIdx].conditions,
		onCondition{kind: onCondIn, logic: o.logic, col: o.column, inVals: vals},
	)
	return o.builder
}

func (o *OnCondBuilder) NotIn(vals ...any) *QueryBuilder {
	if len(vals) == 0 {
		return o.builder
	}
	o.builder.joins[o.joinIdx].conditions = append(
		o.builder.joins[o.joinIdx].conditions,
		onCondition{kind: onCondIn, logic: o.logic, col: o.column, inVals: vals, inNeg: true},
	)
	return o.builder
}

// ─── OnGroupBuilder ───

// OnGroupBuilder 用于 ON 条件子分组。
type OnGroupBuilder struct {
	conditions []onCondition
}

func (og *OnGroupBuilder) AndOn(column string) *OnGroupCondBuilder {
	return &OnGroupCondBuilder{
		group:  og,
		column: column,
		logic:  LogicAnd,
	}
}

func (og *OnGroupBuilder) OrOn(column string) *OnGroupCondBuilder {
	return &OnGroupCondBuilder{
		group:  og,
		column: column,
		logic:  LogicOr,
	}
}

// OnGroupCondBuilder 是 AndOn/OrOn 在 OnGroupBuilder 中的中间态。
type OnGroupCondBuilder struct {
	group  *OnGroupBuilder
	column string
	logic  LogicOp
}

func (o *OnGroupCondBuilder) Eq(val any) *OnGroupBuilder {
	o.group.conditions = append(o.group.conditions,
		onCondition{kind: onCondValue, logic: o.logic, op: OpEq, col: o.column, val: val})
	return o.group
}

func (o *OnGroupCondBuilder) Neq(val any) *OnGroupBuilder {
	o.group.conditions = append(o.group.conditions,
		onCondition{kind: onCondValue, logic: o.logic, op: OpNeq, col: o.column, val: val})
	return o.group
}

func (o *OnGroupCondBuilder) In(vals ...any) *OnGroupBuilder {
	if len(vals) == 0 {
		return o.group
	}
	o.group.conditions = append(o.group.conditions,
		onCondition{kind: onCondIn, logic: o.logic, col: o.column, inVals: vals})
	return o.group
}

func (o *OnGroupCondBuilder) Raw(sql string, args ...any) *OnGroupBuilder {
	o.group.conditions = append(o.group.conditions,
		onCondition{kind: onCondRaw, logic: o.logic, col: o.column, rawSQL: sql, rawVal: args})
	return o.group
}

// ─── JOIN 构建 ───

func buildJoin(b Backend, j joinClause, idx *int, args *[]any) string {
	if !b.SupportsJoinType(j.joinType) {
		panic(fmt.Sprintf("graft: %s JOIN is not supported by this backend", j.joinType))
	}
	var sb strings.Builder

	// JOIN 类型关键字
	sb.WriteString(" ")
	sb.WriteString(j.joinType.String())
	sb.WriteString(" JOIN ")

	if j.subquery != nil {
		// 子查询 JOIN
		subSQL, subArgs := j.subquery.buildWithOffset(b, idx)
		sb.WriteString("(")
		sb.WriteString(subSQL)
		sb.WriteString(")")
		*args = append(*args, subArgs...)
	} else if j.cteName != "" {
		sb.WriteString(j.cteName)
	} else {
		sb.WriteString(b.QuoteIdent(j.table))
	}

	if j.alias != "" {
		sb.WriteString(" AS ")
		sb.WriteString(b.QuoteIdent(j.alias))
	}

	// ON 条件
	if len(j.conditions) > 0 {
		sb.WriteString(" ON ")
		for i, c := range j.conditions {
			if i > 0 {
				sb.WriteString(c.logic.String())
			}
			switch c.kind {
			case onCondEq:
				fmt.Fprintf(&sb, "%s = %s", quoteQualifiedColumn(b, c.left), quoteQualifiedColumn(b, c.right))
			case onCondValue:
				fmt.Fprintf(&sb, "%s %s %s", quoteQualifiedColumn(b, c.col), c.op, b.Placeholder(*idx))
				*idx++
				*args = append(*args, c.val)
			case onCondIn:
				sb.WriteString(quoteQualifiedColumn(b, c.col))
				if c.inNeg {
					sb.WriteString(" NOT")
				}
				sb.WriteString(" IN (")
				for k := range c.inVals {
					if k > 0 {
						sb.WriteString(", ")
					}
					sb.WriteString(b.Placeholder(*idx + k))
				}
				sb.WriteString(")")
				*idx += len(c.inVals)
				*args = append(*args, c.inVals...)
			case onCondGroup:
				sb.WriteString("(")
				for gi, gc := range c.sub {
					if gi > 0 {
						sb.WriteString(gc.logic.String())
					}
					switch gc.kind {
					case onCondValue:
						fmt.Fprintf(&sb, "%s %s %s", quoteQualifiedColumn(b, gc.col), gc.op, b.Placeholder(*idx))
						*idx++
						*args = append(*args, gc.val)
					case onCondIn:
						sb.WriteString(quoteQualifiedColumn(b, gc.col))
						if gc.inNeg {
							sb.WriteString(" NOT")
						}
						sb.WriteString(" IN (")
						for k := range gc.inVals {
							if k > 0 {
								sb.WriteString(", ")
							}
							sb.WriteString(b.Placeholder(*idx + k))
						}
						sb.WriteString(")")
						*idx += len(gc.inVals)
						*args = append(*args, gc.inVals...)
					case onCondRaw:
						*idx += len(gc.rawVal)
						sb.WriteString(gc.rawSQL)
						*args = append(*args, gc.rawVal...)
					}
				}
				sb.WriteString(")")
			case onCondRaw:
				*idx += len(c.rawVal)
				sb.WriteString(c.rawSQL)
				*args = append(*args, c.rawVal...)
			}
		}
	}

	return sb.String()
}
