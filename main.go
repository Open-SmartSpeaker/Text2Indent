// Text2Indent извлекает числа, записанные словами, из русского текста.
//
//	text2indent поставь таймер на двадцать пять минут   → [25]
//	echo "две тысячи двадцать шесть" | text2indent      → [2026]
package main

import (
	"Text2Indent/functions"
	"Text2Indent/numparse"
	"log"
	"strings"
)

type Variables map[string]any
type Variable struct {
	Type      string `json:"type"`
	ValueType string `json:"valueType"`
	Value     string `json:"value"`
}

type Run struct {
	Type     string     `json:"type"`
	Variable []Variable `json:"variable"`
}

type Intent struct {
	Name    string               `json:"name"`
	Desc    string               `json:"desc"`
	Slots   map[string]Variables `json:"slots"`
	Run     Run                  `json:"run"`
	Aliases []string             `json:"aliases"`
}
type TestIntent struct {
	Word   string `json:"word"`
	Intent struct {
		Type   string         `json:"type"`
		Values map[string]any `json:"values"`
	} `json:"intent"`
}

var TokensWord map[string]uint16
var TokensIntent map[string][]uint16
var intents map[string]Intent
var ParserNum *numparse.Parser
var err error

func main() {
	ParserNum, err = numparse.New()
	if err != nil {
		log.Fatal(err)
	}
	functions.JsonReader("./intends.json", &intents)
	IntentPrepare()
	log.Println("intents Loaded")

	testWords := make([]TestIntent, 0)
	functions.JsonReader("./test.json", &testWords)
	for _, word := range testWords {
		log.Println(SearchInIntent(word.Word))
	}
	log.Println(ParserNum.Extract("десять"))
	log.Println(TokensWord)
	log.Println(TokensIntent)
}
func IntentPrepare() {
	TokensWord = make(map[string]uint16)
	TokensIntent = make(map[string][]uint16)
	for intentName, intent := range intents {
		intentsTokens := make([]uint16, 0)
		seen := make(map[uint16]struct{})
		for _, aliases := range intent.Aliases {
			words := strings.SplitSeq(aliases, " ")
			for word := range words {
				if strings.HasPrefix(word, "{") && strings.HasSuffix(word, "}") {
					continue
				}
				word = strings.ToLower(word)
				t, ok := TokensWord[word]
				if !ok {
					t := uint16(len(TokensWord))
					TokensWord[word] = t
				}
				_, ok = seen[t]
				if !ok {
					intentsTokens = append(intentsTokens, t)
					seen[t] = struct{}{}
				}
			}
		}
		TokensIntent[intentName] = intentsTokens
	}

}
func PhraseToTokens(phrase string) ([]uint16, error) {
	tokens := make([]uint16, 0)
	words := strings.SplitSeq(phrase, " ")
	for word := range words {
		word = strings.ToLower(word)
		t, ok := TokensWord[word]
		if !ok {
			continue
		}
		tokens = append(tokens, t)
	}
	return tokens, nil
}
func SearchInIntent(phrase string) (intent []*Intent, err error) {
	Replaced := ParserNum.Replace(phrase)
	log.Println("=====")
	log.Println(Replaced)
	Tokens, _ := PhraseToTokens(Replaced)
	MaybeIntent := make([]string, 0)
	for name, TokenIntent := range TokensIntent {
		found := ContainsAll(TokenIntent, Tokens)
		log.Println(found, TokenIntent, Tokens)
		if found {
			MaybeIntent = append(MaybeIntent, name)
		}
	}
	log.Println("MaybeIntent", MaybeIntent)
	return nil, nil
}
func ContainsAll[T comparable](s, sub []T) bool {
	set := make(map[T]struct{}, len(s))
	for _, t := range s {
		set[t] = struct{}{}
	}
	if len(sub) == 0 {
		return false
	}
	for _, v := range sub {
		if _, ok := set[v]; !ok {
			return false
		}
	}
	return true
}

func (v Variables) Type() (string, bool) {
	t, ok := v["type"].(string)
	return t, ok
}
