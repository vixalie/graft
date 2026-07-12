package graft

import (
	"testing"
)

// ─── PostgreSQL ───

func TestProcCall_Postgres_Positional(t *testing.T) {
	sql, args := Call("get_user", Postgres).
		Args(42, "active").
		Build()
	eq(t, "pg positional", sql, args,
		`SELECT * FROM "get_user"($1, $2)`,
		[]any{42, "active"})
}

func TestProcCall_Postgres_Named(t *testing.T) {
	sql, args := Call("create_user", Postgres).
		Param("name", "Alice").
		Param("age", 30).
		Build()
	eq(t, "pg named", sql, args,
		`SELECT * FROM "create_user"(name => $1, age => $2)`,
		[]any{"Alice", 30})
}

func TestProcCall_Postgres_AsProcedure(t *testing.T) {
	sql, args := Call("update_inventory", Postgres).
		AsProcedure().
		Args(1001, 5).
		Build()
	eq(t, "pg as procedure", sql, args,
		`CALL "update_inventory"($1, $2)`,
		[]any{1001, 5})
}

func TestProcCall_Postgres_AsProcedure_Named(t *testing.T) {
	sql, args := Call("update_inventory", Postgres).
		AsProcedure().
		Param("qty", 5).
		Build()
	eq(t, "pg as procedure named", sql, args,
		`CALL "update_inventory"(qty => $1)`,
		[]any{5})
}

func TestProcCall_Postgres_NoArgs(t *testing.T) {
	sql, args := Call("now", Postgres).Build()
	eq(t, "pg no args", sql, args,
		`SELECT * FROM "now"()`,
		[]any{})
}

func TestProcCall_MySQL_NoArgs(t *testing.T) {
	sql, args := Call("now", Mysql).Build()
	eq(t, "mysql no args", sql, args,
		"CALL `now`()",
		[]any{})
}

func TestProcCall_MariaDB_NoArgs(t *testing.T) {
	sql, args := Call("now", MariaDB).Build()
	eq(t, "mariadb no args", sql, args,
		"CALL `now`()",
		[]any{})
}

func TestProcCall_AsProcedure_Idempotent(t *testing.T) {
	sql, args := Call("p", Postgres).
		AsProcedure().
		AsProcedure().
		Args(1).
		Build()
	eq(t, "as procedure idempotent", sql, args,
		`CALL "p"($1)`,
		[]any{1})
}

// ─── MySQL ───

func TestProcCall_MySQL_Positional(t *testing.T) {
	sql, args := Call("get_user", Mysql).
		Args(1, "active").
		Build()
	eq(t, "mysql positional", sql, args,
		"CALL `get_user`(?, ?)",
		[]any{1, "active"})
}

func TestProcCall_MySQL_NamedDegraded(t *testing.T) {
	sql, args := Call("create_user", Mysql).
		Param("name", "Alice").
		Param("age", 30).
		Build()
	eq(t, "mysql named degraded", sql, args,
		"CALL `create_user`(?, ?)",
		[]any{"Alice", 30})
}

func TestProcCall_MySQL_AsProcedureNoop(t *testing.T) {
	sql, args := Call("proc", Mysql).
		AsProcedure().
		Args(1).
		Build()
	eq(t, "mysql as procedure no-op", sql, args,
		"CALL `proc`(?)",
		[]any{1})
}

// ─── MariaDB ───

func TestProcCall_MariaDB_Positional(t *testing.T) {
	sql, args := Call("get_user", MariaDB).
		Args(1, "active").
		Build()
	eq(t, "mariadb positional", sql, args,
		"CALL `get_user`(?, ?)",
		[]any{1, "active"})
}

func TestProcCall_MariaDB_NamedDegraded(t *testing.T) {
	sql, args := Call("create_user", MariaDB).
		Param("name", "Alice").
		Build()
	eq(t, "mariadb named degraded", sql, args,
		"CALL `create_user`(?)",
		[]any{"Alice"})
}

func TestProcCall_MariaDB_AsProcedureNoop(t *testing.T) {
	sql, args := Call("proc", MariaDB).
		AsProcedure().
		Args(1).
		Build()
	eq(t, "mariadb as procedure no-op", sql, args,
		"CALL `proc`(?)",
		[]any{1})
}

// ─── MSSQL ───

func TestProcCall_MSSQL_Positional(t *testing.T) {
	sql, args := Call("get_user", Mssql).
		Args(1, "active").
		Build()
	eq(t, "mssql positional", sql, args,
		"EXEC [get_user] @p1, @p2",
		[]any{1, "active"})
}

