package main

// Банк вопросов ЕНТ: 597 вопросов на казахском, русском и английском,
// четыре уровня сложности (A–D) и три раздела истории.
// Исходник — список «Қазақстан тарихы: 600 сұрақ», переводы и неверные варианты — в questions/bank.json.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
)

//go:embed questions/bank.json
var bankJSON []byte

type Tr struct {
	KK string `json:"kk"`
	RU string `json:"ru"`
	EN string `json:"en"`
}

func (t Tr) In(lang string) string {
	switch lang {
	case "kk":
		if t.KK != "" {
			return t.KK
		}
	case "en":
		if t.EN != "" {
			return t.EN
		}
	}
	if t.RU != "" {
		return t.RU
	}
	if t.KK != "" {
		return t.KK
	}
	return t.EN
}

type BankQ struct {
	ID      string `json:"id"`
	Lang    string `json:"lang,omitempty"`
	Section string `json:"section"` // ancient, medieval, modern
	Level   int    `json:"level"`   // 1..4 = A..D
	Kind    string `json:"kind"`
	Q       Tr     `json:"q"`
	A       Tr     `json:"a"`
	Wrong   []Tr   `json:"wrong"`
}

var bank []BankQ
var bankMu sync.RWMutex

var (
	langs       = map[string]bool{"kk": true, "ru": true, "en": true}
	sections    = map[string]bool{"ancient": true, "medieval": true, "modern": true}
	levelLetter = []string{"", "A", "B", "C", "D"}
)

func loadBank() {
	if err := json.Unmarshal(bankJSON, &bank); err != nil {
		panic(fmt.Sprintf("questions/bank.json: %v", err))
	}
	for _, b := range bank {
		if b.Level < 1 || b.Level > 4 || !sections[b.Section] || len(b.Wrong) != 3 {
			panic("questions/bank.json: плохой вопрос " + b.ID)
		}
	}
	indexBank()
}

func bankSnapshot() []BankQ {
	bankMu.RLock()
	defer bankMu.RUnlock()
	return append([]BankQ(nil), bank...)
}

// entLimit — секунды на вопрос: длинные ответы и высокий уровень требуют больше времени на чтение.
func entLimit(b BankQ, lang string) int {
	limit := []int{0, 20, 20, 25, 30}[b.Level]
	longest := len([]rune(b.A.In(lang)))
	for _, w := range b.Wrong {
		longest = max(longest, len([]rune(w.In(lang))))
	}
	if longest > 60 {
		limit += 10
	}
	return limit
}

func entQuestion(b BankQ, lang string) Question {
	opts := []Option{{ID: optID(), Text: b.A.In(lang)}}
	ans := opts[0].ID
	for _, w := range b.Wrong {
		opts = append(opts, Option{ID: optID(), Text: w.In(lang)})
	}
	shuffle(opts)
	return Question{Type: "ent", Prompt: b.Q.In(lang), Options: opts, Answer: ans, Source: b.ID,
		Level: b.Level, Section: b.Section, Limit: entLimit(b, lang), Explain: b.A.In(lang)}
}

// entFilter — вопросы банка, подходящие под раздел и уровень (0 = любые).
// Вопросы админа есть только на одном языке: они попадают лишь в тесты на этом языке
// (lang == "" — только вопросы с переводом на все три языка, для общих турниров).
func entFilter(section string, level int, lang string) []BankQ {
	var out []BankQ
	for _, b := range bankSnapshot() {
		if b.Lang != "" && b.Lang != lang {
			continue
		}
		if (section == "" || b.Section == section) && (level == 0 || b.Level == level) {
			out = append(out, b)
		}
	}
	return out
}

// rankedLevels — сложность рангового матча растёт от вопроса к вопросу.
var rankedLevels = []int{1, 1, 2, 2, 2, 3, 3, 3, 4, 4}

// buildEntQuiz собирает n вопросов без повторов.
// Для рангового — лестница сложности, для тренировки — выбранный уровень или смесь.
func buildEntQuiz(n int, lang, section string, level int, ranked bool) []Question {
	used := map[string]bool{}
	pick := func(lv int) (BankQ, bool) {
		pool := entFilter(section, lv, lang)
		shuffle(pool)
		for _, b := range pool {
			if !used[b.ID] {
				used[b.ID] = true
				return b, true
			}
		}
		return BankQ{}, false
	}
	var qs []Question
	for i := 0; len(qs) < n && i < n*3; i++ {
		lv := level
		if ranked {
			lv = rankedLevels[min(len(qs), len(rankedLevels)-1)]
		}
		if b, ok := pick(lv); ok {
			qs = append(qs, entQuestion(b, lang))
		} else if b, ok := pick(0); ok {
			qs = append(qs, entQuestion(b, lang))
		}
	}
	return qs
}

// mixQuiz — ЕНТ-вопросы вперемешку с вопросами по карте и датам из данных стартера.
// Вопросы из данных стартера есть только на русском, поэтому на других языках — только банк.
func mixQuiz(n int, lang, section string, level int, ranked bool) []Question {
	if lang != "ru" || section != "" {
		return buildEntQuiz(n, lang, section, level, ranked)
	}
	extra := n * 3 / 10 // 3 из 10: карта, хронология, правители
	qs := buildEntQuiz(n-extra, lang, section, level, ranked)
	gen := buildQuiz(extra)
	for i, g := range gen {
		pos := min(len(qs), 2+i*3) // разбрасываем по матчу
		qs = append(qs[:pos], append([]Question{g}, qs[pos:]...)...)
	}
	return qs
}

// GET /api/bank — сколько вопросов по разделам и уровням (для экрана выбора теста).
func bankStats(w http.ResponseWriter, r *http.Request) {
	type cell struct {
		Section string `json:"section"`
		Level   string `json:"level"`
		Count   int    `json:"count"`
	}
	items := bankSnapshot()
	counts := map[[2]any]int{}
	for _, b := range items {
		counts[[2]any{b.Section, b.Level}]++
	}
	var out []cell
	for _, s := range []string{"ancient", "medieval", "modern"} {
		for lv := 1; lv <= 4; lv++ {
			out = append(out, cell{s, levelLetter[lv], counts[[2]any{s, lv}]})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"total": len(items), "cells": out, "langs": []string{"kk", "ru", "en"}})
}
