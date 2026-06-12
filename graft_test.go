package graft

import (
	"strings"
	"testing"
)

func eq(t *testing.T, name, gotSQL string, gotArgs []any, wantSQL string, wantArgs []any) {
	t.Helper()
	if gotSQL != wantSQL {
		t.Errorf("%s SQL:\n  got:  %s\n  want: %s", name, gotSQL, wantSQL)
	}
	if len(gotArgs) != len(wantArgs) {
		t.Errorf("%s args len: got %d, want %d\n  got:  %v\n  want: %v", name, len(gotArgs), len(wantArgs), gotArgs, wantArgs)
		return
	}
	for i := range wantArgs {
		if gotArgs[i] != wantArgs[i] {
			t.Errorf("%s args[%d]: got %v, want %v", name, i, gotArgs[i], wantArgs[i])
		}
	}
}

// ─── 1. 基本 SELECT ───

func TestSelect(t *testing.T) {
	sql, args := Select("id", "name").From("users").Build()
	eq(t, "basic select", sql, args,
		"SELECT id, name FROM `users`", nil)
}

func TestSelectDefaultStar(t *testing.T) {
	sql, args := Select().From("users").Build()
	eq(t, "select *", sql, args,
		"SELECT * FROM `users`", nil)
}

// ─── 2. WHERE ───

func TestSelectWhere(t *testing.T) {
	sql, args := Select("id", "name").
		From("users").
		AndWhere("status").Eq("active").
		Build()
	eq(t, "select where", sql, args,
		"SELECT id, name FROM `users` WHERE `status` = ?", []any{"active"})
}

func TestSelectWherePostgres(t *testing.T) {
	sql, args := Select("id", "name").
		From("users").
		AndWhere("status").Eq("active").
		Build(Postgres)
	eq(t, "select where postgres", sql, args,
		`SELECT id, name FROM "users" WHERE "status" = $1`, []any{"active"})
}

func TestSelectWhereMssql(t *testing.T) {
	sql, args := Select("id", "name").
		From("users").
		AndWhere("status").Eq("active").
		Build(Mssql)
	eq(t, "select where mssql", sql, args,
		"SELECT id, name FROM [users] WHERE [status] = @p1", []any{"active"})
}

func TestSelectWhereSqlite(t *testing.T) {
	sql, args := Select("id", "name").
		From("users").
		AndWhere("status").Eq("active").
		Build(Sqlite)
	eq(t, "select where sqlite", sql, args,
		`SELECT id, name FROM "users" WHERE "status" = ?`, []any{"active"})
}

// ─── 3. 多条件 WHERE ───

func TestSelectMultipleWhere(t *testing.T) {
	sql, args := Select("*").
		From("users").
		AndWhere("status").Eq("active").
		AndWhere("age").Gt(18).
		Build()
	eq(t, "multi where", sql, args,
		"SELECT * FROM `users` WHERE `status` = ? AND `age` > ?", []any{"active", 18})
}

func TestSelectOrWhere(t *testing.T) {
	sql, args := Select("*").
		From("orders").
		AndWhere("status").Eq("active").
		OrWhere("status").Eq("pending").
		Build()
	eq(t, "or where", sql, args,
		"SELECT * FROM `orders` WHERE `status` = ? OR `status` = ?", []any{"active", "pending"})
}

// ─── 4. 可选条件 ───

func TestEqOptSkipZero(t *testing.T) {
	// 零值 string 跳过
	sql, args := Select("*").
		From("users").
		AndWhere("dept").EqOpt("").
		AndWhere("status").Eq("active").
		Build()
	eq(t, "eq opt skip zero string", sql, args,
		"SELECT * FROM `users` WHERE `status` = ?", []any{"active"})
}

func TestEqOptSkipNil(t *testing.T) {
	sql, args := Select("*").
		From("users").
		AndWhere("age").GteOpt(nil).
		AndWhere("status").Eq("active").
		Build()
	eq(t, "eq opt skip nil", sql, args,
		"SELECT * FROM `users` WHERE `status` = ?", []any{"active"})
}

func TestLikeOptSkipNil(t *testing.T) {
	var name *string
	sql, args := Select("*").
		From("users").
		AndWhere("name").LikeOpt(name).
		Build()
	eq(t, "like opt skip nil", sql, args,
		"SELECT * FROM `users`", nil)
}

func TestLikeOptSkipEmpty(t *testing.T) {
	empty := ""
	sql, args := Select("*").
		From("users").
		AndWhere("name").LikeOpt(&empty).
		Build()
	eq(t, "like opt skip empty", sql, args,
		"SELECT * FROM `users`", nil)
}

