package main

import (
	"context"
	"designsoft.dev/sdk/model"
	sdk "designsoft.dev/sdk/studiobridge"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Host struct {
	dir, python string
	sources     []Source
	listeners   sync.Map
	registry    sync.RWMutex
	projects    []Business
	locks       sync.Map
	cancel      sync.Map
	exportable  map[string]bool
}
type Release struct {
	ID, Digest, Created, Note string
	Number                    int
	Process                   sdk.Process
	Model                     model.Revision
	Probe                     Probe
}
type Flow struct {
	Mine                       bool `json:",omitempty"`
	ID, Stamp, Updated, Folder string
	Trashed                    bool
	Head                       sdk.Process
	Working                    *sdk.Process
	Shared                     *sdk.Process `json:",omitempty"`
	TrashedAt                  string       `json:",omitempty"`
	Owner                      string
	Lease                      string `json:",omitempty"`
	Releases                   []Release
}

func (f Flow) find(id string) (Release, error) {
	for _, r := range f.Releases {
		if r.ID == id {
			return r, nil
		}
	}
	return Release{}, errors.New("未找到指定发布版本")
}
func now() string { return time.Now().Format("2006-01-02 15:04:05") }
func (h *Host) hold(key string) func() {
	m, _ := h.locks.LoadOrStore(key, new(sync.Mutex))
	v := m.(*sync.Mutex)
	v.Lock()
	return v.Unlock
}

// Windows readers deny replacement while the handle is open. Keep the lock
// around local file I/O only. Never block status polling on a target call.
var records sync.RWMutex

func read[T any](path string) (T, error) {
	var v T
	records.RLock()
	b, e := os.ReadFile(path)
	records.RUnlock()
	if e != nil {
		return v, errors.New("记录不存在或文件不可读")
	}
	e = json.Unmarshal(b, &v)
	return v, e
}
func write(path string, data []byte) error {
	file, e := os.CreateTemp(filepath.Dir(path), "partial-")
	if e != nil {
		return e
	}
	defer os.Remove(file.Name())
	if _, e = file.Write(data); e == nil {
		e = file.Sync()
	}
	if err := file.Close(); e != nil {
		return e
	} else if err != nil {
		return err
	}
	records.Lock()
	defer records.Unlock()
	return os.Rename(file.Name(), path)
}
func (h *Host) putFile(k string, data []byte) error {
	if hash(data) != k {
		return errors.New("附件摘要不符")
	}
	return write(filepath.Join(h.dir, "files", k), data)
}
func (h *Host) flows() ([]obj, error) {
	flows, e := all[Flow](h, "flows")
	if e != nil {
		return nil, e
	}
	result := []obj{}
	for _, f := range flows {
		current := &f.Head
		if f.Shared != nil {
			current = f.Shared
		}
		row := obj{"owner": f.Owner, "id": f.ID, "name": current.Graph.Name, "folder": f.Folder, "updated": f.Updated, "stamp": f.Stamp, "working": f.Working != nil, "shared": f.Shared != nil, "trashed": f.Trashed, "trashedAt": f.TrashedAt, "count": len(f.Releases), "size": len(current.Graph.Nodes)}
		if n := len(f.Releases); n > 0 {
			row["published"] = f.Releases[n-1].Created
		}
		result = append(result, row)
	}
	return result, nil
}
func (h *Host) runs() ([]Trace, error) { return all[Trace](h, "runs") }
func (h *Host) freeze(ctx context.Context, r Release) (FileSet, error) {
	if r.Probe.Signature == "" {
		return nil, nil
	}
	unlock := h.hold("release" + r.ID)
	defer unlock()
	// 撤销接口授权后不能继续用快照发起新调用。
	if _, e := h.bindings(r.Process); e != nil {
		return nil, e
	}
	if err := h.checkPins(r.Probe.Pins); err != nil {
		return nil, err
	}
	path := h.path("modules", r.ID)
	if files, err := get[FileSet](path); !errors.Is(err, missing) {
		return files, err
	}
	probe, files, e := h.probe(ctx, r.Process, r.ID)
	if e != nil {
		return nil, fmt.Errorf("signature/changed · %w", e)
	}
	if probe.Signature != r.Probe.Signature {
		return nil, errors.New("signature/changed · 接口签名发生变更，请重新发布")
	}
	return files, path.put(files)
}
func (h *Host) publish(ctx context.Context, f *Flow, note string) ([]sdk.Issue, error) {
	if f.Working != nil || f.Shared != nil {
		return nil, errors.New("请先提交工作副本")
	}
	id := uid()
	clean := publication(f.Head)
	m, issues := validate(clean, id)
	if len(issues) > 0 {
		return issues, nil
	}
	digest, e := m.SemanticDigest()
	if e != nil {
		return nil, e
	}
	probe, _, e := h.probe(ctx, clean, id)
	if e != nil {
		return nil, e
	}
	f.Head = clean
	f.Releases = append(f.Releases, Release{ID: id, Digest: digest, Number: len(f.Releases) + 1, Created: now(), Note: note, Process: f.Head, Model: m, Probe: probe})
	return nil, nil
}
func (h *Host) newFlow(name string, raw obj) (Flow, error) {
	id := uid()
	f := Flow{ID: id, Head: emptyFlow(id, name), Releases: []Release{}}
	if raw != nil {
		p, e := importFlow(raw, id)
		if e != nil {
			return f, e
		}
		f.Head = p
	}
	if strings.TrimSpace(f.Head.Graph.Name) == "" {
		return f, errors.New("请填写流程名称")
	}
	e := h.save(&f)
	return f, e
}

func (h *Host) mutate(ctx context.Context, id string, body obj) (any, error) {
	defer h.hold("flow" + id)()
	f, e := get[Flow](h.path("flows", id))
	if e != nil {
		return nil, e
	}
	actor := identity(ctx)
	action := text(body["action"])
	admin := action == "admin/commit" || action == "admin/discard"
	if admin && !actor.admin {
		return nil, errors.New("管理员授权不足")
	}
	if f.Owner != "" && f.Lease != actor.key && !admin && action != "validate" {
		return obj{"owner": f.Owner}, fmt.Errorf("工作副本由 %s 持有", f.Owner)
	}
	if text(body["stamp"]) != f.Stamp {
		return nil, errors.New("修订冲突，另一窗口已修改，请保留本地副本后重新打开")
	}

	if f.Trashed && action != "restore" {
		return nil, errors.New("流程在回收站")
	}
	if f.Shared != nil && f.Working == nil && (action == "working" || action == "save") {
		return nil, errors.New("请先检出共享草稿")
	}
	if action == "save" && f.Working != nil {
		action = "commit"
	}
	if action == "working" || action == "checkout" {
		f.Owner = actor.label
		f.Lease = actor.key
	}
	switch action {
	case "handoff":
		// 共享草稿与已提交版本分开保存。交接和解锁由同一次修订写入完成。
		if f.Working == nil || f.Lease == "" || f.Lease != actor.key {
			return nil, errors.New("仅当前持锁人可以移交工作副本")
		}
		f.Shared = f.Working
		f.Working = nil
	case "commit", "admin/commit":
		if f.Working == nil {
			return nil, errors.New("尚未检出")
		}
		if action == "commit" && body["draft"] != nil {
			p, e := decodeDraft(bytesOf(body["draft"]), id)
			if e != nil {
				return nil, e
			}
			f.Working = &p
		}
		if strings.TrimSpace(f.Working.Graph.Name) == "" {
			return nil, errors.New("流程名称不能为空")
		}
		// 仅检查当前类型使用的字段，转回旧类型时仍可找回原配置。
		active := publication(*f.Working)
		if _, issues := validate(active, "commit"); len(issues) > 0 {
			return obj{"issues": issues}, nil
		}
		if _, _, e = h.probe(ctx, active, "commit"); e != nil {
			return nil, e
		}
		f.Head = *f.Working
		f.Shared = nil
		f.Working = nil

	case "working", "save", "validate":
		p, e := decodeDraft(bytesOf(body["draft"]), id)
		if e != nil {
			return nil, e
		}
		if action == "validate" {
			_, issues := validate(p, "check")
			return obj{"issues": issues}, nil
		}
		if strings.TrimSpace(p.Graph.Name) == "" {
			return nil, errors.New("流程名称不能为空")
		}
		if action == "working" {
			f.Working = &p
		} else {
			f.Head = p
			f.Working = nil
		}
	case "publish":
		issues, err := h.publish(ctx, &f, text(body["note"]))
		if err != nil {
			return nil, err
		}
		if len(issues) > 0 {
			return obj{"issues": issues}, nil
		}
	case "folder":
		f.Folder = text(body["folder"])
		if folder := text(body["folderId"]); folder != "" {
			v, err := get[Folder](h.path("folders", folder))
			if err != nil {
				return nil, err
			}
			f.Folder = v.Path
		}
	case "trash":
		f.Trashed = true
		f.TrashedAt = now()
	case "restore":
		f.Trashed = false
		f.TrashedAt = ""
	case "discard", "admin/discard":
		f.Working = nil
	case "checkout":
		if f.Working != nil {
			return nil, errors.New("已有工作副本")
		}
		draft := f.Head
		if f.Shared != nil {
			draft = *f.Shared
		}
		if rev := text(body["release"]); rev != "" {
			r, e := f.find(rev)
			if e != nil {
				return nil, e
			}
			draft = r.Process
		}
		f.Working = &draft
	default:
		return nil, errors.New("不支持的工程操作")
	}
	if f.Working == nil {
		f.Owner = ""
		f.Lease = ""
	}
	e = h.save(&f)
	return f, e
}
func (h *Host) start(ctx context.Context, id string, c Command) (Trace, error) {
	f, e := get[Flow](h.path("flows", id))
	if e != nil || f.Trashed {
		return Trace{}, errors.New("流程已停用")
	}
	j, e := h.begin(ctx, f, c)
	if e != nil {
		return Trace{}, e
	}
	unlock := h.hold(j.ID)
	ctx, stop := context.WithCancel(ctx)
	h.cancel.Store(j.ID, stop)
	release := func() { h.cancel.Delete(j.ID); stop(); unlock() }
	if !c.Background {
		defer release()
		e = h.drive(ctx, j)
		return j.Trace, e
	}
	if e = h.writeRun(j); e != nil {
		release()
		return Trace{}, e
	}
	initial := cast[Trace](j.Trace)
	go func() {
		defer release()
		if err := h.drive(ctx, j); err != nil {
			j.close("failed")
			j.Note = err.Error()
			if e := h.writeRun(j); e != nil {
				log.Printf("run %s: %v", j.ID, e)
			}
		}
	}()
	return initial, nil
}
func (h *Host) update(ctx context.Context, id string, c Command) (Trace, error) {
	if c.Action == "stop" {
		if stop, ok := h.cancel.Load(id); ok {
			stop.(context.CancelFunc)()
		}
	}
	defer h.hold(id)()
	j, e := get[Journey](h.path("runs", id))
	if e != nil {
		return Trace{}, e
	}
	if j.Status == "terminated" && c.Action == "stop" {
		return j.Trace, nil
	}
	f, e := get[Flow](h.path("flows", j.Flow))
	if e != nil {
		return Trace{}, e
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	h.cancel.Store(j.ID, stop)
	defer h.cancel.Delete(j.ID)
	e = h.resume(ctx, &j, c, f)
	return j.Trace, e
}
func (h *Host) command(r *http.Request) (any, error) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
	id := ""
	if len(parts) > 1 {
		id = parts[1]
		if !validKey(id) || !filepath.IsLocal(id) || strings.Contains(id, ":") {
			return nil, errors.New("无效标识")
		}
	}
	path := r.Method + " " + parts[0]
	var body obj
	if r.Method != "GET" && r.Method != "DELETE" && r.ContentLength != 0 {
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			return nil, errors.New("需要 JSON")
		}
		if e := json.NewDecoder(r.Body).Decode(&body); e != nil {
			return nil, e
		}
	}
	if body == nil {
		body = obj{}
	}
	if parts[0] == "folders" {
		return h.folders(r.Method, id, body)
	}
	if parts[0] == "projects" {
		return h.projectAPI(r, parts, body)
	}
	switch path {
	case "GET directory":
		return h.directory(r, id)
	case "GET catalog":
		return obj{"profile": vocabulary, "sources": h.discover()}, nil
	case "GET flows":
		if id == "" {
			return h.flows()
		}
		return get[Flow](h.path("flows", id))
	case "PUT flows", "POST flows":
		if r.Method == "PUT" && (len(parts) != 3 || parts[2] != "working") {
			return nil, missing
		}
		if id == "" {
			return h.newFlow(text(body["name"]), dict(body["import"]))
		}
		if len(parts) == 3 && parts[2] == "runs" {
			return h.start(context.WithoutCancel(r.Context()), id, cast[Command](body))
		}
		if len(parts) > 2 {
			body["action"] = strings.Join(parts[2:], "/")
		}
		return h.mutate(r.Context(), id, body)
	case "GET runs":
		if id == "" {
			if r.URL.Query().Get("summary") == "1" {
				return all[runSummary](h, "runs")
			}
			return h.runs()
		}
		return get[Trace](h.path("runs", id))
	case "POST runs":
		return h.update(context.Background(), id, cast[Command](body))
	}
	return nil, errors.New("未找到接口")
}
func (h *Host) handler(dir string) http.Handler {
	return h.routes(dir, nil)
}

