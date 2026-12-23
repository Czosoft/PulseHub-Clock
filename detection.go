package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"time"
)

const detectionFile = "/state/detection.json"

// Keep the device identity, domain and LAN settings in the read-only clock.json.
type detection struct {
	Direct                          bool
	NTPIP, PTPInterface, PTPClockID string
}

type detectionConfig struct {
	Revision uint64
	Devices  map[string]detection
}

func (d *detection) validate() error {
	if *d == (detection{}) {
		return nil
	}
	d.NTPIP = strings.TrimSpace(d.NTPIP)
	ip, err := netip.ParseAddr(d.NTPIP)
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return fmt.Errorf("请填写 NTP 服务器的内网 IPv4 地址")
	}
	d.PTPInterface = strings.TrimSpace(d.PTPInterface)
	if !ptpNIC.MatchString(d.PTPInterface) {
		return fmt.Errorf("请填写有效的 PTP 物理网卡名")
	}
	d.PTPClockID = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(d.PTPClockID), ".", ""))
	if _, err := hex.DecodeString(d.PTPClockID); err != nil || len(d.PTPClockID) != 16 {
		return fmt.Errorf("源时钟 ID 应为 16 位十六进制数，可带点号")
	}
	return nil
}

func (cfg detectionConfig) apply(base []Device) ([]Device, error) {
	devices := append([]Device(nil), base...)
	seen := map[string]bool{}
	for i := range devices {
		d := &devices[i]
		id := key(Row{Device: *d})
		opt, found := cfg.Devices[id]
		if err := opt.validate(); err != nil {
			return nil, err
		}
		if found {
			cfg.Devices[id] = opt
		}
		if opt.Direct {
			required := true
			d.PTPTransport, d.PTPInterface, d.PTPClockID, d.MonitorPTP = "L2", opt.PTPInterface, opt.PTPClockID, &required
		}
		if d.PTPTransport == "L2" {
			src := fmt.Sprintf("%s/%d/%s", d.PTPInterface, d.Domain, d.PTPClockID)
			if seen[src] {
				return nil, fmt.Errorf("该网卡、域号和源时钟 ID 已用于其他设备")
			}
			seen[src] = true
		}
	}
	return devices, nil
}

func readDetection(path string) (detectionConfig, error) {
	cfg := detectionConfig{Devices: make(map[string]detection)}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	if json.Unmarshal(data, &cfg) != nil || cfg.Devices == nil || cfg.Revision == 0 {
		return cfg, fmt.Errorf("invalid detection.json")
	}
	return cfg, nil
}

func (m *monitor) initDetection(path string) error {
	cfg, err := readDetection(path)
	if err != nil {
		return err
	}
	m.base = make([]Device, len(m.rows))
	m.wake = make([]chan struct{}, len(m.rows))
	for i, r := range m.rows {
		m.base[i] = r.Device
		m.wake[i] = make(chan struct{})
	}
	devices, err := cfg.apply(m.base)
	if err != nil {
		return err
	}
	m.detectionPath, m.settings = path, cfg
	for i, d := range devices {
		r := &m.rows[i]
		r.Device = d
		r.Detection = cfg.Devices[key(*r)]
		r.HubIP = os.Getenv("HUB_IP")
	}
	return nil
}

func (m *monitor) editDetection(w http.ResponseWriter, req *http.Request) {
	id := req.PathValue("ip") + "/" + req.PathValue("domain")
	dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 2048))
	dec.DisallowUnknownFields()
	var input struct {
		Direct                          *bool
		NTPIP, PTPInterface, PTPClockID string
	}
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF || input.Direct == nil {
		http.Error(w, "请检查检测模式和输入内容", 400)
		return
	}
	opt := detection{*input.Direct, input.NTPIP, input.PTPInterface, input.PTPClockID}
	if err := opt.validate(); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	// Serialize configuration writes without blocking packet collection during fsync.
	m.detectionMu.Lock()
	defer m.detectionMu.Unlock()
	for i, base := range m.base {
		if key(Row{Device: base}) != id {
			continue
		}
		previous := m.settings.Devices[id]
		if !opt.Direct {
			opt = previous
			opt.Direct = false
		}
		if opt != previous {
			next := detectionConfig{Revision: m.settings.Revision + 1, Devices: maps.Clone(m.settings.Devices)}
			next.Devices[id] = opt
			devices, err := next.apply(m.base)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			// The host listener is a different uid, with only the shared group and a read-only mount.
			if err = saveState(m.detectionPath, next, 0640); err != nil {
				http.Error(w, "无法写入检测配置，请检查 state 目录权限", 500)
				return
			}
			m.mu.Lock()
			m.settings = next
			r := &m.rows[i]
			d := devices[i]
			d.Name, d.Service, d.Region = r.Name, r.Service, r.Region
			*r = Row{Device: d, Detection: opt, HubIP: r.HubIP, State: "检测中", changed: time.Now().UnixMilli()}
			m.trackers[i], m.ethernet[i] = tracker{}, tracker{}
			close(m.wake[i])
			m.wake[i] = make(chan struct{})
			m.mu.Unlock()
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(opt)
		return
	}
	http.NotFound(w, req)
}
