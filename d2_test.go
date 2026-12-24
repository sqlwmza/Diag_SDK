package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 本地模式只有一个身份，多用户协作用独立的认证主体模拟。
type testEditor string

func (e testEditor) Authenticate(*http.Request) (SSOIdentity, error) {
	return SSOIdentity{Issuer: "test", Subject: string(e), DisplayName: string(e)}, nil
}

func api(t *testing.T, h *Host, method, path, editor string, body any, want int) any {
	t.Helper()
	var payload []byte
	if body != nil {
		payload = bytesOf(body)
	}
	r := httptest.NewRequest(method, "http://localhost:9317/api/"+path, bytes.NewReader(payload))
	r.Header.Set("Content-Type", "application/json")
	if editor == "admin" || editor == "review" {
		r.Header.Set("Authorization", "Bearer "+os.Getenv("DIAG_"+strings.ToUpper(editor)+"_TOKEN"))
	}
	w := httptest.NewRecorder()
	h.handlerWithSSO(t.TempDir(), testEditor(editor)).ServeHTTP(w, r)
	if w.Code != want {
		t.Fatalf("%s %s got %d want %d %.450s", method, path, w.Code, want, w.Body.String())
	}
	var value any
	must(t, json.Unmarshal(w.Body.Bytes(), &value))
	return value
}
func tokens(t *testing.T) {
	t.Setenv("DIAG_ADMIN_TOKEN", uid())
	t.Setenv("DIAG_REVIEW_TOKEN", uid())
}
func TestD2RegistryAndMetadata(t *testing.T) {
	tokens(t)
	python, e := exec.LookPath("python")
	must(t, e)
	h, e := openHost(t.TempDir(), python, nil)
	must(t, e)
	api(t, h, "GET", "projects", "other", nil, 409)
	var ids []string
	var calls []Binding
	for i := 0; i < 2; i++ {
		root := t.TempDir()
		py := python
		if i == 1 {
			venv := filepath.Join(t.TempDir(), "env")
			must(t, exec.Command(python, "-m", "venv", "--without-pip", venv).Run())
			py = filepath.Join(venv, "Scripts", "python.exe")
			if _, e = os.Stat(py); e != nil {
				py = filepath.Join(venv, "bin", "python")
			}
		}
		code := fmt.Sprintf(`import sys
def measure(x: float, *, scale=2, optional=None):
    """测量读数"""
    assert (sys.prefix != sys.base_prefix)==%s
    return x*scale+%d
class Tool:
    def __init__(self, x=3):
        self.x=x
    def read(self): return self.x
    @classmethod
    def version(cls): return 1
    @staticmethod
    def plus(x): return x+1
`, []string{"False", "True"}[i], i)
		must(t, os.WriteFile(filepath.Join(root, "sensor.py"), []byte(code), 0600))
		must(t, os.WriteFile(filepath.Join(root, "auxiliary.py"), []byte("def data(): return 1"), 0600))
		name := []string{"A", "B"}[i]
		b := dict(api(t, h, "POST", "projects", "admin", obj{"name": name, "root": root, "python": py, "module": "sensor", "exports": []string{"measure", "Tool", "Tool.read", "Tool.version", "Tool.plus"}, "modules": obj{"auxiliary": []string{"data"}}}, 200))
		id := text(b["id"])
		ids = append(ids, id)
		base := "projects/" + id
		meta := list(api(t, h, "GET", base+"/probe", "admin", nil, 200))
		for j, k := range []string{"function", "constructor", "instance_method", "class_method", "static_method"} {
			c := dict(meta[j])
			if c["kind"] != k || len(text(c["signatureFingerprint"])) != 64 {
				t.Fatal(c)
			}
		}
		m := dict(meta[0])
		if m["docstring"] != "测量读数" || len(list(m["parameters"])) != 3 || len(list(m["required"])) != 1 || dict(m["defaults"])["scale"] != float64(2) || len(dict(m["defaults"])) != 2 {
			t.Fatal(m)
		}
		api(t, h, "GET", base+"/probe?module=auxiliary", "admin", nil, 200)
		api(t, h, "GET", base+"/probe?module=denied", "admin", nil, 409)
		call := obj{"project": name, "module": "sensor", "interface": "measure", "arguments": obj{"x": obj{"lit": 2}}}
		calls = append(calls, Binding{"n", "test", call})
		t.Log(name, "target", py, "5 kinds, defaults incl null, required, docs and signature", m["signatureFingerprint"])
	}
	h, e = openHost(h.dir, python, nil)
	must(t, e)
	src, e := h.sourcesFor(calls)
	must(t, e)
	for i, c := range calls {
		r, _, err := h.call(context.Background(), src, "rev", "n", obj{"action": "execute", "slots": obj{"test": c.Call}}, nil)
		must(t, err)
		if r["test"] != float64(4+i) {
			t.Fatal(r)
		}
		t.Log(c.Call["project"], "same sensor.measure(2) =", r["test"])
	}
	api(t, h, "PATCH", "projects/"+ids[1], "admin", obj{"python": "missing-interpreter-xyz"}, 409)
	api(t, h, "PATCH", "projects/"+ids[1], "admin", obj{"exports": []string{"Tool"}}, 200)
	if _, err := h.permission(calls[1].Call); err == nil {
		t.Fatal("revoked")
	}
	api(t, h, "DELETE", "projects/"+ids[0], "admin", nil, 200)
	h, e = openHost(h.dir, python, nil)
	must(t, e)
	if len(h.businesses()) != 1 {
		t.Fatal("delete not persisted")
	}
}

