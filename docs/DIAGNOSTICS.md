# Diagnostics

Scorium diagnostic codes are the cross-language contract. Every code is
namespaced as `scorium::<stage>::<name>`:

```text
scorium::lex::*     lexer
scorium::parse::*   parser
scorium::eval::*    evaluator
scorium::schema::*  schema validation
```

`scorium-go` errors are `*scorium.ScoriumError`, exposing a catchable
`.Code` field set directly at the raise site. Message text is
informative, not a stable machine interface.

```go
var se *scorium.ScoriumError
_, err := scorium.Evaluate(doc, scorium.EvalOptions{})
if errors.As(err, &se) && se.Code == "scorium::eval::division_by_zero" {
    // Recover or present an application-specific message.
}
```

## Lexer (`scorium::lex`)

| Code | Meaning |
| --- | --- |
| `scorium::lex::unexpected_char` | A character cannot start a token here. |
| `scorium::lex::unterminated_string` | A quoted string has no closing quote. |
| `scorium::lex::unterminated_comment` | A block comment has no closing `]]`. |
| `scorium::lex::squeezed_operator` | A binary operator lacks required surrounding spaces. |
| `scorium::lex::integer_out_of_range` | An integer literal does not fit in a signed 64-bit integer. |

## Parser (`scorium::parse`)

| Code | Meaning |
| --- | --- |
| `scorium::parse::unexpected_token` | The current token cannot continue the construct. |
| `scorium::parse::at_in_expression` | `@name` appears in an expression; use `name`. |
| `scorium::parse::dollar_in_expression` | `$name` appears as an expression operand; use `name`. |
| `scorium::parse::unexpected_eof` | Input ended before a construct was complete. |
| `scorium::parse::nesting_too_deep` | Parentheses, lists, calls, bodies, unary operands and binary operands nest deeper than `ParseOptions.MaxNestingDepth` (default 256). |

## Evaluator (`scorium::eval`)

| Code | Meaning |
| --- | --- |
| `scorium::eval::undefined_interpolation` | `$name` has no matching definition. |
| `scorium::eval::unknown_function` | Neither a Scorium function nor host function exists. |
| `scorium::eval::return_outside_function` | `return` was evaluated without an active Scorium function. |
| `scorium::eval::type_error` | An operand, call, method, or include path has the wrong type. |
| `scorium::eval::division_by_zero` | Division or modulo uses a zero divisor. |
| `scorium::eval::arithmetic_overflow` | Integer arithmetic leaves the signed 64-bit range. |
| `scorium::eval::includes_disabled` | The host disabled `include`. |
| `scorium::eval::include_path_denied` | The host path policy rejected an include. |
| `scorium::eval::include_cycle` | The include chain returns to an active file. |
| `scorium::eval::include_io` | An included file cannot be read. |
| `scorium::eval::include_parse` | An included file cannot be parsed. |
| `scorium::eval::script_error` | Script execution was requested; this package has no Lua VM. |
| `scorium::eval::loop_budget_exceeded` | The evaluation exceeded its loop budget. |
| `scorium::eval::call_depth_exceeded` | Scorium function nesting exceeded its limit. |
| `scorium::eval::step_budget_exceeded` | Loop iterations plus function calls exceeded `MaxEvalSteps`. |
| `scorium::eval::string_size_exceeded` | A string is longer, in UTF-8 bytes, than `MaxStringBytes`. |
| `scorium::eval::list_size_exceeded` | A list has more items than `MaxListItems`. |

## Schema (`scorium::schema`)

| Code | Meaning |
| --- | --- |
| `scorium::schema::unknown_node` | A node has no matching entry in the schema. |
| `scorium::schema::unknown_key` | A leaf key has no matching entry in the schema. |
| `scorium::schema::missing_required_key` | A `RequiredKey` was not present. |
| `scorium::schema::wrong_type` | A value's type does not match the schema's `ValueType`. |
| `scorium::schema::duplicate_key` | A key repeats where the schema's `DuplicateKeyPolicy` is `error`. |
| `scorium::schema::invalid_header` | A node's header failed its `HeaderValidator`. |

These match `scorium-rs`'s `scorium-schema` crate's codes exactly.

## Error type

Every `*scorium.ScoriumError` carries `.Code`, `.Message`, and, whenever
a source was available, a structured `.Span` (byte offsets), `.Location`
/`.EndLocation` (1-based line/column), and `.SourceName`. Call
`.Format()` for a rendered `path:line:column`, message, source excerpt,
and underline -- the same shape the CLI prints. `schema.SchemaError`
embeds `scorium.ScoriumError` and adds `.Suggestion` (a Levenshtein-based
typo suggestion for unknown nodes/keys), `.Node`, and `.Key`. Consumers
should match on `.Code`, never parse locations or wording out of
`.Message`.
