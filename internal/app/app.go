package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/imranbru99/vellum-alternative-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

const schema = `
CREATE TABLE IF NOT EXISTS prompt_versions(id INTEGER PRIMARY KEY, prompt_id INTEGER NOT NULL REFERENCES prompts(id) ON DELETE CASCADE, workspace_id INTEGER NOT NULL, n INTEGER NOT NULL, system TEXT NOT NULL, template TEXT NOT NULL, model_id INTEGER NOT NULL, temperature TEXT NOT NULL DEFAULT '', max_tokens INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', created_by INTEGER NOT NULL, created_at INTEGER NOT NULL, UNIQUE(prompt_id,n));
CREATE TABLE IF NOT EXISTS releases(id INTEGER PRIMARY KEY, prompt_id INTEGER NOT NULL REFERENCES prompts(id) ON DELETE CASCADE, version_id INTEGER NOT NULL, env TEXT NOT NULL, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_releases ON releases(prompt_id,env,id);
CREATE TABLE IF NOT EXISTS calls(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, prompt_id INTEGER NOT NULL, version_id INTEGER NOT NULL, env TEXT NOT NULL, source TEXT NOT NULL, ref_id INTEGER NOT NULL DEFAULT 0, inputs TEXT NOT NULL, output TEXT NOT NULL, status TEXT NOT NULL, error TEXT NOT NULL, tokens INTEGER NOT NULL, millis INTEGER NOT NULL, microdollars INTEGER NOT NULL, rating TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_calls ON calls(workspace_id,id);
CREATE TABLE IF NOT EXISTS evaluations(id INTEGER PRIMARY KEY, workspace_id INTEGER NOT NULL, suite_id INTEGER NOT NULL REFERENCES suites(id) ON DELETE CASCADE, version_id INTEGER NOT NULL, status TEXT NOT NULL DEFAULT 'running', passed INTEGER NOT NULL DEFAULT 0, total INTEGER NOT NULL DEFAULT 0, created_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS evaluation_results(id INTEGER PRIMARY KEY, evaluation_id INTEGER NOT NULL REFERENCES evaluations(id) ON DELETE CASCADE, case_name TEXT NOT NULL, inputs TEXT NOT NULL, output TEXT NOT NULL, pass INTEGER NOT NULL, detail TEXT NOT NULL, millis INTEGER NOT NULL, tokens INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS workflow_steps(id INTEGER PRIMARY KEY, workflow_id INTEGER NOT NULL REFERENCES workflows(id) ON DELETE CASCADE, name TEXT NOT NULL, kind TEXT NOT NULL, prompt_id INTEGER NOT NULL DEFAULT 0, body TEXT NOT NULL DEFAULT '');
`

var envs = []string{"staging", "production"}

type service struct {
	a  *platform.App
	bg context.Context
}

// Setup registers modules and pages.
func Setup(bg context.Context, a *platform.App) error {
	s := &service{a, bg}
	for _, m := range s.modules() {
		if err := a.AddResource(m); err != nil {
			return err
		}
	}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	_, _ = a.DB.Run("UPDATE evaluations SET status='failed' WHERE status='running'")
	s.routes()
	a.Dashboard = s.dashboard
	a.Starter = func(ws, owner int64) error {
		_, err := a.DB.Insert("models", Row{"workspace_id": ws, "created_by": owner, "created_at": platform.Now(), "name": "Mock model", "kind": "mock", "mock_text": "This is a fixed answer from the mock model.", "status": "active"})
		return err
	}
	return nil
}

func (s *service) slug(table string) func(*ctx, Row) error {
	return func(c *ctx, r Row) error {
		if r.I("id") > 0 {
			return nil // the address of a live prompt never changes
		}
		v := platform.Slug(r.S("name"))
		if v == "" {
			return platform.UserError("Use letters or numbers in the name.")
		}
		if _, err := strconv.Atoi(v); err == nil {
			v = "p-" + v
		}
		if s.a.DB.Int("SELECT COUNT(*) FROM "+table+" WHERE workspace_id=? AND slug=?", c.WSID(), v) > 0 {
			return platform.UserError("This name is already in use.")
		}
		r["slug"] = v
		return nil
	}
}

