package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"regexp"

	bolt "go.etcd.io/bbolt"
)

var localUUID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$")

// 一个本地工作目录共用一个 UUID。创建身份和承接旧浏览器锁必须同时提交。
func (h *Host) localSession() (session, error) {
	var actor session
	err := h.tx(true, func(tx *bolt.Tx) error {
		settings := bucket(tx, "settings")
		key := []byte("local-editor-uuid")
		raw := settings.Get(key)
		var id string
		if raw == nil {
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				return err
			}
			b[6] = b[6]&0x0f | 0x40
			b[8] = b[8]&0x3f | 0x80
			id = fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
			if err := settings.Put(key, bytesOf(id)); err != nil {
				return err
			}
		} else if json.Unmarshal(raw, &id) != nil || !localUUID.MatchString(id) {
			return errors.New("本地编辑 UUID 已损坏")
		}
		digest := hash([]byte(id))
		actor = session{label: "本地-" + digest[:6], key: "local:" + digest}
		if raw == nil {
			return migrateBrowserLocks(bucket(tx, "flows"), actor)
		}
		return nil
	})
	if err != nil {
		log.Printf("初始化本地编辑身份失败: %v", err)
		return session{}, err
	}
	return actor, nil
}

func migrateBrowserLocks(flows *bolt.Bucket, actor session) error {
	// 仅承接旧前端自动生成的匿名锁。具名、SSO 和来源不明的锁保持原状。
	var ids []string
	err := flows.ForEach(func(k, v []byte) error {
		var lock struct{ Owner, Lease string }
		if err := json.Unmarshal(v, &lock); err != nil {
			return err
		}
		if digestID.MatchString(lock.Lease) && lock.Owner == "本地-"+lock.Lease[:6] {
			ids = append(ids, string(k))
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		key := []byte(id)
		// 保留工作副本、正式版本、修订号和未知字段，只替换锁的归属。
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(flows.Get(key), &fields); err != nil {
			return err
		}
		if raw := fields["Working"]; len(raw) == 0 || string(raw) == "null" {
			continue
		}
		fields["Owner"], fields["Lease"] = bytesOf(actor.label), bytesOf(actor.key)
		if err := flows.Put(key, bytesOf(fields)); err != nil {
			return err
		}
	}
	return nil
}
