package main

import (
	"context"
	"designsoft.dev/sdk/runstate"
	sdk "designsoft.dev/sdk/studiobridge"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

type Step struct{ Node, Parent string }
type Visit struct {
	Ended                                                                     string `json:",omitempty"`
	ID, Node, Parent, Title, Kind, Mode, Status, Task, Reason, Route, Started string
	Generation                                                                int
	Result                                                                    obj
	Current                                                                   bool
}

// 流程库和记录列表只读取摘要，不把历史输入和到访详情发往列表页。
type runSummary struct {
	ID, Flow, Name, Release, Digest, Mode, Status, Started, Ended string
	Initiator                                                     string
	ReleaseNumber                                                 int
	VisitCount                                                    int
}

// 旧记录没有缓存到访数，只统计数组长度，不反序列化结果和现场参数。
func (r *runSummary) UnmarshalJSON(data []byte) error {
	type summary runSummary
	if err := json.Unmarshal(data, (*summary)(r)); err != nil {
		return err
	}
	if r.VisitCount == 0 && r.ReleaseNumber == 0 {
		var old struct{ Visits []struct{} }
		if err := json.Unmarshal(data, &old); err != nil {
			return err
		}
		r.VisitCount = len(old.Visits)
	}
	return nil
}

type intervention struct {
	At, Visit, Mode, Action, Choice string
}

type Trace struct {
	Updated                                                      string `json:",omitempty"`
	Ended, Initiator                                             string `json:",omitempty"`
	ReleaseNumber, VisitCount                                    int
	ID, Flow, Name, Release, Digest, Mode, Status, Started, Note string
	Generation, Limit, Peak                                      int
	Inputs                                                       obj
	Visits                                                       []*Visit
	Actions                                                      []intervention `json:",omitempty"`
}
type Receipt struct {
	Job  runstate.Ticket
	Pin  string
	Data []byte
}
type Journey struct {
	Trace
	Process  sdk.Process
	Queue    []Step
	Source   FileSet
	Pins     map[string]string
	State    map[string][]byte
	Latest   string
	Retained obj
	Jobs     map[string]Receipt
}
type Command struct {
	Background                                          bool
	Action, Task, Choice, Reason, Target, Mode, Release string
	Values                                              obj
	Limit                                               int
}

func inputs(schema []any, data obj, probe Probe) (obj, error) {
	result := obj{}
	for _, s := range schema {
		f := dict(s)
		k := text(f["name"])
		v, ok := data[k]
		if !ok {
			v, ok = f["default"]
		}
		if !ok {
			v, ok = probe.Defaults[k]
		}
		if !ok || v == nil || v == "" {
			if f["required"] == true || slices.Contains(probe.Required, k) {
				return nil, fmt.Errorf("%s 为必填参数", k)
			}
			result[k] = nil
			continue
		}
		valid := true
		switch f["type"] {
		case "number", "integer":
			n, isNum := v.(float64)
			valid = isNum && (f["type"] != "integer" || float64(int64(n)) == n)
			if x, exists := f["min"].(float64); exists && n < x {
				valid = false
			}
			if x, exists := f["max"].(float64); exists && n > x {
				valid = false
			}
		case "boolean", "bool":
			_, valid = v.(bool)
		case "file":
			valid = digestID.MatchString(text(dict(v)["hash"]))
		case "text", "string", "datetime":
			_, valid = v.(string)
		case "list", "array":
			_, valid = v.([]any)
		case "object", "dict":
			_, valid = v.(obj)
		case "json", nil:
		default:
			valid = false
		}
		if !valid {
			return nil, fmt.Errorf("%s 类型或范围不符", k)
		}
		result[k] = v
	}
	return result, nil
}
func settings(mode string, n int) (int, error) {
	if mode == "manual" || mode == "serial" {
		return 1, nil
	}
	if mode != "parallel" {
		return 0, errors.New("请选择运行模式")
	}
	if n == 0 {
		n = 4
	}
	if n < 1 || n > 64 {
		return 0, errors.New("并发上限应为 1 至 64")
	}
	return n, nil
}
func (h *Host) begin(ctx context.Context, f Flow, c Command) (*Journey, error) {
	release, e := f.find(c.Release)
	if e != nil {
		return nil, e
	}
	limit, e := settings(c.Mode, c.Limit)
	if e != nil {
		return nil, e
	}
	p := release.Process
	root := startNode(p)
	values, e := inputs(list(cfg(root)["inputs"]), c.Values, release.Probe)
	if e != nil {
		return nil, e
	}
	j := &Journey{Trace: Trace{ID: uid(), Flow: f.ID, Name: p.Graph.Name, Release: release.ID, Digest: release.Digest, Started: now(), Mode: c.Mode, Inputs: values, Status: "running", Generation: 1, Limit: limit, Visits: []*Visit{}}, Process: p, Pins: release.Probe.Pins, Jobs: map[string]Receipt{}, State: map[string][]byte{}, Queue: []Step{{root.ID, ""}}}
	j.ReleaseNumber = release.Number
	j.Initiator = identity(ctx).label
	if c.Mode != "manual" {
		j.Source, e = h.freeze(ctx, release)
		if e != nil {
			j.Status = "failed"
			j.Note = e.Error()
			j.Queue = nil
		}
	}
	return j, nil
}
func (j *Journey) expand(ids []string) ([]string, error) {
	var result []string
	var walk func(string, map[string]bool) error
	walk = func(id string, stack map[string]bool) error {
		if len(result) > 2048 {
			return errors.New("展开分支超过本地容量")
		}
		if j.Mode == "manual" || lookup(j.Process, id).Kind != "category" {
			result = append(result, id)
			return nil
		}
		if stack[id] {
			return errors.New("分类回路无法自动穿透")
		}
		stack[id] = true
		for _, to := range next(j.Process, id, "") {
			if e := walk(to, stack); e != nil {
				return e
			}
		}
		delete(stack, id)
		return nil
	}
	for _, id := range ids {
		if e := walk(id, map[string]bool{}); e != nil {
			return nil, e
		}
	}
	return result, nil
}
func (j *Journey) route(parent string, ids []string) error {
	list, e := j.expand(ids)
	if e != nil {
		return e
	}
	var items []Step
	for _, id := range list {
		items = append(items, Step{id, parent})
	}
	if j.Mode == "parallel" {
		j.Queue = append(j.Queue, items...)
	} else {
		j.Queue = append(items, j.Queue...)
	}
	return nil
}
func (j *Journey) visit(id string) *Visit {
	for _, v := range j.Visits {
		if v.ID == id {
			return v
		}
	}
	return nil
}
func (j *Journey) waiting() (int, bool) {
	count := 0
	hold := false
	for _, v := range j.Visits {
		if v.Current && v.Task != "" {
			count++
			if v.Status == "failure" || v.Status == "after_success" {
				hold = true
			}
		}
	}
	return count, hold
}
func (j *Journey) wait(v *Visit, kind string) {
	v.Status = kind
	v.Task = uid()
}
func (j *Journey) checkpoint(v *Visit, r *runstate.Run, t runstate.Ticket) error {
	b, pin, e := r.Save(j.Digest)
	if e != nil {
		return e
	}
	j.Jobs[v.ID] = Receipt{t, pin, b}
	return nil
}
func (j *Journey) reopen(v *Visit) (*runstate.Run, runstate.Ticket, error) {
	m := j.Jobs[v.ID]
	r, e := runstate.Reopen(m.Data, m.Pin, m.Job.Run, j.Digest)
	return r, m.Job, e
}

// 每轮就绪到访由 SDK 发票。产品只负责把实际选择展开成下一批动作。
func (j *Journey) dispatch(count int) ([]*Visit, error) {
	steps := j.Queue[:count]
	j.Queue = j.Queue[count:]
	actions := make([]runstate.Action, count)
	picked := map[string]*Visit{}
	for i, s := range steps {
		n := lookup(j.Process, s.Node)
		v := &Visit{ID: uid(), Node: n.ID, Parent: s.Parent, Kind: n.Kind, Title: n.Title, Generation: j.Generation, Status: "running", Started: now(), Mode: j.Mode, Current: true, Result: obj{}}
		actions[i] = runstate.Action{ID: v.ID, Flow: j.Flow, Share: v.ID}
		picked[v.ID] = v
	}
	batch, e := runstate.New(uid(), actions, j.Limit)
	if e != nil {
		return nil, e
	}
	defer batch.Close()
	tickets, e := batch.Claim()
	if e != nil {
		return nil, e
	}
	if len(tickets) != count {
		return nil, errors.New("SDK 派发数与就绪分支数不一致")
	}
	visits := []*Visit{}
	for _, job := range tickets {
		v := picked[job.Ticket.ID]
		if e := j.checkpoint(v, batch, job.Ticket); e != nil {
			return nil, e
		}
		visits = append(visits, v)
		j.Visits = append(j.Visits, v)
		parent := v.Parent
		if j.Mode == "serial" && j.Latest != "" {
			parent = j.Latest
		}
		j.State[v.ID] = j.State[parent]
	}
	return visits, nil
}
func (j *Journey) finish(v *Visit, choice, reason string) error {
	if reason != "" {
		v.Reason = reason
	}
	v.Route = choice
	v.Task = ""
	ids := next(j.Process, v.Node, choice)
	if v.Kind == "category" {
		ids = []string{choice}
	}
	if !terminal(v.Kind) && len(ids) == 0 {
		v.Reason = "route/no-successor"
		v.Status = "failed"
	} else {
		v.Status = "done"
	}
	r, t, e := j.reopen(v)
	if e != nil {
		return e
	}
	defer r.Close()
	if e = r.Commit(t, bytesOf(v.Result)); e != nil {
		return e
	}
	if e = r.Checkpoint(v.ID); e != nil {
		return e
	}
	if e = j.checkpoint(v, r, t); e != nil {
		return e
	}
	j.Latest = v.ID
	if v.Kind == "problemSolved" && j.Mode == "serial" && len(j.Queue) > 0 {
		j.wait(v, "after_success")
		return nil
	}
	v.Ended = now()
	return j.route(v.ID, ids)
}

type execution struct {
	result obj
	state  []byte
	err    error
}

func (h *Host) execute(ctx context.Context, j *Journey, v *Visit, params obj) execution {
	n := lookup(j.Process, v.Node)
	slots := dict(cfg(n)["slots"])
	if j.Mode == "manual" || len(slots) == 0 {
		return execution{obj{}, j.State[v.ID], nil}
	}
	if len(j.Source) == 0 {
		if len(slots) == 1 && dict(slots["decide"])["human"] == true {
			return execution{obj{}, j.State[v.ID], nil}
		}
		return execution{err: errors.New("缺少冻结工程")}
	}
	if err := h.checkPins(j.Pins); err != nil {
		return execution{err: err}
	}
	if _, err := h.bindings(j.Process); err != nil {
		return execution{err: err}
	}
	slots, err := h.resolvedSlots(slots)
	if err != nil {
		return execution{err: err}
	}
	out, b, e := h.call(ctx, j.Source, j.Digest, n.ID, obj{"action": "execute", "retained": j.Retained, "input": j.Inputs, "parameter": params, "slots": slots}, j.State[v.ID])
	return execution{out, b, e}
}
func (j *Journey) accept(v *Visit, r execution) error {
	v.Task = ""
	if r.err != nil {
		v.Reason = "execution/exception · " + r.err.Error()
		j.wait(v, "failure")
		return nil
	}
	j.State[v.ID] = r.state
	if cache := dict(r.result["_retained"]); j.Mode == "serial" && cache != nil {
		j.Retained = cache
	}
	delete(r.result, "_retained")
	v.Result = r.result
	switch v.Kind {
	case "category":
		j.wait(v, "choice")
	case "investigation":
		if route := text(v.Result["result"]); route != "" {
			return j.finish(v, route, text(v.Result["reason"]))
		}
		j.wait(v, "decision")
	case "remediation", "jump", "investigationAction":
		j.wait(v, "action")
	case "conclusion":
		if j.Mode == "manual" {
			j.wait(v, "action")
		} else {
			return j.finish(v, "default", "")
		}
	default:
		return j.finish(v, "default", "")
	}
	return nil
}
func (j *Journey) close(status string) {
	j.Status = status
	j.Queue = nil
	j.Jobs = nil
	j.Source = nil
	j.State = nil
	j.Retained = nil
	for _, v := range j.Visits {
		if v.Task != "" || v.Status == "running" {
			v.Status = "cancelled"
			v.Ended = now()
			v.Task = ""
		}
	}
}
func (h *Host) drive(ctx context.Context, j *Journey) error {
	for j.Status == "running" {
		if ctx.Err() != nil {
			j.close("terminated")
			break
		}
		pending, hold := j.waiting()
		count := min(j.Limit-pending, len(j.Queue))
		if hold || count <= 0 {
			if pending > 0 {
				j.Status = "waiting"
			} else {
				status := "failed"
				for _, v := range j.Visits {
					if v.Current && v.Status == "done" {
						if v.Kind == "problemSolved" {
							status = "success"
							break
						}
						if v.Kind == "escalation" {
							status = "escalated"
						}
					}
				}
				j.close(status)
			}
			break
		}
		if len(j.Visits)+count > 4096 {
			j.Note = "到访超过保护上限"
			j.close("failed")
			break
		}
		visits, e := j.dispatch(count)
		if e != nil {
			return e
		}
		j.Peak = max(j.Peak, len(visits)+pending)
		if e = h.writeRun(j); e != nil {
			return e
		}
		results := make([]execution, len(visits))
		var wg sync.WaitGroup
		for i, v := range visits {
			if j.Mode != "manual" && len(list(cfg(lookup(j.Process, v.Node))["runtimeInputs"])) > 0 {
				j.wait(v, "parameters")
				continue
			}
			wg.Add(1)
			go func() { defer wg.Done(); results[i] = h.execute(ctx, j, v, nil) }()
		}
		wg.Wait()
		if ctx.Err() != nil {
			j.close("terminated")
			break
		}
		for i, v := range visits {
			if v.Task == "" {
				if e := j.accept(v, results[i]); e != nil {
					return e
				}
			}
		}
	}
	return h.writeRun(j)
}
func (j *Journey) rollback(c Command) error {
	v := j.visit(c.Target)
	if v == nil || !v.Current || v.Status != "done" || v.Kind == "start" || terminal(v.Kind) || strings.TrimSpace(c.Reason) == "" {
		return errors.New("请选择可回退到访并填写原因")
	}
	ids := next(j.Process, v.Node, c.Choice)
	if v.Kind == "category" {
		ids = nil
		if slices.Contains(next(j.Process, v.Node, ""), c.Choice) {
			ids = []string{c.Choice}
		}
	}
	if len(ids) == 0 {
		return errors.New("回退目标没有对应出口")
	}
	r, t, e := j.reopen(v)
	if e != nil {
		return e
	}
	defer r.Close()
	if e = r.Restore(v.ID); e != nil {
		return e
	}
	saved, ok := r.Shared(v.ID)
	if !ok {
		return errors.New("回退结果不可读")
	}
	if e = json.Unmarshal(saved.Data, &v.Result); e != nil {
		return e
	}
	if e = j.checkpoint(v, r, t); e != nil {
		return e
	}
	keep := map[string]bool{}
	for a := v; a != nil; a = j.visit(a.Parent) {
		keep[a.ID] = true
	}
	for _, old := range j.Visits {
		if !keep[old.ID] {
			old.Current = false
			if old.Task != "" {
				old.Task = ""
				old.Status = "cancelled"
				old.Ended = now()
			}
			delete(j.Jobs, old.ID)
			delete(j.State, old.ID)
		}
	}
	j.Generation++
	j.Queue = nil
	j.Latest = v.ID
	j.Visits = append(j.Visits, &Visit{ID: uid(), Node: v.Node, Parent: v.ID, Kind: "rollback", Title: v.Title, Generation: j.Generation, Mode: j.Mode, Current: true, Status: "rollback", Reason: c.Reason, Route: c.Choice, Started: now()})
	return j.route(v.ID, ids)
}
func (h *Host) resume(ctx context.Context, j *Journey, c Command, f Flow) error {
	record := func(id, mode, action, choice string) {
		j.Actions = append(j.Actions, intervention{now(), id, mode, action, choice})
	}
	if c.Action == "stop" && (j.Status == "running" || j.Status == "waiting") {
		record("", j.Mode, "stop", "")
		j.close("terminated")
		return h.writeRun(j)
	}
	if j.Status != "waiting" {
		return errors.New("当前实例没有有效待办")
	}
	if c.Action == "rollback" {
		if e := j.rollback(c); e != nil {
			return e
		}
		record(j.Visits[len(j.Visits)-1].ID, j.Mode, "rollback", c.Choice)
	} else if c.Action == "switch" {
		if j.Mode != "manual" || c.Mode == "manual" {
			return errors.New("只允许手动转自动")
		}
		limit, e := settings(c.Mode, c.Limit)
		if e != nil {
			return e
		}
		release, e := f.find(j.Release)
		if e != nil {
			return e
		}
		src, e := h.freeze(ctx, release)
		if e != nil {
			return e
		}
		root := startNode(j.Process)
		j.Source = src
		j.Mode = c.Mode
		j.Limit = limit
		result := h.execute(ctx, j, &Visit{Node: root.ID}, nil)
		if result.err != nil {
			return result.err
		}
		var todo *Visit
		for _, v := range j.Visits {
			if v.Task != "" {
				todo = v
				break
			}
		}
		if todo == nil || todo.Status == "failure" {
			return errors.New("此停点不能切换")
		}
		record(todo.ID, "manual", "switch", j.Mode)
		todo.Status = "cancelled"
		todo.Ended = now()
		todo.Task = ""
		todo.Current = false
		j.State[todo.Parent] = result.state
		j.Latest = todo.Parent
		if e = j.route(todo.Parent, []string{todo.Node}); e != nil {
			return e
		}
	} else if c.Action == "answer" {
		var v *Visit
		for _, a := range j.Visits {
			if c.Task != "" && a.Task == c.Task && a.Current {
				v = a
				break
			}
		}
		if v == nil {
			return runstate.ErrStale
		}
		// 仅随成功写入的运行状态保存操作类型和有效选项，现场值不重复记录。
		choice := c.Choice
		if v.Status == "parameters" {
			choice = ""
		}
		record(v.ID, j.Mode, v.Status, choice)
		if v.Status == "after_success" {
			if c.Choice != "finish" && c.Choice != "continue" {
				return errors.New("请选择结束或继续")
			}
			v.Status = "done"
			v.Task = ""
			v.Ended = now()
			if c.Choice == "finish" {
				j.close("success")
				return h.writeRun(j)
			}
		} else if v.Status == "failure" {
			if c.Choice != "finish" {
				return errors.New("执行异常只允许结束或回退")
			}
			v.Task = ""
			v.Status = "failed"
			v.Ended = now()
			if j.Mode != "parallel" {
				j.close("failed")
				return h.writeRun(j)
			}
		} else if v.Status == "parameters" {
			vs, e := inputs(list(cfg(lookup(j.Process, v.Node))["runtimeInputs"]), c.Values, Probe{})
			if e != nil {
				return e
			}
			r := h.execute(ctx, j, v, vs)

			r.result = merge(r.result, "parameters", vs)
			if e = j.accept(v, r); e != nil {
				return e
			}

		} else {
			switch v.Status {
			case "decision":
				if (c.Choice != "yes" && c.Choice != "no") || strings.TrimSpace(c.Reason) == "" {
					return errors.New("请选择是或否并填写判断依据")
				}
			case "choice":
				if !slices.Contains(next(j.Process, v.Node, ""), c.Choice) {
					return errors.New("不可选的分类")
				}
			case "action":
				if c.Choice != "default" {
					return errors.New("操作未确认")
				}
			default:
				return runstate.ErrStale
			}
			v.Result = merge(v.Result, "answer", c.Choice)
			if e := j.finish(v, c.Choice, c.Reason); e != nil {
				return e
			}
		}
	} else {
		return errors.New("未知运行命令")
	}
	j.Status = "running"
	return h.drive(ctx, j)
}
func merge(m obj, k string, v any) obj {
	if m == nil {
		m = obj{}
	}
	m[k] = v
	return m
}
