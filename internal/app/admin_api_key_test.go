package app

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ccLoad/internal/config"
	"ccLoad/internal/model"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 验证轮换即时失效、只存摘要、管理会话隔离及设置接口不可绕过。
 * @param t 测试上下文
 */
func TestAdminAPIKeyLifecycle(t *testing.T) {
	s, store, cleanup := setupAdminTestServer(t)
	defer cleanup()
	if err := s.configService.LoadDefaults(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.authService = &AuthService{store: store, validTokens: map[string]model.WebSession{
		model.HashToken("web"): {Role: model.WebRoleAdmin, ExpiresAt: time.Now().Add(time.Hour)},
	}}
	r := gin.New()
	s.setupWebRoutes(r)
	request := func(method, path, key string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(`{"admin_api_key_hash":"override"}`))
		if key == "web" {
			req.Header.Set("Authorization", "Bearer web")
		} else {
			req.Header.Set("X-Admin-API-Key", key)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d", method, path, w.Code, status)
		}
		return w.Body.String()
	}
	const path = "/admin/api-key"
	rotate := func() string {
		var out struct {
			Data struct {
				Key string `json:"key"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(request("POST", path, "web", 200)), &out); err != nil {
			t.Fatal(err)
		}
		setting, err := store.GetSetting(t.Context(), config.AdminAPIKeyHashSettingKey)
		if err != nil || out.Data.Key == "" || setting.Value != model.HashToken(out.Data.Key) {
			t.Fatal("missing key or incorrect stored digest")
		}
		return out.Data.Key
	}
	first := rotate()
	if strings.Contains(request("GET", path, "web", 200), `"key"`) || strings.Contains(request("GET", "/admin/settings", first, 200), config.AdminAPIKeyHashSettingKey) {
		t.Fatal("credential exposed")
	}
	request("GET", "/admin/settings/admin_api_key_hash", first, 404)
	request("POST", "/admin/settings/batch", first, 400)
	// 模拟大小写不敏感的存储按别名命中内部设置。
	s.configService.cache["ADMIN_API_KEY_HASH"] = s.configService.cache[config.AdminAPIKeyHashSettingKey]
	if w := batchUpdateSetting(t, s, "ADMIN_API_KEY_HASH", "override"); w.Code != 400 {
		t.Fatalf("internal setting alias accepted: %d", w.Code)
	}
	request("GET", path, first, 401)
	request("POST", path, first, 401)
	request("DELETE", path, first, 401)
	request("GET", "/dashboard/session", first, 401)
	request("GET", "/dashboard/stats", first, 200)
	second := rotate()
	request("GET", "/admin/channels", first, 401)
	request("GET", "/admin/channels", second, 200)
	request("DELETE", path, "web", 200)
	request("GET", "/admin/channels", second, 401)
	if !strings.Contains(request("GET", path, "web", 200), `"enabled":false`) {
		t.Fatal("revoked key still enabled")
	}
}