func TestProcCall_MSSQL_Named(t *testing.T) {
	sql, args := Call("create_user", Mssql).
		Param("name", "Alice").
		Param("age", 30).
		Build()
	eq(t, "mssql named", sql, args,
		"EXEC [create_user] @name = @p1, @age = @p2",
		[]any{"Alice", 30})
}

func TestProcCall_MSSQL_AsProcedureNoop(t *testing.T) {
	sql, args := Call("get_user", Mssql).
		AsProcedure().
		Args(1).
		Build()
	eq(t, "mssql as procedure no-op", sql, args,
		"EXEC [get_user] @p1",
		[]any{1})
}

func TestProcCall_MSSQL_NoArgs(t *testing.T) {
	sql, args := Call("get_user", Mssql).Build()
	eq(t, "mssql no args", sql, args,
		"EXEC [get_user]",
		[]any{})
}

// ─── SQLite ───

func TestProcCall_SQLite_Panics(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Error("expected panic for SQLite, got none")
			return
		}
		msg, ok := r.(string)
		if !ok || msg != "graft: SQLite does not support stored procedures" {
			t.Errorf("unexpected panic value: %v", r)
		}
	}()
	Call("any_proc", Sqlite).Args(1).Build()
}

// ─── 混用与边界 ───

func TestProcCall_MixedArgs_Panics(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Error("expected panic for mixed args, got none")
			return
		}
		msg, ok := r.(string)
		if !ok || msg != "graft: cannot mix positional and named parameters" {
			t.Errorf("unexpected panic value: %v", r)
		}
	}()
	Call("p", Postgres).Arg(1).Param("a", 2).Build()
}

func TestProcCall_EmptyParamName_Panics(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Error("expected panic for empty param name, got none")
			return
		}
		msg, ok := r.(string)
		if !ok || msg != "graft: parameter name must not be empty" {
			t.Errorf("unexpected panic value: %v", r)
		}
	}()
	// Param() 立即 panic（在链式调用中从 Param 那行抛出，所以不会到 Build）
	Call("p", Postgres).Param("", "x")
}

func TestProcCall_EmptyName_Panics(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Error("expected panic for empty proc name, got none")
			return
		}
		msg, ok := r.(string)
		if !ok || msg != "graft: stored procedure name must not be empty" {
			t.Errorf("unexpected panic value: %v", r)
		}
	}()
	Call("", Postgres).Args(1).Build()
}

func TestProcCall_AtPrefixParam(t *testing.T) {
	sql, args := Call("p", Mssql).
		Param("@name", "Alice").
		Build()
	eq(t, "mssql @prefix stripped", sql, args,
		"EXEC [p] @name = @p1",
		[]any{"Alice"})
}

func TestProcCall_AtPrefixParam_OnlyAt(t *testing.T) {
	defer func() {
		r := recover()
		if r == nil {
			t.Error("expected panic for Param(\"@\", val), got none")
			return
		}
		msg, ok := r.(string)
		if !ok || msg != "graft: parameter name must not be empty" {
			t.Errorf("unexpected panic value: %v", r)
		}
	}()
	// Param("@") 在链式调用中即可触发 panic
	Call("p", Postgres).Param("@", "x")
}

func TestProcCall_NilBackend_DefaultsToMySQL(t *testing.T) {
	sql, args := Call("p").Args(1, 2).Build()
	eq(t, "nil backend defaults to mysql", sql, args,
		"CALL `p`(?, ?)",
		[]any{1, 2})
}

func TestProcCall_Args_Multiple(t *testing.T) {
	sql, args := Call("p", Postgres).
		Args(1).
		Args(2, 3).
		Build()
	eq(t, "args multiple", sql, args,
		`SELECT * FROM "p"($1, $2, $3)`,
		[]any{1, 2, 3})
}

func TestProcCall_ArgAndArgs_Mixed(t *testing.T) {
	sql, args := Call("p", Postgres).
		Arg(1).
		Args(2, 3).
		Build()
	eq(t, "arg and args mixed", sql, args,
		`SELECT * FROM "p"($1, $2, $3)`,
		[]any{1, 2, 3})
}

func TestProcCall_SchemaQualifiedName(t *testing.T) {
	sql, args := Call("myschema.get_user", Postgres).
		Args(1).
		Build()
	eq(t, "schema qualified pg", sql, args,
		`SELECT * FROM "myschema"."get_user"($1)`,
		[]any{1})
}

func TestProcCall_SchemaQualifiedName_MSSQL(t *testing.T) {
	sql, args := Call("dbo.get_user", Mssql).
		Args(1).
		Build()
	eq(t, "schema qualified mssql", sql, args,
		"EXEC [dbo].[get_user] @p1",
		[]any{1})
}
