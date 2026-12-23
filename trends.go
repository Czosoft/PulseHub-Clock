package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"time"
)

// Each point is the last observation of a minute. Minutes retains the worst
// status independently, including for records written before trends existed.
type trend struct {
	NTPIP   string     `json:",omitempty"`
	Stratum *uint8     `json:",omitempty"`
	Timing  *timing    `json:",omitempty"`
	PTP     *ptpSample `json:",omitempty"`
	Alert   string     `json:",omitempty"`
}
type ptpSample struct {
	Mode             string
	Counts           [3]int
	Paired, Expected int
}

func (rec *record) observe(r Row, track *tracker, level int) {
	minute := r.Now / 60000
	if rec.Trends == nil {
		rec.Trends = make(map[int64]trend)
	}
	if rec.lastMinute != minute {
		for at := range rec.Trends {
			if at > minute || minute-at >= 1440 {
				delete(rec.Trends, at)
			}
		}
		rec.lastMinute = minute
	}
	// A poll may finish just before the collector crosses a minute boundary.
	if at := r.At / 60; r.At != 0 && at <= minute && at >= minute-1 && r.NTP {
		sample := rec.Trends[at]
		stratum := r.Stratum
		sample.NTPIP = r.IP
		if r.Detection.Direct {
			sample.NTPIP = r.Detection.NTPIP
		}
		sample.Stratum = &stratum
		sample.Timing = r.Timing
		rec.Trends[at] = sample
	}
	sample := rec.Trends[minute]
	if level >= 2 && level >= rec.Minutes[minute] {
		sample.Alert = r.State
		if r.State == "PTP 告警" {
			sample.Alert = r.PTP.State
		}
	}
	sample.PTP = nil
	if r.PTP.Seen && r.PTP.State != "监听中断" && r.PTP.State != "已停用" {
		ptp := &ptpSample{Mode: r.PTPTransport}
		for _, b := range track.traffic {
			age := r.Now/1000 - b.second
			if age >= 0 && age < 60 {
				for i, v := range b.counts {
					ptp.Counts[i] += v
				}
			}
		}
		if r.PTP.Sync.TwoStep {
			ptp.Paired, ptp.Expected = r.PTP.Paired, r.PTP.Expected
		}
		sample.PTP = ptp
	}
	rec.Trends[minute] = sample
}

// Fetch only the selected device and only when its history is opened.
// Point values are replaced, never mutated after publication.
func (m *monitor) history(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("ip") + "/" + r.PathValue("domain")
	m.mu.RLock()
	rec := m.past[id]
	if rec == nil {
		m.mu.RUnlock()
		http.NotFound(w, r)
		return
	}
	data := struct {
		Now     int64
		Minutes map[int64]int
		Trends  map[int64]trend
	}{time.Now().UnixMilli(), maps.Clone(rec.Minutes), maps.Clone(rec.Trends)}
	m.mu.RUnlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}
