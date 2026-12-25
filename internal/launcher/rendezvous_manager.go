package launcher

import (
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// RendezvousStatus reports the launcher-managed rendezvous server state.
type RendezvousStatus struct {
	Running   bool   `json:"running"`
	Managed   bool   `json:"managed"`  // started through this UI
	External  bool   `json:"external"` // healthy :7331 responder this launcher didn't start
	Port      string `json:"port"`
	LANIP     string `json:"lan_ip"`
	LANSuffix string `json:"lan_suffix"`
	PublicIP  string `json:"public_ip,omitempty"` // explicit config override or auto-detected
	Detail    string `json:"detail,omitempty"`
}

// PrimaryIPv4 detects the machine's non-loopback IPv4 and its /24, used both
// for the LAN IP display and the rendezvous's private-range override.
func PrimaryIPv4() (ip net.IP, cidr string) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, ""
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP.To4() == nil || ipNet.IP.IsLoopback() {
			continue
		}
		ones, _ := ipNet.Mask.Size()
		if ones == 24 {
			return ipNet.IP, ipNet.IP.String() + "/24"
		}
		ip, cidr = ipNet.IP, ipNet.IP.String()+"/24"
	}
	return ip, cidr
}

func (l *Launcher) rendezvousPort(cfg *Config) string {
	if cfg != nil && cfg.RendezvousPort != "" {
		return cfg.RendezvousPort
	}
	return "7331"
}

func (l *Launcher) healthyRendezvous(port string) bool {
	client := &http.Client{Timeout: 900 * time.Millisecond}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// StartRendezvous spawns this launcher binary in rendezvous mode. If the port
// is already served by a healthy instance (this one, or an external launch),
// it reports running instead of failing.
func (l *Launcher) StartRendezvous() RendezvousStatus {
	l.rvMu.Lock()
	defer l.rvMu.Unlock()
	cfg := l.Config()
	port := l.rendezvousPort(&cfg)
	st := RendezvousStatus{Port: port}

	self, _ := os.Executable()
	l.rvExternal = l.healthyRendezvous(port)
	if l.rvCmd != nil {
		// Liveness = the reaper channel hasn't closed (no signal probes —
		// Signal(SIGTERM) as a "is alive" check actually killed the child).
		dead := false
		if l.rvDone != nil {
			select {
			case <-l.rvDone:
				dead = true
			default:
			}
		}
		if !dead && l.healthyRendezvous(port) {
			st.Running, st.Managed = true, true
			return st
		}
		l.rvCmd, l.rvDone = nil, nil
	}
	if l.healthyRendezvous(port) {
		l.rvExternal = true
		st.Running, st.External = true, true
		st.Detail = "already running (not started by this window)"
		return st
	}

	ip, cidr := PrimaryIPv4()
	if ip != nil {
		st.LANIP = ip.String()
	}
	st.LANSuffix = cidr

	exe := self
	runtimeDir := l.runtimeDir
	publicIP := publicIPOrEmpty(&cfg)
	if publicIP == "" {
		publicIP = detectPublicIP()
	}
	st.PublicIP = publicIP
	cmd := exec.Command(exe,
		"-serve-rendezvous",
		"-rv-listen", ":"+port,
		"-rv-private-net", cidr,
		"-rv-public-ip", publicIP,
	)
	cmd.Env = append(os.Environ(), "BRAWLBACK_LITE_CHILD=1")
	cmd.Dir = runtimeDir
	logPath := filepath.Join(runtimeDir, "rendezvous.log")
	if f, ferr := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); ferr == nil {
		cmd.Stdout = f
		cmd.Stderr = f
	}
	if runtime.GOOS == "windows" {
		hideWindow(cmd)
	}
	if err := cmd.Start(); err != nil {
		st.Detail = "could not start: " + err.Error()
		return st
	}
	l.rvCmd = cmd
	l.rvPID = cmd.Process.Pid
	l.rvPort = port

	reapDone := make(chan struct{})
	l.rvDone = reapDone
	go func() {
		_ = cmd.Wait()
		close(reapDone)
		l.rvMu.Lock()
		if l.rvDone == reapDone {
			l.rvCmd, l.rvDone = nil, nil
		}
		l.rvMu.Unlock()
	}()

	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if l.healthyRendezvous(port) {
			st.Running, st.Managed = true, true
			return st
		}
		select {
		case <-reapDone:
			st.Detail = "server exited early — is port " + port + " free?"
			l.rvCmd = nil
			return st
		case <-time.After(200 * time.Millisecond):
		}
	}
	st.Detail = "started but not responding on " + port
	return st
}

