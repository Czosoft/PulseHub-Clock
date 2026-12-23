package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const socketPath = "/state/ptp.sock"
const group = "224.0.1.129"

// Only the listener uses host networking. It cannot read the dashboard key.
func listenPTP() error {
	var m monitor
	f, err := os.Open("/clock.json")
	if err != nil {
		return err
	}
	defer f.Close()
	if err = m.configure(f, true); err != nil {
		return err
	}
	var mu sync.Mutex
	var out *net.UnixConn
	send := func(data []byte) {
		mu.Lock()
		defer mu.Unlock()
		if out == nil {
			out, _ = net.DialUnix("unixgram", nil, &net.UnixAddr{Name: socketPath, Net: "unixgram"})
		}
		if out != nil {
			out.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
			if _, e := out.Write(data); e != nil {
				out.Close()
				out = nil
			}
		}
	}
	base := make([]Device, len(m.rows))
	for i, r := range m.rows {
		base[i] = r.Device
	}
	var stop context.CancelFunc
	var active uint64
	var workers sync.WaitGroup
	for {
		cfg, err := readDetection(detectionFile)
		if err == nil && (stop == nil || cfg.Revision != active) {
			var devices []Device
			devices, err = cfg.apply(base)
			if err == nil {
				if stop != nil {
					stop()
					workers.Wait()
				}
				ctx, cancel := context.WithCancel(context.Background())
				stop, active = cancel, cfg.Revision
				// A frame from the previous listener must not populate the new device state.
				startListeners(ctx, &workers, devices, func(b []byte) {
					send(append(binary.BigEndian.AppendUint64(nil, cfg.Revision), b...))
				})
			}
		}
		if err != nil {
			log.Printf("PTP detection settings: %v", err)
		}
		time.Sleep(time.Second)
	}
}

func startListeners(ctx context.Context, workers *sync.WaitGroup, devices []Device, send func([]byte)) {
	allowed := map[string]uint8{}
	groups := map[string][]Device{}
	for _, d := range devices {
		if d.MonitorPTP != nil && !*d.MonitorPTP {
			continue
		}
		if d.PTPTransport == "L2" {
			groups[d.PTPInterface] = append(groups[d.PTPInterface], d)
		} else {
			allowed[d.IP] = d.Domain
			if d.PTPTransport == "AUTO" {
				groups[""] = append(groups[""], d)
			}
		}
	}
	launch := func(label string, listen func() error) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for ctx.Err() == nil {
				err := listen()
				if ctx.Err() != nil {
					return
				}
				log.Printf("%s: %v; retrying in 5s", label, err)
				select {
				case <-ctx.Done():
					return
				case <-time.After(5 * time.Second):
				}
			}
		}()
	}
	if len(allowed) > 0 {
		launch("PTP UDP", func() error { return listenUDP(ctx, allowed, send) })
	}
	for name, list := range groups {
		launch("L2 "+name, func() error { return listenEthernet(ctx, name, list, send) })
	}
}

func hubInterface() (*net.Interface, error) {
	var iface *net.Interface
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	for i := range interfaces {
		addrs, _ := interfaces[i].Addrs()
		for _, addr := range addrs {
			ip, _, _ := net.ParseCIDR(addr.String())
			if ip.String() == os.Getenv("HUB_IP") {
				iface = &interfaces[i]
			}
		}
	}
	if iface == nil {
		return nil, fmt.Errorf("HUB_IP is not on a host interface")
	}
	return iface, nil
}

func listenUDP(ctx context.Context, allowed map[string]uint8, send func([]byte)) error {
	iface, err := hubInterface()
	if err != nil {
		return err
	}
	var readers sync.WaitGroup
	defer readers.Wait()
	errors := make(chan error, 2)
	for _, port := range []int{319, 320} {
		conn, e := net.ListenMulticastUDP("udp4", iface, &net.UDPAddr{IP: net.ParseIP(group), Port: port})
		if e != nil {
			return e
		}
		defer conn.Close()
		readers.Add(1)
		go func() {
			defer readers.Done()
			var buf [2048]byte
			for {
				n, addr, err := conn.ReadFromUDP(buf[6:])
				if err != nil {
					errors <- err
					return
				}
				domain, ok := allowed[addr.IP.String()]
				if !ok || n < 34 || buf[10] != domain {
					continue
				}
				if _, ok := decodePTP(buf[6:6+n], port); !ok {
					continue
				}
				copy(buf[:4], addr.IP.To4())
				binary.BigEndian.PutUint16(buf[4:6], uint16(port))
				send(buf[:6+n])
			}
		}()
	}
	log.Print("PTPv2 UDP multicast listener ready on ", iface.Name)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-errors:
			return err
		case <-tick.C:
			send([]byte{1})
		}
	}
}