func TestD2Workflow(t *testing.T) {
	tokens(t)
	h, _ := fixture(t)
	b := h.businesses()[0]
	base := "projects/" + b.ID + "/interfaces"
	port := func(k, kind string) obj {
		return obj{"key": k, "label": "端口" + k, "schema": obj{"type": kind, "required": true}}
	}
	number := func(k string) obj { return port(k, "number") }
	source := func(path string) obj { return obj{"kind": "source", "path": path} }
	ctor := obj{"symbol": "Meter", "objectOutput": "sensor", "inputs": []obj{number("temperature"), number("pressure")}, "publicInputs": []obj{number("temp"), merge(number("p"), "value", 0.45)}, "inputMap": obj{"temperature": source("temp"), "pressure": source("p")}}
	method := obj{"symbol": "Meter.read", "objectBinding": "sensor", "inputs": []obj{port("channel", "text")}, "inputMap": obj{"channel": source("channel")}, "publicInputs": []obj{merge(port("channel", "text"), "value", "temperature")}, "outputs": []obj{number("value"), number("count")}, "publicOutputs": []obj{number("value"), number("count")}, "outputMap": obj{"value": source("value"), "count": source("count")}}
	for _, id := range []string{"create", "read", "wrong"} {
		body := obj{"name": "构造仪表", "id": id, "version": "1.0.0", "spec": ctor, "sample": obj{"temp": 82}, "expected": obj{}}
		if id != "create" {
			body["spec"] = method
			body["name"] = "测量"
			body["constructor"] = obj{"temperature": 82, "pressure": 0.45}
			body["sample"] = obj{}
			body["expected"] = obj{"value": 82, "count": 1}
			if id == "wrong" {
				body["expected"] = obj{"value": 70, "count": 1}
			}
		}
		saved := dict(api(t, h, "POST", base, "admin", body, 200))
		api(t, h, "POST", base+"/publish", "admin", saved, 409)
		if id == "wrong" {
			api(t, h, "POST", base+"/trial", "admin", saved, 409)
			continue
		}
		trial := dict(api(t, h, "POST", base+"/trial", "admin", saved, 200))
		api(t, h, "POST", base+"/publish", "admin", trial, 409)
		trial["approve"] = true
		trial["reason"] = "核对通过"
		api(t, h, "POST", base+"/review", "admin", trial, 409)
		approved := api(t, h, "POST", base+"/review", "review", trial, 200)
		pub := api(t, h, "POST", base+"/publish", "admin", approved, 200)
		t.Log("SDK publication", id, trial["actual"], pub)
	}
	h, e := openHost(h.dir, h.python, nil)
	must(t, e)
	public := list(api(t, h, "GET", base, "user", nil, 200))
	if len(public) != 2 || strings.Contains(string(bytesOf(public)), "Meter") {
		t.Fatal(public)
	}
	f := sample()
	ref := func(id string, args obj) obj {
		return obj{"project": b.Name, "managed": obj{"id": id, "version": "1.0.0"}, "arguments": args}
	}
	dict(cfg(startNode(f.Head))["slots"])["constructs"] = []any{ref("create", obj{"temp": obj{"source": "input", "name": "temperature"}})}
	dict(cfg(lookup(f.Head, "temperature"))["slots"])["fetch"] = ref("read", obj{})
	issues, e := h.publish(context.Background(), &f, "managed")
	must(t, e)
	if len(issues) > 0 {
		t.Fatal(issues)
	}
	must(t, h.save(&f))
	tr := start(t, h, f, "serial", nil)
	if tr.Status != "waiting" || tr.Visits[1].Route != "yes" || !strings.Contains(tr.Visits[1].Reason, "82") {
		t.Fatalf("%.900s", bytesOf(tr))
	}
	t.Log("published constructor -> bound method -> direct process/presentation/decision", tr.Visits[1].Reason)
	h.exportable[b.Name] = true
	checkPythonZip(t, h, tr, "serial", "\nfinish\n", "success")
	api(t, h, "PATCH", "projects/"+b.ID, "admin", obj{"exports": []string{"Meter"}}, 200)
	if tr = start(t, h, f, "serial", nil); tr.Status != "failed" {
		t.Fatal("stale publication survived revocation")
	}
}
func TestD2FoldersLocks(t *testing.T) {
	tokens(t)
	h, f := fixture(t)
	create := func(name, parent string) string {
		return text(dict(api(t, h, "POST", "folders", "alice", obj{"name": name, "parent": parent}, 200))["id"])
	}
	a := create("A", "")
	b := create("B", a)
	c := create("C", b)
	api(t, h, "POST", "folders", "alice", obj{"name": "b", "parent": a}, 409)
	for _, id := range []string{a, c} {
		api(t, h, "PATCH", "folders/"+a, "alice", obj{"parent": id}, 409)
	}
	api(t, h, "DELETE", "folders/"+a, "alice", nil, 409)
	path := "flows/" + f.ID
	cmd := func(actor, action string, extra obj, status int) obj {
		current := dict(api(t, h, "GET", path, actor, nil, 200))
		body := merge(extra, "stamp", current["Stamp"])
		method := "POST"
		if action == "working" {
			method = "PUT"
		}
		return dict(api(t, h, method, path+"/"+action, actor, body, status))
	}
	cmd("alice", "folder", obj{"folder": "A/B/C"}, 200)
	api(t, h, "PATCH", "folders/"+a, "alice", obj{"name": "X"}, 200)
	if cmd("alice", "checkout", nil, 200)["Folder"] != "X/B/C" {
		t.Fatal("recursive rename")
	}
	if cmd("bob", "discard", nil, 409)["owner"] != "alice" {
		t.Fatal("lock owner")
	}
	cmd("bob", "admin/discard", nil, 409)
	h, e := openHost(h.dir, h.python, nil)
	must(t, e)
	cmd("bob", "checkout", nil, 409)
	draft := func() obj {
		return obj{"draft": obj{"projectId": f.ID, "revisionId": "edit", "processes": []any{f.Head}}}
	}
	f.Head.Graph.Name = "提交后"
	cmd("alice", "working", draft(), 200)
	cmd("bob", "save", draft(), 409)
	if cmd("admin", "admin/commit", nil, 200)["Owner"] != "" {
		t.Fatal("still locked")
	}
	cmd("bob", "checkout", nil, 200)
	cmd("admin", "admin/discard", nil, 200)
	cmd("alice", "working", draft(), 200)
	cmd("alice", "commit", nil, 200)
	cmd("alice", "checkout", nil, 200)
	cmd("alice", "discard", nil, 200)
	f.Head.Graph.Edges = nil
	cmd("alice", "working", draft(), 200)
	if len(list(cmd("alice", "commit", nil, 200)["issues"])) == 0 {
		t.Fatal("invalid commit")
	}
	cmd("bob", "checkout", nil, 409)
	cmd("alice", "discard", nil, 200)
	cmd("alice", "folder", obj{"folder": ""}, 200)
	api(t, h, "DELETE", "folders/"+c, "alice", nil, 200)
	t.Log("tree rename, sibling/cycle rejection, restart, owner + independent admin, invalid commit keeps lock")
}
func TestD2Events(t *testing.T) {
	h, f := fixture(t)
	tr := start(t, h, f, "manual", nil)
	server := httptest.NewServer(h.handler(t.TempDir()))
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	resp, e := client.Get(server.URL + "/api/runs/" + tr.ID + "/events")
	must(t, e)
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(resp.Status)
	}
	reader := bufio.NewReader(resp.Body)
	event := func() Trace {
		for {
			line, e := reader.ReadString('\n')
			must(t, e)
			if strings.HasPrefix(line, "data: ") {
				if strings.Contains(line, "Retained") {
					t.Fatal("state leaked")
				}
				var v Trace
				must(t, json.Unmarshal([]byte(line[6:]), &v))
				return v
			}
		}
	}
	if event().Status != "waiting" {
		t.Fatal("initial")
	}
	_, e = h.update(context.Background(), tr.ID, Command{Action: "stop"})
	must(t, e)
	if event().Status != "terminated" {
		t.Fatal("final")
	}
	_, e = io.ReadAll(reader)
	must(t, e)
	t.Log("SSE initial waiting -> committed termination -> EOF")
}

