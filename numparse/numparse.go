// Package numparse извлекает числа, записанные словами, из русского текста:
// «двести сорок шесть рублей» → [246], «без пятнадцати восемь» → [15 8].
package numparse

import (
	"embed"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	morph "github.com/jus1d/gomorphy"
)

//go:embed data/*.json
var dataFS embed.FS

// formOverrides задаёт формы вручную там, где gomorphy берёт не тот разбор:
// у «сорок» первым идёт птица (сороки, сороке…), у «сто» нет формы «ста».
var formOverrides = map[string][]string{
	"сто":   {"сто", "ста"},
	"сорок": {"сорок", "сорока"},
}

type kind int

const (
	numeral    kind = iota // числительное: «двадцать», «пятисот»
	multiplier             // разряд: «тысяча», «сотни», «десятка»
	noun                   // число-существительное: «пятерка», «единицу»
)

type entry struct {
	value  int
	plural bool // для множителей: форма похожа на мн. число («сотни», «тысяч»)
}

// Parser превращает текст в список чисел. Безопасен для конкурентного
// использования: после New все таблицы только читаются.
type Parser struct {
	forms [3]map[string]entry // словоформа → значение, по видам слов
}

// New загружает словари и строит таблицы всех словоформ.
func New() (*Parser, error) {
	a, err := morph.Default()
	if err != nil {
		return nil, fmt.Errorf("gomorphy: %w", err)
	}
	p := &Parser{}
	files := [3]string{numeral: "numbers.json", multiplier: "multipliers.json", noun: "nouns.json"}
	for k, name := range files {
		lemmas, err := readDict(name)
		if err != nil {
			return nil, err
		}
		p.forms[k] = make(map[string]entry)
		for lemma, value := range lemmas {
			forms, ok := formOverrides[lemma]
			if !ok {
				forms = append(a.WordForms(lemma), lemma)
			}
			for _, f := range forms {
				f = normalize(f)
				p.forms[k][f] = entry{value: value, plural: kind(k) == multiplier && isPluralForm(a, f)}
			}
		}
	}
	return p, nil
}

func readDict(name string) (map[string]int, error) {
	raw, err := dataFS.ReadFile("data/" + name)
	if err != nil {
		return nil, err
	}
	var m map[string]int
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return m, nil
}

// isPluralForm: у «сотни/тысячи/десятки» род. ед. совпадает с им. мн.,
// и gomorphy выбирает единственное, поэтому окончание проверяем отдельно.
func isPluralForm(a *morph.Analyzer, f string) bool {
	return strings.Contains(a.Tag(f), "plur") || strings.HasSuffix(f, "и") || strings.HasSuffix(f, "ы")
}

func normalize(s string) string {
	return strings.ReplaceAll(strings.ToLower(s), "ё", "е")
}

// minDictatedRun — со скольких чисел подряд считать их продиктованным номером:
// «восемь девятьсот шестнадцать сто двадцать три сорок пять шестьдесят семь»
// → "89161234567". Короче — отдельные числа: «три четыре пять» → 3, 4, 5.
const minDictatedRun = 4

// maxWordLen — буфер под слово в байтах. Самая длинная форма в словарях
// («восьмьюдесятью») — 28 байт, всё длиннее точно не число.
const maxWordLen = 64

// Numbers — результат ExtractTo. Цифры всех чисел лежат в одном буфере,
// поэтому при переиспользовании между вызовами аллокаций нет.
type Numbers struct {
	digits []byte
	ends   []int // конец каждого числа в digits
	starts []int // начало числа в исходном тексте, байты
	stops  []int // конец числа в исходном тексте, байты
}

// Len возвращает количество найденных чисел.
func (n *Numbers) Len() int { return len(n.ends) }

// Bytes возвращает цифры i-го числа. Срез живёт до следующего ExtractTo.
func (n *Numbers) Bytes(i int) []byte {
	start := 0
	if i > 0 {
		start = n.ends[i-1]
	}
	return n.digits[start:n.ends[i]]
}

// String возвращает i-е число строкой (аллоцирует).
func (n *Numbers) String(i int) string { return string(n.Bytes(i)) }