func TestLikeOptWithValue(t *testing.T) {
	val := "%alice%"
	sql, args := Select("*").
		From("users").
		AndWhere("name").LikeOpt(&val).
		Build()
	eq(t, "like opt with value", sql, args,
		"SELECT * FROM `users` WHERE `name` LIKE ?", []any{"%alice%"})
}

// ─── 5. NULL 条件 ───

func TestIsNull(t *testing.T) {
	sql, args := Select("*").
		From("users").
		AndWhere("deleted_at").IsNull().
		Build()
	eq(t, "is null", sql, args,
		"SELECT * FROM `users` WHERE `deleted_at` IS NULL", nil)
}

func TestIsNotNull(t *testing.T) {
	sql, args := Select("*").
		From("users").
		AndWhere("deleted_at").IsNotNull().
		Build()
	eq(t, "is not null", sql, args,
		"SELECT * FROM `users` WHERE `deleted_at` IS NOT NULL", nil)
}

// ─── 6. IN / NOT IN ───

func TestIn(t *testing.T) {
	sql, args := Select("*").
		From("users").
		AndWhere("status").In("active", "pending").
		Build()
	eq(t, "in", sql, args,
		"SELECT * FROM `users` WHERE `status` IN (?, ?)", []any{"active", "pending"})
}

func TestNotIn(t *testing.T) {
	sql, args := Select("*").
		From("users").
		AndWhere("status").NotIn("deleted", "banned").
		Build()
	eq(t, "not in", sql, args,
		"SELECT * FROM `users` WHERE `status` NOT IN (?, ?)", []any{"deleted", "banned"})
}

func TestInEmptySkip(t *testing.T) {
	sql, args := Select("*").
		From("users").
		AndWhere("status").In().
		Build()
	eq(t, "in empty skip", sql, args,
		"SELECT * FROM `users`", nil)
}

// ─── 7. BETWEEN ───

func TestBetween(t *testing.T) {
	sql, args := Select("*").
		From("users").
		AndWhere("age").Between(18, 65).
		Build()
	eq(t, "between", sql, args,
		"SELECT * FROM `users` WHERE `age` BETWEEN ? AND ?", []any{18, 65})
}

// ─── 8. GROUP BY / ORDER BY / LIMIT / OFFSET ───

func TestGroupByOrderByLimit(t *testing.T) {
	sql, args := Select("dept", "COUNT(*) AS cnt").
		From("users").
		GroupBy("dept").
		OrderBy("cnt", SortDesc).
		Limit(10).
		Build()
	eq(t, "group order limit", sql, args,
		"SELECT dept, COUNT(*) AS cnt FROM `users` GROUP BY dept ORDER BY `cnt` DESC LIMIT 10", nil)
}

func TestLimitOffset(t *testing.T) {
	sql, args := Select("*").
		From("users").
		Limit(10).Offset(20).
		Build()
	eq(t, "limit offset", sql, args,
		"SELECT * FROM `users` LIMIT 10 OFFSET 20", nil)
}

func TestLimitOffsetMssql(t *testing.T) {
	sql, args := Select("*").
		From("users").
		OrderBy("id", SortAsc).
		Limit(10).Offset(20).
		Build(Mssql)
	eq(t, "limit offset mssql", sql, args,
		"SELECT * FROM [users] ORDER BY [id] ASC OFFSET 20 ROWS FETCH NEXT 10 ROWS ONLY", nil)
}

// ─── 9. WHERE 分组 ───

func TestAndGroup(t *testing.T) {
	sql, args := Select("*").From("orders").
		AndGroup(func(g *GroupBuilder) {
			g.OrWhere("status").Eq("active")
			g.OrWhere("status").Eq("pending")
		}).
		AndWhere("amount").Gt(1000).
		Build()
	eq(t, "and group", sql, args,
		"SELECT * FROM `orders` WHERE (`status` = ? OR `status` = ?) AND `amount` > ?",
		[]any{"active", "pending", 1000})
}

func TestNestedGroup(t *testing.T) {
	sql, args := Select("*").From("users").
		OrGroup(func(g1 *GroupBuilder) {
			g1.AndWhere("a").Eq(1)
			g1.OrGroup(func(g2 *GroupBuilder) {
				g2.AndWhere("b").Eq(2)
				g2.AndGroup(func(g3 *GroupBuilder) {
					g3.OrWhere("c").In(3, 4, 5)
					g3.OrWhere("d").Eq(6)
				})
			})
		}).
		Build()
	eq(t, "nested group", sql, args,
		"SELECT * FROM `users` WHERE (`a` = ? OR (`b` = ? AND (`c` IN (?, ?, ?) OR `d` = ?)))",
		[]any{1, 2, 3, 4, 5, 6})
}

