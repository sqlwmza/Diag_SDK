package main

import (
	"context"
	"crypto/sha256"
	"designsoft.dev/sdk/catalog"
	"designsoft.dev/sdk/codegen"
	sdk "designsoft.dev/sdk/studiobridge"
	"designsoft.dev/sdk/target"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

//go:embed bridge.py
var bridge string

type Source struct {
	Name    string   `json:"name"`
	Root    string   `json:"root,omitempty"`
	Module  string   `json:"module"`
	Exports []string `json:"exports"`
	Include []string `json:"include,omitempty"`
}
type Binding struct {
	Node string `json:"node"`
	Slot string `json:"slot"`
	Call obj    `json:"call"`
}
type Probe struct {
	Pins      map[string]string `json:"pins,omitempty"`
	Signature string            `json:"signature"`
	Defaults  obj               `json:"defaults"`
	Required  []string          `json:"required"`
}
type FileSet map[string][]byte

var ident = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]*$")
var inputName = regexp.MustCompile("^[A-Za-z_][A-Za-z0-9_]*$")

func validModule(name string) bool {
	for _, part := range strings.Split(name, ".") {
		if !ident.MatchString(part) || part == "node_sdk" {
			return false
		}
	}
	return true
}
func moduleFile(module string) string { return strings.ReplaceAll(module, ".", "/") + ".py" }

var digestID = regexp.MustCompile("^[a-f0-9]{64}$")