// Extract возвращает все числа из текста в порядке появления, цифрами.
// Строки, а не int, чтобы номера не теряли ведущие нули.
// Для горячего пути без аллокаций — ExtractTo.
func (p *Parser) Extract(text string) []string {
	var n Numbers
	p.ExtractTo(&n, text)
	if n.Len() == 0 {
		return nil
	}
	out := make([]string, n.Len())
	for i := range out {
		out[i] = n.String(i)
	}
	return out
}

// Replace заменяет найденные числа словами на цифры, сохраняя остальной текст.
// Диктованные подряд числа («ноль ноль семь один») заменяются одним числом,
// поэтому позиции берутся сразу из ExtractTo, а не ищутся заново по словам.
func (p *Parser) Replace(text string) string {
	var n Numbers
	p.ExtractTo(&n, text)
	if n.Len() == 0 {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	pos := 0
	for i := range n.ends {
		out.WriteString(text[pos:n.starts[i]])
		out.Write(n.Bytes(i))
		pos = n.stops[i]
	}
	out.WriteString(text[pos:])
	return out.String()
}

// ExtractTo — то же, что Extract, но пишет в dst, затирая прежнее содержимое.
func (p *Parser) ExtractTo(dst *Numbers, text string) {
	dst.digits, dst.ends = dst.digits[:0], dst.ends[:0]
	dst.starts, dst.stops = dst.starts[:0], dst.stops[:0]
	s := scanner{p: p, dst: dst}

	var buf [maxWordLen]byte
	word := buf[:0]
	start := -1 // начало слова в text, -1 — вне слова
	digits := true
	for i, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start < 0 {
				start, word, digits = i, buf[:0], true
			}
			digits = digits && r >= '0' && r <= '9'
			if r = unicode.ToLower(r); r == 'ё' {
				r = 'е'
			}
			if len(word)+utf8.UTFMax <= cap(word) {
				word = utf8.AppendRune(word, r)
			} else {
				word = buf[:cap(buf)] // переполнение: такое слово ни с чем не совпадёт
			}
			continue
		}
		if start >= 0 {
			s.word(word, text[start:i], start, i, digits)
			start = -1
		}
	}
	if start >= 0 {
		s.word(word, text[start:], start, len(text), digits)
	}
	s.endRun()
}

// scanner — состояние одного прохода ExtractTo.
type scanner struct {
	p        *Parser
	dst      *Numbers
	b        builder
	runStart int // с какого числа в dst начался текущий ряд чисел подряд
}

// word обрабатывает очередное слово: w — в нижнем регистре, raw — как в тексте,
// start/stop — границы слова в тексте в байтах.
func (s *scanner) word(w []byte, raw string, start, stop int, digits bool) {
	if digits {
		s.flush()
		s.push(raw, start, stop)
		return
	}
	b := &s.b
	if e, ok := s.p.forms[multiplier][string(w)]; ok {
		if b.applyMultiplier(e.value) {
			b.extend(stop)
			return
		}
		if b.started && b.group > 0 {
			next := b.detach()
			s.flush()
			s.b = next
			b.applyMultiplier(e.value)
			b.extend(stop)
			return
		}
		// «тысяча двести» — число, «сотни раз говорил» — нет.
		if e.plural {
			s.endRun()
		} else {
			s.flush()
			b.touch(start, stop)
			b.startMultiplier(e.value)
		}
		return
	}
	if e, ok := s.p.forms[numeral][string(w)]; ok {
		if b.impliesThousands(e.value) {
			b.applyMultiplier(1000)
		}
		if !b.canAdd(e.value) {
			s.flush()
		}
		b.touch(start, stop)
		b.add(e.value)
		return
	}
	s.endRun()
	if e, ok := s.p.forms[noun][string(w)]; ok {
		s.dst.digits = strconv.AppendInt(s.dst.digits, int64(e.value), 10)
		s.dst.ends = append(s.dst.ends, len(s.dst.digits))
		s.dst.starts = append(s.dst.starts, start)
		s.dst.stops = append(s.dst.stops, stop)
		s.runStart = len(s.dst.ends)
	}
}

func (s *scanner) push(digits string, start, stop int) {
	s.dst.digits = append(s.dst.digits, digits...)
	s.dst.ends = append(s.dst.ends, len(s.dst.digits))
	s.dst.starts = append(s.dst.starts, start)
	s.dst.stops = append(s.dst.stops, stop)
}