// ─── 10. INSERT ───

func TestInsert(t *testing.T) {
	sql, args := InsertInto("users").
		Columns("name", "age", "dept").
		Values("alice", 30, "eng").
		Build()
	eq(t, "insert", sql, args,
		"INSERT INTO `users` (`name`, `age`, `dept`) VALUES (?, ?, ?)",
		[]any{"alice", 30, "eng"})
}

func TestBulkInsert(t *testing.T) {
	sql, args := InsertInto("users").
		Columns("name", "age", "dept").
		Rows(
			[]any{"alice", 30, "eng"},
			[]any{"bob", 25, "sales"},
			[]any{"carol", 28, "eng"},
		).
		Build()
	eq(t, "bulk insert", sql, args,
		"INSERT INTO `users` (`name`, `age`, `dept`) VALUES (?, ?, ?), (?, ?, ?), (?, ?, ?)",
		[]any{"alice", 30, "eng", "bob", 25, "sales", "carol", 28, "eng"})
}

// ─── 11. UPDATE ───

func TestUpdate(t *testing.T) {
	sql, args := Update("users").
		Set("name", "bob").
		Set("age", 25).
		AndWhere("id").Eq(42).
		Build()
	eq(t, "update", sql, args,
		"UPDATE `users` SET `name` = ?, `age` = ? WHERE `id` = ?",
		[]any{"bob", 25, 42})
}

func TestUpdateSetOpt(t *testing.T) {
	var name *string
	age := 25
	sql, args := Update("users").
		SetOpt("name", name).  // nil → 跳过
		SetOpt("age", age).
		AndWhere("id").Eq(42).
		Build()
	eq(t, "update set opt", sql, args,
		"UPDATE `users` SET `age` = ? WHERE `id` = ?",
		[]any{25, 42})
}

// ─── 12. DELETE ───

func TestDelete(t *testing.T) {
	sql, args := DeleteFrom("users").
		AndWhere("id").Eq(42).
		Build()
	eq(t, "delete", sql, args,
		"DELETE FROM `users` WHERE `id` = ?", []any{42})
}

// ─── 13. JOIN ───

func TestJoin(t *testing.T) {
	sql, args := Select("id", "name", "d.name AS dept_name").
		From("users").
		Join("departments", "d").
		On("users.dept_id", "d.id").
		Build(Mssql)
	eq(t, "join", sql, args,
		"SELECT id, name, d.name AS dept_name FROM [users] INNER JOIN [departments] AS d ON [users].[dept_id] = [d].[id]", nil)
}

func TestJoinWithParamCondition(t *testing.T) {
	sql, args := Select("*").From("users").
		Join("orders", "o").
		On("users.id", "o.user_id").
		AndOn("o.status").Eq("active").
		AndOn("o.amount").Gte(1000).
		Build()
	eq(t, "join with param", sql, args,
		"SELECT * FROM `users` INNER JOIN `orders` AS o ON `users`.`id` = `o`.`user_id` AND `o`.`status` = ? AND `o`.`amount` >= ?",
		[]any{"active", 1000})
}

func TestLeftJoin(t *testing.T) {
	sql, args := Select("u.id", "o.id AS order_id").
		From("users", "u").
		LeftJoin("orders", "o").
		On("u.id", "o.user_id").
		Build()
	eq(t, "left join", sql, args,
		"SELECT u.id, o.id AS order_id FROM `users` AS u LEFT JOIN `orders` AS o ON `u`.`id` = `o`.`user_id`", nil)
}

// ─── 14. RETURNING ───

func TestInsertReturningPostgres(t *testing.T) {
	sql, args := InsertInto("users").
		Columns("name", "age").
		Values("alice", 30).
		Returning("id").
		Build(Postgres)
	eq(t, "insert returning postgres", sql, args,
		`INSERT INTO "users" ("name", "age") VALUES ($1, $2) RETURNING id`,
		[]any{"alice", 30})
}

func TestInsertReturningMssql(t *testing.T) {
	sql, args := InsertInto("users").
		Columns("name", "age").
		Values("alice", 30).
		Returning("id").
		Build(Mssql)
	eq(t, "insert returning mssql", sql, args,
		"INSERT INTO [users] ([name], [age]) VALUES (@p1, @p2) OUTPUT INSERTED.id",
		[]any{"alice", 30})
}