func TestD2MoreExternalContracts(t *testing.T) {
	root := os.Getenv("DIAG_BEHAVIOR_FIXTURES")
	if root == "" {
		t.Skip("set DIAG_BEHAVIOR_FIXTURES")
	}
	py, e := exec.LookPath("python")
	must(t, e)
	for _, name := range []string{"composed-basic", "desktop-mvc", "code-export-standalone"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(root, name)
			src := func(label, sub, module string, names ...string) Source {
				return Source{label, filepath.Join(dir, sub), module, names, nil}
			}
			var sources []Source
			switch name {
			case "composed-basic":
				sources = []Source{src("组合数据示例", "data_tools", "records", "Dataset", "Dataset.series"), src("组合判断示例", "analysis_tools", "checks", "create_rules", "ThresholdRules.check")}
			case "desktop-mvc":
				sources = []Source{src("数据拉取", "app", "desktop_app.source", "Sensor", "Sensor.read"), src("桌面应用", "app", "desktop_app.model", "Model", "Model.smooth", "Model.summary"), src("桌面应用", "app", "desktop_app.view", "View", "View.chart", "View.metrics"), src("判定规则", "rules", "desktop_rules", "Rules", "Rules.overheating")}
				for i := 0; i < 3; i++ {
					sources[i].Include = []string{"desktop_app/__init__.py"}
				}
			case "code-export-standalone":
				sources = []Source{src("代码导出演示", "project", "business", "Analyzer", "Analyzer.inspect")}
			}
			h, e := openHost(t.TempDir(), py, sources)
			must(t, e)
			raw, e := read[obj](filepath.Join(dir, "workflow.json"))
			must(t, e)
			f, e := h.newFlow("", raw)
			must(t, e)
			issues, e := h.publish(context.Background(), &f, "external")
			must(t, e)
			if len(issues) != 0 {
				t.Fatal(issues)
			}
			must(t, h.save(&f))
			tr := start(t, h, f, "serial", nil)
			if len(tr.Visits) < 2 || tr.Visits[1].Route != "yes" {
				t.Fatalf("%.1450s", bytesOf(tr))
			}
			switch name {
			case "composed-basic":
				tr = answer(t, h, tr, "decision", "no")
				tr, e = h.update(context.Background(), tr.ID, Command{Action: "answer", Task: todo(t, tr, "parameters").Task, Values: obj{"scale": 0.25}})
				must(t, e)
				if tr.Visits[3].Route != "no" {
					t.Fatal(tr.Visits[3])
				}
			case "desktop-mvc":
				view := dict(tr.Visits[1].Result["view"])
				_, e = h.asset(text(view["value"]))
				must(t, e)
				if dict(list(tr.Visits[2].Result["calls"])[0])["cached"] != true {
					t.Fatal("expected cache")
				}
				tr = answer(t, h, tr, "decision", "no")
			case "code-export-standalone":
				if len(list(tr.Visits[1].Result["views"])) != 3 {
					t.Fatal("missing presentation")
				}
			}
			if tr.Status != "escalated" {
				t.Fatal(tr.Status)
			}
			t.Log(name, tr.Visits[1].Reason, tr.Status)
			for _, src := range sources {
				h.exportable[src.Name] = true
			}
			answer := map[string]string{"composed-basic": "no test\n{\"scale\":0.25}\n", "desktop-mvc": "no test\n"}[name]
			checkPythonZip(t, h, tr, "serial", answer, "escalated")
		})
	}
}
func TestD2ImagesAndFailureClasses(t *testing.T) {
	h, f := fixture(t)
	s := benchSource()
	s.Root = t.TempDir()
	code := `def show(form):
    import node_sdk
    a = node_sdk.save_file(bytes.fromhex("89504e470d0a1a0a01"))
    b = node_sdk.save_file(bytes.fromhex("89504e470d0a1a0a02"))
    return [a,[a,b],dict(images=[a,b]),dict(images=["x"])][form]
`
	must(t, os.WriteFile(filepath.Join(s.Root, "meter.py"), []byte(code), 0600))
	h2, e := openHost(t.TempDir(), h.python, []Source{{s.Name, s.Root, s.Module, []string{"show"}, nil}})
	must(t, e)
	var key string
	for i := 0; i < 4; i++ {
		call := obj{"project": s.Name, "module": "meter", "interface": "show", "arguments": obj{"form": obj{"lit": i}}, "view": "image"}
		src, e := h2.sourcesFor([]Binding{{"img", "present", call}})
		must(t, e)
		r, _, e := h2.call(context.Background(), src, "r", "img", obj{"action": "execute", "slots": obj{"present": call}}, nil)
		if i == 3 {
			if e == nil {
				t.Fatal("invalid digest")
			}
			continue
		}
		must(t, e)
		val := dict(r["view"])["value"]
		if i == 0 {
			key = text(val)
		} else if len(list(val)) != 2 || list(val)[0] != key {
			t.Fatal(val)
		}
	}
	serve := func(k, name, want string) {
		req := httptest.NewRequest("GET", "http://localhost:9317/api/files/"+k+"?name="+name, nil)
		w := httptest.NewRecorder()
		h2.handler(t.TempDir()).ServeHTTP(w, req)
		if w.Code != 200 || w.Header().Get("Content-Disposition") != want || w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal(name, w.Code, w.Header())
		}
	}
	serve(key, "plot.PNG", "inline")
	for _, bad := range []string{"plot.svg", "doc.html", "plot.XML", "plot.png.exe", "spoof.jpg"} {
		serve(key, bad, "attachment")
	}
	data := []byte("<svg onload='bad()'></svg>")
	must(t, h2.putFile(hash(data), data))
	serve(hash(data), "spoof.png", "attachment")
	tr := start(t, h, f, "serial", obj{"temperature": float64(-1)})
	if !strings.HasPrefix(todo(t, tr, "failure").Reason, "execution/exception") {
		t.Fatal(tr.Visits)
	}
	// 缺失出口是分支失败，不能制造人工异常待办。
	j, e := h.begin(context.Background(), f, Command{Mode: "manual", Release: f.Releases[0].ID})
	must(t, e)
	j.Queue = []Step{{"temperature", ""}}
	visits, e := j.dispatch(1)
	must(t, e)
	must(t, j.finish(visits[0], "missing", ""))
	must(t, h.drive(context.Background(), j))
	if j.Status != "failed" || visits[0].Reason != "route/no-successor" || visits[0].Task != "" {
		t.Fatal(visits[0])
	}
	t.Log("single/list/images object, inline allowlist + spoof blocked, execution/exception held, route/no-successor closed")
}