// flush дописывает собранное число в текущий ряд.
func (s *scanner) flush() {
	if v, ok := s.b.result(); ok {
		s.dst.digits = strconv.AppendInt(s.dst.digits, int64(v), 10)
		s.dst.ends = append(s.dst.ends, len(s.dst.digits))
		s.dst.starts = append(s.dst.starts, s.b.spanStart)
		s.dst.stops = append(s.dst.stops, s.b.spanEnd)
	}
	s.b = builder{}
}

// endRun закрывает ряд чисел подряд. Цифры ряда уже лежат в буфере
// вплотную, так что склеить номер — значит просто убрать границы между ними.
func (s *scanner) endRun() {
	s.flush()
	ends := s.dst.ends
	if len(ends)-s.runStart >= minDictatedRun {
		ends[s.runStart] = ends[len(ends)-1]
		s.dst.ends = ends[:s.runStart+1]
		stops := s.dst.stops
		stops[s.runStart] = stops[len(stops)-1]
		s.dst.stops = stops[:s.runStart+1]
		s.dst.starts = s.dst.starts[:s.runStart+1]
	}
	s.runStart = len(s.dst.ends)
}

// builder накапливает одно составное число:
// «сто двадцать тысяч пятьсот» = (100+20)·1000 + 500.
type builder struct {
	total   int  // уже закрытые разряды
	group   int  // текущая группа до множителя
	last    int  // последнее слагаемое группы, 0 — группа пуста
	lastMul int  // последний применённый множитель, 0 — не было
	started bool // группа содержит хотя бы одно слово (в т.ч. «ноль»)

	spanStart, spanEnd int // границы числа в исходном тексте
	groupStart         int // начало текущей группы — граница при detach
	prevSpanEnd        int // конец предыдущего числа перед новой группой
	hasSpan            bool
}

// touch включает слово в число: первое слово задаёт начало, остальные — конец.
func (b *builder) touch(start, stop int) {
	if !b.hasSpan {
		b.hasSpan, b.spanStart = true, start
	}
	if b.group == 0 {
		b.groupStart, b.prevSpanEnd = start, b.spanEnd
	}
	b.spanEnd = stop
}

func (b *builder) extend(stop int) { b.spanEnd = stop }

func (b *builder) result() (int, bool) {
	return b.total + b.group, b.started || b.lastMul > 0
}

// canAdd: «двадцать» + «пять» можно, «двадцать» + «двадцать» и «пятнадцать» + «пять» — нельзя.
func (b *builder) canAdd(n int) bool {
	if n == 0 {
		return !b.started && b.lastMul == 0
	}
	switch {
	case !b.started:
		return b.lastMul == 0 || n < b.lastMul
	case b.last >= 100 && b.last%100 == 0:
		return n < 100
	case b.last >= 20 && b.last%10 == 0:
		return n < 10
	default: // 0, единицы, 10–19 — дальше ничего не прибавить
		return false
	}
}

// impliesThousands: в разговорной речи «тысяч» опускают — «две пятьсот» = 2500,
// «сто пятьдесят три пятьсот» = 153500. Сотни после сотен («двести пятьсот») — нет.
func (b *builder) impliesThousands(n int) bool {
	return b.started && b.lastMul == 0 && b.group > 0 && b.last < 100 &&
		n >= 100 && n%100 == 0
}

func (b *builder) add(n int) {
	b.group += n
	b.last = n
	b.started = true
}

// applyMultiplier применяет разряд к текущей группе («двести» + «тысяч»).
// false — применять не к чему или разряд не меньше предыдущего.
func (b *builder) applyMultiplier(m int) bool {
	if !b.started || b.group == 0 || (b.lastMul > 0 && m >= b.lastMul) {
		return false
	}
	b.total += b.group * m
	b.group, b.last, b.lastMul, b.started = 0, 0, m, false
	return true
}

// detach уносит текущую группу в новое число: в «пять тысяч три тысячи»
// «три» относится уже ко второй тысяче.
func (b *builder) detach() builder {
	next := builder{
		group: b.group, last: b.last, started: true,
		hasSpan: true, spanStart: b.groupStart, spanEnd: b.groupStart,
		groupStart: b.groupStart,
	}
	b.group, b.last, b.started = 0, 0, false
	b.spanEnd = b.prevSpanEnd // отделяемая группа уходит вместе со словом
	return next
}

// startMultiplier начинает число с голого разряда: «тысяча двести».
func (b *builder) startMultiplier(m int) {
	b.total, b.lastMul = m, m
}
