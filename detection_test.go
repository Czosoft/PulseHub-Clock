package main

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSwitchDetection(t *testing.T) {
	file := filepath.Join(t.TempDir(), "detection.json")
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test" {
			w.WriteHeader(401)
		}
	}))
	defer hub.Close()
	u, _ := url.Parse(hub.URL)
	var m *monitor
	id := "10.0.0.7/0"
	start := func() {
		m = &monitor{past: map[string]*record{id: {Minutes: map[int64]int{}}}, trackers: make([]tracker, 1), ethernet: make([]tracker, 1)}
		if err := m.configure(strings.NewReader(`{"Devices":[{"Name":"test","IP":"10.0.0.7","PTPTransport":"L4","MonitorPTP":false}]}`), true); err != nil {
			t.Fatal(err)
		}
		if err := m.initDetection(file); err != nil {
			t.Fatal(err)
		}
	}
	start()
	send := func(body string, code int) {
		r := httptest.NewRequest("PUT", "/api/detection/"+id, strings.NewReader(body))
		if code != 401 {
			r.Header.Set("Authorization", "Bearer test")
		}
		w := httptest.NewRecorder()
		plugin(m, u, hub.Client().Transport).ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("got %d want %d: %s", w.Code, code, w.Body.String())
		}
	}
	direct := `{"Direct":true,"PTPInterface":"eno2","PTPClockID":"001122.fffe.334455","NTPIP":"10.0.0.8"}`
	send(direct, 401)
	for _, bad := range []string{`{}`, `{"Direct":true}`, strings.Replace(direct, "10.0.0.8", "127.0.0.1", 1), strings.Replace(direct, "eno2", "eth/0", 1), strings.Replace(direct, "001122", "123", 1)} {
		send(bad, 400)
	}
	old := m.wake[0]
	m.rows[0].Name = "edited"
	m.rows[0].Observation = Observation{ST: true, Position: &Position{}}
	m.rows[0].At = 10
	m.past[id].Minutes[42] = 3
	send(direct, 200)
	select {
	case <-old:
	default:
		t.Fatal("poll not interrupted")
	}
	r := m.rows[0]
	if r.Name != "edited" || r.ST || r.Position != nil || r.At != 0 || key(r) != id || m.past[id].Minutes[42] != 3 {
		t.Fatal(r)
	}
	start()
	r = m.rows[0]
	if r.PTPTransport != "L2" || !*r.MonitorPTP || r.PTPClockID != "001122fffe334455" || r.Detection.NTPIP != "10.0.0.8" {
		t.Fatal(r)
	}
	beat := func(rev uint64) { m.acceptFrame(append(binary.BigEndian.AppendUint64(nil, rev), 2, 10, 0, 0, 7)) }
	beat(0)
	if m.ethernet[0].linkBeat != 0 {
		t.Fatal("stale event")
	}
	beat(1)
	now := time.Now().UnixMilli()
	src := "001122fffe334455:1"
	if !r.acceptsPTP(packet{Source: src}) || r.acceptsPTP(packet{Source: "123456789abcdef0:1"}) {
		t.Fatal("wrong source filter")
	}
	m.ethernet[0].add(packet{Source: src, Type: "Announce"}, now)
	m.ethernet[0].add(packet{Source: src, Type: "Sync"}, now)
	m.rows[0].At = now / 1000
	m.rows[0].Observation = Observation{NTP: true, Stratum: 2}
	m.rows[0].State = probeState(m.rows[0].Observation, true)
	if got := m.snapshot(now, true)[0]; got.State != "正常" || got.Hours[23] != "ok" || m.past[id].Trends[now/60000].NTPIP != "10.0.0.8" {
		t.Fatal(got)
	}
	if got := m.snapshot(now+12000, false)[0]; got.State != "PTP 告警" {
		t.Fatal(got)
	}
	m.rows[0].Observation = Observation{}
	m.rows[0].State = probeState(Observation{}, true)
	if got := m.snapshot(now, false)[0]; got.State != "NTP 无响应" || got.Hours[23] != "warn" {
		t.Fatal(got)
	}
	if got := m.snapshot(now+12000, false)[0]; got.Hours[23] != "down" {
		t.Fatal(got)
	}
	send(`{"Direct":false}`, 200)
	if m.ethernet[0].linkBeat != 0 || m.rows[0].At != 0 {
		t.Fatal("old samples remain")
	}
	start()
	r = m.rows[0]
	if r.Detection.Direct || r.Detection.PTPInterface != "eno2" || r.PTPTransport != "L4" || *r.MonitorPTP || r.IP != "10.0.0.7" {
		t.Fatal(r)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	send(direct, 500)
	if m.rows[0].Detection.Direct {
		t.Fatal("failed save applied")
	}
}

func TestDetectionHealth(t *testing.T) {
	good := Observation{NTP: true, Stratum: 2}
	if probeState(good, false) != "位置查询失败" || probeState(good, true) != "正常" {
		t.Fatal("position policy")
	}
	for _, tc := range []struct {
		o    Observation
		want string
	}{
		{Observation{}, "NTP 无响应"}, {Observation{NTP: true}, "拒绝授时"},
		{Observation{NTP: true, Stratum: 2, Leap: 3}, "未同步"}, {Observation{NTP: true, Stratum: 16}, "未同步"},
	} {
		if got := probeState(tc.o, true); got != tc.want {
			t.Fatalf("%q want %q", got, tc.want)
		}
	}
}
