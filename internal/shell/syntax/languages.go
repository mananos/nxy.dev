package syntax

import "strings"

// Lang is how a language is cut.
type Lang struct {
	names      string // its name, aliases and extensions, apart by spaces
	words      map[string]bool
	fold       bool     // its key words are written in any case
	comments   []string // that go to the end of the line
	spaced     bool     // those start a line or follow a space
	blocks     [][2]string
	quotes     []quote
	key        string // what follows the name of a field
	quotedKeys bool   // a text followed by ":" is the name of a field
	dashes     bool   // a word may have "-"
	noCalls    bool   // a word before "(" is not a name
	tags       bool   // of html
	css        bool
	diff       bool
}

type quote struct {
	open, close string
	multiline   bool
	escape      bool // "\" takes the meaning off what follows
	char        bool // only around one character
	value       bool // only after "="
}

var (
	double   = quote{open: `"`, close: `"`, escape: true}
	single   = quote{open: "'", close: "'", escape: true}
	backtick = quote{open: "`", close: "`", multiline: true, escape: true}
	triple   = quote{open: `"""`, close: `"""`, multiline: true, escape: true}
	slashes  = []string{"//"}
	hash     = []string{"#"}
	starred  = [][2]string{{"/*", "*/"}}
)

func set(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

// long is a quote that goes on over several lines.
func long(q quote) quote {
	q.multiline = true
	return q
}

const jsWords = "as async await break case catch class const continue debugger default delete do else export extends false finally for from function if import in instanceof let new null of return static super switch this throw true try typeof undefined var void while with yield"

var languages = []*Lang{
	{names: "go golang", comments: slashes, blocks: starred,
		quotes: []quote{double, single, {open: "`", close: "`", multiline: true}},
		words:  set("break case chan const continue default defer else fallthrough false for func go goto if import interface iota map nil package range return select struct switch true type var")},
	{names: "js javascript jsx mjs cjs node", comments: slashes, blocks: starred,
		quotes: []quote{double, single, backtick}, words: set(jsWords)},
	{names: "ts typescript tsx mts cts", comments: slashes, blocks: starred,
		quotes: []quote{double, single, backtick},
		words:  set(jsWords + " abstract any declare enum implements interface is keyof namespace never private protected public readonly satisfies type unknown")},
	{names: "python py pyi python3", comments: hash,
		quotes: []quote{triple, {open: "'''", close: "'''", multiline: true, escape: true}, double, single},
		words:  set("False None True and as assert async await break case class continue def del elif else except finally for from global if import in is lambda match nonlocal not or pass raise return self try while with yield")},
	{names: "rust rs", comments: slashes, blocks: starred,
		quotes: []quote{long(double), {open: "'", close: "'", escape: true, char: true}},
		words:  set("Self as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self static struct super trait true type unsafe use where while")},
	{names: "java kotlin kt", comments: slashes, blocks: starred, quotes: []quote{triple, double, single},
		words: set("abstract boolean break byte case catch char class const continue default do double else enum extends false final finally float for fun if implements import instanceof int interface long new null package private protected public record return short static super switch synchronized this throw throws true try val var void volatile when while yield")},
	{names: "c h cpp c++ cc cxx hpp", comments: slashes, blocks: starred, quotes: []quote{double, single},
		words: set("NULL auto bool break case catch char class const constexpr continue default delete do double else enum extern false float for goto if inline int long namespace new nullptr private protected public return short signed sizeof static struct switch template this throw true try typedef typename union unsigned using virtual void volatile while")},
	{names: "c# cs csharp", comments: slashes, blocks: starred,
		quotes: []quote{triple, {open: `@"`, close: `"`, multiline: true}, double, single},
		words:  set("abstract as async await base bool break case catch char class const continue decimal default delegate do double else enum event false finally float for foreach get if in int interface internal is long namespace new null object out override private protected public readonly record ref return sealed set static string struct switch this throw true try typeof using var virtual void while yield")},
	{names: "php", comments: []string{"//", "#"}, blocks: starred, quotes: []quote{long(double), long(single)},
		words: set("abstract array as break case catch class const continue declare default do echo else elseif enum extends false final finally fn for foreach function global if implements include instanceof interface match namespace new null private protected public readonly require return static switch this throw trait true try use var while yield")},
	{names: "ruby rb", comments: hash, quotes: []quote{long(double), long(single)},
		words: set("BEGIN END alias and begin break case class def defined do else elsif end ensure false for if in module next nil not or redo require rescue retry return self super then true undef unless until when while yield")},
	{names: "sh bash shell zsh shellscript console", comments: hash, spaced: true, noCalls: true,
		quotes: []quote{long(double), {open: "'", close: "'", multiline: true}},
		words:  set("break case continue do done elif else esac exit export fi for function if in local return set shift then until while")},
	{names: "sql mysql postgres postgresql sqlite", comments: []string{"--"}, blocks: starred, fold: true,
		quotes: []quote{long(single), double},
		words:  set("add all alter and as asc begin between by case check column commit constraint create cross default delete desc distinct drop else end exists foreign from full group having in index inner insert into is join key left like limit not null offset on or order outer primary references right rollback select set table then union unique update values view when where with")},
	{names: "json jsonc json5", comments: slashes, blocks: starred, quotes: []quote{double},
		quotedKeys: true, words: set("false null true")},
	{names: "yaml yml", comments: hash, spaced: true, key: ":", dashes: true, noCalls: true,
		quotes: []quote{double, {open: "'", close: "'"}}, words: set("false no null true yes")},
	{names: "toml", comments: hash, key: "=", dashes: true, noCalls: true,
		quotes: []quote{triple, {open: "'''", close: "'''", multiline: true}, double, {open: "'", close: "'"}},
		words:  set("false true")},
	{names: "html htm xml svg vue", blocks: [][2]string{{"<!--", "-->"}}, key: "=", dashes: true, noCalls: true, tags: true,
		quotes: []quote{{open: `"`, close: `"`, multiline: true, value: true}, {open: "'", close: "'", value: true}}},
	{names: "css scss less", blocks: starred, key: ":", dashes: true, css: true,
		quotes: []quote{double, single}, words: set("charset font-face import important keyframes media supports")},
	{names: "diff patch", diff: true},
}

var byName = func() map[string]*Lang {
	out := map[string]*Lang{}
	for _, l := range languages {
		for _, name := range strings.Fields(l.names) {
			out[name] = l
		}
	}
	return out
}()

// Find is the language of a name, an alias or an extension, or nil if it is not
// known.
func Find(name string) *Lang { return byName[strings.ToLower(name)] }

// ForFile is the language of a file by its extension, or nil.
func ForFile(path string) *Lang {
	path = path[strings.LastIndexAny(path, `/\`)+1:]
	i := strings.LastIndexByte(path, '.')
	if i < 0 {
		return nil
	}
	return Find(path[i+1:])
}
