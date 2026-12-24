package main

import (
	"crypto/rand"
	"designsoft.dev/sdk/model"
	sdk "designsoft.dev/sdk/studiobridge"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

type obj = map[string]any

func uid() string {
	var v [12]byte
	if _, e := rand.Read(v[:]); e != nil {
		panic(e)
	}
	return "d" + hex.EncodeToString(v[:])
}
func bytesOf(v any) []byte {
	b, e := json.Marshal(v)
	if e != nil {
		panic(e)
	}
	return b
}
func cast[T any](v any) T {
	var t T
	if e := json.Unmarshal(bytesOf(v), &t); e != nil {
		panic(e)
	}
	return t
}
func text(v any) string { s, _ := v.(string); return s }
func dict(v any) obj    { x, _ := v.(map[string]any); return x }
func list(v any) []any  { x, _ := v.([]any); return x }

type typeSpec struct {
	Key      string      `json:"key"`
	Name     string      `json:"name"`
	Fields   []sdk.Field `json:"fields"`
	Ports    []obj       `json:"ports"`
	Multiple bool        `json:"multiple"`
}
type Profile struct {
	Types  []typeSpec `json:"types"`
	Policy sdk.Policy `json:"policy"`
}

// 诊断产品仅声明业务字典。前端和宿主使用同一份策略，客户端不可自授连接许可。
func profile() Profile {
	p := Profile{Policy: sdk.Policy{Version: 1}}
	targets := map[string][]string{}
	add := func(k, title, detail, allowed string, many bool) {
		spec := typeSpec{Key: k, Name: title, Fields: []sdk.Field{}, Multiple: many}
		field := func(key, name string, required bool) {
			spec.Fields = append(spec.Fields, sdk.Field{Key: key, Label: name, Category: "配置", Schema: obj{"type": "text", "required": required}, Value: ""})
		}
		if detail != "" {
			field("detail", detail, k != "category")
		}
		if k == "investigation" {
			field("observation", "观察对象", true)
			field("acquisition", "取数方式", true)
			field("assessment", "判定依据", true)
		}
		port := func(id, name, dir string) {
			spec.Ports = append(spec.Ports, obj{"id": id, "label": name, "kind": "exec", "direction": dir})
		}
		if k != "start" {
			port("in", "进入", "in")
		}
		if k == "investigation" {
			port("yes", "是", "out")
			port("no", "否", "out")
		} else if allowed != "" {
			port("default", "后继", "out")
		}
		targets[k] = strings.Fields(allowed)
		p.Types = append(p.Types, spec)
	}
	const paths = "category investigation"
	add("start", "开始", "", paths, true)
	add("category", "分类", "分流说明", paths, true)
	add("investigation", "排查", "排查说明", paths+" investigationAction conclusion jump escalation", true)
	add("investigationAction", "排查动作", "操作步骤", paths, false)
	add("conclusion", "结论", "", "remediation jump escalation", false)
	add("remediation", "处置措施", "操作步骤", "remediation problemSolved jump escalation", false)
	add("jump", "跳转", "转交链接", paths+" investigationAction conclusion remediation jump problemSolved escalation", false)
	add("problemSolved", "问题解决", "", "", false)
	add("escalation", "上升", "", "", false)
	for _, a := range p.Types {
		for _, b := range p.Types {
			state := "deny"
			if slices.Contains(targets[a.Key], b.Key) {
				state = "allow"
			}
			p.Policy.Rules = append(p.Policy.Rules, sdk.ConnectionRule{From: a.Key, To: b.Key, State: state})
		}
		if len(targets[a.Key]) == 0 {
			continue
		}
		r := sdk.ConnectionRule{From: a.Key, To: "category:诊断", State: "allow", TargetPort: "in", Required: true}
		if !a.Multiple {
			r.Max = 1
		}
		if a.Key != "investigation" {
			r.SourcePort = "default"
		}
		p.Policy.Rules = append(p.Policy.Rules, r)
	}
	return p
}

var vocabulary = profile()

func spec(kind string) (typeSpec, bool) {
	for _, x := range vocabulary.Types {
		if x.Key == kind {
			return x, true
		}
	}
	return typeSpec{}, false
}
func node(id, kind, title string, x, y float64) sdk.Node {
	n := sdk.Node{ID: id, Kind: kind, Title: title, Meta: obj{"operation": kind, "category": "诊断", "definitionId": "diag." + kind, "version": "1"}}
	n.Position.X = x
	n.Position.Y = y
	if typ, ok := spec(kind); ok {
		n.Ports = bytesOf(typ.Ports)
	}
	return n
}
func emptyFlow(id, name string) sdk.Process {
	return sdk.Process{Graph: sdk.Graph{ID: id, Name: name, Direction: "LR", Nodes: []sdk.Node{node("start", "start", "开始", 55, 150)}, Edges: []sdk.Edge{}}, Fields: map[string][]sdk.Field{"start": {}}}
}
func (p *Profile) canonical(x *sdk.Process) error {
	if len(x.Graph.Nodes) > 600 || len(x.Graph.Edges) > 2400 {
		return fmt.Errorf("流程超过单图容量")
	}
	values := map[string][]sdk.Field{}
	for i, raw := range x.Graph.Nodes {
		typ, ok := spec(raw.Kind)
		if !ok || len(raw.Subflow) > 0 || !validKey(raw.ID) {
			return fmt.Errorf("无效节点 %q 或不支持的组合类型", raw.ID)
		}
		n := node(raw.ID, raw.Kind, raw.Title, raw.Position.X, raw.Position.Y)
		if cfg := dict(raw.Meta["diag"]); cfg != nil {
			cfg2 := obj{}
			for _, key := range []string{"inputs", "runtimeInputs", "slots", "attachments", "detail", "parked"} {
				if v, ok := cfg[key]; ok {
					cfg2[key] = v
				}
			}
			n.Meta["diag"] = cfg2
		}
		x.Graph.Nodes[i] = n
		fields := slices.Clone(typ.Fields)
		for j := range fields {
			for _, f := range x.Fields[n.ID] {
				if f.Key == fields[j].Key {
					fields[j].Value = text(f.Value)
				}
			}
		}
		if c := cfg(n); c != nil {
			for _, field := range fields {
				if field.Key == "detail" {
					delete(c, "detail")
				}
			}
		}
		values[n.ID] = fields
	}
	x.Fields = values
	if x.Graph.Edges == nil {
		x.Graph.Edges = []sdk.Edge{}
	}
	for i := range x.Graph.Edges {
		e := &x.Graph.Edges[i]
		if !validKey(e.ID) || (e.Kind != "" && e.Kind != "exec") {
			return fmt.Errorf("只接受诊断控制流")
		}
		e.Kind = "exec"
		switch e.SourcePort {
		case "yes":
			e.Label = "是"
		case "no":
			e.Label = "否"
		default:
			e.Label = ""
		}
	}
	return nil
}
func validKey(s string) bool {
	return s != "" && len(s) < 256 && s != "constructor" && s != "prototype" && s != "__proto__" && !strings.ContainsAny(s, "\x00/\\")
}
func decodeDraft(raw []byte, id string) (sdk.Process, error) {
	d, e := sdk.Decode(raw)
	if e != nil {
		return sdk.Process{}, e
	}
	if d.ProjectID != id || len(d.Processes) != 1 || d.Processes[0].Graph.ID != id {
		return sdk.Process{}, fmt.Errorf("工程或流程身份不匹配")
	}
	p := d.Processes[0]
	return p, vocabulary.canonical(&p)
}
func cfg(n sdk.Node) obj { return dict(n.Meta["diag"]) }
func lookup(p sdk.Process, id string) sdk.Node {
	for _, n := range p.Graph.Nodes {
		if n.ID == id {
			return n
		}
	}
	return sdk.Node{}
}
func next(p sdk.Process, id, port string) []string {
	var out []string
	for _, e := range p.Graph.Edges {
		if e.Source == id && (port == "" || port == e.SourcePort) {
			out = append(out, e.Target)
		}
	}
	return out
}
func validate(p sdk.Process, version string) (model.Revision, []sdk.Issue) {
	g := p.Graph
	m := model.Revision{ProjectID: g.ID, ID: version}
	blocks, _ := sdk.PolicyIssues(g, vocabulary.Policy)
	issues := append([]sdk.Issue{}, blocks...)
	problem := func(id, code, msg string) {
		issues = append(issues, sdk.Issue{ProcessID: g.ID, NodeID: id, Code: code, Message: msg})
	}
	var roots, ends []string
	fwd, rev := map[string][]string{}, map[string][]string{}
	for _, n := range g.Nodes {
		label := strings.TrimSpace(n.Title)
		if n.Kind == "start" {
			roots = append(roots, n.ID)
			if label == "" {
				label = "开始"
			}
		}
		if terminal(n.Kind) {
			ends = append(ends, n.ID)
		}
		m.Elements = append(m.Elements, model.Element{ID: n.ID, Kind: model.Action, Name: label, Attributes: obj{"kind": n.Kind, "fields": cast[[]any](p.Fields[n.ID]), "diag": cfg(n), "orderedSuccessors": cast[[]any](next(p, n.ID, ""))}})
		m.Layouts = append(m.Layouts, model.Layout{ViewID: g.ID, ElementID: n.ID, X: n.Position.X, Y: n.Position.Y})
		for _, f := range p.Fields[n.ID] {
			if f.Schema["required"] == true && strings.TrimSpace(text(f.Value)) == "" {
				problem(n.ID, "required", "请填写"+f.Label)
			}
		}
		if n.Kind == "category" && len(next(p, n.ID, "")) < 2 {
			problem(n.ID, "options", "分类至少需要两个选项")
		}
	}
	pairs := map[[3]string]bool{}
	for _, e := range g.Edges {
		m.Relations = append(m.Relations, model.Relation{ID: e.ID, Kind: model.Succession, SourceID: e.Source, TargetID: e.Target, Guard: e.SourcePort})
		if e.Source == e.Target {
			problem(e.Source, "self", "节点不能自连")
		}
		if lookup(p, e.Source).Kind == "investigation" && e.SourcePort != "yes" && e.SourcePort != "no" {
			problem(e.Source, "branch", "排查出口必须是「是」或「否」")
		}
		pair := [3]string{e.Source, e.SourcePort, e.Target}
		if pairs[pair] {
			problem(e.Source, "duplicate", "同一出口与目标重复连接")
		}
		pairs[pair] = true
		fwd[e.Source] = append(fwd[e.Source], e.Target)
		rev[e.Target] = append(rev[e.Target], e.Source)
	}
	for _, i := range m.Validate() {
		id := i.ElementID
		if id == "" {
			for _, e := range g.Edges {
				if e.ID == i.RelationID {
					id = e.Source
				}
			}
		}
		problem(id, i.Code, i.Message)
	}
	if len(roots) != 1 {
		problem("", "entry", "全图必须有且只有一个开始节点")
	}
	if len(ends) == 0 {
		problem("", "end", "缺少问题解决或上升节点")
	}
	reach := func(queue []string, paths map[string][]string) map[string]bool {
		seen := map[string]bool{}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			if !seen[cur] {
				seen[cur] = true
				queue = append(queue, paths[cur]...)
			}
		}
		return seen
	}
	from, to := reach(roots, fwd), reach(ends, rev)
	for _, n := range g.Nodes {
		if !from[n.ID] {
			problem(n.ID, "unreachable", "从开始节点不可达")
		} else if !to[n.ID] {
			problem(n.ID, "dead_end", "此路径无法到达诊断终点")
		}
	}
	return m, issues
}
func terminal(k string) bool { return k == "problemSolved" || k == "escalation" }