func (s *service) modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "prompts", Title: "Prompts", Singular: "prompt", Limit: "prompts", Desc: "Each prompt has numbered versions and its own releases.", Check: s.slug("prompts"), Show: s.showPrompt, Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "slug", Label: "API name", Type: "text", Internal: true, List: true},
			{Name: "purpose", Label: "Purpose", Type: "text", List: true},
			{Name: "gate", Label: "Pass rate needed for production (%)", Type: "number", Default: "0", Help: "0 turns the gate off. Otherwise the latest evaluation of the version must reach this rate."},
		}},
		{Key: "suites", Title: "Test suites", Singular: "suite", Desc: "A suite is a set of test cases for one prompt.", Show: s.showSuite, Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "prompt_id", Label: "Prompt", Type: "ref", Ref: "prompts", Required: true, List: true},
		}},
		{Key: "cases", Title: "Test cases", Singular: "case", Desc: "Inputs for a prompt and what the answer must look like.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "suite_id", Label: "Suite", Type: "ref", Ref: "suites", Required: true, List: true},
			{Name: "inputs", Label: "Inputs (JSON)", Type: "textarea", Default: "{}", Help: `For example {"message": "Where is my parcel?"}`},
			{Name: "check_kind", Label: "Check", Type: "select", Options: []string{"contains", "not_contains", "equals", "matches", "valid_json", "max_length"}, Default: "contains", List: true},
			{Name: "expected", Label: "Expected", Type: "text", List: true, Help: "Text, a regular expression or a number, depending on the check."},
		}, Check: func(_ *ctx, r Row) error {
			if _, err := parseInputs(r.S("inputs")); err != nil {
				return err
			}
			switch k := r.S("check_kind"); {
			case k == "matches":
				if _, err := regexp.Compile(r.S("expected")); err != nil {
					return platform.UserError("The expected pattern is not a valid regular expression.")
				}
			case k == "max_length":
				if _, err := strconv.Atoi(r.S("expected")); err != nil {
					return platform.UserError("Enter the length as a number.")
				}
			case k != "valid_json" && r.S("expected") == "":
				return platform.UserError("Enter what you expect.")
			}
			return nil
		}},
		{Key: "workflows", Title: "Workflows", Singular: "workflow", Limit: "workflows", Desc: "Several steps behind one API call.", Check: s.slug("workflows"), Show: s.showWorkflow, Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "slug", Label: "API name", Type: "text", Internal: true, List: true},
			{Name: "purpose", Label: "Purpose", Type: "text", List: true},
		}},
		{Key: "models", Title: "Models", Singular: "model", Write: "manager", Desc: "Connections that prompt versions can use.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true},
			{Name: "kind", Label: "Kind", Type: "select", Options: []string{"api", "mock"}, Default: "api", List: true, Help: "A mock model returns fixed text and costs nothing."},
			{Name: "base", Label: "Endpoint", Type: "url", Help: "For example https://api.openai.com/v1"},
			{Name: "model", Label: "Model name", Type: "text", List: true},
			{Name: "api_key", Label: "API key", Type: "secret"},
			{Name: "price", Label: "Price per million tokens", Type: "money", Help: "Used for cost figures."},
			{Name: "mock_text", Label: "Mock answer", Type: "textarea", Help: "Inputs can be used as {{name}}."},
			{Name: "status", Label: "Status", Type: "select", Options: []string{"active", "paused"}, Default: "active", List: true},
		}, Check: func(c *ctx, r Row) error {
			if id := r.I("id"); id > 0 && r["api_key"] == nil {
				if old, err := s.a.Record("models", c.WSID(), id); err != nil {
					return err
				} else if old.S("base") != r.S("base") {
					r["api_key"] = "" // never send a stored key to a different host
				}
			}
			if r.S("kind") == "api" && (r.S("base") == "" || r.S("model") == "") {
				return platform.UserError("An API model needs an endpoint and a model name.")
			}
			if r.S("kind") == "mock" && r.S("mock_text") == "" {
				return platform.UserError("Write the mock answer.")
			}
			return nil
		}},
	}
}

func (s *service) versions(prompt int64) []Row {
	rs, _ := s.a.DB.All("SELECT v.*,u.name AS author,m.name AS model,(SELECT passed||' / '||total FROM evaluations e WHERE e.version_id=v.id AND e.status='done' ORDER BY e.id DESC LIMIT 1) AS score FROM prompt_versions v LEFT JOIN users u ON u.id=v.created_by LEFT JOIN models m ON m.id=v.model_id WHERE prompt_id=? ORDER BY n DESC", prompt)
	for _, e := range envs {
		if l, _ := s.a.DB.One("SELECT version_id FROM releases WHERE prompt_id=? AND env=? ORDER BY id DESC LIMIT 1", prompt, e); l != nil {
			for _, r := range rs {
				if r.I("id") == l.I("version_id") {
					r[e] = true
				}
			}
		}
	}
	return rs
}

func (s *service) version(ws, id int64) (Row, error) {
	return s.a.Record("prompt_versions", ws, id)
}

func num(s string) int64 { return Row{"n": s}.I("n") }

