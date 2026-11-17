// SPDX-License-Identifier: BUSL-1.1
// SPDX-FileCopyrightText: 2026 ООО «Старшип.про» (Starship.pro LLC, 1Yes), OGRN 1251600000651
// Use of this file is governed by the Business Source License 1.1 in the LICENSE file.
// Change Date: 2029-11-17. Change License: Apache-2.0.
// OAF Anti-Circumvention Rider 1.0 (RIDER.md) applies; it is not part of the License.

// Порт engine/core/bsl.py: разбор процедуры (_Parser) – операторы и выражения.
package bsl

// ends – ключевые слова, на которых кончается блок (_ENDS).
func isEnd(key string) bool {
	switch key {
	case "endif", "else", "elsif", "enddo", "endtry", "except", "endprocedure", "endfunction":
		return true
	}
	return false
}

// parser – _Parser: ошибка разбора – panic(*Error), её ловит catch на входе.
type parser struct {
	t     []Token
	i, n  int
	exec  bool   // EXEC_OPERATOR["on"] на момент разбора
	src   string // (base.Ext) текст процедуры и строка её заголовка в модуле – extPPBetween
	line0 int
}

func newParser(toks []Token, exec bool) *parser { return &parser{t: toks, n: len(toks), exec: exec} }

// catch – BslError из разбора → err (прочие паники – дальше).
func catch(err *error) {
	if r := recover(); r != nil {
		e, ok := r.(*Error)
		if !ok {
			panic(r)
		}
		*err = e
	}
}

func (p *parser) peek() *Token {
	if p.i < p.n {
		return &p.t[p.i]
	}
	return &eofTok
}

func (p *parser) at(i int) *Token {
	if i < p.n {
		return &p.t[i]
	}
	return &eofTok
}

func (p *parser) next() *Token {
	t := p.peek()
	p.i++
	return t
}

func (p *parser) isKw(key string) bool {
	t := p.peek()
	return t.Kind == KKw && t.Key == key
}

func (p *parser) isOp(op string) bool {
	t := p.peek()
	return t.Kind == KOp && t.Text == op
}

func (p *parser) isEndKw() bool {
	t := p.peek()
	return t.Kind == KKw && isEnd(t.Key)
}

func (p *parser) fail(what string) *Error {
	t := p.peek()
	return errorf("строка %d: ожидается %s, а не %s", t.Line, what, t.repr())
}

func (p *parser) expectKw(key, what string) *Token {
	if !p.isKw(key) {
		panic(p.fail(what))
	}
	return p.next()
}

func (p *parser) expectOp(op string) *Token {
	if !p.isOp(op) {
		panic(p.fail("«" + op + "»"))
	}
	return p.next()
}

func (p *parser) ident() *Token {
	t := p.next()
	if t.Kind != KID {
		p.i--
		panic(p.fail("имя"))
	}
	return t
}

func (p *parser) proc() *ProcAST {
	for p.peek().Kind == KAnn {
		p.next()
	}
	if p.isKw("async") {
		p.next()
	}
	if !p.isKw("procedure") && !p.isKw("function") {
		panic(p.fail("Процедура или Функция"))
	}
	p.next()
	p.ident()
	p.expectOp("(")
	var params []Param
	for !p.isOp(")") {
		byval := p.isKw("val")
		if byval {
			p.next()
		}
		key := p.ident().Key
		var def Expr
		if p.isOp("=") {
			p.next()
			def = p.expr()
		}
		params = append(params, Param{Key: key, ByVal: byval, Default: def})
		if !p.isOp(",") {
			break
		}
		p.next()
	}
	p.expectOp(")")
	if p.isKw("export") {
		p.next()
	}
	body := p.block()
	if !p.isKw("endprocedure") && !p.isKw("endfunction") {
		panic(p.fail("КонецПроцедуры"))
	}
	return &ProcAST{Params: params, Body: body}
}

func (p *parser) block() Block {
	var out Block
	for {
		t := p.peek()
		if t.Kind == KEOF || t.Kind == KKw && isEnd(t.Key) {
			return out
		}
		if t.Kind == KOp && t.Text == ";" {
			p.next()
			continue
		}
		if p.extLabel() {
			continue
		}
		if s := p.statement(); s != nil {
			out = append(out, s)
		}
		if p.isOp(";") {
			p.next()
		} else if !p.isEndKw() {
			panic(p.fail("«;»"))
		}
	}
}

// executeBare – после «Выполнить» в начале оператора – выражение (не скобка, присваивание, точка, индекс, конец).
func (p *parser) executeBare() bool {
	x := p.at(p.i + 1)
	return !(x.Kind == KEOF || x.Kind == KOp && (x.Text == "(" || x.Text == "=" || x.Text == "." ||
		x.Text == "[" || x.Text == ";") || x.Kind == KKw && isEnd(x.Key))
}

