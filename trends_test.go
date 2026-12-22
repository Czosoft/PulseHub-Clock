package main

import (
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestNTPMeasurement(t *testing.T) {
	// Simulate a 2 ms round trip with 200 us at the server. Cross an NTP era.
	b := make([]byte, 48)
	b[1] = 1
	base := ^uint64(0) - 2000000
	binary.BigEndian.PutUint64(b[24:], base)
	timestamp := func(at int64) uint64 { return base + uint64(at*(1<<32)/1000000) }
	now := time.Now()
	for _, shift := range []int64{-1500, 0, 500} {
		binary.BigEndian.PutUint64(b[32:], timestamp(900+shift))
		binary.BigEndian.PutUint64(b[40:], timestamp(1100+shift))
		res := ntpMetrics(b, now, now.Add(2*time.Millisecond))
		if res == nil || res.RTT != 2000 || res.Offset == nil || *res.Offset != float64(shift) {
			t.Fatalf("shift %d: %+v", shift, res)
		}
	}
	b[0] = 0xc0
	if p := ntpMetrics(b, now, now.Add(2*time.Millisecond)); p.Offset != nil || p.RTT != 2000 {
		t.Fatal(p)
	}
}

func TestMinuteTrends(t *testing.T) {
	var rec record
	if err := json.Unmarshal([]byte(`{"Seen":true,"Minutes":{"1999":2}}`), &rec); err != nil {
		t.Fatal(err)
	}
	r := Row{Device: Device{IP: "10.0.0.7", PTPTransport: "AUTO"}, At: 120001, Observation: Observation{NTP: true, Stratum: 1}, State: "正常"}
	m := monitor{rows: []Row{r}, trackers: make([]tracker, 1), ethernet: make([]tracker, 1), past: map[string]*record{key(r): &rec}, heartbeat: 120002000}
	track := &m.ethernet[0]
	track.linkBeat = m.heartbeat
	track.add(packet{Type: "Sync", Source: "clock", TwoStep: true, Sequence: 1}, 119942000)
	track.add(packet{Type: "Sync", Source: "clock", TwoStep: true, Sequence: 2}, 120001900)
	track.add(packet{Type: "Follow_Up", Source: "clock", Sequence: 2}, 120001950)
	track.add(packet{Type: "Announce", Source: "clock"}, 120001970)
	m.snapshot(m.heartbeat, true)
	p := rec.Trends[2000]
	if rec.Minutes[1999] != 2 || p.PTP == nil || p.PTP.Mode != "L2" || p.PTP.Counts != [3]int{1, 1, 1} || p.Stratum == nil || *p.Stratum != 1 {
		t.Fatal(p)
	}
	track.linkBeat = 120011000
	m.snapshot(track.linkBeat, true)
	if rec.Trends[2000].Alert != "Sync 中断" {
		t.Fatal(rec.Trends)
	}
	track.linkBeat = 120070000
	m.snapshot(track.linkBeat, true)
	if p := rec.Trends[2001]; p.PTP == nil || p.PTP.Counts != [3]int{} || p.Stratum != nil {
		t.Fatal(p)
	}
	m.snapshot(120130000, true)
	if rec.Trends[2002].PTP != nil {
		t.Fatal("listener failure recorded as zero traffic")
	}
	m.snapshot(3440*60000, true)
	if _, ok := rec.Trends[2000]; ok || rec.Minutes[1999] != 0 {
		t.Fatal("stale data")
	}
	if _, ok := rec.Trends[2001]; !ok {
		t.Fatal("lost in-range data")
	}
}
func TestHistoryRequiresHubLogin(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ok" {
			w.WriteHeader(401)
		}
	}))
	defer hub.Close()
	u, _ := url.Parse(hub.URL)
	m := monitor{past: map[string]*record{"10.0.0.1/7": {Minutes: map[int64]int{42: 3}}, "10.0.0.2/7": {Minutes: map[int64]int{42: 2}}}}
	h := plugin(&m, u, hub.Client().Transport)
	for _, tc := range []struct {
		path, token string
		code        int
	}{
		{"10.0.0.1/7", "", 401}, {"10.0.0.1/0", "ok", 404}, {"10.0.0.1/7", "ok", 200},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "/api/history/"+tc.path, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		h.ServeHTTP(w, req)
		if w.Code != tc.code || (tc.code == 200 && !strings.Contains(w.Body.String(), `"Minutes":{"42":3}`)) {
			t.Fatal(w)
		}
	}
}