func TestDeleteReturningPostgres(t *testing.T) {
	sql, args := DeleteFrom("users").
		Returning("id").
		AndWhere("age").Lt(18).
		Build(Postgres)
	eq(t, "delete returning postgres", sql, args,
		`DELETE FROM "users" WHERE "age" < $1 RETURNING id`,
		[]any{18})
}

// ─── 15. ON CONFLICT ───

func TestOnConflictDoNothing(t *testing.T) {
	sql, args := InsertInto("users").
		Columns("id", "name", "age").
		Values(1, "alice", 30).
		OnConflict([]string{"id"}, ConflictDoNothing).
		Build(Postgres)
	eq(t, "on conflict do nothing", sql, args,
		`INSERT INTO "users" ("id", "name", "age") VALUES ($1, $2, $3) ON CONFLICT (id) DO NOTHING`,
		[]any{1, "alice", 30})
}

// ─── 16. When ───

func TestWhenTrue(t *testing.T) {
	sql, args := Select("*").From("users").
		When(true, func(q *QueryBuilder) *QueryBuilder {
			return q.AndWhere("status").Eq("active")
		}).
		Build()
	eq(t, "when true", sql, args,
		"SELECT * FROM `users` WHERE `status` = ?", []any{"active"})
}

func TestWhenFalse(t *testing.T) {
	sql, args := Select("*").From("users").
		When(false, func(q *QueryBuilder) *QueryBuilder {
			return q.AndWhere("status").Eq("active")
		}).
		Build()
	eq(t, "when false", sql, args,
		"SELECT * FROM `users`", nil)
}

// ─── 17. 原始 SQL ───

func TestRawWhere(t *testing.T) {
	sql, args := Select("*").From("users").
		AndWhere("created_at").Raw(">= DATE_SUB(NOW(), INTERVAL ? DAY)", 7).
		Build()
	eq(t, "raw where", sql, args,
		"SELECT * FROM `users` WHERE `created_at` >= DATE_SUB(NOW(), INTERVAL ? DAY)",
		[]any{7})
}

// ─── 18. 列引用 ───

func TestEqCol(t *testing.T) {
	sql, args := Select("*").From("orders").
		AndWhere("orders.user_id").EqCol("users.id").
		Build()
	eq(t, "eq col", sql, args,
		"SELECT * FROM `orders` WHERE `orders`.`user_id` = `users`.`id`", nil)
}

// ─── 19. EXISTS ───

func TestExists(t *testing.T) {
	sql, args := Select("id", "name").From("users").
		AndWhere("age").Gt(18).
		AndExists(
			Select("1").From("orders").
				AndWhere("orders.user_id").EqCol("users.id"),
		).
		Build(Postgres)
	eq(t, "exists", sql, args,
		`SELECT id, name FROM "users" WHERE "age" > $1 AND EXISTS (SELECT 1 FROM "orders" WHERE "orders"."user_id" = "users"."id")`,
		[]any{18})
}

// ─── 20. 子查询 IN ───

func TestInSubquery(t *testing.T) {
	inner := Select("id").From("banned_users").
		AndWhere("status").Eq("active")

	sql, args := Select("*").From("orders").
		AndWhere("user_id").InSubquery(inner).
		Build()
	eq(t, "in subquery", sql, args,
		"SELECT * FROM `orders` WHERE `user_id` IN (SELECT id FROM `banned_users` WHERE `status` = ?)",
		[]any{"active"})
}

// ─── 21. OrderBySafe ───

func TestOrderBySafeValid(t *testing.T) {
	sql, args := Select("*").From("users").
		OrderBySafe("name", SortAsc, []string{"id", "name", "created_at"}).
		Build()
	eq(t, "order by safe valid", sql, args,
		"SELECT * FROM `users` ORDER BY `name` ASC", nil)
}

func TestOrderBySafePanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("OrderBySafe should panic on invalid column")
		}
	}()
	Select("*").From("users").OrderBySafe("password", SortAsc, []string{"id", "name"})
}

// ─── 22. CTE ───

func TestSimpleCTE(t *testing.T) {
	sql, args := Select("id", "name").
		From("users").
		WithCTE("recent_users", Select("id", "name").From("users").AndWhere("status").Eq("active")).
		Build()
	eq(t, "simple cte", sql, args,
		"WITH recent_users AS (SELECT id, name FROM `users` WHERE `status` = ?) SELECT id, name FROM `users`",
		[]any{"active"})
}

// ─── 23. HAVING ───