// handlerWithSSO 供企业版启动入口注入已初始化的适配器。缺少适配器时禁止降级为本地模式。
func (h *Host) handlerWithSSO(dir string, provider SSOProvider) http.Handler {
	if provider == nil {
		panic("SSO 模式必须配置身份适配器")
	}
	return h.routes(dir, provider)
}

func (h *Host) routes(dir string, provider SSOProvider) http.Handler {
	local := sync.OnceValues(h.localSession)
	mux := http.NewServeMux()
	mux.HandleFunc("/api/packages/", h.packages)
	mux.HandleFunc("GET /api/runs/{id}/events", h.events)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		defer func() {
			if recover() != nil {
				w.WriteHeader(400)
				json.NewEncoder(w).Encode(obj{"error": "输入格式错误，操作未完成"})
			}
		}()
		r.Body = http.MaxBytesReader(w, r.Body, 12<<20)
		if provider == nil {
			actor, err := local()
			if err != nil {
				w.WriteHeader(http.StatusServiceUnavailable)
				json.NewEncoder(w).Encode(obj{"error": "本地身份初始化失败，请检查工作目录后重启服务"})
				return
			}
			r = withSession(r, actor)
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/identity" {
			mode := "local"
			if provider != nil {
				mode = "sso"
			}
			json.NewEncoder(w).Encode(obj{"mode": mode, "displayName": identity(r.Context()).label})
			return
		}
		result, e := h.command(r)
		if f, ok := result.(Flow); ok {
			f.Mine = f.Lease != "" && f.Lease == identity(r.Context()).key
			f.Lease = ""
			result = f
		}
		if e != nil {
			w.WriteHeader(409)
			result = merge(dict(result), "error", e.Error())
		}
		json.NewEncoder(w).Encode(result)
	})
	mux.HandleFunc("/api/files/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			b, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
			if e != nil || len(b) == 0 {
				http.Error(w, "附件为空或超过 64 MiB", 400)
				return
			}
			id := hash(b)
			if e = h.putFile(id, b); e != nil {
				http.Error(w, "保存附件失败", 500)
				return
			}
			json.NewEncoder(w).Encode(obj{"hash": id})
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/files/")
		if !digestID.MatchString(id) {
			http.NotFound(w, r)
			return
		}
		b, e := os.ReadFile(filepath.Join(h.dir, "files", id))
		if e != nil || hash(b) != id {
			http.NotFound(w, r)
			return
		}
		sendAsset(w, r, b)
	})
	// 企业模式统一保护业务接口、附件、导入导出和事件流。静态页面仍可加载。
	var api http.Handler = mux
	if provider != nil {
		api = requireSSO(provider, mux)
	}
	root := http.NewServeMux()
	root.Handle("/api/", api)
	root.Handle("/", http.FileServer(http.Dir(dir)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, _, _ := net.SplitHostPort(r.Host)
		if name != "127.0.0.1" && name != "localhost" && name != "::1" {
			http.Error(w, "仅限本地访问", 403)
			return
		}
		if raw := r.Header.Get("Origin"); raw != "" {
			u, e := url.Parse(raw)
			if e != nil || u.Host != r.Host {
				http.Error(w, "来源不符", 403)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		root.ServeHTTP(w, r)
	})
}
func openHost(dir, python string, sources []Source) (*Host, error) {
	return openWithPreset(dir, python, sources, "")
}
func openWithPreset(dir, python string, sources []Source, preset string) (*Host, error) {
	root, e := filepath.Abs(dir)
	if e != nil {
		return nil, e
	}
	for _, part := range []string{"flows", "runs", "files", "modules"} {
		if e = os.MkdirAll(filepath.Join(root, part), 0700); e != nil {
			return nil, e
		}
	}
	h := &Host{dir: root, python: python, sources: sources, exportable: map[string]bool{}}
	if e = h.migrate(); e != nil {
		return nil, e
	}
	if e = h.initialize(sources, preset); e != nil {
		return nil, e
	}
	// 已领票的外部操作可能已生效。重启不自动重放，保留到访供人工核对。
	traces, e := h.runs()
	if e != nil {
		return nil, e
	}
	for _, r := range traces {
		if r.Status == "running" {
			j, e := get[Journey](h.path("runs", r.ID))
			if e != nil {
				return nil, e
			}
			j.Status = "waiting"
			j.Note = "宿主中断，先核对在途调用。不会自动重放。"
			for _, v := range j.Visits {
				if v.Status == "running" {
					v.Reason = "execution/interrupted"
					j.wait(v, "failure")
				}
			}
			if e = h.writeRun(&j); e != nil {
				return nil, e
			}
		}
	}
	return h, nil
}