func (h *Host) discover() []obj {
	out := []obj{}
	for _, s := range h.authorized() {
		d, err := catalog.DiscoverPython(s.Root)
		var available []string
		for _, c := range d.Candidates {
			if strings.ReplaceAll(c.Module, "/", ".") == s.Module && slices.Contains(s.Exports, c.Name) {
				available = append(available, c.Name)
			}
		}
		_, e := os.Stat(filepath.Join(s.Root, moduleFile(s.Module)))
		out = append(out, obj{"name": s.Name, "module": s.Module, "exports": s.Exports, "found": available, "healthy": err == nil && e == nil})
	}
	return out
}
func (h *Host) permission(call obj) (Source, error) {
	project, module, name := text(call["project"]), text(call["module"]), text(call["interface"])
	for _, s := range h.authorized() {
		if s.Name == project && s.Module == module && slices.Contains(s.Exports, name) {
			return s, nil
		}
	}
	return Source{}, fmt.Errorf("接口未授权 %s / %s / %s", project, module, name)
}
func collectInputs(items []any) (map[string]bool, error) {
	names := map[string]bool{}
	for _, v := range items {
		k := text(dict(v)["name"])
		if !inputName.MatchString(k) || !validKey(k) || names[k] {
			return nil, fmt.Errorf("参数名称不合法或重复 %q", k)
		}
		names[k] = true
	}
	return names, nil
}
func checkArg(raw any, inputs, params map[string]bool, previous, present bool) error {
	v := dict(raw)
	if _, ok := v["lit"]; ok {
		return nil
	}
	if a, ok := v["items"].([]any); ok {
		for _, child := range a {
			if err := checkArg(child, inputs, params, previous, present); err != nil {
				return err
			}
		}
		return nil
	}
	if f, ok := v["fields"].(obj); ok {
		for _, child := range f {
			if err := checkArg(child, inputs, params, previous, present); err != nil {
				return err
			}
		}
		return nil
	}
	key := text(v["name"])
	switch text(v["source"]) {
	case "input":
		if inputs[key] {
			return nil
		}
	case "parameter":
		if params[key] {
			return nil
		}
	case "previous":
		if previous {
			return nil
		}
	case "presentation":
		if present {
			return nil
		}
	}
	return fmt.Errorf("无效参数来源 %s %s", text(v["source"]), key)
}
func startNode(p sdk.Process) sdk.Node {
	for _, n := range p.Graph.Nodes {
		if n.Kind == "start" {
			return n
		}
	}
	return sdk.Node{}
}
func (h *Host) bindings(p sdk.Process) ([]Binding, error) {
	first := startNode(p)
	input, err := collectInputs(list(cfg(first)["inputs"]))
	if err != nil {
		return nil, err
	}
	objects := map[string]obj{}
	var all []Binding
	for _, call := range list(dict(cfg(first)["slots"])["constructs"]) {
		c, e := h.resolve(dict(call))
		if e != nil {
			return nil, e
		}
		name := text(c["object"])
		if !ident.MatchString(name) || objects[name] != nil {
			return nil, fmt.Errorf("构造对象名无效或重复 %s", name)
		}
		if _, err := h.permission(c); err != nil {
			return nil, err
		}
		for _, a := range dict(c["arguments"]) {
			if err := checkArg(a, input, nil, false, false); err != nil {
				return nil, err
			}
		}
		objects[name] = c
		all = append(all, Binding{first.ID, "constructs", c})
	}
	for _, n := range p.Graph.Nodes {
		params, e := collectInputs(list(cfg(n)["runtimeInputs"]))
		if e != nil {
			return nil, e
		}
		slots := dict(cfg(n)["slots"])
		if cfg(n)["slots"] != nil && slots == nil {
			return nil, fmt.Errorf("%s 槽位应为对象", n.Title)
		}
		if slots["constructs"] != nil && len(list(slots["constructs"])) == 0 {
			return nil, fmt.Errorf("%s 构造槽应为非空数组", n.Title)
		}
		for k := range slots {
			if !((n.Kind == "start" && slices.Contains([]string{"constructs", "fetch", "process"}, k)) || (n.Kind == "investigation" && slices.Contains([]string{"fetch", "process", "present", "decide"}, k))) {
				return nil, fmt.Errorf("%s 不支持 %s 槽", n.Title, k)
			}
		}
		prev, shown := false, false
		for _, slot := range []string{"fetch", "process", "present", "decide"} {
			c, e := h.resolve(dict(slots[slot]))
			if e != nil {
				return nil, e
			}
			if slots[slot] != nil && c == nil {
				return nil, fmt.Errorf("%s %s 槽配置无效", n.Title, slot)
			}
			if val, ok := c["useCache"]; ok {
				if _, ok := val.(bool); !ok || slot != "fetch" {
					return nil, fmt.Errorf("%s 仅拉取槽允许布尔缓存开关", n.Title)
				}
			}
			if c["arguments"] != nil && dict(c["arguments"]) == nil {
				return nil, fmt.Errorf("%s %s 实参应为对象", n.Title, slot)
			}
			if c["human"] == true && (slot != "decide" || text(c["interface"]) != "" || text(c["function"]) != "") {
				return nil, fmt.Errorf("%s 人工判断与接口不得同时配置", n.Title)
			}
			if len(c) == 0 {
				continue
			}
			if slot == "decide" && c["human"] == true {
				continue
			}
			if _, err := h.permission(c); err != nil {
				return nil, fmt.Errorf("%s · %s · %w", n.Title, slot, err)
			}
			ref := text(c["object"])
			iface := text(c["interface"])
			if ref != "" {
				ctor := objects[ref]
				if ctor == nil || (dict(ctor["_contract"])["kind"] == "constructor" && !strings.HasPrefix(iface, text(ctor["interface"])+".")) || ctor["project"] != c["project"] || ctor["module"] != c["module"] || !strings.Contains(iface, ".") {
					return nil, fmt.Errorf("方法与构造对象不匹配 %s", ref)
				}
			} else if dict(c["_contract"])["kind"] == "instance_method" {
				return nil, errors.New("方法须绑定已构造对象")
			}
			if slot == "present" {
				if !slices.Contains([]string{"line", "metrics", "image", "table", "text"}, text(c["view"])) {
					return nil, errors.New("请选择展示样式")
				}
			} else if text(c["view"]) != "" {
				return nil, errors.New("只允许展示槽指定样式")
			}
			for _, a := range dict(c["arguments"]) {
				if err := checkArg(a, input, params, prev, slot == "decide" && shown); err != nil {
					return nil, fmt.Errorf("%s · %s · %w", n.Title, slot, err)
				}
			}
			if slot == "process" || slot == "fetch" {
				prev = true
			}
			if slot == "present" {
				shown = true
			}
			all = append(all, Binding{n.ID, slot, c})
		}
	}
	return all, nil
}
func scope(project string) string { return "p" + hash([]byte(project))[:20] }
func (h *Host) sourcesFor(calls []Binding) (FileSet, error) {
	files := FileSet{}
	seen := map[string]bool{}
	for _, b := range calls {
		src, e := h.permission(b.Call)
		if e != nil {
			return nil, e
		}
		if seen[src.Name+"."+src.Module] {
			continue
		}
		seen[src.Name+"."+src.Module] = true
		if !validModule(src.Module) || src.Module == "node_sdk" {
			return nil, errors.New("模块名称不合法")
		}
		names := append([]string{moduleFile(src.Module)}, src.Include...)
		root, e := filepath.Abs(src.Root)
		if e != nil {
			return nil, e
		}
		root, e = filepath.EvalSymlinks(root)
		if e != nil {
			return nil, e
		}
		project, e := h.project(src.Name)
		if e != nil {
			return nil, e
		}
		c := target.Config{Project: project.ID, Revision: "inspect", Root: root, Python: project.Python, Inputs: names}
		prefix := scope(src.Name) + "/"
		pin, e := target.Pin(c)
		if e != nil {
			return nil, fmt.Errorf("无法锁定授权工程 %s", src.Name)
		}
		for _, name := range names {
			if !filepath.IsLocal(name) || filepath.ToSlash(filepath.Clean(name)) != name || strings.ContainsAny(name, ":\\") || slices.Contains([]string{"visit.json", "objects.bin", "after.bin", "files", "uploads", "generated"}, strings.Split(name, "/")[0]) {
				return nil, fmt.Errorf("依赖路径冲突 %s", name)
			}
			data, e := os.ReadFile(filepath.Join(root, name))
			if e != nil {
				return nil, e
			}
			files[prefix+name] = data
		}
		if after, e := target.Pin(c); e != nil || after != pin {
			return nil, target.ErrDrift
		}
	}
	for _, binding := range calls {
		if want := text(binding.Call["_content"]); want != "" {
			src, e := h.permission(binding.Call)
			if e != nil {
				return nil, e
			}
			subset := FileSet{}
			for _, file := range append([]string{moduleFile(src.Module)}, src.Include...) {
				key := scope(src.Name) + "/" + file
				subset[key] = files[key]
			}
			if hash(bytesOf(subset)) != want {
				return nil, catalog.ErrDrift
			}
		}
	}
	return files, nil
}
func hash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func (h *Host) call(ctx context.Context, src FileSet, rev, nid string, req obj, state []byte) (obj, []byte, error) {
	dir, e := os.MkdirTemp(h.dir, "task-")
	if e != nil {
		return nil, nil, e
	}
	defer os.RemoveAll(dir)
	dir, e = filepath.EvalSymlinks(dir)
	if e != nil {
		return nil, nil, e
	}
	targets := obj{}
	var python string
	for _, b := range h.businesses() {
		for name := range src {
			if strings.HasPrefix(name, scope(b.Name)+"/") {
				targets[b.Name] = obj{"folder": scope(b.Name), "python": b.Python}
				if python == "" {
					python = b.Python
				}
				break
			}
		}
	}
	if len(targets) == 0 {
		python = h.python
	} else {
		req["targets"] = targets
	}
	c := target.Config{Project: "diag", Root: dir, Python: python, Revision: rev}
	put := func(name string, b []byte) error {
		if !filepath.IsLocal(name) {
			return errors.New("路径不合法")
		}
		c.Inputs = append(c.Inputs, name)
		file := filepath.Join(dir, name)
		if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
			return e
		}
		return os.WriteFile(file, b, 0600)
	}
	for k, v := range src {
		if e = put(k, v); e != nil {
			return nil, nil, e
		}
	}
	uploaded := map[string]bool{}
	for _, data := range []obj{dict(req["input"]), dict(req["parameter"])} {
		for _, v := range data {
			d := text(dict(v)["hash"])
			if digestID.MatchString(d) && !uploaded[d] {
				b, err := h.asset(d)
				if err != nil {
					return nil, nil, err
				}
				if err = put("uploads/"+d, b); err != nil {
					return nil, nil, err
				}
				uploaded[d] = true
			}
		}
	}
	if e = put("visit.json", bytesOf(req)); e != nil {
		return nil, nil, e
	}
	if len(state) > 0 {
		if e = put("objects.bin", state); e != nil {
			return nil, nil, e
		}
	}
	pin, e := target.Pin(c)
	if e != nil {
		return nil, nil, e
	}
	m, e := target.Install(c, pin, "generated", codegen.Result{Source: bridge, Mapping: []codegen.SourceLocation{{NodeID: nid, Line: strings.Count(strings.Split(bridge, "def execute():")[0], "\n") + 1}}})
	if e != nil {
		return nil, nil, e
	}
	out, e := target.RunPython(ctx, c, m, 120*time.Second)
	if e != nil {
		return nil, nil, e
	}
	var answer obj
	if e = json.Unmarshal(out, &answer); e != nil {
		return nil, nil, e
	}
	if msg := text(answer["error"]); msg != "" {
		return nil, nil, fmt.Errorf("%s · %s", nid, msg)
	}
	if req["action"] == "probe" {
		return answer, nil, nil
	}
	fresh, e := os.ReadFile(filepath.Join(dir, "after.bin"))
	if e != nil {
		return nil, nil, e
	}
	assets, _ := os.ReadDir(filepath.Join(dir, "files"))
	for _, a := range assets {
		if !digestID.MatchString(a.Name()) || a.Type()&os.ModeSymlink != 0 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, "files", a.Name()))
		if err != nil || hash(b) != a.Name() {
			return nil, nil, errors.New("展示文件校验失败")
		}
		if err = h.putFile(a.Name(), b); err != nil {
			return nil, nil, err
		}
	}
	return answer, fresh, nil
}
func (h *Host) probe(ctx context.Context, p sdk.Process, rev string) (Probe, FileSet, error) {
	calls, e := h.bindings(p)
	if e != nil || len(calls) == 0 {
		return Probe{}, nil, e
	}
	src, e := h.sourcesFor(calls)
	if e != nil {
		return Probe{}, nil, e
	}
	r, _, e := h.call(ctx, src, rev, p.Graph.ID, obj{"action": "probe", "calls": calls}, nil)
	if e != nil {
		return Probe{}, nil, e
	}
	result := cast[Probe](r)
	result.Pins = map[string]string{}
	for _, call := range calls {
		name := text(call.Call["project"])
		if result.Pins[name] != "" {
			continue
		}
		pin, err := h.projectPin(name)
		if err != nil {
			return Probe{}, nil, err
		}
		result.Pins[name] = pin
	}
	return result, src, nil
}

// 版本只保存授权环境摘要，避免工程重名或撤销后错误沿用旧的对象快照。
func (h *Host) projectPin(name string) (string, error) {
	b, e := h.project(name)
	if e != nil {
		return "", e
	}
	p, env := b.sdk()
	exe, e := os.ReadFile(b.Python)
	if e != nil {
		return "", e
	}
	return hash(bytesOf([]string{catalog.Lock(p, env).Digest, hash(exe)})), nil
}
func (h *Host) checkPins(pins map[string]string) error {
	for name, want := range pins {
		got, e := h.projectPin(name)
		if e != nil || got != want {
			return fmt.Errorf("signature/changed · %s 授权环境变化，请重新发布", name)
		}
	}
	return nil
}
