package main

import (
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestST(t *testing.T) {
	b := make([]byte, 30)
	copy(b, "{ST")
	b[29] = '}'
	put := func(i int, v float64) { binary.LittleEndian.PutUint64(b[i:], math.Float64bits(v)) }
	put(3, 1230)
	put(12, 4515)
	put(21, -5)
	b[20] = 1
	if p := parse(b); p == nil || p.Longitude != -12.5 || p.Latitude != 45.25 || p.AltitudeM != -5 {
		t.Fatal(p)
	}
	if parse(b[:29]) != nil {
		t.Fatal("short frame")
	}
	for _, tc := range []struct {
		i int
		v float64
	}{{3, 1260}, {3, 18001}, {12, 9001}, {21, math.Inf(1)}, {12, math.NaN()}} {
		orig := append([]byte(nil), b...)
		put(tc.i, tc.v)
		if parse(b) != nil {
			t.Fatal(tc)
		}
		copy(b, orig)
	}
	b[11] = 2
	if parse(b) != nil {
		t.Fatal("invalid direction")
	}
}

func TestCheckBeforeActivation(t *testing.T) {
	for _, tc := range []struct {
		devices string
		ok      bool
	}{
		{`[{"Name":"test","IP":"10.0.0.7"}]`, true},
		{`[{"Name":"test","IP":"192.0.2.1"}]`, false},
		{`[{"Name":"a","IP":"10.0.0.7"},{"Name":"b","IP":"10.0.0.7"}]`, false},
		{`[]`, false},
	} {
		var m monitor
		err := m.configure(strings.NewReader(`{"Devices":`+tc.devices+`}`), true)
		if (err == nil) != tc.ok {
			t.Fatalf("%s: %v", tc.devices, err)
		}
	}
}

func TestHubAuthorizationAndWidget(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/nodes":
			if r.Header.Get("Authorization") != "Bearer valid-for-test" {
				w.WriteHeader(401)
				return
			}
			w.Write([]byte("private hub response"))
		case "/":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html><head></head><body>hub</body></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer hub.Close()
	u, _ := url.Parse(hub.URL)
	h := plugin(&monitor{rows: []Row{{Device: Device{Name: "test-device"}}}}, u, hub.Client().Transport)
	get := func(path, key string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", key)
		res := httptest.NewRecorder()
		h.ServeHTTP(res, r)
		return res
	}
	for _, key := range []string{"", "Bearer invalid"} {
		if w := get("/api/status", key); w.Code != 401 || w.Body.Len() != 0 {
			t.Fatal(w)
		}
	}
	w := get("/api/status", "Bearer valid-for-test")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "test-device") || strings.Contains(w.Body.String(), "private hub response") {
		t.Fatal(w)
	}
	html := get("/", "").Body.String()
	for _, s := range []string{"PulseHub", "clock.css", "clock.js"} {
		if !strings.Contains(html, s) {
			t.Fatal(html)
		}
	}
	for _, ext := range []string{".css", ".js"} {
		w := get("/widget"+ext, "")
		if w.Code != 200 || w.Body.Len() == 0 || w.Body.String() != get("/clock"+ext, "").Body.String() {
			t.Fatal(ext, w.Code)
		}
	}
}
