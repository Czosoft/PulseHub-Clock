package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"time"
)

const historyFile = "/state/history.json"

type record struct {
	Seen    bool
	Minutes map[int64]int
}

func key(r Row) string { return fmt.Sprintf("%s/%d", r.IP, r.Domain) }
func (m *monitor) loadHistory() {
	saved := map[string]*record{}
	if b, e := os.ReadFile(historyFile); e == nil {
		if err := json.Unmarshal(b, &saved); err != nil {
			log.Print("invalid history: ", err)
			saved = nil
		}
	} else if !os.IsNotExist(e) {
		log.Print(e)
	}
	m.past = map[string]*record{}
	for i, r := range m.rows {
		rec := saved[key(r)]
		if rec == nil || rec.Minutes == nil {
			rec = &record{Minutes: map[int64]int{}}
		}
		m.past[key(r)] = rec
		m.trackers[i].Seen = rec.Seen
	}
}

func (rec *record) hours(now int64, level int, write bool) (hours [24]string) {
	minute := now / 60000
	if write && level > 0 {
		rec.Minutes[minute] = max(rec.Minutes[minute], level)
	}
	var peak [24]int
	peak[23] = level
	for at, v := range rec.Minutes {
		age := minute - at
		if age < 0 || age >= 1440 || v < 1 || v > 3 {
			if write {
				delete(rec.Minutes, at)
			}
			continue
		}
		idx := 23 - age/60
		peak[idx] = max(peak[idx], v)
	}
	for i, v := range peak {
		hours[i] = [4]string{"", "ok", "warn", "down"}[v]
	}
	return
}

func (m *monitor) snapshot(now int64, write bool) []Row {
	m.mu.Lock()
	defer m.mu.Unlock()
	rows := append([]Row(nil), m.rows...)
	for i := range rows {
		r := &rows[i]
		if i >= len(m.trackers) {
			continue
		}
		r.Now = now
		r.PTP = m.trackers[i].status(now, m.heartbeat, m.started, r.MonitorPTP)
		rec := m.past[key(*r)]
		if write {
			rec.Seen = r.PTP.Seen
		}
		expected := r.PTP.Seen
		if r.MonitorPTP != nil {
			expected = *r.MonitorPTP
		}
		level := 1
		switch {
		case r.At == 0:
			level = 0
		case r.State == "未响应":
			level = 3
			if r.PTP.State == "正常" {
				level = 2
				r.State = "仅 PTP 响应"
			}
		case r.State != "正常":
			level = 2
		case expected:
			switch r.PTP.State {
			case "等待配对", "等待报文":
				level = 0
				r.State = "检测中"
			case "正常":
			default:
				level = 2
				r.State = "PTP 告警"
			}
		}
		r.Hours = rec.hours(now, level, write)
	}
	return rows
}

func (m *monitor) collect() {
	var previous []byte
	for range time.Tick(time.Second) {
		m.snapshot(time.Now().UnixMilli(), true)
		// Only this goroutine changes the history after startup.
		data, err := json.Marshal(m.past)
		if err != nil {
			log.Print(err)
			continue
		}
		if string(data) == string(previous) {
			continue
		}
		if err = os.WriteFile(historyFile+".tmp", data, 0600); err == nil {
			err = os.Rename(historyFile+".tmp", historyFile)
		}
		if err != nil {
			log.Print("cannot persist history: ", err)
			time.Sleep(5 * time.Second)
			continue
		}
		previous = data
	}
}
