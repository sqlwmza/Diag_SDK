package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"
)

// SSOProvider 由公司适配器实现。验证当前请求的登录状态后返回身份，
// 未登录或登录过期返回 ErrUnauthenticated，其他错误表示认证服务不可用。
// 不得直接信任浏览器提交的用户标识，也不要在此处读取业务请求体。
type SSOProvider interface {
	Authenticate(*http.Request) (SSOIdentity, error)
}

var ErrUnauthenticated = errors.New("未登录或登录已过期")

type SSOIdentity struct {
	Issuer      string // 稳定的身份来源，必要时包含租户
	Subject     string // 来源内唯一、不可复用的用户标识
	DisplayName string // 可选，仅用于持锁人和诊断发起人展示
}

type session struct {
	label, key string
	admin      bool
}
type sessionKey struct{}

func identity(ctx context.Context) session {
	if s, ok := ctx.Value(sessionKey{}).(session); ok {
		return s
	}
	return session{label: "本地", key: "internal"}
}

func ssoSession(provider SSOProvider, r *http.Request) (session, error) {
	user, err := provider.Authenticate(r)
	if err != nil {
		return session{}, err
	}
	for _, id := range []string{user.Issuer, user.Subject} {
		if strings.TrimSpace(id) == "" || !utf8.ValidString(id) {
			return session{}, ErrUnauthenticated
		}
	}
	// 保留来源与用户 ID 的边界、大小写和原值。与本地锁使用不同的键空间。
	digest := hash(bytesOf([2]string{user.Issuer, user.Subject}))
	label := strings.TrimSpace(user.DisplayName)
	if label == "" {
		label = "SSO-" + digest[:8]
	}
	return session{label: label, key: "sso:" + digest}, nil
}

func withSession(r *http.Request, actor session) *http.Request {
	secret := os.Getenv("DIAG_ADMIN_TOKEN")
	actor.admin = secret != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+secret)) == 1
	return r.WithContext(context.WithValue(r.Context(), sessionKey{}, actor))
}

func requireSSO(provider SSOProvider, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, err := ssoSession(provider, r)
		if err != nil {
			status, message := http.StatusServiceUnavailable, "企业身份认证服务暂不可用"
			if errors.Is(err, ErrUnauthenticated) {
				status, message = http.StatusUnauthorized, "请先登录企业账号"
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(obj{"error": message})
			return
		}
		next.ServeHTTP(w, withSession(r, actor))
	})
}