// Only use complete, unique neighbors on the Hub interface. Never assign an
// unknown source by domain alone, even when there is only one configured clock.
func localNeighbors(raw, iface string) map[string]string {
	neighbors := map[string]string{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 6 || fields[5] != iface || (fields[2] != "0x2" && fields[2] != "0x6") {
			continue
		}
		mac := strings.ToLower(fields[3])
		if old, ok := neighbors[mac]; ok && old != fields[0] {
			neighbors[mac] = ""
		} else {
			neighbors[mac] = fields[0]
		}
	}
	return neighbors
}

// An Ethernet PTP message has no IP header. The configured IP is only the
// internal device key. Port zero distinguishes it from UDP in the local socket.
func forwardEthernet(buf []byte, devices []Device, sourceIP string, send func([]byte)) {
	if len(buf) < 6+34 {
		return
	}
	p, ok := decodePTP(buf[6:], 0)
	if !ok {
		return
	}
	for _, d := range devices {
		if d.acceptsPTP(p) && (d.PTPTransport == "L2" || d.IP == sourceIP) {
			copy(buf[:4], net.ParseIP(d.IP).To4())
			binary.BigEndian.PutUint16(buf[4:], 0)
			send(buf[:6+p.Size])
			return
		}
	}
}

func (d Device) acceptsPTP(p packet) bool {
	if (d.MonitorPTP != nil && !*d.MonitorPTP) || p.Domain != d.Domain {
		return false
	}
	if d.PTPTransport == "L2" {
		return p.Port == 0 && strings.HasPrefix(p.Source, d.PTPClockID+":")
	}
	return (d.PTPTransport == "AUTO" && p.Port == 0) || p.Port == 319 || p.Port == 320
}

func (m *monitor) receivePTP() error {
	if err := os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	s, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: socketPath, Net: "unixgram"})
	if err != nil {
		return err
	}
	if err = os.Chmod(socketPath, 0660); err != nil {
		s.Close()
		return err
	}
	go func() {
		var buf [2056]byte
		for {
			n, _, err := s.ReadFromUnix(buf[:])
			if err != nil {
				log.Print(err)
				return
			}
			m.acceptFrame(buf[:n])
		}
	}()
	return nil
}

func (m *monitor) acceptFrame(frame []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(frame) < 9 || binary.BigEndian.Uint64(frame) != m.settings.Revision {
		return
	}
	buf := frame[8:]
	n := len(buf)
	now := time.Now().UnixMilli()
	if n == 1 && buf[0] == 1 {
		m.heartbeat = now
		return
	}
	if n == 5 && (buf[0] == 2 || buf[0] == 3) {
		ip := net.IP(buf[1:5]).String()
		for i, r := range m.rows {
			if r.IP == ip && r.PTPTransport != "L4" {
				if buf[0] == 2 {
					m.ethernet[i].linkBeat = now
				} else {
					m.ethernet[i].unidentified = now
				}
			}
		}
		return
	}
	if n < 40 {
		return
	}
	p, ok := decodePTP(buf[6:n], int(binary.BigEndian.Uint16(buf[4:6])))
	if !ok {
		return
	}
	ip := net.IP(buf[:4]).String()
	for i, r := range m.rows {
		if r.IP == ip && r.acceptsPTP(p) {
			if p.Port == 0 {
				m.ethernet[i].add(p, now)
			} else {
				m.trackers[i].add(p, now)
			}
			break
		}
	}
}

type packet struct {
	Type                                string
	Domain, Class, Priority1, Priority2 uint8
	Port, Size                          int
	Source, Grandmaster                 string
	Sequence, Steps                     uint16
	TwoStep                             bool
	LogInterval                         int8
	At                                  int64
}