// 仅处理公开的文档交换格式，不装载旧运行器和旧实例。
func importFlow(raw obj, id string) (sdk.Process, error) {
	if raw["processes"] != nil {
		d, e := sdk.Decode(bytesOf(raw))
		if e != nil || len(d.Processes) != 1 {
			return sdk.Process{}, fmt.Errorf("需要单流程 Studio 草稿")
		}
		p := d.Processes[0]
		p.Graph.ID = id
		return p, vocabulary.canonical(&p)
	}
	flow := raw
	var bindings, positions obj
	if raw["format"] == float64(2) {
		flow = dict(raw["flow"])
		bindings = dict(dict(raw["bindings"])["nodes"])
		positions = dict(dict(raw["presentation"])["nodes"])
	}
	if flow["format"] != float64(1) || flow["nodes"] == nil || flow["edges"] == nil {
		return sdk.Process{}, fmt.Errorf("需要 Diag v1 / v2 或 StudioDraft")
	}
	if flow["composition"] != nil {
		var err error
		flow, err = translateOperation(flow)
		if err != nil {
			return sdk.Process{}, err
		}
	}
	p := emptyFlow(id, text(flow["name"]))
	p.Graph.Nodes = nil
	unplaced := map[string]bool{}
	for _, row := range list(flow["nodes"]) {
		x := dict(row)
		key := text(x["id"])
		kind := text(x["kind"])
		for _, obsolete := range []string{"composition", "binding", "operation", "pipeline", "dataPreparation", "method", "outputs"} {
			if x[obsolete] != nil {
				return p, fmt.Errorf("不支持已停用配置 %s", obsolete)
			}
		}
		pos := dict(x["position"])
		if pos == nil {
			pos = dict(dict(positions[key])["position"])
		}
		a, hasX := pos["x"].(float64)
		b, hasY := pos["y"].(float64)
		if !hasX || !hasY {
			unplaced[key] = true
		}
		n := node(key, kind, text(x["title"]), a, b)
		c := obj{}
		for _, k := range []string{"slots", "runtimeInputs", "inputs", "attachments"} {
			if v := x[k]; v != nil {
				c[k] = v
			}
			if v := dict(bindings[key])[k]; v != nil {
				c[k] = v
			}
		}
		if kind != "investigation" && dict(x["fields"]) != nil {
			c["parked"] = x["fields"]
		}
		if x["detail"] != nil {
			c["detail"] = x["detail"]
		}
		n.Meta["diag"] = c
		p.Graph.Nodes = append(p.Graph.Nodes, n)
		p.Fields[key] = []sdk.Field{{Key: "detail", Value: x["detail"]}}
		for k, v := range dict(x["fields"]) {
			p.Fields[key] = append(p.Fields[key], sdk.Field{Key: k, Value: v})
		}
	}
	edges := list(flow["edges"])
	order := func(v any) float64 {
		f, ok := dict(v)["order"].(float64)
		if !ok {
			return 1.7976931348623157e308
		}
		return f
	}
	sort.SliceStable(edges, func(i, j int) bool { return order(edges[i]) < order(edges[j]) })
	for _, row := range edges {
		e := dict(row)
		port := text(e["branch"])
		if port == "" {
			port = "default"
		}
		p.Graph.Edges = append(p.Graph.Edges, sdk.Edge{ID: text(e["id"]), Source: text(e["from"]), SourcePort: port, Target: text(e["to"]), TargetPort: "in", Kind: "exec"})
	}
	if err := vocabulary.canonical(&p); err != nil {
		return p, err
	}
	if len(unplaced) > 0 {
		placeImportedNodes(&p.Graph, unplaced)
	}
	return p, nil
}

