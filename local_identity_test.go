package main

import (
	"strings"
	"testing"
)

func TestLocalIdentityRestartAndBrowserLocks(t *testing.T) {
	h, err := openHost(t.TempDir(), "", nil)
	must(t, err)
	old := hash([]byte("legacy-browser"))
	for _, pair := range []struct{ owner, lease string }{
		{"本地-" + old[:6], old}, {"具名用户", old}, {"本地-" + old[:6], "sso:" + old},
	} {
		f, err := h.newFlow(pair.owner, nil)
		must(t, err)
		draft := f.Head
		draft.Graph.Name = "暂存内容"
		f.Owner, f.Lease, f.Working = pair.owner, pair.lease, &draft
		must(t, h.save(&f))
	}
	before, err := all[Flow](h, "flows")
	must(t, err)
	first, err := h.localSession()
	must(t, err)
	id, err := get[string](h.path("settings", "local-editor-uuid"))
	must(t, err)
	if !localUUID.MatchString(id) || !strings.HasPrefix(first.key, "local:") {
		t.Fatal("missing persisted local UUID")
	}
	h, err = openHost(h.dir, "", nil)
	must(t, err)
	again, err := h.localSession()
	must(t, err)
	if first != again {
		t.Fatal("local identity changed after restart")
	}
	for _, f := range before {
		got, err := get[Flow](h.path("flows", f.ID))
		must(t, err)
		if f.Lease == old && f.Owner == "本地-"+old[:6] {
			f.Owner, f.Lease = first.label, first.key
		}
		if string(bytesOf(f)) != string(bytesOf(got)) {
			t.Fatal("unexpected changes in", f.ID)
		}
	}
	must(t, h.path("settings", "local-editor-uuid").put("invalid"))
	if _, err = h.localSession(); err == nil {
		t.Fatal("must not silently replace a damaged identity")
	}
}
