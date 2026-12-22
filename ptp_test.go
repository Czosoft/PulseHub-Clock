package main

import (
	"encoding/binary"
	"net"
	"strings"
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

func TestEthernetSourceAndTransport(t *testing.T) {
	const cfg = `{"Name":"A","IP":"10.0.0.2","Domain":7,"PTPTransport":"L2","PTPInterface":"eno2","PTPClockID":"001122.FFFE.334455"}`
	var m monitor
	if err := m.configure(strings.NewReader("{\"Devices\":["+cfg+",{\"Name\":\"B\",\"IP\":\"10.0.0.3\"}]}"), true); err != nil {
		t.Fatal(err)
	}
	a, b := m.rows[0].Device, m.rows[1].Device
	if b.PTPTransport != "AUTO" || a.PTPClockID != "001122fffe334455" {
		t.Fatal(a, b)
	}
	var track tracker
	devices := []Device{a}
	count := 0
	send := func(data []byte) {
		count++
		p, ok := decodePTP(data[6:], int(binary.BigEndian.Uint16(data[4:6])))
		if !ok || p.Port != 0 || net.IP(data[:4]).String() != a.IP || !a.acceptsPTP(p) {
			t.Fatal(p)
		}
		track.add(p, 10000)
		p.Port = 320
		if a.acceptsPTP(p) {
			t.Fatal("UDP passed as L2")
		}
		p.Port, p.Domain = 0, 0
		b.PTPTransport = "L4"
		if b.acceptsPTP(p) {
			t.Fatal("L2 passed as UDP")
		}
	}
	buf := make([]byte, 6+64)
	frame := buf[6:]
	frame[1], frame[3], frame[4], frame[6] = 2, 44, 7, 2
	binary.BigEndian.PutUint64(frame[20:28], 0x001122fffe334455)
	forwardEthernet(buf[:40], devices, "", send)
	frame[4] = 8
	forwardEthernet(buf, devices, "", send)
	frame[4], frame[20] = 7, 1
	forwardEthernet(buf, devices, "", send)
	frame[20] = 0
	forwardEthernet(buf, devices, "", send)
	frame[0] = 8
	forwardEthernet(buf, devices, "", send)
	frame[0], frame[3] = 11, 64
	forwardEthernet(buf, devices, "", send)
	if p := track.status(11000, 11000, 0, nil); count != 3 || p.State != "正常" || p.Paired != 1 {
		t.Fatal(count, p)
	}
	for _, bad := range []string{
		strings.Replace(cfg, "eno2", "bad;nic", 1), strings.Replace(cfg, "L2", "L5", 1),
		strings.Replace(cfg, "334455", "zz", 1), cfg + "," + strings.Replace(cfg, "10.0.0.2", "10.0.0.3", 1),
	} {
		var m monitor
		if m.configure(strings.NewReader("{\"Devices\":["+bad+"]}"), true) == nil {
			t.Fatal(bad)
		}
	}
}

func TestAutoDetectEthernetWithoutCrossPairing(t *testing.T) {
	const mac = "00:11:22:33:44:55"
	const neighbor = "10.0.0.7 0x1 0x2 " + mac + " * bridge0\n"
	n := localNeighbors(neighbor+"10.0.0.6 0x1 0x0 "+mac+" * bridge0\n", "bridge0")
	if n[mac] != "10.0.0.7" || localNeighbors(neighbor, "eno2")[mac] != "" ||
		localNeighbors(neighbor+"10.0.0.8 0x1 0x2 "+mac+" * bridge0\n", "bridge0")[mac] != "" {
		t.Fatal(n)
	}
	dev := Device{IP: "10.0.0.7", PTPTransport: "AUTO"}
	m := monitor{trackers: make([]tracker, 1), ethernet: make([]tracker, 1), heartbeat: 20000}
	m.ethernet[0].linkBeat = 20000
	buf := make([]byte, 6+64)
	frame := buf[6:]
	frame[1], frame[3], frame[6] = 2, 44, 2
	count := 0
	send := func(b []byte) {
		count++
		p, ok := decodePTP(b[6:], 0)
		if !ok || net.IP(b[:4]).String() != dev.IP {
			t.Fatal(p)
		}
		m.ethernet[0].add(p, 16000)
	}
	forwardEthernet(buf, []Device{dev}, "", send)
	forwardEthernet(buf, []Device{dev}, "10.0.0.8", send)
	if count != 0 {
		t.Fatal("unverified source")
	}
	forwardEthernet(buf, []Device{dev}, n[mac], send)
	frame[0], frame[3] = 11, 64
	forwardEthernet(buf, []Device{dev}, n[mac], send)
	frame[0], frame[3] = 8, 44
	follow, _ := decodePTP(frame, 320)
	m.trackers[0].add(follow, 16000)
	r := Row{Device: dev}
	if p := m.observedPTP(0, &r, 20000); p.State != "配对不全" || r.PTPTransport != "L2" {
		t.Fatal(p)
	}
	forwardEthernet(buf, []Device{dev}, n[mac], send)
	r.Device = dev
	if p := m.observedPTP(0, &r, 20000); p.State != "正常" || r.PTPTransport != "L2" {
		t.Fatal(p)
	}
	if dev.PTPTransport != "AUTO" {
		t.Fatal("configuration mutated")
	}
}

func TestPTPRestartAndSignalLoss(t *testing.T) {
	r := Row{Device: Device{IP: "10.0.0.7", PTPTransport: "AUTO"}, At: 1, State: "正常"}
	rec := &record{Seen: true, Minutes: map[int64]int{}}
	m := monitor{rows: []Row{r}, trackers: make([]tracker, 1), ethernet: make([]tracker, 1), past: map[string]*record{key(r): rec}}
	check := func(now int64, state, ptp string) {
		t.Helper()
		m.heartbeat = now
		row := m.snapshot(now, true)[0]
		if row.State != state || row.PTP.State != ptp || !rec.Seen {
			t.Fatalf("at %d: %s / %s, history=%v", now, row.State, row.PTP.State, rec.Seen)
		}
	}
	eth := &m.ethernet[0]
	check(2000, "检测中", "等待报文")
	check(9000, "PTP 告警", "L2 监听不可用")
	eth.linkBeat = 10000
	check(10000, "PTP 告警", "未收到报文")
	eth.unidentified = 11000
	check(11000, "PTP 告警", "L2 来源未确认")
	eth.add(packet{Type: "Announce", Source: "a"}, 12000)
	eth.linkBeat = 21000
	check(21000, "PTP 告警", "未收到 Sync")
	eth.add(packet{Type: "Sync", Source: "a"}, 22000)
	eth.add(packet{Type: "Announce", Source: "a"}, 22000)
	check(22000, "正常", "正常")
	eth.linkBeat = 30000
	check(30000, "PTP 告警", "Sync 中断")
	off := false
	m.rows[0].MonitorPTP = &off
	check(31000, "正常", "已停用")
}

func TestPTPOptionalDoesNotAlertOnUnknownSource(t *testing.T) {
	r := Row{Device: Device{IP: "10.0.0.7", PTPTransport: "AUTO"}, At: 1, State: "正常"}
	rec := &record{Minutes: map[int64]int{}}
	m := monitor{rows: []Row{r}, trackers: make([]tracker, 1), ethernet: []tracker{{linkBeat: 9000, unidentified: 9000}}, past: map[string]*record{key(r): rec}, heartbeat: 9000}
	row := m.snapshot(9000, true)[0]
	if row.State != "正常" || rec.Seen || row.PTP.State != "L2 来源未确认" {
		t.Fatal(row)
	}
}