func (p *parser) atEnd() bool {
	t := p.peek()
	return t.Kind == KEOF || t.Kind == KOp && t.Text == ";" || t.Kind == KKw && isEnd(t.Key)
}

func isExecute(t *Token) bool {
	return t.Kind == KID && (t.Key == "выполнить" || t.Key == "execute")
}

func (p *parser) statement() Stmt {
	t := p.peek()
	line := t.Line
	if t.Kind == KKw {
		switch t.Key {
		case "if":
			return p.if_()
		case "for":
			return p.for_()
		case "while":
			p.next()
			cond := p.expr()
			p.expectKw("do", "Цикл")
			body := p.block()
			p.expectKw("enddo", "КонецЦикла")
			return &While{Cond: cond, Body: body, At: line}
		case "try":
			p.next()
			body := p.block()
			p.expectKw("except", "Исключение")
			exc := p.block()
			p.expectKw("endtry", "КонецПопытки")
			return &Try{Body: body, Except: exc, At: line}
		case "return":
			p.next()
			var x Expr
			if !p.atEnd() {
				x = p.expr()
			}
			return &Ret{X: x, At: line}
		case "continue":
			p.next()
			return &Cont{At: line}
		case "break":
			p.next()
			return &Brk{At: line}
		case "raise":
			p.next()
			var e Expr
			if !p.atEnd() {
				if p.isOp("(") { // ВызватьИсключение(Текст, Категория, ...) – текст первым параметром
					if a := p.args(); len(a) > 0 {
						e = a[0]
					}
				} else {
					e = p.expr()
				}
			}
			return &Raise{X: e, At: line}
		case "var":
			p.next()
			names := []string{p.ident().Key}
			for p.isOp(",") {
				p.next()
				names = append(names, p.ident().Key)
			}
			return &Var{Names: names, At: line}
		case "addhandler", "removehandler", "goto":
			if t.Key == "goto" && p.extGoto() {
				return nil
			}
			for !p.atEnd() {
				p.next()
			}
			return nil
		case "await":
			p.next()
			return &Call{X: p.expr(), At: line}
		}
	}
	if p.exec && isExecute(t) {
		nxt := p.at(p.i + 1)
		if !(nxt.Kind == KOp && (nxt.Text == "(" || nxt.Text == "." || nxt.Text == "=" || nxt.Text == "[" ||
			nxt.Text == ";")) && nxt.Kind != KEOF {
			// оператор Выполнить без скобок: Выполнить ИмяМетода + "(" + Параметры + ")"
			p.next()
			return &Call{X: &F{Fn: &N{Key: t.Key, Name: t.Text}, Args: []Expr{p.expr()}}, At: line}
		}
	}
	if p.isOp("~") { // метка ~Имя:
		p.next()
		p.next()
		if p.isOp(":") {
			p.next()
		}
		return nil
	}
	if isExecute(t) && p.executeBare() {
		// оператор «Выполнить <выражение>» без скобок (так пишет старая БСП) – тот же вызов, что «Выполнить(...)»
		p.next()
		return &Call{X: &F{Fn: &N{Key: t.Key, Name: t.Text}, Args: []Expr{p.expr()}}, At: line}
	}
	e := p.postfix()
	if p.isOp("=") {
		p.next()
		return &Set{Target: e, Value: p.expr(), At: line}
	}
	return &Call{X: e, At: line}
}

func (p *parser) if_() Stmt {
	line := p.next().Line
	cond := p.expr()
	p.expectKw("then", "Тогда")
	s := &If{Branches: []Branch{{Cond: cond, Body: p.block(), At: line}}, At: line}
	for p.isKw("elsif") {
		at := p.next().Line
		cond := p.expr()
		p.expectKw("then", "Тогда")
		s.Branches = append(s.Branches, Branch{Cond: cond, Body: p.block(), At: at})
	}
	if p.isKw("else") {
		p.next()
		s.Else, s.HasElse = p.block(), true
	}
	p.expectKw("endif", "КонецЕсли")
	return s
}

func (p *parser) for_() Stmt {
	line := p.next().Line
	if p.isKw("each") {
		p.next()
		v := p.ident().Key
		p.expectKw("in", "Из")
		coll := p.expr()
		p.expectKw("do", "Цикл")
		body := p.block()
		p.expectKw("enddo", "КонецЦикла")
		return &Each{Var: v, Coll: coll, Body: body, At: line}
	}
	v := p.ident().Key
	p.expectOp("=")
	a := p.expr()
	p.expectKw("to", "По")
	b := p.expr()
	p.expectKw("do", "Цикл")
	body := p.block()
	p.expectKw("enddo", "КонецЦикла")
	return &For{Var: v, From: a, To: b, Body: body, At: line}
}

// ---------- выражения ----------

func (p *parser) expr() Expr {
	a := p.and()
	for p.isKw("or") {
		p.next()
		a = &Or{A: a, B: p.and()}
	}
	return a
}

func (p *parser) and() Expr {
	a := p.not()
	for p.isKw("and") {
		p.next()
		a = &And{A: a, B: p.not()}
	}
	return a
}

