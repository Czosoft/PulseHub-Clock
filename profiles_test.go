package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditOnlyKnownDevice(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/nodes" || r.Header.Get("Authorization") != "Bearer test" {
			w.WriteHeader(401)
		}
	}))
	defer hub.Close()
	u, _ := url.Parse(hub.URL)
	file := filepath.Join(t.TempDir(), "profiles.json")
	start := func() *monitor {
		m := &monitor{rows: []Row{{Device: Device{IP: "10.0.0.1", Name: "NTP-01", Region: "内网"}, State: "正常", At: 42}}}
		if err := m.loadProfiles(file); err != nil {
			t.Fatal(err)
		}
		return m
	}
	m := start()
	send := func(method, path, key, data string, want int) {
		r := httptest.NewRequest(method, "/_clock/devices/10.0.0.1/"+path, strings.NewReader(data))
		r.Header.Set("Authorization", key)
		w := httptest.NewRecorder()
		plugin(m, u, hub.Client().Transport).ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	body := `{"Name":" TIME-01 ","Service":"网络授时","Region":"华东"}`
	send("PUT", "0", "", body, 401)
	send("PUT", "1", "Bearer test", body, 404)
	send("PUT", "0", "Bearer test", `{"Name":"   "}`, 400)
	send("PUT", "0", "Bearer test", `{"Name":"A","IP":"10.0.0.2"}`, 400)
	send("PUT", "0", "Bearer test", body, 200)
	if m.rows[0].Name != "TIME-01" || m.rows[0].At != 42 || key(m.rows[0]) != "10.0.0.1/0" {
		t.Fatal(m.rows)
	}
	m = start()
	if m.rows[0].Service != "网络授时" || m.rows[0].Region != "华东" {
		t.Fatal(m.rows)
	}
	send("DELETE", "0", "", "", 401)
	send("DELETE", "0", "Bearer test", "", 200)
	if start().rows[0].Name != "NTP-01" {
		t.Fatal("reset failed")
	}
	os.Remove(file)
	os.Mkdir(file, 0700)
	send("PUT", "0", "Bearer test", body, 500)
	if m.rows[0].Name != "NTP-01" {
		t.Fatal("unpersisted change")
	}
}