func TestHaving(t *testing.T) {
	sql, args := Select("dept", "COUNT(*) AS cnt").
		From("users").
		GroupBy("dept").
		Having(func(g *GroupBuilder) {
			g.AndWhere("cnt").Gt(5)
		}).
		Build()
	eq(t, "having", sql, args,
		"SELECT dept, COUNT(*) AS cnt FROM `users` GROUP BY dept HAVING `cnt` > ?",
		[]any{5})
}

// ─── 24. 安全校验 ───

func TestUpdateNoSetPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("UPDATE without SET should panic")
		}
	}()
	Update("users").AndWhere("id").Eq(1).Build()
}

func TestUpdateNoWherePanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("UPDATE without WHERE should panic")
		}
	}()
	Update("users").Set("name", "bob").Build()
}

func TestUpdateNoWhereAllowed(t *testing.T) {
	sql, args := Update("users").
		Set("name", "bob").
		AllowUnsafeUpdate().
		Build()
	eq(t, "update no where allowed", sql, args,
		"UPDATE `users` SET `name` = ?", []any{"bob"})
}

func TestDeleteNoWherePanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("DELETE without WHERE should panic")
		}
	}()
	DeleteFrom("users").Build()
}

func TestDeleteNoWhereAllowed(t *testing.T) {
	sql, args := DeleteFrom("users").
		AllowUnsafeDelete().
		Build()
	eq(t, "delete no where allowed", sql, args,
		"DELETE FROM `users`", nil)
}

// ─── 25. 综合示例：动态检索 ───

func TestSearchUsersExample(t *testing.T) {
	name := "%alice%"
	params := struct {
		Name   *string
		Dept   string
		MinAge int
		Tags   []string
		Page   int
		Size   int
	}{
		Name:   &name,
		Dept:   "",
		MinAge: 0,
		Tags:   []string{"dev", "ops"},
		Page:   0,
		Size:   20,
	}

	sql, args := Select("id", "name", "age", "dept").
		From("users").
		AndWhere("name").LikeOpt(params.Name).
		AndWhere("dept").EqOpt(params.Dept).
		AndWhere("age").GteOpt(params.MinAge).
		When(len(params.Tags) > 0, func(q *QueryBuilder) *QueryBuilder {
			anyVals := make([]any, len(params.Tags))
			for i, v := range params.Tags {
				anyVals[i] = v
			}
			return q.AndWhere("tag").In(anyVals...)
		}).
		OrderBy("id", SortAsc).
		Limit(params.Size).
		Offset(params.Page * params.Size).
		Build(Postgres)

	eq(t, "search users example", sql, args,
		`SELECT id, name, age, dept FROM "users" WHERE "name" LIKE $1 AND "tag" IN ($2, $3) ORDER BY "id" ASC LIMIT 20 OFFSET 0`,
		[]any{"%alice%", "dev", "ops"})
}

// ─── 26. 复杂分组查询 ───

func TestComplexGroupQuery(t *testing.T) {
	sql, args := Select("*").From("orders").
		AndGroup(func(g *GroupBuilder) {
			g.OrWhere("status").Eq("active")
			g.OrWhere("status").Eq("pending")
		}).
		AndGroup(func(g *GroupBuilder) {
			g.OrWhere("dept").Eq("eng")
			g.OrWhere("role").In("dev", "qa", "ops")
		}).
		AndWhere("amount").Gt(1000).
		Build(Mssql)
	eq(t, "complex group query", sql, args,
		"SELECT * FROM [orders] WHERE ([status] = @p1 OR [status] = @p2) AND ([dept] = @p3 OR [role] IN (@p4, @p5, @p6)) AND [amount] > @p7",
		[]any{"active", "pending", "eng", "dev", "qa", "ops", 1000})
}

// ─── 27. 子查询 EQ ───

func TestEqSubquery(t *testing.T) {
	sub := Select("MAX(amount)").From("orders").AndWhere("user_id").EqCol("users.id")
	sql, args := Select("id", "name").
		From("users").
		AndWhere("balance").EqSubquery(sub).
		Build()
	eq(t, "eq subquery", sql, args,
		"SELECT id, name FROM `users` WHERE `balance` = (SELECT MAX(amount) FROM `orders` WHERE `user_id` = `users`.`id`)",
		nil)
}

// ─── 28. 参数连续性：多条件子查询 ───

func TestParameterContinuity(t *testing.T) {
	sql, args := Select("*").From("orders").
		AndWhere("status").Eq("active").
		AndWhere("user_id").InSubquery(
			Select("id").From("users").AndWhere("age").Gt(18),
		).
		AndWhere("amount").Gt(100).
		Build(Postgres)
	eq(t, "parameter continuity", sql, args,
		`SELECT * FROM "orders" WHERE "status" = $1 AND "user_id" IN (SELECT id FROM "users" WHERE "age" > $2) AND "amount" > $3`,
		[]any{"active", 18, 100})
}

