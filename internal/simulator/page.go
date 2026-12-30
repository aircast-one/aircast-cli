package simulator

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
)

type tone string

var (
	tones   = []tone{"", "ok", "attention", "problem", "neutral", "idle"}
	fields  = []string{"", "text", "password", "number", "select", "file", "checkbox", "slider"}
	methods = []string{"POST", "PUT", "PATCH", "DELETE"}
	filled  = map[string]func(block) bool{
		"text":     func(b block) bool { return b.Text != "" },
		"alert":    func(b block) bool { return b.Text != "" },
		"row":      func(b block) bool { return b.Title != "" },
		"details":  func(b block) bool { return len(b.Details) > 0 },
		"chart":    func(b block) bool { return b.Chart != nil },
		"list":     func(b block) bool { return len(b.Items) > 0 || b.Text != "" },
		"form":     func(b block) bool { return b.Form != nil },
		"address":  func(b block) bool { return b.Path != "" || b.URL != "" || b.Port != 0 },
		"links":    func(b block) bool { return len(b.Links) > 0 },
		"picture":  func(b block) bool { return strings.HasPrefix(b.Path, "/") },
		"timeline": func(b block) bool { return b.Timeline != nil },
		"lanes":    func(b block) bool { return b.Lanes != nil },
		"folded":   func(b block) bool { return b.Title != "" && len(b.Blocks) > 0 },
	}
	needed = map[string]string{
		"text": "text", "alert": "text", "row": "title", "details": "details", "chart": "chart", "list": "items or text", "form": "form",
		"address": "path, url or port", "links": "links", "picture": "path, like /picture.jpg", "timeline": "timeline", "lanes": "lanes", "folded": "title and blocks",
	}
)

func pageProblems(raw []byte, watch bool) []string {
	var p page
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return []string{strings.TrimPrefix(err.Error(), "json: ")}
	}
	problems := toneProblems("status", p.Status.Tone)
	for i, s := range p.Sections {
		problems = append(problems, blockProblems(fmt.Sprintf("sections[%d]", i), s.Blocks, watch)...)
	}
	for i, s := range p.Shapes {
		problems = append(problems, shapeProblems(fmt.Sprintf("shapes[%d]", i), s)...)
	}
	return problems
}

func shapeProblems(at string, s shape) []string {
	problems := toneProblems(at, s.Tone)
	switch {
	case !slices.Contains([]string{"box", "line", "text"}, s.Type):
		problems = append(problems, fmt.Sprintf("%s: %q isn't a type of shape: use box, line or text", at, s.Type))
	case s.Type == "line" && len(s.Points) < 2:
		problems = append(problems, at+": line needs points, like [[0.1, 0.8], [0.3, 0.7]]")
	case s.Type == "box" && (s.W <= 0 || s.H <= 0):
		problems = append(problems, at+": box needs w and h")
	case s.Type == "text" && s.Label == "":
		problems = append(problems, at+": text needs label")
	}
	for _, n := range append(slices.Concat(s.Points...), s.X, s.Y, s.X+s.W, s.Y+s.H) {
		if n < 0 || n > 1.001 {
			return append(problems, at+": places on the picture go from 0 to 1")
		}
	}
	return problems
}

func blockProblems(at string, blocks []block, watch bool) []string {
	var problems []string
	for i, b := range blocks {
		where := fmt.Sprintf("%s.blocks[%d]", at, i)
		full, known := filled[b.Type]
		switch {
		case !known:
			problems = append(problems, fmt.Sprintf("%s: %q isn't a type of block", where, b.Type))
		case !full(b):
			problems = append(problems, fmt.Sprintf("%s: %s needs %s", where, b.Type, needed[b.Type]))
		}
		problems = append(problems, toneProblems(where, b.Tone)...)
		if b.Badge != nil {
			problems = append(problems, toneProblems(where+".badge", b.Badge.Tone)...)
		}
		if b.Form != nil {
			problems = append(problems, formProblems(where+".form", *b.Form, watch && len(b.Form.Fields) > 0)...)
		}
		if b.Toggle != nil {
			problems = append(problems, formProblems(where+".toggle.start", b.Toggle.Start, true)...)
			problems = append(problems, formProblems(where+".toggle.stop", b.Toggle.Stop, true)...)
		}
		for j, it := range b.Items {
			for k, action := range it.Actions {
				problems = append(problems, formProblems(fmt.Sprintf("%s.items[%d].actions[%d]", where, j, k), action, false)...)
			}
		}
		problems = append(problems, blockProblems(where, b.Blocks, watch)...)
	}
	return problems
}

func formProblems(at string, f form, unlabelled bool) []string {
	var problems []string
	require := func(ok bool, format string, args ...any) {
		if !ok {
			problems = append(problems, at+": "+fmt.Sprintf(format, args...))
		}
	}
	require(f.Label != "" || unlabelled, "write a label for the button")
	require(slices.Contains(methods, f.Method), "method %q isn't one of %s", f.Method, strings.Join(methods, ", "))
	require(strings.HasPrefix(f.Path, "/"), "path %q must start with /, like /settings", f.Path)
	for _, input := range f.Fields {
		require(input.Name != "", "a field has no name")
		require(slices.Contains(fields, input.Type), "%q isn't a type of field: use one of %s", input.Type, strings.Join(fields[1:], ", "))
		require(input.Type != "select" || len(input.Options) > 0, "the select %q has no options", input.Name)
		require(input.Type != "slider" || input.Max > input.Min, "the slider %q needs a max above its min", input.Name)
	}
	return problems
}

