// Package words holds the texts the person sees, one file per language. The
// code only names keys.
package words

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"
)

//go:embed locales/*.json
var locales embed.FS

// Words are the texts of one language.
type Words struct {
	lang  string
	texts map[string]string
}

// New reads the texts of the language that lang matches, and no others.
func New(lang string) *Words {
	lang = Match(lang)
	w := &Words{lang: lang}
	file, err := locales.ReadFile("locales/" + lang + ".json")
	if err == nil {
		err = json.Unmarshal(file, &w.texts)
	}
	if err != nil {
		panic("words: bad catalog " + lang + ": " + err.Error())
	}
	return w
}

// Every is the text of a key in each language. The catalogs are read only now.
func Every(key string) []string {
	files, err := locales.ReadDir("locales")
	if err != nil {
		panic("words: no catalogs: " + err.Error())
	}
	texts := make([]string, 0, len(files))
	for _, f := range files {
		texts = append(texts, New(strings.TrimSuffix(f.Name(), ".json")).Say(key))
	}
	return texts
}

// Lang is the language of the texts: es or en.
func (w *Words) Lang() string { return w.lang }

// Say is the text of a key with its {data} filled from the pairs of name and
// value. A key in two forms, key.one and key.many, takes the first when the
// datum n is 1. An error as a value is said too. A key nobody has is returned
// as it is, and so is a datum nobody gave.
func (w *Words) Say(key string, data ...any) string {
	var n any
	var filled []string
	for i := 0; i+1 < len(data); i += 2 {
		name, value := fmt.Sprint(data[i]), data[i+1]
		if name == "n" {
			n = value
		}
		said := ""
		if err, ok := value.(error); ok {
			said = w.Error(err)
		} else {
			said = fmt.Sprint(value)
		}
		filled = append(filled, "{"+name+"}", said)
	}
	text, ok := w.texts[key]
	if !ok {
		form := ".many"
		if fmt.Sprint(n) == "1" {
			form = ".one"
		}
		if text, ok = w.texts[key+form]; !ok {
			return key
		}
	}
	// in one pass: what a datum says is not filled again
	return strings.NewReplacer(filled...).Replace(text)
}
