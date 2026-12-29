package govhertz

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// TestNewTimeoutMiddleware_NoRedundantAfterFunc 回归 #580：到点取消由
// context.WithTimeout 的内部定时器负责，中间件不得再挂一份 time.AfterFunc
// （旧实现每请求多占一个 timer+闭包；父 ctx 提前取消时 WithTimeout 会停掉
// 内部定时器而 AfterFunc 仍存活至 deadline）。AST 守卫钉住
// NewTimeoutMiddleware 函数体内不出现 AfterFunc 调用。
func TestNewTimeoutMiddleware_NoRedundantAfterFunc(t *testing.T) {
	fset := token.NewFileSet()
	node, err := parser.ParseFile(fset, "hertz.go", nil, 0)
	if err != nil {
		t.Fatalf("parse governance/hertz.go: %v", err)
	}
	var found *ast.FuncDecl
	for _, decl := range node.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name != nil && fn.Name.Name == "NewTimeoutMiddleware" {
			found = fn
			break
		}
	}
	if found == nil {
		t.Fatal("NewTimeoutMiddleware func decl not found in governance/hertz.go")
	}
	ast.Inspect(found.Body, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if ok && sel.Sel != nil && sel.Sel.Name == "AfterFunc" {
			t.Errorf("NewTimeoutMiddleware must not call time.AfterFunc at %s: context.WithTimeout already cancels at deadline (#580)", fset.Position(sel.Pos()))
		}
		return true
	})
}