func toneProblems(at string, t tone) []string {
	if slices.Contains(tones, t) {
		return nil
	}
	return []string{fmt.Sprintf("%s: tone %q isn't one of ok, attention, problem, neutral, idle", at, t)}
}

type page struct {
	Status   status    `json:"status"`
	Sections []section `json:"sections"`
	Shapes   []shape   `json:"shapes,omitempty"`
}

type shape struct {
	Type   string      `json:"type"`
	X      float64     `json:"x"`
	Y      float64     `json:"y"`
	W      float64     `json:"w,omitempty"`
	H      float64     `json:"h,omitempty"`
	Points [][]float64 `json:"points,omitempty"`
	Label  string      `json:"label,omitempty"`
	Tone   tone        `json:"tone,omitempty"`
}

type status struct {
	Text string `json:"text"`
	Tone tone   `json:"tone"`
}

type section struct {
	Title  string  `json:"title"`
	Blocks []block `json:"blocks"`
}

type block struct {
	Type     string   `json:"type"`
	Key      string   `json:"key,omitempty"`
	Title    string   `json:"title,omitempty"`
	Text     string   `json:"text,omitempty"`
	Tone     tone     `json:"tone,omitempty"`
	Badge    *badge   `json:"badge,omitempty"`
	Signal   *int     `json:"signal,omitempty"`
	Details  []detail `json:"details,omitempty"`
	Chart    *chart   `json:"chart,omitempty"`
	Items    []item   `json:"items,omitempty"`
	Form     *form    `json:"form,omitempty"`
	Path     string   `json:"path,omitempty"`
	URL      string   `json:"url,omitempty"`
	Port     int      `json:"port,omitempty"`
	Open     bool     `json:"open,omitempty"`
	Toggle   *toggle  `json:"toggle,omitempty"`
	Timeline []part   `json:"timeline,omitempty"`
	Lanes    *lanes   `json:"lanes,omitempty"`
	Links    []link   `json:"links,omitempty"`
	Blocks   []block  `json:"blocks,omitempty"`
}

type toggle struct {
	Label string `json:"label"`
	On    bool   `json:"on"`
	Start form   `json:"start"`
	Stop  form   `json:"stop"`
}

type part struct {
	Title    string   `json:"title,omitempty"`
	Span     string   `json:"span,omitempty"`
	Recorded *period  `json:"recorded,omitempty"`
	Videos   []video  `json:"videos,omitempty"`
	Moments  []moment `json:"moments"`
}

type period struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type video struct {
	Camera    string `json:"camera"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	File      string `json:"file"`
	Subtitles bool   `json:"subtitles,omitempty"`
	Size      string `json:"size"`
}

type moment struct {
	At    string `json:"at"`
	Text  string `json:"text"`
	Tone  tone   `json:"tone,omitempty"`
	Note  string `json:"note,omitempty"`
	Badge string `json:"badge,omitempty"`
	Minor bool   `json:"minor,omitempty"`
}

type lanes struct {
	StartUnix   int64    `json:"startUnix"`
	TZOffset    int      `json:"tzOffset"`
	StepSeconds int      `json:"stepSeconds"`
	Lanes       []lane   `json:"lanes"`
	Spans       []span   `json:"spans,omitempty"`
	Markers     []marker `json:"markers,omitempty"`
}

type lane struct {
	Key    string    `json:"key"`
	Label  string    `json:"label"`
	Short  string    `json:"short"`
	Values []float64 `json:"values"`
	Notes  []string  `json:"notes,omitempty"`
	Unit   string    `json:"unit"`
	Max    float64   `json:"max"`
	Shown  bool      `json:"shown,omitempty"`
	Peak   string    `json:"peak,omitempty"`
}

type span struct {
	Label string  `json:"label"`
	From  float64 `json:"from"`
	To    float64 `json:"to"`
}

type marker struct {
	OffsetSeconds int    `json:"offsetSeconds"`
	Label         string `json:"label"`
	Tone          tone   `json:"tone,omitempty"`
}

type link struct {
	Label string `json:"label"`
	Path  string `json:"path,omitempty"`
	Copy  string `json:"copy,omitempty"`
}

type badge struct {
	Text string `json:"text"`
	Tone tone   `json:"tone,omitempty"`
}

type detail struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type chart struct {
	Values      []float64 `json:"values"`
	Max         float64   `json:"max"`
	StepSeconds int       `json:"stepSeconds"`
	Unit        string    `json:"unit,omitempty"`
}

type item struct {
	Title   string   `json:"title"`
	When    string   `json:"when,omitempty"`
	Lines   []string `json:"lines,omitempty"`
	Badges  []badge  `json:"badges,omitempty"`
	Actions []form   `json:"actions,omitempty"`
}

type form struct {
	Label   string            `json:"label"`
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Success string            `json:"success,omitempty"`
	Confirm string            `json:"confirm,omitempty"`
	Danger  bool              `json:"danger,omitempty"`
	Values  map[string]string `json:"values,omitempty"`
	Fields  []field           `json:"fields,omitempty"`
	Note    string            `json:"note,omitempty"`
}

type field struct {
	Name        string   `json:"name"`
	Label       string   `json:"label"`
	Type        string   `json:"type,omitempty"`
	Value       string   `json:"value,omitempty"`
	Placeholder string   `json:"placeholder,omitempty"`
	Hint        string   `json:"hint,omitempty"`
	Options     []option `json:"options,omitempty"`
	Accept      string   `json:"accept,omitempty"`
	Required    bool     `json:"required,omitempty"`
	Min         float64  `json:"min,omitempty"`
	Max         float64  `json:"max,omitempty"`
	Step        float64  `json:"step,omitempty"`
	Unit        string   `json:"unit,omitempty"`
}

type option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}
