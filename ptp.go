package main

import (
	"encoding/binary"
	"fmt"
	"log"
	"net"
	"os"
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
	allowed := map[string]uint8{}
	for _, r := range m.rows {
		if r.MonitorPTP == nil || *r.MonitorPTP {
			allowed[r.IP] = r.Domain
		}
	}
	if len(allowed) == 0 {
		log.Print("PTP disabled")
		for {
			time.Sleep(time.Hour)
		}
	}
	var iface *net.Interface
	interfaces, err := net.Interfaces()
	if err != nil {
		return err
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
		return fmt.Errorf("HUB_IP is not on a host interface")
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
	for _, port := range []int{319, 320} {
		conn, e := net.ListenMulticastUDP("udp4", iface, &net.UDPAddr{IP: net.ParseIP(group), Port: port})
		if e != nil {
			return e
		}
		go func() {
			var buf [2048]byte
			for {
				n, addr, err := conn.ReadFromUDP(buf[6:])
				if err != nil {
					log.Fatal(err)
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
	log.Print("PTPv2 multicast listener ready on ", iface.Name)
	for {
		send([]byte{1})
		time.Sleep(time.Second)
	}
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
		var buf [2048]byte
		for {
			n, _, e := s.ReadFromUnix(buf[:])
			if e != nil {
				log.Print(e)
				return
			}
			now := time.Now().UnixMilli()
			if n == 1 && buf[0] == 1 {
				m.mu.Lock()
				m.heartbeat = now
				m.mu.Unlock()
				continue
			}
			if n < 40 {
				continue
			}
			p, ok := decodePTP(buf[6:n], int(binary.BigEndian.Uint16(buf[4:6])))
			if !ok {
				continue
			}
			ip := net.IP(buf[:4]).String()
			m.mu.Lock()
			for i, r := range m.rows {
				if r.IP == ip && r.Domain == p.Domain && (r.MonitorPTP == nil || *r.MonitorPTP) {
					m.trackers[i].add(p, now)
					break
				}
			}
			m.mu.Unlock()
		}
	}()
	return nil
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
		if port != 319 {
			return p, false
		}
		p.Type = "Sync"
		p.TwoStep = b[6]&2 != 0
	case 8:
		if port != 320 {
			return p, false
		}
		p.Type = "Follow_Up"
	case 11:
		if port != 320 || size < 64 {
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
	State                  string
	Sync, Follow, Announce packet
	Paired, Expected       int
	Seen                   bool
}
type sequencePair struct{ sync, follow int64 }
type tracker struct {
	ptpStatus
	pairs  map[uint16]sequencePair
	source string
	first  int64
}

func (t *tracker) add(p packet, now int64) {
	if t.source != p.Source {
		*t = tracker{source: p.Source, first: now, pairs: make(map[uint16]sequencePair)}
	}
	p.At = now
	t.Seen = true
	switch p.Type {
	case "Announce":
		t.Announce = p
		return
	case "Sync":
		t.Sync = p
	case "Follow_Up":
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
	case s.Sync.At == 0 || now-s.Sync.At > ptpTimeout(s.Sync):
		s.State = "Sync 中断"
	case s.Announce.At == 0 || now-s.Announce.At > ptpTimeout(s.Announce):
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