func checkPythonZip(t *testing.T, h *Host, tr Trace, mode, answers, status string) {
	t.Helper()
	files, e := h.codePackage(tr.ID)
	must(t, e)
	body, e := h.distribute(tr.ID, files)
	must(t, e)
	pub, _, e := h.signer()
	must(t, e)
	if !ed25519.Verify(pub, files["manifest.json"], files["manifest.sig"]) {
		t.Fatal("missing SDK signature")
	}
	z, e := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	must(t, e)
	dst := t.TempDir()
	for _, item := range z.File {
		if !filepath.IsLocal(item.Name) || strings.HasSuffix(item.Name, ".exe") {
			t.Fatal(item.Name)
		}
		file := filepath.Join(dst, item.Name)
		must(t, os.MkdirAll(filepath.Dir(file), 0700))
		stream, err := item.Open()
		must(t, err)
		data, err := io.ReadAll(stream)
		must(t, err)
		stream.Close()
		must(t, os.WriteFile(file, data, 0600))
	}
	cmd := exec.Command(h.python, "-X", "utf8", "flow.py", "--mode", mode, "--max-parallel", "2")
	cmd.Dir = dst
	cmd.Stdin = strings.NewReader(answers)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("offline %s %v", out, err)
	}
	result, err := read[obj](filepath.Join(dst, "result.json"))
	must(t, err)
	if result["Status"] != status || result["Digest"] != tr.Digest {
		t.Fatal(result["Status"])
	}
	for i, v := range list(result["Visits"]) {
		if i >= len(tr.Visits) {
			break
		}
		got := dict(v)
		want := tr.Visits[i]
		if got["Node"] != want.Node || want.Route != "" && (got["Route"] != want.Route || string(bytesOf(got["Result"])) != string(bytesOf(want.Result))) {
			t.Fatalf("offline mismatch %v %v", got, want)
		}
	}
	t.Log("SDK signed ZIP, independent Python", mode, status)
}

func TestD2InitialImportAndCAS(t *testing.T) {
	dir := t.TempDir()
	py, err := exec.LookPath("python")
	must(t, err)
	h, err := openWithPreset(dir, py, nil, "bench/allow.json")
	must(t, err)
	f, err := h.example()
	must(t, err)
	h, err = openWithPreset(dir, py, nil, "preset-removed.json")
	must(t, err)
	if len(h.businesses()) != 1 {
		t.Fatal("missing preset")
	}
	pending := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func(copy Flow) { pending <- h.save(&copy) }(f)
	}
	if (<-pending == nil) == (<-pending == nil) {
		t.Fatal("expected exactly one commit")
	}
	if h.putFile(hash([]byte("a")), []byte("b")) == nil {
		t.Fatal("accepted bad attachment")
	}
	t.Log("preset imported once, one concurrent commit, content mismatch blocked")
}