// 保留已有位置。无坐标节点按拓扑分层放在右侧，环路按原文档顺序选起点。
func placeImportedNodes(g *sdk.Graph, missing map[string]bool) {
	left := 55.0
	for _, n := range g.Nodes {
		if !missing[n.ID] {
			left = max(left, n.Position.X+320)
		}
	}
	for len(missing) > 0 {
		blocked := map[string]bool{}
		for _, e := range g.Edges {
			if missing[e.Source] {
				blocked[e.Target] = true
			}
		}
		var layer []int
		first := -1
		for i, n := range g.Nodes {
			if missing[n.ID] {
				if first < 0 {
					first = i
				}
				if !blocked[n.ID] {
					layer = append(layer, i)
				}
			}
		}
		if first < 0 {
			break
		}
		if len(layer) == 0 {
			layer = []int{first}
		}
		for row, i := range layer {
			n := &g.Nodes[i]
			n.Position.X, n.Position.Y = left, 100+float64(row)*200
			delete(missing, n.ID)
		}
		left += 320
	}
}

// Keep dormant authoring data through reversible type changes, never through publication.
func publication(p sdk.Process) sdk.Process {
	q := cast[sdk.Process](p)
	for _, n := range q.Graph.Nodes {
		d := cfg(n)
		delete(d, "parked")
		if n.Kind != "start" {
			delete(d, "inputs")
		}
		if n.Kind != "start" && n.Kind != "investigation" {
			delete(d, "slots")
			delete(d, "runtimeInputs")
		}
	}
	return q
}

