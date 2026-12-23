package desktop

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

const maxHighlightBytes = 16 << 10

type syntaxPalette struct {
	plain, keyword, str, comment, number, key ui.Color
}

func codeSyntaxPalette(dark bool, ink ui.Color) syntaxPalette {
	if dark {
		return syntaxPalette{
			plain:   ink,
			keyword: ui.Hex("#c792ea"),
			str:     ui.Hex("#a5d6a7"),
			comment: ui.Hex("#7b8496"),
			number:  ui.Hex("#f78c6c"),
			key:     ui.Hex("#82aaff"),
		}
	}
	return syntaxPalette{
		plain:   ink,
		keyword: ui.Hex("#7c3aed"),
		str:     ui.Hex("#15803d"),
		comment: ui.Hex("#6b7280"),
		number:  ui.Hex("#c2410c"),
		key:     ui.Hex("#1d4ed8"),
	}
}

var codeKeywords = map[string]bool{
	"func": true, "return": true, "if": true, "else": true, "for": true, "range": true,
	"switch": true, "case": true, "default": true, "break": true, "continue": true,
	"type": true, "struct": true, "interface": true, "map": true, "chan": true, "go": true,
	"defer": true, "select": true, "package": true, "import": true, "var": true, "const": true,
	"nil": true, "true": true, "false": true, "err": false,
	"function": true, "let": true, "async": true, "await": true, "export": true, "from": true,
	"class": true, "extends": true, "new": true, "this": true, "try": true, "catch": true,
	"finally": true, "throw": true, "null": true, "undefined": true, "typeof": true,
	"def": true, "elif": true, "with": true, "as": true, "pass": true, "yield": true,
	"lambda": true, "None": true, "True": true, "False": true, "and": true, "or": true, "not": true, "in": true,
	"fn": true, "pub": true, "mut": true, "impl": true, "match": true, "enum": true, "use": true, "mod": true,
	"public": true, "private": true, "protected": true, "static": true, "void": true, "final": true,
	"SELECT": true, "FROM": true, "WHERE": true, "JOIN": true, "LEFT": true, "RIGHT": true, "INNER": true,
	"GROUP": true, "ORDER": true, "BY": true, "LIMIT": true, "INSERT": true, "INTO": true, "VALUES": true,
	"UPDATE": true, "SET": true, "DELETE": true, "CREATE": true, "TABLE": true, "AND": true, "OR": true, "NOT": true,
	"where": true, "join": true, "insert": true, "update": true, "delete": true, "create": true, "table": true,
	"echo": true, "fi": true, "then": true, "done": true, "do": true, "local": true,
}

func highlightCodeSpans(code, lang string, dark bool, ink ui.Color) []ui.Span {
	if len(code) == 0 || len(code) > maxHighlightBytes {
		return []ui.Span{{Text: code, Color: ink}}
	}
	p := codeSyntaxPalette(dark, ink)
	l := strings.ToLower(strings.TrimSpace(lang))
	hashComment := l == "py" || l == "python" || l == "sh" || l == "bash" || l == "zsh" || l == "shell" || l == "powershell" || l == "ps1" || l == "yaml" || l == "yml" || l == "toml" || l == "ruby" || l == "rb" || l == "makefile" || l == ""
	dashComment := l == "sql" || l == "lua"
	slashComment := !dashComment && l != "yaml" && l != "yml" && l != "json"
	isJSON := l == "json"

	type rawSpan struct {
		start, end int
		col        ui.Color
		bold       bool
	}
	raw := make([]rawSpan, 0, 32)
	appendSpan := func(start, end int, col ui.Color, bold bool) {
		if end <= start {
			return
		}
		if k := len(raw); k > 0 && raw[k-1].end == start && raw[k-1].col == col && raw[k-1].bold == bold {
			raw[k-1].end = end
			return
		}
		raw = append(raw, rawSpan{start: start, end: end, col: col, bold: bold})
	}

	i, n := 0, len(code)
	for i < n {
		c := code[i]
		// Line comments: //, #, --
		if (slashComment && c == '/' && i+1 < n && code[i+1] == '/') ||
			(hashComment && c == '#' && (i == 0 || code[i-1] == '\n' || code[i-1] == ' ' || code[i-1] == '\t')) ||
			(dashComment && c == '-' && i+1 < n && code[i+1] == '-') {
			end := i + 1
			for end < n && code[end] != '\n' {
				end++
			}
			appendSpan(i, end, p.comment, false)
			i = end
			continue
		}
		// Block comments: /* ... */
		if slashComment && c == '/' && i+1 < n && code[i+1] == '*' {
			end := i + 2
			for end+1 < n && !(code[end] == '*' && code[end+1] == '/') {
				end++
			}
			if end+1 < n {
				end += 2
			} else {
				end = n
			}
			appendSpan(i, end, p.comment, false)
			i = end
			continue
		}
		// Strings: "...", '...', `...`
		if c == '"' || c == '\'' || c == '`' {
			quote := c
			end := i + 1
			for end < n {
				if code[end] == '\\' && quote != '`' && end+1 < n {
					end += 2
					continue
				}
				if code[end] == quote {
					end++
					break
				}
				if code[end] == '\n' && quote != '`' {
					break
				}
				end++
			}
			col := p.str
			if isJSON && quote == '"' {
				j := end
				for j < n && (code[j] == ' ' || code[j] == '\t') {
					j++
				}
				if j < n && code[j] == ':' {
					col = p.key
				}
			}
			appendSpan(i, end, col, false)
			i = end
			continue
		}
		// Numbers
		if c >= '0' && c <= '9' && (i == 0 || !isIdentPart(code[i-1])) {
			end := i + 1
			for end < n && (isIdentPart(code[end]) || code[end] == '.') {
				end++
			}
			appendSpan(i, end, p.number, false)
			i = end
			continue
		}
		// Identifiers & keywords
		if isIdentStart(c) {
			end := i + 1
			for end < n && isIdentPart(code[end]) {
				end++
			}
			word := code[i:end]
			if !isJSON && codeKeywords[word] {
				appendSpan(i, end, p.keyword, true)
			} else {
				appendSpan(i, end, p.plain, false)
			}
			i = end
			continue
		}
		// Plain run until next interesting ASCII token
		end := i + 1
		for end < n {
			b := code[end]
			if b == '/' || b == '#' || b == '-' || b == '"' || b == '\'' || b == '`' || (b >= '0' && b <= '9') || isIdentStart(b) {
				break
			}
			end++
		}
		appendSpan(i, end, p.plain, false)
		i = end
	}
	spans := make([]ui.Span, len(raw))
	for idx, r := range raw {
		sp := ui.Span{Text: code[r.start:r.end], Color: r.col}
		if r.bold {
			sp.Weight = 600
		}
		spans[idx] = sp
	}
	return spans
}

func isIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isIdentPart(b byte) bool {
	return isIdentStart(b) || (b >= '0' && b <= '9')
}