func decodePTP(b []byte, port int) (packet, bool) {
	var p packet
	if len(b) < 34 || b[1]&15 != 2 {
		return p, false
	}
	size := int(binary.BigEndian.Uint16(b[2:4]))
	if size < 44 || size > len(b) {
		return p, false
	}
	switch b[0] & 15 {
	case 0:
		if port != 0 && port != 319 {
			return p, false
		}
		p.Type = "Sync"
		p.TwoStep = b[6]&2 != 0
	case 8:
		if port != 0 && port != 320 {
			return p, false
		}
		p.Type = "Follow_Up"
	case 11:
		if (port != 0 && port != 320) || size < 64 {
			return p, false
		}
		p.Type = "Announce"
		p.Priority1 = b[47]
		p.Class = b[48]
		p.Priority2 = b[52]
		p.Grandmaster = fmt.Sprintf("%x", b[53:61])
		p.Steps = binary.BigEndian.Uint16(b[61:63])
	default:
		return p, false
	}
	p.Port = port
	p.Size = size
	p.Domain = b[4]
	p.Source = fmt.Sprintf("%x:%d", b[20:28], binary.BigEndian.Uint16(b[28:30]))
	p.Sequence = binary.BigEndian.Uint16(b[30:32])
	p.LogInterval = int8(b[33])
	return p, true
}

type ptpStatus struct {
	ObservationNote        string
	State                  string
	Sync, Follow, Announce packet
	Paired, Expected       int
	Seen                   bool
}
type sequencePair struct{ sync, follow int64 }
type packetBucket struct {
	second int64
	counts [3]int
}
type tracker struct {
	traffic [60]packetBucket
	ptpStatus
	pairs                         map[uint16]sequencePair
	source                        string
	first, linkBeat, unidentified int64
}

func (t *tracker) add(p packet, now int64) {
	if t.source != p.Source {
		*t = tracker{linkBeat: t.linkBeat, source: p.Source, first: now, pairs: make(map[uint16]sequencePair)}
	}
	p.At = now
	t.Seen = true
	sec := now / 1000
	slot := &t.traffic[sec%60]
	if slot.second != sec {
		*slot = packetBucket{second: sec}
	}
	switch p.Type {
	case "Announce":
		slot.counts[2]++
		t.Announce = p
		return
	case "Sync":
		slot.counts[0]++
		t.Sync = p
	case "Follow_Up":
		slot.counts[1]++
		t.Follow = p
	}
	pair := t.pairs[p.Sequence]
	if p.Type == "Sync" {
		if !p.TwoStep {
			return
		}
		pair.sync = now
	} else {
		pair.follow = now
	}
	t.pairs[p.Sequence] = pair
}
func ptpTimeout(p packet) int64 {
	if p.LogInterval < 0 || p.LogInterval > 7 {
		return 6000
	}
	return max(int64(6000), int64(3000)<<p.LogInterval)
}
func (t *tracker) status(now, heartbeat, started int64, required *bool) ptpStatus {
	s := t.ptpStatus
	for id, p := range t.pairs {
		if max(p.sync, p.follow) < now-60000 {
			delete(t.pairs, id)
			continue
		}
		if p.sync == 0 || p.sync < now-60000 {
			continue
		}
		paired := p.follow != 0 && p.follow-p.sync <= 2000 && p.sync-p.follow <= 2000
		if paired || now-p.sync >= 2000 {
			s.Expected++
		}
		if paired {
			s.Paired++
		}
	}
	switch {
	case required != nil && !*required:
		s.State = "已停用"
	case now-started < 8000 && (heartbeat == 0 || s.Sync.At == 0 || s.Announce.At == 0):
		s.State = "等待报文"
	case now-heartbeat > 4000 || heartbeat == 0:
		s.State = "监听中断"
	case !s.Seen && required == nil:
		s.State = "未检测到"
	case !s.Seen:
		s.State = "未收到报文"
	case now-t.first < 8000 && (s.Sync.At == 0 || s.Announce.At == 0):
		s.State = "等待报文"
	case s.Sync.At == 0:
		s.State = "未收到 Sync"
	case now-s.Sync.At > ptpTimeout(s.Sync):
		s.State = "Sync 中断"
	case s.Announce.At == 0:
		s.State = "未收到 Announce"
	case now-s.Announce.At > ptpTimeout(s.Announce):
		s.State = "Announce 中断"
	case s.Sync.TwoStep && s.Expected == 0:
		s.State = "等待配对"
	case s.Sync.TwoStep && s.Paired < s.Expected:
		s.State = "配对不全"
	default:
		s.State = "正常"
	}
	return s
}