// 早期交换格式的无资源单调用可以无损降为构造槽和处理槽，拒绝静默丢弃复杂编排。
func translateOperation(raw obj) (obj, error) {
	flow := cast[obj](raw)
	x := dict(flow["composition"])
	fail := fmt.Errorf("仅支持无资源、无额外参数的单调用对象投影")
	if len(list(x["resources"])) != 0 || len(list(x["operations"])) != 1 {
		return nil, fail
	}
	op := dict(list(x["operations"])[0])
	if len(list(op["calls"])) != 1 || len(list(op["parameters"])) != 0 {
		return nil, fail
	}
	call := dict(list(op["calls"])[0])
	if dict(call["target"])["source"] != "object" || dict(op["decision"])["result"] == nil {
		return nil, fail
	}
	call["object"] = dict(call["target"])["name"]
	call["projection"] = obj{"id": call["id"], "presentation": op["presentation"], "decision": op["decision"]}
	var constructors []any
	for _, v := range list(x["objects"]) {
		c := dict(v)
		c["object"] = c["id"]
		c["interface"] = c["function"]
		constructors = append(constructors, c)
	}
	used := false
	for _, v := range list(flow["nodes"]) {
		n := dict(v)
		if n["slots"] != nil {
			return nil, fail
		}
		if n["kind"] == "start" {
			n["slots"] = obj{"constructs": constructors}
		}
		if n["operation"] != nil {
			if n["operation"] != op["id"] || len(dict(n["operationArguments"])) > 0 {
				return nil, fail
			}
			delete(n, "operation")
			delete(n, "operationArguments")
			n["slots"] = obj{"process": call}
			used = true
		}
	}
	if !used {
		return nil, fail
	}
	return flow, nil
}