// ─── 29. SelectSubquery 标量子查询 ───

func TestSelectSubquery(t *testing.T) {
	inner := Select("MAX(age)").From("profiles").AndWhere("active").Eq(true)
	sql, args := Select("id").From("users").
		SelectSubquery(inner, "max_age").
		Build(Postgres)
	eq(t, "select subquery", sql, args,
		`SELECT id, (SELECT MAX(age) FROM "profiles" WHERE "active" = $1) AS "max_age" FROM "users"`,
		[]any{true})
}

func TestSelectSubqueryOnly(t *testing.T) {
	inner := Select("COUNT(*)").From("orders").AndWhere("user_id").EqCol("u.id")
	sql, args := Select("name").
		From("users", "u").
		SelectSubquery(inner, "order_count").
		Build(Mssql)
	eq(t, "select subquery only", sql, args,
		"SELECT name, (SELECT COUNT(*) FROM [orders] WHERE [user_id] = [u].[id]) AS [order_count] FROM [users] AS u",
		nil)
}

// ─── 30. 混合 CTE 中 RECURSIVE 关键字位置 ───

func TestMixedCTERequiresRecursive(t *testing.T) {
	sql, _ := Select("*").From("main").
		WithCTE("non_rec", Select("1").From("x")).
		WithRecursive("rec", nil, Select("1").From("x"), Select("1").From("rec"), UnionAll).
		Build()
	// RECURSIVE 关键字必须紧跟 WITH 之后（SQL 标准 / Snowflake / PostgreSQL / SQLite），
	// 不能放在中间 CTE 前。任一 CTE 递归时整体加 RECURSIVE。
	eq(t, "mixed cte recursive", sql, nil,
		"WITH RECURSIVE non_rec AS (SELECT 1 FROM `x`), rec AS (SELECT 1 FROM `x` UNION ALL SELECT 1 FROM `rec`) SELECT * FROM `main`",
		nil)
}

// ─── 31. JoinSubquery/JoinCTE 强制别名校验 ───

func TestJoinSubqueryRequiresAlias(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("JoinSubquery with empty alias should panic")
		}
	}()
	Select("*").From("a").JoinSubquery(Select("*").From("b"), "")
}

func TestJoinCTERequiresAlias(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("JoinCTE with empty alias should panic")
		}
	}()
	Select("*").From("a").
		WithCTE("cte", Select("*").From("b")).
		JoinCTE("cte", "")
}

// ─── 32. MSSQL OFFSET/FETCH 缺 ORDER BY panic ───

func TestMssqlLimitRequiresOrderBy(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("MSSQL LIMIT without ORDER BY should panic")
		}
	}()
	Select("*").From("users").Limit(10).Build(Mssql)
}

func TestMssqlOffsetRequiresOrderBy(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("MSSQL OFFSET without ORDER BY should panic")
		}
	}()
	Select("*").From("users").Offset(20).Build(Mssql)
}

// ─── 33. SQLite JOIN 类型与后端能力 ───

func TestSqliteRightJoinPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("SQLite RightJoin should panic")
		}
	}()
	Select("*").From("a").RightJoin("b", "b").On("a.id", "b.a_id").Build(Sqlite)
}

func TestSqliteFullJoinPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("SQLite FullJoin should panic")
		}
	}()
	Select("*").From("a").FullJoin("b", "b").On("a.id", "b.a_id").Build(Sqlite)
}

func TestMysqlOnConflictDoNothingPanic(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("MySQL ON CONFLICT DO NOTHING should panic")
		}
	}()
	InsertInto("users").Columns("id", "name").Values(1, "alice").
		OnConflict([]string{"id"}, ConflictDoNothing).
		Build(Mysql)
}

// ─── 34. OnGroupCondBuilder.In 感知 Backend ───

func TestOnGroupInPostgres(t *testing.T) {
	sql, args := Select("*").From("a").
		Join("b", "b").On("a.id", "b.a_id").
		AndOnGroup(func(og *OnGroupBuilder) {
			og.OrOn("b.status").In("active", "pending")
		}).
		Build(Postgres)
	eq(t, "on group in postgres", sql, args,
		`SELECT * FROM "a" INNER JOIN "b" AS b ON "a"."id" = "b"."a_id" AND ("b"."status" IN ($1, $2))`,
		[]any{"active", "pending"})
}

