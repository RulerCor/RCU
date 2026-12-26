package core

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOrganizationCodeResolvesBothProducts(t *testing.T) {
	home := t.TempDir()
	const origin = "https://rcu.example.org"
	native := "RCR-ORG-" + base64.RawURLEncoding.EncodeToString([]byte("https://remote.example.org|"))
	cfg := organizationConfig{Origin: origin, RCRemote: native}
	if err := json.Unmarshal([]byte(`{"Schema":1,"Name":"Studio","Nodes":[{"Host":"192.0.2.1","Port":18443,"Certificate":"public-cert"}]}`), &cfg.RCFRP); err != nil {
		t.Fatal(err)
	}
	set := func() {
		t.Helper()
		raw, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		if err := SetOrganization(home, raw); err != nil {
			t.Fatal(err)
		}
	}
	token := func(code string) string {
		t.Helper()
		encoded, ok := strings.CutPrefix(code, "RCU-ORG1-")
		raw, err := base64.RawURLEncoding.DecodeString(encoded)
		address, key, split := strings.Cut(string(raw), "|")
		if !ok || err != nil || !split || address != origin || !validHex(key, 32) {
			t.Fatal("invalid shared code")
		}
		return key
	}
	resolve := func(product, key string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, origin+organizationPath+product, nil)
		req.Header.Set("Authorization", "Bearer "+key)
		w := httptest.NewRecorder()
		serveOrganization(home, w, req)
		return w
	}
	set()
	code, err := OrganizationCode(home, false)
	if err != nil {
		t.Fatal(err)
	}
	key := token(code)
	if w := resolve("rcfrp", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous resolver status = %d", w.Code)
	}
	if w := resolve("rcproxy", key); w.Code != http.StatusNotFound {
		t.Fatalf("unsupported product status = %d", w.Code)
	}
	if w := resolve("rcremote", key); w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("RCRemote resolver status = %d", w.Code)
	} else if varCode := new(string); json.Unmarshal(w.Body.Bytes(), varCode) != nil || *varCode != native {
		t.Fatal("wrong RCRemote invitation")
	}
	cfg.RCFRP.Name = "Updated Studio"
	set()
	if w := resolve("rcfrp", key); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Updated Studio") {
		t.Fatalf("RCFRP update was unavailable, status = %d", w.Code)
	}
	updated, err := OrganizationCode(home, false)
	if err != nil || updated != code {
		t.Fatal("invitation update changed the public code")
	}
	replacement, err := OrganizationCode(home, true)
	if err != nil {
		t.Fatal(err)
	}
	if w := resolve("rcremote", key); w.Code != http.StatusUnauthorized {
		t.Fatalf("rotated code still accepted, status = %d", w.Code)
	}
	if w := resolve("rcremote", token(replacement)); w.Code != http.StatusOK {
		t.Fatalf("replacement code status = %d", w.Code)
	}
}