// detectPublicIP asks an IP-echo service for the machine's WAN address. It is
// only consulted when the config override is blank; any failure yields "" and
// the server simply runs without the private-range rewrite.
func detectPublicIP() string {
	endpoints := []string{
		"https://api.ipify.org",
		"https://ifconfig.me/ip",
		"https://icanhazip.com",
	}
	client := &http.Client{Timeout: 3 * time.Second}
	for _, ep := range endpoints {
		resp, err := client.Get(ep)
		if err != nil {
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			continue
		}
		cand := strings.TrimSpace(string(body))
		if ip := net.ParseIP(cand); ip != nil && ip.To4() != nil && !ip.IsPrivate() && !ip.IsLoopback() {
			return cand
		}
	}
	return ""
}

func publicIPOrEmpty(cfg *Config) string {
	if cfg == nil {
		return ""
	}
	return strings.TrimSpace(cfg.PublicIP)
}

// StopRendezvous stops the launcher-managed child if one exists. External
// servers are reported but not touched unless force is set.
func (l *Launcher) StopRendezvous(force bool) RendezvousStatus {
	cfg := l.Config()
	port := l.rendezvousPort(&cfg)
	st := RendezvousStatus{Port: port, LANSuffix: LANCIDROrEmpty()}
	st.LANIP = LANIPOrEmpty()
	l.rvMu.Lock()
	if l.rvCmd != nil {
		if l.rvCmd.Process != nil {
			_ = l.rvCmd.Process.Kill()
		}
		if l.rvDone != nil {
			select {
			case <-l.rvDone:
			case <-time.After(3 * time.Second):
			}
		}
		l.rvCmd, l.rvDone, l.rvPID = nil, nil, 0
	}
	external := l.healthyRendezvous(port)
	l.rvExternal = external
	l.rvMu.Unlock()
	st.Running, st.External = external, external
	if external && !force {
		st.Detail = "an external rendezvous is serving this port"
		return st
	}
	if external && force {
		killed := l.CleanupInstances()
		st.Running = l.healthyRendezvous(port)
		st.Detail = "stopped managed + " + strconv.Itoa(len(killed)) + " external process(es)"
		return st
	}
	st.Detail = "stopped"
	return st
}

// RendezvousStatusView snapshots the managed/external state without side effects.
func (l *Launcher) RendezvousStatusView() RendezvousStatus {
	l.rvMu.Lock()
	defer l.rvMu.Unlock()
	cfg := l.Config()
	port := l.rendezvousPort(&cfg)
	st := RendezvousStatus{Port: port}
	st.LANIP = LANIPOrEmpty()
	st.LANSuffix = LANCIDROrEmpty()
	if l.rvCmd != nil {
		alive := true
		if l.rvDone != nil {
			select {
			case <-l.rvDone:
				alive = false
			default:
			}
		}
		if alive {
			st.Running, st.Managed = true, true
		}
	}
	if l.healthyRendezvous(port) {
		st.Running = true
		st.External = l.rvCmd == nil
	}
	return st
}

func LANIPOrEmpty() string {
	ip, _ := PrimaryIPv4()
	if ip == nil {
		return ""
	}
	return ip.String()
}

func LANCIDROrEmpty() string {
	_, cidr := PrimaryIPv4()
	return cidr
}

func executableBase() string {
	base := "brawlback-lite"
	if exe, err := os.Executable(); err == nil {
		base = strings.TrimSuffix(filepath.Base(exe), filepath.Ext(exe))
	}
	return base
}
