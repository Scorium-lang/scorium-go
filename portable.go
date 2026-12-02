package scorium

import (
	"math"
	"strconv"
	"strings"
)

// PortableAST returns the stable, implementation-neutral syntax tree used by
// `scorium parse --json`. Implementation-specific spans and trivia are omitted.
func PortableAST(document *Document) any {
	return map[string]any{"type": "document", "language_version": SCORIUM_LANGUAGE_VERSION, "items": portableItems(document.Items)}
}

func portableItems(items []Item) []any {
	result := make([]any, 0, len(items))
	for _, item := range items {
		result = append(result, portableItem(item))
	}
	return result
}

func portableItem(item Item) any {
	switch item := item.(type) {
	case *LeafDecl:
		return map[string]any{"kind": "leaf", "key": item.Key, "value": portableExpr(item.Value)}
	case *NodeDecl:
		var header any
		if item.Header != nil {
			kind := "bare"
			if item.Header.Quoted {
				kind = "quoted"
			}
			header = map[string]any{"kind": kind, "text": item.Header.Text}
		}
		return map[string]any{"kind": "node", "name": item.Name, "header": header, "body": portableItems(item.Body)}
	case *VarDef:
		return map[string]any{"kind": "var", "name": item.Name, "value": portableExpr(item.Value)}
	case *IncludeStmt:
		return map[string]any{"kind": "include", "path": portableExpr(item.Path)}
	case *IfStmt:
		elifs := make([]any, 0, len(item.Elifs))
		for _, branch := range item.Elifs {
			elifs = append(elifs, map[string]any{"condition": portableExpr(branch.Cond), "body": portableItems(branch.Body)})
		}
		var otherwise any
		if item.HasElse {
			otherwise = portableItems(item.ElseBody)
		}
		return map[string]any{"kind": "if", "condition": portableExpr(item.Cond), "then": portableItems(item.ThenBody), "else_if": elifs, "else": otherwise}
	case *ForStmt:
		var step any
		if item.Step != nil {
			step = portableExpr(item.Step)
		}
		return map[string]any{"kind": "for", "variable": item.VarName, "start": portableExpr(item.Start), "stop": portableExpr(item.Stop), "step": step, "body": portableItems(item.Body)}
	case *WhileStmt:
		return map[string]any{"kind": "while", "condition": portableExpr(item.Cond), "body": portableItems(item.Body)}
	case *LocalStmt:
		return map[string]any{"kind": "local", "name": item.Name, "value": portableExpr(item.Value)}
	case *ReturnStmt:
		var value any
		if item.Value != nil {
			value = portableExpr(item.Value)
		}
		return map[string]any{"kind": "return", "value": value}
	case *FnDef:
		parameters := append([]string{}, item.Params...) // [] not null for fn f()
		return map[string]any{"kind": "function", "name": item.Name, "parameters": parameters, "body": portableItems(item.Body)}
	case *ExprStmt:
		return map[string]any{"kind": "call", "expression": portableExpr(item.Expr)}
	case *ScriptBlock:
		return map[string]any{"kind": "script", "raw": item.Raw}
	default:
		panic("unknown Scorium item")
	}
}

func portableExpr(expr Expr) any {
	switch expr := expr.(type) {
	case IntExpr:
		return map[string]any{"kind": "int", "value": strconv.FormatInt(expr.Value, 10)}
	case FloatExpr:
		return map[string]any{"kind": "float", "value": portableFloat(expr.Value)}
	case BoolExpr:
		return map[string]any{"kind": "bool", "value": expr.Value}
	case NilExpr:
		return map[string]any{"kind": "nil"}
	case ColorExpr:
		return map[string]any{"kind": "color", "value": strings.ToUpper(expr.Hex)}
	case DurationExpr:
		return map[string]any{"kind": "duration", "amount": portableFloat(expr.Amount), "unit": expr.Unit}
	case StrExpr:
		return map[string]any{"kind": "string", "value": portableString(expr.Lit)}
	case ListExpr:
		items := make([]any, 0, len(expr.Items))
		for _, item := range expr.Items {
			items = append(items, portableExpr(item))
		}
		return map[string]any{"kind": "list", "items": items}
	case IdentExpr:
		return map[string]any{"kind": "identifier", "name": expr.Name}
	case UnaryExpr:
		return map[string]any{"kind": "unary", "operator": string(expr.Op), "operand": portableExpr(expr.Operand)}
	case BinaryExpr:
		return map[string]any{"kind": "binary", "operator": string(expr.Op), "left": portableExpr(expr.Left), "right": portableExpr(expr.Right)}
	case MemberExpr:
		return map[string]any{"kind": "member", "base": portableExpr(expr.Base), "field": expr.Field}
	case CallExpr:
		args := make([]any, 0, len(expr.Args))
		for _, arg := range expr.Args {
			args = append(args, portableExpr(arg))
		}
		return map[string]any{"kind": "invoke", "callee": portableExpr(expr.Callee), "arguments": args}
	default:
		panic("unknown Scorium expression")
	}
}

func portableString(lit StrLit) any {
	if lit.Kind == StrLitQuoted {
		return map[string]any{"kind": "quoted", "text": lit.Text}
	}
	parts := make([]any, 0, len(lit.Parts))
	for _, part := range lit.Parts {
		if part.Kind == BarePartLit {
			parts = append(parts, map[string]any{"kind": "literal", "text": part.Text})
		} else {
			parts = append(parts, map[string]any{"kind": "interpolation", "name": part.Name})
		}
	}
	return map[string]any{"kind": "bare", "parts": parts}
}

func portableFloat(value float64) string {
	if math.IsNaN(value) {
		return "nan"
	}
	if math.IsInf(value, 1) {
		return "inf"
	}
	if math.IsInf(value, -1) {
		return "-inf"
	}
	return formatFloatPlain(value) // shortest round-trip, no exponent
}