func TestOnGroupInMssql(t *testing.T) {
	sql, args := Select("*").From("a").
		Join("b", "b").On("a.id", "b.a_id").
		AndOnGroup(func(og *OnGroupBuilder) {
			og.OrOn("b.status").In("active", "pending")
		}).
		Build(Mssql)
	eq(t, "on group in mssql", sql, args,
		"SELECT * FROM [a] INNER JOIN [b] AS b ON [a].[id] = [b].[a_id] AND ([b].[status] IN (@p1, @p2))",
		[]any{"active", "pending"})
}

// ─── 35. MariaDB 独立方言 ───

func TestMariaDBOnConflictDoNothing(t *testing.T) {
	sql, args := InsertInto("users").Columns("id", "name").Values(1, "alice").
		OnConflict([]string{"id"}, ConflictDoNothing).
		Build(MariaDB)
	eq(t, "mariadb on conflict do nothing", sql, args,
		"INSERT INTO `users` (`id`, `name`) VALUES (?, ?) ON CONFLICT (id) DO NOTHING",
		[]any{1, "alice"})
}

// ─── 36. Having 追加语义 ───

func TestMultipleHavingAppends(t *testing.T) {
	sql, args := Select("dept", "COUNT(*) AS cnt").From("users").
		GroupBy("dept").
		Having(func(g *GroupBuilder) { g.AndWhere("cnt").Gt(5) }).
		Having(func(g *GroupBuilder) { g.AndWhere("dept").Eq("eng") }).
		Build()
	eq(t, "multiple having appends", sql, args,
		"SELECT dept, COUNT(*) AS cnt FROM `users` GROUP BY dept HAVING `cnt` > ? AND `dept` = ?",
		[]any{5, "eng"})
}

// ─── 37. OnCondBuilder.In/NotIn ───

func TestOnCondBuilderIn(t *testing.T) {
	sql, args := Select("*").From("a").
		Join("b", "b").On("a.id", "b.a_id").
		AndOn("b.status").In("active", "pending").
		Build(Postgres)
	eq(t, "on cond builder in", sql, args,
		`SELECT * FROM "a" INNER JOIN "b" AS b ON "a"."id" = "b"."a_id" AND "b"."status" IN ($1, $2)`,
		[]any{"active", "pending"})
}

func TestOnCondBuilderNotIn(t *testing.T) {
	sql, args := Select("*").From("a").
		Join("b", "b").On("a.id", "b.a_id").
		AndOn("b.status").NotIn("deleted", "banned").
		Build(Mssql)
	eq(t, "on cond builder not in", sql, args,
		"SELECT * FROM [a] INNER JOIN [b] AS b ON [a].[id] = [b].[a_id] AND [b].[status] NOT IN (@p1, @p2)",
		[]any{"deleted", "banned"})
}

// ─── 38. InsertSelect ───

func TestInsertSelectBasic(t *testing.T) {
	sql, args := InsertInto("archive_users").
		Columns("id", "name", "created_at").
		InsertSelect(
			Select("id", "name", "created_at").From("users").
				AndWhere("status").Eq("deleted"),
		).
		Build(Postgres)
	eq(t, "insert select basic", sql, args,
		`INSERT INTO "archive_users" ("id", "name", "created_at") SELECT id, name, created_at FROM "users" WHERE "status" = $1`,
		[]any{"deleted"})
}

func TestInsertSelectMysql(t *testing.T) {
	sql, args := InsertInto("archive_users").
		Columns("id", "name").
		InsertSelect(
			Select("id", "name").From("users").
				AndWhere("status").Eq("deleted"),
		).
		Build(Mysql)
	eq(t, "insert select mysql", sql, args,
		"INSERT INTO `archive_users` (`id`, `name`) SELECT id, name FROM `users` WHERE `status` = ?",
		[]any{"deleted"})
}

func TestInsertSelectPostgresReturning(t *testing.T) {
	sql, args := InsertInto("archive_users").
		Columns("id").
		InsertSelect(Select("id").From("users").AndWhere("active").Eq(true)).
		Returning("id").
		Build(Postgres)
	eq(t, "insert select postgres returning", sql, args,
		`INSERT INTO "archive_users" ("id") SELECT id FROM "users" WHERE "active" = $1 RETURNING id`,
		[]any{true})
}

// ─── 39. CROSS JOIN ───

func TestCrossJoin(t *testing.T) {
	sql, args := Select("a.id", "b.id").
		From("users", "a").
		CrossJoin("orders").
		Build()
	eq(t, "cross join", sql, args,
		"SELECT a.id, b.id FROM `users` AS a CROSS JOIN `orders`", nil)
}

