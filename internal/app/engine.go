package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/imranbru99/vellum-alternative-source-code/internal/agent"
	"github.com/imranbru99/vellum-alternative-source-code/internal/platform"
)

var varRe = regexp.MustCompile(`\{\{\s*([A-Za-z_][A-Za-z0-9_]*)\s*\}\}`)

// Variables lists the inputs used in the given templates, in order.
func Variables(ts ...string) []string {
	out, seen := []string{}, map[string]bool{}
	for _, t := range ts {
		for _, m := range varRe.FindAllStringSubmatch(t, -1) {
			if !seen[m[1]] {
				seen[m[1]] = true
				out = append(out, m[1])
			}
		}
	}
	return out
}

// Fill replaces each variable once. Values are never expanded again.
func Fill(t string, in map[string]string) string {
	return varRe.ReplaceAllStringFunc(t, func(m string) string { return in[varRe.FindStringSubmatch(m)[1]] })
}

// Check compares an output with an expectation.
func Check(kind, out, want string) (bool, string) {
	low := func(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
	switch kind {
	case "contains":
		return strings.Contains(low(out), low(want)), "should contain “" + want + "”"
	case "not_contains":
		return !strings.Contains(low(out), low(want)), "should not contain “" + want + "”"
	case "equals":
		return strings.TrimSpace(out) == strings.TrimSpace(want), "should equal “" + want + "”"
	case "matches":
		re, err := regexp.Compile(want)
		return err == nil && re.MatchString(out), "should match " + want
	case "valid_json":
		return json.Valid([]byte(strings.TrimSpace(out))), "should be valid JSON"
	case "max_length":
		n, err := strconv.Atoi(strings.TrimSpace(want))
		return err == nil && utf8.RuneCountInString(out) <= n, "should have at most " + want + " characters"
	}
	return false, "unknown check"
}

type answer struct {
	text         string
	tokens, ms   int64
	microdollars int64
}

// complete runs one version against its model.
func (s *service) complete(c context.Context, ws int64, v Row, in map[string]string) (answer, error) {
	missing := []string{}
	for _, k := range Variables(v.S("system"), v.S("template")) {
		if _, ok := in[k]; !ok {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		return answer{}, platform.UserError("Missing inputs: " + strings.Join(missing, ", ") + ".")
	}
	m, err := s.a.Record("models", ws, v.I("model_id"))
	if err != nil {
		return answer{}, platform.UserError("The model of this version no longer exists.")
	}
	if m.S("status") != "active" {
		return answer{}, platform.UserError("The model " + m.S("name") + " is paused.")
	}
	at := time.Now()
	if m.S("kind") == "mock" {
		return answer{text: Fill(m.S("mock_text"), in), ms: time.Since(at).Milliseconds()}, nil
	}
	am := agent.Model{Base: m.S("base"), Name: m.S("model"), Key: s.a.Open(m.S("api_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, MaxTokens: v.I("max_tokens")}
	if t, err := strconv.ParseFloat(v.S("temperature"), 64); err == nil {
		am.Temperature = &t
	}
	msgs := []agent.Message{}
	if v.S("system") != "" {
		msgs = append(msgs, agent.Message{Role: "system", Content: Fill(v.S("system"), in)})
	}
	msgs = append(msgs, agent.Message{Role: "user", Content: Fill(v.S("template"), in)})
	r, tok, err := am.Chat(c, msgs, nil)
	return answer{r.Content, tok, time.Since(at).Milliseconds(), tok * m.I("price") / 100}, err
}

// call checks the allowance, runs a version and records the result.
func (s *service) call(c context.Context, ws int64, v Row, in map[string]string, env, source string, ref int64) (int64, answer, error) {
	if err := s.a.CheckQuota(ws, "calls"); err != nil {
		return 0, answer{}, err
	}
	a, err := s.complete(c, ws, v, in)
	var ue platform.UserError
	if errors.As(err, &ue) {
		return 0, a, err
	}
	s.a.Meter(ws, "calls", 1)
	b, _ := json.Marshal(in)
	r := Row{"workspace_id": ws, "prompt_id": v.I("prompt_id"), "version_id": v.I("id"), "env": env, "source": source, "ref_id": ref, "inputs": string(b), "output": a.text, "status": "done", "error": "", "tokens": a.tokens, "millis": a.ms, "microdollars": a.microdollars, "created_at": platform.Now()}
	if err != nil {
		r["status"], r["error"] = "failed", platform.Trunc(500, err.Error())
	}
	id, e := s.a.DB.Insert("calls", r)
	if e != nil {
		return 0, a, e
	}
	return id, a, err
}

type trace struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Output string `json:"output"`
	Millis int64  `json:"millis"`
}

// flow runs workflow steps in order. Each output becomes a variable named after its step.
func (s *service) flow(c context.Context, wf Row, in map[string]string, source string) (string, []trace, error) {
	ws := wf.I("workspace_id")
	steps, err := s.a.DB.All("SELECT * FROM workflow_steps WHERE workflow_id=? ORDER BY id", wf.I("id"))
	if err != nil {
		return "", nil, err
	}
	if len(steps) == 0 {
		return "", nil, platform.UserError("Add a step first.")
	}
	vars, tr, last := map[string]string{}, []trace{}, ""
	for k, v := range in {
		vars[k] = v
	}
	for _, st := range steps {
		body := st.S("body")
		if st.S("kind") != "prompt" {
			for _, k := range Variables(body) {
				if _, ok := vars[k]; !ok {
					return "", tr, platform.UserError("Step " + st.S("name") + " needs the input " + k + ".")
				}
			}
		}
		t := trace{Name: st.S("name"), Kind: st.S("kind")}
		switch st.S("kind") {
		case "text":
			t.Output = Fill(body, vars)
		case "stop_if":
			left, word, _ := strings.Cut(body, " contains ")
			if ok, _ := Check("contains", Fill(left, vars), Fill(word, vars)); ok {
				t.Output = "Stopped here"
				return last, append(tr, t), nil
			}
			t.Output = "Continued"
			tr = append(tr, t)
			continue
		case "prompt":
			v, err := s.pick(ws, st.I("prompt_id"), "production")
			if err != nil {
				return "", tr, err
			}
			_, a, err := s.call(c, ws, v, vars, "production", source, wf.I("id"))
			if err != nil {
				return "", tr, err
			}
			t.Output, t.Millis = a.text, a.ms
		}
		last, vars[st.S("name")] = t.Output, t.Output
		tr = append(tr, t)
	}
	return last, tr, nil
}

// pick returns the version released to an environment.
func (s *service) pick(ws, prompt int64, env string) (Row, error) {
	v, err := s.a.DB.One("SELECT v.* FROM releases r JOIN prompt_versions v ON v.id=r.version_id JOIN prompts p ON p.id=r.prompt_id WHERE r.prompt_id=? AND r.env=? AND p.workspace_id=? ORDER BY r.id DESC LIMIT 1", prompt, env, ws)
	if err != nil {
		return nil, err
	}
	if v == nil {
		p, err := s.a.Record("prompts", ws, prompt)
		if err != nil {
			return nil, platform.UserError("A prompt used here no longer exists.")
		}
		return nil, platform.UserError(p.S("name") + " has no version released to " + env + ".")
	}
	return v, nil
}

// Line is one line of a comparison: kind is "same", "add" or "del".
type Line struct{ Kind, Text string }

// Diff compares two texts line by line.
func Diff(a, b string) []Line {
	x, y := strings.Split(a, "\n"), strings.Split(b, "\n")
	if len(x)*len(y) > 4_000_000 {
		return []Line{{"same", "These versions are too long to compare."}}
	}
	l := make([][]int, len(x)+1)
	for i := range l {
		l[i] = make([]int, len(y)+1)
	}
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				l[i][j] = l[i+1][j+1] + 1
			} else {
				l[i][j] = max(l[i+1][j], l[i][j+1])
			}
		}
	}
	out, i, j := []Line{}, 0, 0
	for i < len(x) || j < len(y) {
		switch {
		case i < len(x) && j < len(y) && x[i] == y[j]:
			out = append(out, Line{"same", x[i]})
			i, j = i+1, j+1
		case j == len(y) || (i < len(x) && l[i+1][j] >= l[i][j+1]):
			out = append(out, Line{"del", x[i]})
			i++
		default:
			out = append(out, Line{"add", y[j]})
			j++
		}
	}
	return out
}

func parseInputs(s string) (map[string]string, error) {
	raw, out := map[string]any{}, map[string]string{}
	if strings.TrimSpace(s) == "" {
		return out, nil
	}
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, platform.UserError(`Inputs must be a JSON object such as {"message": "Hello"}.`)
	}
	for k, v := range raw {
		if t, ok := v.(string); ok {
			out[k] = t
		} else {
			b, _ := json.Marshal(v)
			out[k] = string(b)
		}
	}
	return out, nil
}

func dollars(u int64) string { return fmt.Sprintf("$%.4f", float64(u)/1e6) }
