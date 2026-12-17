package main

import (
	"encoding/binary"
	"testing"
)

func TestPTPPairAndTimeout(t *testing.T) {
	frame := make([]byte, 64)
	frame[0] = 11
	frame[1] = 2
	frame[4] = 7
	frame[33] = 1
	frame[48] = 5
	frame[52] = 50
	binary.BigEndian.PutUint16(frame[2:], 64)
	a, ok := decodePTP(frame, 320)
	if !ok || a.Class != 5 || a.Priority2 != 50 || a.Domain != 7 {
		t.Fatal(a)
	}
	if _, ok := decodePTP(frame[:63], 320); ok {
		t.Fatal("truncated announce")
	}
	frame[0] = 0
	frame[6] = 2
	frame[31] = 8
	frame[33] = 0
	frame[3] = 44
	s, ok := decodePTP(frame[:44], 319)
	if !ok || !s.TwoStep || s.Sequence != 8 {
		t.Fatal(s)
	}
	if _, ok := decodePTP(frame, 320); ok {
		t.Fatal("wrong port")
	}
	frame[0] = 8
	f, ok := decodePTP(frame, 320)
	if !ok {
		t.Fatal(f)
	}
	var track tracker
	track.add(a, 100000)
	track.add(f, 100100)
	track.add(s, 100120)
	track.add(s, 100121)
	if p := track.status(101000, 101000, 0, nil); p.State != "正常" || p.Expected != 1 || p.Paired != 1 {
		t.Fatal(p)
	}
	s.Sequence++
	track.add(s, 101000)
	if p := track.status(103100, 103100, 0, nil); p.State != "配对不全" {
		t.Fatal(p)
	}
	if p := track.status(110000, 110000, 0, nil); p.State != "Sync 中断" {
		t.Fatal(p)
	}
	if p := track.status(110000, 102000, 0, nil); p.State != "监听中断" {
		t.Fatal(p)
	}
	if p := track.status(171000, 171000, 0, nil); p.Expected != 0 {
		t.Fatal(p)
	}
}
func TestHourlyWorstAndGap(t *testing.T) {
	r := record{Minutes: map[int64]int{}}
	now := int64(2000 * 60000)
	r.hours(now-1440*60000, 3, true)
	r.hours(now-1439*60000, 1, true)
	r.hours(now-60*60000, 2, true)
	r.hours(now-59*60000, 3, true)
	h := r.hours(now, 1, true)
	if h[0] != "ok" || h[1] != "" || h[22] != "warn" || h[23] != "down" || len(r.Minutes) != 4 {
		t.Fatal(h)
	}
}