func (s *service) showPrompt(c *ctx, p Row) error {
	vs := s.versions(p.I("id"))
	var cur, call Row
	for _, v := range vs {
		if cur == nil || v.I("n") == num(c.F("v")) {
			cur = v
		}
	}
	d := Row{"Title": p.S("name"), "P": p, "Versions": vs, "Cur": cur, "Base": s.a.Cfg.BaseURL}
	d["Models"], _ = s.a.DB.All("SELECT id,name FROM models WHERE workspace_id=? AND status='active' ORDER BY id DESC", c.WSID())
	d["History"], _ = s.a.DB.All("SELECT r.*,v.n,u.name FROM releases r JOIN prompt_versions v ON v.id=r.version_id LEFT JOIN users u ON u.id=r.created_by WHERE r.prompt_id=? ORDER BY r.id DESC LIMIT 12", p.I("id"))
	vals := map[string]string{}
	if x := num(c.F("call")); x > 0 {
		if call, _ = s.a.Record("calls", c.WSID(), x); call != nil {
			vals, _ = parseInputs(call.S("inputs"))
			call["cost"] = dollars(call.I("microdollars"))
		}
	}
	in := []Row{}
	if cur != nil {
		for _, k := range Variables(cur.S("system"), cur.S("template")) {
			in = append(in, Row{"k": k, "v": vals[k]})
		}
		if o := num(c.F("diff")); o > 0 {
			for _, v := range vs {
				if v.I("n") == o {
					d["Diff"], d["DiffN"] = Diff(v.S("system")+"\n---\n"+v.S("template"), cur.S("system")+"\n---\n"+cur.S("template")), o
				}
			}
		}
	}
	d["Inputs"], d["Call"] = in, call
	return c.Render("prompt", d)
}

func (s *service) showSuite(c *ctx, r Row) error {
	cs, err := s.a.DB.All("SELECT * FROM cases WHERE suite_id=? AND workspace_id=? ORDER BY id", r.I("id"), c.WSID())
	if err != nil {
		return err
	}
	es, err := s.a.DB.All("SELECT e.*,v.n,u.name FROM evaluations e LEFT JOIN prompt_versions v ON v.id=e.version_id LEFT JOIN users u ON u.id=e.created_by WHERE suite_id=? ORDER BY e.id DESC LIMIT 40", r.I("id"))
	if err != nil {
		return err
	}
	return c.Render("suite", Row{"Title": r.S("name"), "Suite": r, "Cases": cs, "Evals": es, "Versions": s.versions(r.I("prompt_id"))})
}

func (s *service) showWorkflow(c *ctx, w Row) error {
	return s.workflowPage(c, w, nil)
}

func (s *service) workflowPage(c *ctx, w Row, extra Row) error {
	st, err := s.a.DB.All("SELECT w.*,p.name AS prompt FROM workflow_steps w LEFT JOIN prompts p ON p.id=w.prompt_id WHERE workflow_id=? ORDER BY w.id", w.I("id"))
	if err != nil {
		return err
	}
	ps, _ := s.a.DB.All("SELECT id,name FROM prompts WHERE workspace_id=? ORDER BY name", c.WSID())
	texts, names := []string{}, []string{}
	need := []string{}
	for _, x := range st {
		texts = []string{x.S("body")}
		if x.S("kind") == "prompt" {
			if v, err := s.pick(c.WSID(), x.I("prompt_id"), "production"); err == nil {
				texts = []string{v.S("system"), v.S("template")}
			}
		}
		for _, k := range Variables(texts...) {
			if !slices.Contains(names, k) && !slices.Contains(need, k) {
				need = append(need, k)
			}
		}
		names = append(names, x.S("name"))
	}
	d := Row{"Title": w.S("name"), "W": w, "Steps": st, "Prompts": ps, "Need": need, "Base": s.a.Cfg.BaseURL}
	for k, v := range extra {
		d[k] = v
	}
	return c.Render("workflow", d)
}

func formInputs(c *ctx) map[string]string {
	_ = c.R.ParseForm()
	in := map[string]string{}
	for k := range c.R.PostForm {
		if n, ok := strings.CutPrefix(k, "in_"); ok {
			in[n] = c.R.PostForm.Get(k)
		}
	}
	return in
}

func modelError(err error) error {
	var ue platform.UserError
	if errors.As(err, &ue) {
		return err
	}
	return platform.UserError(platform.Trunc(400, "The model call failed: "+err.Error()))
}

