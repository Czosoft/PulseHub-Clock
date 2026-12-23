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
	Seen       bool
	Minutes    map[int64]int
	Trends     map[int64]trend
	lastMinute int64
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
	for _, r := range m.rows {
		rec := saved[key(r)]
		if rec == nil || rec.Minutes == nil {
			rec = &record{Minutes: map[int64]int{}}
		}
		m.past[key(r)] = rec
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

// Keep the two message streams independent. Prefer a live UDP source when
// both are present and never pair Sync and Follow_Up across transports.
func (m *monitor) observedPTP(i int, r *Row, now int64) ptpStatus {
	// History determines whether absence should alert. Only packets from
	// the current run can establish a live transport or a Sync timeout.
	required := r.MonitorPTP
	if rec := m.past[key(*r)]; required == nil && rec != nil && rec.Seen {
		required = &rec.Seen
	}
	udp := m.trackers[i].status(now, m.heartbeat, max(m.started, r.changed), required)
	if r.PTPTransport == "L4" || len(m.ethernet) <= i {
		return udp
	}
	eth := &m.ethernet[i]
	l2 := eth.status(now, eth.linkBeat, max(m.started, r.changed), required)
	if r.PTPTransport == "L2" {
		return l2
	}
	fresh := func(p ptpStatus) bool {
		return p.Sync.At != 0 && now-p.Sync.At <= ptpTimeout(p.Sync) && p.State != "监听中断"
	}
	if fresh(udp) {
		r.PTPTransport = "L4"
		return udp
	}
	if fresh(l2) {
		r.PTPTransport = "L2"
		return l2
	}
	selected := udp
	if l2.Sync.At > udp.Sync.At || (l2.Sync.At == 0 && !udp.Seen && l2.Seen) {
		r.PTPTransport = "L2"
		selected = l2
	} else if udp.Seen {
		r.PTPTransport = "L4"
	}
	if now-max(m.started, r.changed) < 8000 || selected.State == "已停用" {
		return selected
	}
	if eth.unidentified > 0 && now-eth.unidentified < 8000 {
		if !selected.Seen {
			selected.State = "L2 来源未确认"
		}
		selected.ObservationNote = "收到同域 L2 Sync，但源 MAC 未能匹配唯一的设备 IP。请核对 clock-ptp 日志和网桥邻居表。"
	} else if l2.State == "监听中断" {
		if !selected.Seen && udp.State != "监听中断" {
			selected.State = "L2 监听不可用"
		}
		selected.ObservationNote = "请检查 clock-ptp 日志、网卡和 NET_RAW 权限。"
	} else if !selected.Seen && udp.State == "监听中断" {
		selected.State = "L4 监听不可用"
		selected.ObservationNote = "L2 尚未收到本设备的报文。请检查 clock-ptp 日志和 UDP 319、320 端口。"
	} else if !selected.Seen {
		selected.ObservationNote = "本次启动尚未收到可归属到本设备的 PTP 报文。请检查域号和组播转发。"
	}
	return selected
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
		r.PTP = m.observedPTP(i, r, now)
		rec := m.past[key(*r)]
		expected := rec.Seen || r.PTP.Seen
		if write && !r.Detection.Direct {
			rec.Seen = expected
		}
		if r.MonitorPTP != nil {
			expected = *r.MonitorPTP
		}
		level := 1
		switch {
		case r.At == 0:
			level = 0
		case r.Detection.Direct && !r.NTP:
			level = 3
			if r.PTP.State == "正常" {
				level = 2
			}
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
		if write {
			track := &m.trackers[i]
			if r.PTPTransport == "L2" {
				track = &m.ethernet[i]
			}
			rec.observe(*r, track, level)
		}
		r.Hours = rec.hours(now, level, write)
	}
	return rows
}

func (m *monitor) collect() {
	var savedMinute int64
	var previous []string
	for range time.Tick(time.Second) {
		now := time.Now().UnixMilli()
		rows := m.snapshot(now, true)
		// Persist each completed minute and state changes, not every packet.
		changed := now/60000 != savedMinute
		states := make([]string, len(rows))
		for i, r := range rows {
			states[i] = r.State + "/" + r.PTP.State
			if i >= len(previous) || states[i] != previous[i] {
				changed = true
			}
		}
		if !changed {
			continue
		}
		// Only this goroutine changes the history after startup.
		data, err := json.Marshal(m.past)
		if err != nil {
			log.Print(err)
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
		previous = states
		savedMinute = now / 60000
	}
}