func (p *parser) not() Expr {
	if p.isKw("not") {
		p.next()
		return &Not{X: p.not()}
	}
	a := p.add()
	for {
		t := p.peek()
		if t.Kind != KOp {
			return a
		}
		switch t.Text {
		case "=", "<>", "<", ">", "<=", ">=":
			p.next()
			a = &Op{Sign: t.Text, A: a, B: p.add()}
		default:
			return a
		}
	}
}

func (p *parser) add() Expr {
	a := p.mul()
	for p.isOp("+") || p.isOp("-") {
		sign := p.next().Text
		a = &Op{Sign: sign, A: a, B: p.mul()}
	}
	return a
}

func (p *parser) mul() Expr {
	a := p.unary()
	for p.isOp("*") || p.isOp("/") || p.isOp("%") {
		sign := p.next().Text
		a = &Op{Sign: sign, A: a, B: p.unary()}
	}
	return a
}

func (p *parser) unary() Expr {
	if p.isOp("-") {
		p.next()
		return &Neg{X: p.unary()}
	}
	if p.isOp("+") {
		p.next()
		return p.unary()
	}
	return p.postfix()
}

func (p *parser) postfix() Expr {
	e := p.primary()
	for {
		switch {
		case p.isOp("."):
			p.next()
			t := p.next()
			if t.Kind != KID && t.Kind != KKw {
				p.i--
				panic(p.fail("имя свойства"))
			}
			e = &M{X: e, Key: lower(t.Text), Name: t.Text}
		case p.isOp("["):
			p.next()
			idx := p.expr()
			p.expectOp("]")
			e = &I{X: e, Index: idx}
		case p.isOp("("):
			e = &F{Fn: e, Args: p.args()}
		default:
			return e
		}
	}
}

func (p *parser) args() []Expr {
	p.expectOp("(")
	out := []Expr{}
	if p.isOp(")") {
		p.next()
		return out
	}
	for {
		if p.isOp(",") || p.isOp(")") {
			out = append(out, nil)
		} else {
			out = append(out, p.expr())
		}
		if p.isOp(",") {
			p.next()
			continue
		}
		p.expectOp(")")
		return out
	}
}

func (p *parser) primary() Expr {
	t := p.next()
	switch t.Kind {
	case KNum:
		p.extNumDot(t)
		return &C{V: t.Num()}
	case KStr:
		return &C{V: p.extStrJoin(t.Text)}
	case KDate:
		d := t.Text
		for len(d) < 14 {
			d += "0"
		}
		return &D{Digits: d}
	case KID:
		return &N{Key: t.Key, Name: t.Text}
	case KKw:
		switch t.Key {
		case "true", "false":
			return &C{V: t.Key == "true"}
		case "undefined":
			return &C{V: nil}
		case "null":
			return &Null{}
		case "await":
			return p.postfix()
		case "new":
			if p.isOp("(") {
				return &NewD{Args: p.args()}
			}
			tn := p.next()
			if tn.Kind != KID && tn.Kind != KKw {
				p.i--
				panic(p.fail("имя типа"))
			}
			var a []Expr
			if p.isOp("(") {
				a = p.args()
			}
			return &New{Type: lower(tn.Text), Args: a}
		}
	case KOp:
		switch t.Text {
		case "(":
			e := p.expr()
			p.expectOp(")")
			return e
		case "?":
			p.expectOp("(")
			c := p.expr()
			p.expectOp(",")
			a := p.expr()
			p.expectOp(",")
			b := p.expr()
			p.expectOp(")")
			return &Cond{If: c, Then: a, Else: b}
		}
	}
	p.i--
	panic(p.fail("выражение"))
}

// ParseProc – разбор текста процедуры (с заголовком; line – строка заголовка в модуле) без кеша; exec – разбирать ли
// оператор «Выполнить Строка» без скобок (EXEC_OPERATOR). Ошибка – *Error или *PyError.
func ParseProc(text string, line int, exec bool) (ast *ProcAST, err error) {
	err = withTokens(text, line, func(toks []Token) (err error) {
		defer catch(&err)
		q := newParser(toks, exec)
		q.src, q.line0 = text, line
		ast = q.proc()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ast, nil
}

func parseExpression(text string, exec bool) (e Expr, err error) {
	err = withTokens(text, 1, func(toks []Token) (err error) {
		defer catch(&err)
		p := newParser(toks, exec)
		e = p.expr()
		if p.peek().Kind != KEOF {
			panic(p.fail("конец выражения"))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return e, nil
}

func parseStatements(text string, exec bool) (b Block, err error) {
	err = withTokens(text+"\n;", 1, func(toks []Token) (err error) { // последний оператор бывает без «;»
		defer catch(&err)
		p := newParser(toks, exec)
		b = p.block()
		if p.peek().Kind != KEOF {
			panic(p.fail("конец кода"))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}
