// Package graft 轻量多后端动态 SQL 查询构建器
//
// # 设计哲学
//
//   - "SQL 字符串骨架 + 参数填充"：所有用户输入走 []any，SQL 字符串只含关键字、标识符、占位符
//   - 不搞厚重的表达式系统，直接 column + value 写 SQL 的直觉
//   - 可选条件原生支持：EqOpt / LikeOpt / When —— 零值或 nil 自动跳过
//   - 闭包即括号：AndGroup(func(g){...}) 直接对应 AND (...)
//   - 多后端抽象：Backend interface 封装方言差异，Build(backend) 时选择
//
// # 快速开始
//
//	sql, args := graft.Select("id", "name").
//	    From("users").
//	    AndWhere("status").Eq("active").
//	    Build(graft.Postgres)
//
//	// SELECT "id", "name" FROM "users" WHERE "status" = $1
//	// args: ["active"]
//
// # 存储过程调用
//
// ProcBuilder 用于生成存储过程/函数的调用 SQL（同 SELECT/JOIN 等 CRUD 操作
// 互不耦合，按各后端方言自动适配关键字和占位符风格）：
//
//	sql, args := graft.Call("get_user", graft.Postgres).Args(42).Build()
//
//	// SELECT * FROM "get_user"($1)
//	// args: [42]
package graft