// ─── 40. FromSubquery ───

func TestFromSubquery(t *testing.T) {
	sub := Select("user_id", "MAX(amount) AS max_amt").
		From("orders").
		GroupBy("user_id")

	sql, args := Select("u.id", "m.max_amt").
		FromSubquery(sub, "m").
		AndWhere("m.max_amt").Gt(1000).
		Build(Postgres)
	eq(t, "from subquery", sql, args,
		`SELECT u.id, m.max_amt FROM (SELECT user_id, MAX(amount) AS max_amt FROM "orders" GROUP BY user_id) AS m WHERE "m.max_amt" > $1`,
		[]any{1000})
}

// ─── 41. JOIN ON 子分组 ───

func TestJoinAndGroup(t *testing.T) {
	sql, args := Select("*").From("a").
		Join("b", "b").On("a.id", "b.a_id").
		AndOnGroup(func(og *OnGroupBuilder) {
			og.AndOn("b.status").Eq("active")
			og.OrOn("b.priority").Eq(5)
		}).
		AndOnGroup(func(og *OnGroupBuilder) {
			og.AndOn("b.region").Eq("us")
		}).
		Build(Postgres)
	eq(t, "join and group", sql, args,
		`SELECT * FROM "a" INNER JOIN "b" AS b ON "a"."id" = "b"."a_id" AND ("b"."status" = $1 OR "b"."priority" = $2) AND ("b"."region" = $3)`,
		[]any{"active", 5, "us"})
}

// ─── 42. 子查询 JOIN ───

func TestJoinSubquery(t *testing.T) {
	sub := Select("user_id", "MAX(amount) AS max_amt").
		From("orders").
		GroupBy("user_id")

	sql, args := Select("u.id", "m.max_amt").
		From("users", "u").
		JoinSubquery(sub, "m").
		On("u.id", "m.user_id").
		Build(Postgres)
	eq(t, "join subquery", sql, args,
		`SELECT u.id, m.max_amt FROM "users" AS u INNER JOIN (SELECT user_id, MAX(amount) AS max_amt FROM "orders" GROUP BY user_id) AS m ON "u"."id" = "m"."user_id"`,
		nil)
}

// ─── 43. CTE JOIN ───

func TestJoinCTE(t *testing.T) {
	sql, args := Select("u.id", "r.total").
		From("users", "u").
		WithCTE("user_totals",
			Select("user_id", "SUM(amount) AS total").
				From("orders").GroupBy("user_id")).
		JoinCTE("user_totals", "r").
		On("u.id", "r.user_id").
		Build(Postgres)
	eq(t, "join cte", sql, args,
		`WITH user_totals AS (SELECT user_id, SUM(amount) AS total FROM "orders" GROUP BY user_id) SELECT u.id, r.total FROM "users" AS u INNER JOIN user_totals AS r ON "u"."id" = "r"."user_id"`,
		nil)
}

// ─── 44. 递归 CTE ───

func TestRecursiveCTE(t *testing.T) {
	anchor := Select("id", "name", "manager_id").
		From("employees").
		AndWhere("manager_id").IsNull()
	recursive := Select("e.id", "e.name", "e.manager_id").
		From("employees", "e").
		Join("org_tree", "t").On("e.manager_id", "t.id")

	sql, args := Select("*").
		From("org_tree").
		WithRecursive("org_tree", []string{"id", "name", "manager_id"},
			anchor, recursive, UnionAll).
		Build(Postgres)
	eq(t, "recursive cte", sql, args,
		`WITH RECURSIVE org_tree (id, name, manager_id) AS (SELECT id, name, manager_id FROM "employees" WHERE "manager_id" IS NULL UNION ALL SELECT e.id, e.name, e.manager_id FROM "employees" AS e INNER JOIN "org_tree" AS t ON "e"."manager_id" = "t"."id") SELECT * FROM "org_tree"`,
		nil)
}

func TestRecursiveCTESecondIsRecursive(t *testing.T) {
	nonRec := Select("1").From("x")

	sql, _ := Select("*").From("main").
		WithCTE("non_rec", nonRec).
		WithRecursive("rec", nil,
			Select("1").From("x"),
			Select("1").From("rec"),
			UnionAll).
		Build()
	// 任意 CTE 递归时整体加 RECURSIVE 关键字（紧跟 WITH 之后）。
	if !strings.Contains(sql, "RECURSIVE") {
		t.Errorf("RECURSIVE keyword should appear when any CTE is recursive, got: %s", sql)
	}
}