func (s *service) routes() {
	a := s.a
	a.Member("POST /app/prompts/{id}/versions", "editor", func(c *ctx) error {
		p, err := a.Record("prompts", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		tpl := strings.TrimSpace(c.R.FormValue("template"))
		if tpl == "" || len(tpl) > 100000 || len(c.F("system")) > 100000 {
			return platform.UserError("Write a prompt of up to 100,000 characters.")
		}
		if _, err := a.Record("models", c.WSID(), num(c.F("model_id"))); err != nil {
			return platform.UserError("Choose a model.")
		}
		if t := c.F("temperature"); t != "" {
			if f, err := strconv.ParseFloat(t, 64); err != nil || !(f >= 0 && f <= 2) {
				return platform.UserError("Temperature must be between 0 and 2.")
			}
		}
		if num(c.F("max_tokens")) < 0 {
			return platform.UserError("The answer limit cannot be negative.")
		}
		if _, err = a.DB.Run("INSERT INTO prompt_versions(prompt_id,workspace_id,n,system,template,model_id,temperature,max_tokens,note,created_by,created_at) SELECT ?1,?2,COALESCE(MAX(n),0)+1,?3,?4,?5,?6,?7,?8,?9,?10 FROM prompt_versions WHERE prompt_id=?1", p.I("id"), c.WSID(), c.F("system"), tpl, num(c.F("model_id")), c.F("temperature"), num(c.F("max_tokens")), platform.Trunc(200, c.F("note")), c.UID(), platform.Now()); err != nil {
			return err
		}
		c.Audit("prompt.version", p.S("name"))
		return c.Go(fmt.Sprintf("/app/prompts/%d", p.I("id")), "Version saved.")
	})
	a.Member("POST /app/versions/{id}/try", "editor", func(c *ctx) error {
		v, err := s.version(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		id, _, err := s.call(c.R.Context(), c.WSID(), v, formInputs(c), "none", "editor", 0)
		if err != nil && id == 0 {
			return err
		}
		return c.Go(fmt.Sprintf("/app/prompts/%d?v=%d&call=%d#result", v.I("prompt_id"), v.I("n"), id), "")
	})
	a.Member("POST /app/versions/{id}/release", "manager", func(c *ctx) error {
		v, err := s.version(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		env := c.F("env")
		if !slices.Contains(envs, env) {
			return platform.UserError("Choose an environment.")
		}
		p, err := a.Record("prompts", c.WSID(), v.I("prompt_id"))
		if err != nil {
			return err
		}
		if g := p.I("gate"); env == "production" && g > 0 {
			e, _ := a.DB.One("SELECT * FROM evaluations WHERE version_id=? AND status='done' ORDER BY id DESC LIMIT 1", v.I("id"))
			if e == nil {
				return platform.UserError(fmt.Sprintf("Run a test suite on this version first. Production needs a pass rate of %d%%.", g))
			}
			if e.I("total") == 0 || e.I("passed")*100 < g*e.I("total") {
				return platform.UserError(fmt.Sprintf("The latest evaluation passed %d of %d cases. Production needs %d%%.", e.I("passed"), e.I("total"), g))
			}
		}
		if _, err := a.DB.Insert("releases", Row{"prompt_id": p.I("id"), "version_id": v.I("id"), "env": env, "created_by": c.UID(), "created_at": platform.Now()}); err != nil {
			return err
		}
		c.Audit("prompt.release", fmt.Sprintf("%s version %d to %s", p.S("name"), v.I("n"), env))
		return c.Go(fmt.Sprintf("/app/prompts/%d?v=%d", p.I("id"), v.I("n")), fmt.Sprintf("Version %d is live in %s.", v.I("n"), env))
	})
	cmp := func(c *ctx, res []Row, in map[string]string) error {
		ps, err := a.DB.All("SELECT id,name FROM prompts WHERE workspace_id=? ORDER BY name", c.WSID())
		if err != nil {
			return err
		}
		pid := num(c.F("prompt"))
		if pid == 0 && len(ps) > 0 {
			pid = ps[0].I("id")
		}
		d := Row{"Title": "Compare", "Prompts": ps, "Pid": pid, "Results": res}
		if _, err := a.Record("prompts", c.WSID(), pid); err == nil {
			vs := s.versions(pid)
			ts, inputs := []string{}, []Row{}
			for i, v := range vs {
				ts = append(ts, v.S("system"), v.S("template"))
				v["on"] = i < 2
				if res != nil {
					v["on"] = slices.Contains(c.R.PostForm["v"], v.S("id"))
				}
			}
			for _, k := range Variables(ts...) {
				inputs = append(inputs, Row{"k": k, "v": in[k]})
			}
			d["Versions"], d["Inputs"] = vs, inputs
		}
		return c.Render("compare", d)
	}
	a.Member("GET /app/compare", "editor", func(c *ctx) error { return cmp(c, nil, map[string]string{}) })
	a.Member("POST /app/compare", "editor", func(c *ctx) error {
		in, ids := formInputs(c), c.R.PostForm["v"]
		if len(ids) == 0 || len(ids) > 3 {
			return platform.UserError("Choose one to three versions.")
		}
		vs := []Row{}
		for _, x := range ids {
			v, err := s.version(c.WSID(), num(x))
			if err != nil {
				return err
			}
			vs = append(vs, v)
		}
		out := make([]Row, len(vs))
		var wg sync.WaitGroup
		for i, v := range vs {
			wg.Go(func() {
				_, r, err := s.call(c.R.Context(), c.WSID(), v, in, "none", "compare", 0)
				out[i] = Row{"n": v.I("n"), "text": r.text, "ms": r.ms, "tokens": r.tokens, "cost": dollars(r.microdollars)}
				if err != nil {
					out[i]["err"] = modelError(err).Error()
				}
			})
		}
		wg.Wait()
		return cmp(c, out, in)
	})
	a.Member("POST /app/suites/{id}/run", "editor", func(c *ctx) error {
		su, err := a.Record("suites", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		v, err := s.version(c.WSID(), num(c.F("version")))
		if err != nil || v.I("prompt_id") != su.I("prompt_id") {
			return platform.UserError("Choose a version of this prompt.")
		}
		id, err := s.evaluate(c.WSID(), c.UID(), su.I("id"), v)
		if err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/evaluations/%d", id), "")
	})
	a.Member("GET /app/evaluations/{id}", "viewer", func(c *ctx) error {
		e, err := a.Record("evaluations", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		rs, _ := a.DB.All("SELECT * FROM evaluation_results WHERE evaluation_id=? ORDER BY pass,id", e.I("id"))
		su, _ := a.DB.One("SELECT * FROM suites WHERE id=?", e.I("suite_id"))
		v, _ := a.DB.One("SELECT * FROM prompt_versions WHERE id=?", e.I("version_id"))
		if su == nil || v == nil {
			return platform.ErrNotFound
		}
		return c.Render("evaluation", Row{"Title": fmt.Sprintf("%s, version %d", su.S("name"), v.I("n")), "E": e, "Rows": rs, "Suite": su, "V": v})
	})
	a.Member("GET /app/calls", "viewer", func(c *ctx) error {
		q, args := "", []any{c.WSID()}
		if v := c.F("status"); v != "" {
			q, args = q+" AND c.status=?", append(args, v)
		}
		if v := c.F("source"); v != "" {
			q, args = q+" AND c.source=?", append(args, v)
		}
		if v := c.F("q"); v != "" {
			q, args = q+" AND (c.inputs LIKE ? OR c.output LIKE ?)", append(args, "%"+v+"%", "%"+v+"%")
		}
		rs, err := a.DB.All("SELECT c.*,p.name AS prompt,v.n FROM calls c LEFT JOIN prompts p ON p.id=c.prompt_id LEFT JOIN prompt_versions v ON v.id=c.version_id WHERE c.workspace_id=?"+q+" ORDER BY c.id DESC LIMIT 100", args...)
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["cost"] = dollars(r.I("microdollars"))
		}
		return c.Render("calls", Row{"Title": "Calls", "Rows": rs, "Q": c.F("q"), "Status": c.F("status"), "Source": c.F("source"), "Sources": []string{"api", "workflow", "evaluation", "editor", "compare"}, "Stats": s.stats(c.WSID()), "Chart": a.Daily("calls", "workspace_id=? AND created_at>?", 14, c.WSID(), platform.Now()-14*86400)})
	})
	a.Member("GET /app/calls/{id}", "viewer", func(c *ctx) error {
		r, err := a.Record("calls", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		r["cost"] = dollars(r.I("microdollars"))
		p, _ := a.DB.One("SELECT * FROM prompts WHERE id=?", r.I("prompt_id"))
		v, _ := a.DB.One("SELECT * FROM prompt_versions WHERE id=?", r.I("version_id"))
		su, _ := a.DB.All("SELECT id,name FROM suites WHERE prompt_id=? AND workspace_id=?", r.I("prompt_id"), c.WSID())
		in, _ := parseInputs(r.S("inputs"))
		return c.Render("call", Row{"Title": "Call " + r.S("id"), "R": r, "P": p, "V": v, "Suites": su, "In": in})
	})
	a.Member("POST /app/calls/{id}/rate", "editor", func(c *ctx) error {
		if err := s.rate(c, c.F("rating")); err != nil {
			return err
		}
		return c.Go("/app/calls/"+c.R.PathValue("id"), "Rating saved.")
	})
	a.Member("POST /app/calls/{id}/case", "editor", func(c *ctx) error {
		r, err := a.Record("calls", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		su, err := a.Record("suites", c.WSID(), num(c.F("suite")))
		if err != nil || su.I("prompt_id") != r.I("prompt_id") {
			return platform.UserError("Choose a suite of this prompt.")
		}
		id, err := a.DB.Insert("cases", Row{"workspace_id": c.WSID(), "created_by": c.UID(), "created_at": platform.Now(), "name": "From call " + r.S("id"), "suite_id": su.I("id"), "inputs": r.S("inputs"), "check_kind": "contains", "expected": "replace this"})
		if err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/cases/%d/edit", id), "Case created. Enter what a good answer must contain.")
	})
	a.Member("POST /app/workflows/{id}/steps", "editor", func(c *ctx) error {
		w, err := a.Record("workflows", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		back := fmt.Sprintf("/app/workflows/%d", w.I("id"))
		if x := num(c.F("remove")); x > 0 {
			_, _ = a.DB.Run("DELETE FROM workflow_steps WHERE id=? AND workflow_id=?", x, w.I("id"))
			return c.Go(back, "Step removed.")
		}
		n, k, pid := c.F("name"), c.F("kind"), num(c.F("prompt_id"))
		if !regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,39}$`).MatchString(n) {
			return platform.UserError("Name the step with letters, numbers and underscores.")
		}
		switch k {
		case "prompt":
			if _, err := a.Record("prompts", c.WSID(), pid); err != nil {
				return platform.UserError("Choose a prompt.")
			}
		case "text":
			if c.F("body") == "" {
				return platform.UserError("Write the text of this step.")
			}
		case "stop_if":
			if !strings.Contains(c.F("body"), " contains ") {
				return platform.UserError("Write the condition as {{step}} contains word.")
			}
		default:
			return platform.UserError("Choose a kind of step.")
		}
		if a.DB.Int("SELECT COUNT(*) FROM workflow_steps WHERE workflow_id=?", w.I("id")) >= 20 {
			return platform.UserError("A workflow can have up to 20 steps.")
		}
		if a.DB.Int("SELECT COUNT(*) FROM workflow_steps WHERE workflow_id=? AND name=?", w.I("id"), n) > 0 {
			return platform.UserError("Another step already has this name.")
		}
		if _, err := a.DB.Insert("workflow_steps", Row{"workflow_id": w.I("id"), "name": n, "kind": k, "prompt_id": pid, "body": c.F("body")}); err != nil {
			return err
		}
		return c.Go(back, "Step added.")
	})
	a.Member("POST /app/workflows/{id}/run", "editor", func(c *ctx) error {
		w, err := a.Record("workflows", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		in := formInputs(c)
		out, tr, err := s.flow(c.R.Context(), w, in, "workflow")
		x := Row{"Ran": true, "Output": out, "Trace": tr, "Vals": in}
		if err != nil {
			x["Err"] = modelError(err).Error()
		}
		return s.workflowPage(c, w, x)
	})
	body := func(c *ctx) (map[string]string, string, error) {
		var b struct {
			Inputs json.RawMessage `json:"inputs"`
			Env    string          `json:"environment"`
		}
		if json.NewDecoder(c.R.Body).Decode(&b) != nil {
			return nil, "", platform.UserError("Send a JSON object with inputs.")
		}
		if b.Env == "" {
			b.Env = "production"
		}
		in, err := parseInputs(string(b.Inputs))
		if err == nil && !slices.Contains(envs, b.Env) {
			err = platform.UserError("The environment must be staging or production.")
		}
		return in, b.Env, err
	}
	a.API("POST /api/v1/prompts/{slug}/execute", "editor", func(c *ctx) error {
		p, _ := a.DB.One("SELECT * FROM prompts WHERE workspace_id=? AND slug=?", c.WSID(), c.R.PathValue("slug"))
		if p == nil {
			return platform.ErrNotFound
		}
		in, env, err := body(c)
		if err != nil {
			return err
		}
		v, err := s.pick(c.WSID(), p.I("id"), env)
		if err != nil {
			return err
		}
		id, r, err := s.call(c.R.Context(), c.WSID(), v, in, env, "api", 0)
		if err != nil {
			if id == 0 {
				return err
			}
			return c.JSON(http.StatusBadGateway, Row{"error": "the model call failed", "call_id": id})
		}
		return c.JSON(200, Row{"call_id": id, "version": v.I("n"), "output": r.text, "tokens": r.tokens, "millis": r.ms})
	})
	a.API("POST /api/v1/workflows/{slug}/execute", "editor", func(c *ctx) error {
		w, _ := a.DB.One("SELECT * FROM workflows WHERE workspace_id=? AND slug=?", c.WSID(), c.R.PathValue("slug"))
		if w == nil {
			return platform.ErrNotFound
		}
		in, _, err := body(c)
		if err != nil {
			return err
		}
		out, tr, err := s.flow(c.R.Context(), w, in, "workflow")
		if err != nil {
			var ue platform.UserError
			if errors.As(err, &ue) {
				return err
			}
			return c.JSON(http.StatusBadGateway, Row{"error": "a model call failed", "steps": tr})
		}
		return c.JSON(200, Row{"output": out, "steps": tr})
	})
	a.API("POST /api/v1/calls/{id}/rating", "editor", func(c *ctx) error {
		var b struct{ Rating string }
		_ = json.NewDecoder(c.R.Body).Decode(&b)
		if err := s.rate(c, b.Rating); err != nil {
			return err
		}
		return c.JSON(200, Row{"ok": true})
	})
}

func (s *service) rate(c *ctx, v string) error {
	if v != "good" && v != "bad" {
		return platform.UserError("The rating must be good or bad.")
	}
	if _, err := s.a.Record("calls", c.WSID(), c.ID("id")); err != nil {
		return err
	}
	_, err := s.a.DB.Run("UPDATE calls SET rating=? WHERE id=?", v, c.ID("id"))
	return err
}

// evaluate runs every case of a suite in the background.
func (s *service) evaluate(ws, user, suite int64, v Row) (int64, error) {
	cs, err := s.a.DB.All("SELECT * FROM cases WHERE suite_id=? AND workspace_id=? ORDER BY id LIMIT 500", suite, ws)
	if err != nil {
		return 0, err
	}
	if len(cs) == 0 {
		return 0, platform.UserError("Add a test case first.")
	}
	if err := s.a.CheckQuota(ws, "calls"); err != nil {
		return 0, err
	}
	id, err := s.a.DB.Insert("evaluations", Row{"workspace_id": ws, "suite_id": suite, "version_id": v.I("id"), "total": len(cs), "created_by": user, "created_at": platform.Now()})
	if err != nil {
		return 0, err
	}
	go func() {
		slots, wg := make(chan bool, 4), sync.WaitGroup{}
		for _, x := range cs {
			slots <- true
			wg.Go(func() {
				defer func() { <-slots }()
				c, cancel := context.WithTimeout(s.bg, 3*time.Minute)
				defer cancel()
				in, err := parseInputs(x.S("inputs"))
				var r answer
				if err == nil {
					_, r, err = s.call(c, ws, v, in, "none", "evaluation", id)
				}
				ok, detail := false, ""
				if err != nil {
					detail = platform.Trunc(400, err.Error())
				} else {
					ok, detail = Check(x.S("check_kind"), r.text, x.S("expected"))
				}
				_, _ = s.a.DB.Insert("evaluation_results", Row{"evaluation_id": id, "case_name": x.S("name"), "inputs": x.S("inputs"), "output": r.text, "pass": ok, "detail": detail, "millis": r.ms, "tokens": r.tokens})
			})
		}
		wg.Wait()
		if s.bg.Err() != nil {
			return
		}
		_, err := s.a.DB.Run("UPDATE evaluations SET status='done',passed=(SELECT COUNT(*) FROM evaluation_results WHERE evaluation_id=?1 AND pass=1) WHERE id=?1", id)
		if err != nil {
			slog.Error("evaluation", "err", err)
		}
		s.a.Hub.Publish(fmt.Sprintf("ws:%d", ws), "evaluation", Row{"id": id})
	}()
	return id, nil
}

func (s *service) stats(ws int64) Row {
	r, _ := s.a.DB.One("SELECT COUNT(*) AS n,COALESCE(SUM(status='failed'),0) AS failed,COALESCE(CAST(AVG(millis) AS INTEGER),0) AS ms,COALESCE(SUM(tokens),0) AS tokens,COALESCE(SUM(microdollars),0) AS usd,COALESCE(SUM(rating='good'),0) AS good,COALESCE(SUM(rating='bad'),0) AS bad FROM calls WHERE workspace_id=? AND created_at>?", ws, platform.Now()-30*86400)
	if r == nil {
		r = Row{}
	}
	r["cost"] = dollars(r.I("usd"))
	return r
}

func (s *service) dashboard(c *ctx) (string, Row, error) {
	ps, err := s.a.DB.All("SELECT * FROM prompts WHERE workspace_id=? ORDER BY id LIMIT 8", c.WSID())
	if err != nil {
		return "", nil, err
	}
	for _, p := range ps {
		for _, v := range s.versions(p.I("id")) {
			if p["latest"] == nil {
				p["latest"], p["score"] = v.I("n"), v["score"]
			}
			for _, e := range envs {
				if v[e] == true {
					p[e] = v.I("n")
				}
			}
		}
	}
	es, _ := s.a.DB.All("SELECT e.*,s.name,v.n FROM evaluations e JOIN suites s ON s.id=e.suite_id JOIN prompt_versions v ON v.id=e.version_id WHERE e.workspace_id=? ORDER BY e.id DESC LIMIT 5", c.WSID())
	return "dash", Row{"Title": "Overview", "Prompts": ps, "Evals": es, "Stats": s.stats(c.WSID()), "Chart": s.a.Daily("calls", "workspace_id=? AND created_at>?", 14, c.WSID(), platform.Now()-14*86400)}, nil
}

// Seed adds sample records for the demo.
func Seed(a *platform.App, ws, owner int64) error {
	s, now := &service{a, context.Background()}, platform.Now()
	var fail error
	add := func(t string, r Row) int64 {
		if t != "prompt_versions" && t != "releases" && t != "workflow_steps" {
			r["workspace_id"] = ws
		}
		if t != "workflow_steps" {
			r["created_by"], r["created_at"] = owner, now
		}
		id, err := a.DB.Insert(t, r)
		if err != nil && fail == nil {
			fail = fmt.Errorf("%s: %w", t, err)
		}
		return id
	}
	m1 := add("models", Row{"name": "Mock: short reply", "kind": "mock", "mock_text": "Hello {{customer}}, thank you for writing. We are looking into it and will answer today.", "status": "active"})
	m2 := add("models", Row{"name": "Mock: detailed reply", "kind": "mock", "mock_text": "Hello {{customer}}, thank you for writing about “{{message}}”. You can follow your order at the tracking page. A refund takes three working days once the parcel is back with us.", "status": "active"})
	m3 := add("models", Row{"name": "Mock: labels", "kind": "mock", "mock_text": `{"topic": "delivery", "urgent": false}`, "status": "active"})
	p1 := add("prompts", Row{"name": "Support reply", "slug": "support-reply", "purpose": "First answer to a customer email", "gate": 100})
	p2 := add("prompts", Row{"name": "Ticket labels", "slug": "ticket-labels", "purpose": "Topic and urgency as JSON"})
	v := func(p, n, m int64, sys, t, note string) Row {
		r := Row{"prompt_id": p, "workspace_id": ws, "n": n, "system": sys, "template": t, "model_id": m, "temperature": "0.3", "max_tokens": 400, "note": note}
		r["id"] = add("prompt_versions", r)
		return r
	}
	v1 := v(p1, 1, m1, "You answer customer emails for a small shop.", "Customer: {{customer}}\n\n{{message}}\n\nWrite a short, friendly reply.", "First draft")
	v2 := v(p1, 2, m2, "You answer customer emails for a small shop.\nNever promise a date you cannot see in the order.", "Customer: {{customer}}\n\n{{message}}\n\nWrite a friendly reply.\nMention the tracking page and how refunds work.", "Adds tracking and refunds")
	v3 := v(p2, 1, m3, "Return only JSON.", "Label this message with a topic and whether it is urgent.\n\n{{message}}", "First draft")
	add("releases", Row{"prompt_id": p1, "version_id": v2["id"], "env": "staging"})
	add("releases", Row{"prompt_id": p1, "version_id": v2["id"], "env": "production"})
	add("releases", Row{"prompt_id": p2, "version_id": v3["id"], "env": "production"})
	su := add("suites", Row{"name": "Reply quality", "prompt_id": p1})
	for _, x := range [][4]string{{"Greets by name", `{"customer":"Rana","message":"Where is my parcel?"}`, "contains", "Rana"}, {"Mentions tracking", `{"customer":"Mila","message":"Where is my parcel?"}`, "contains", "tracking"}, {"Explains refunds", `{"customer":"Tomas","message":"I want my money back"}`, "contains", "refund"}, {"Stays short", `{"customer":"Aya","message":"Hello"}`, "max_length", "400"}} {
		add("cases", Row{"name": x[0], "suite_id": su, "inputs": x[1], "check_kind": x[2], "expected": x[3]})
	}
	w := add("workflows", Row{"name": "Answer a ticket", "slug": "answer-a-ticket", "purpose": "Label, stop when urgent, otherwise reply"})
	add("workflow_steps", Row{"workflow_id": w, "name": "labels", "kind": "prompt", "prompt_id": p2})
	add("workflow_steps", Row{"workflow_id": w, "name": "urgent_check", "kind": "stop_if", "body": `{{labels}} contains "urgent": true`})
	add("workflow_steps", Row{"workflow_id": w, "name": "reply", "kind": "prompt", "prompt_id": p1})
	add("workflow_steps", Row{"workflow_id": w, "name": "note", "kind": "text", "body": "Labels: {{labels}}\n\n{{reply}}"})
	if fail != nil {
		return fail
	}
	for _, x := range []Row{v1, v2} {
		if _, err := s.evaluate(ws, owner, su, x); err != nil {
			return err
		}
	}
	for _, q := range []string{"Where is my parcel?", "The lamp arrived broken", "Can I change the address?"} {
		if _, _, err := s.call(context.Background(), ws, v2, map[string]string{"customer": "Sample customer", "message": q}, "production", "api", 0); err != nil {
			return err
		}
	}
	return nil
}
