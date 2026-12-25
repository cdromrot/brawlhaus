package rendezvous

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

// RunServerOptions configures RunServer.
type RunServerOptions struct {
	Listen     string
	MatchTTL   time.Duration
	PrivateNet string
	PublicIP   string
	Quiet      bool
	Log        *log.Logger
}

// RunServer binds the lobby TCP API and the UDP rendezvous and serves until a
// process signal (or the passed context) tells it to stop. It is the reusable
// core behind cmd/rendezvous and the launcher's "Start rendezvous" panel.
func RunServer(opts RunServerOptions) error {
	logger := opts.Log
	if logger == nil {
		logger = log.Default()
	}
	if opts.Quiet {
		logger.SetFlags(log.LstdFlags)
	}

	store := NewStore(logger)
	if opts.MatchTTL > 0 {
		store.SetMatchTTL(opts.MatchTTL)
	}
	if opts.PublicIP != "" && opts.PrivateNet != "" {
		if _, err := store.SetAddressOverride(opts.PrivateNet, opts.PublicIP); err != nil {
			return fmt.Errorf("address override: %w", err)
		}
		logger.Printf("address override active: registers from %s are recorded as %s:<port>",
			opts.PrivateNet, opts.PublicIP)
	}

	udp, err := net.ListenUDP("udp", resolveListen(opts.Listen))
	if err != nil {
		return fmt.Errorf("udp listen %s: %w", opts.Listen, err)
	}
	defer udp.Close()

	tcpAddr := resolveListen(opts.Listen)
	ln, err := net.Listen("tcp", net.JoinHostPort(HostString(tcpAddr.IP), fmt.Sprint(tcpAddr.Port)))
	if err != nil {
		return fmt.Errorf("tcp listen %s: %w", opts.Listen, err)
	}

	ctx, stopSignal := context.WithCancel(context.Background())
	defer stopSignal()
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	go func() {
		select {
		case <-sigs:
			stopSignal()
		case <-ctx.Done():
		}
	}()

	server := &http.Server{
		Handler:           lobbyHandler(store, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		if err := server.Serve(ln); err != nil && err != http.ErrServerClosed {
			logger.Printf("http: %v", err)
		}
	}()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				store.Purge(time.Now())
			case <-ctx.Done():
				return
			}
		}
	}()

	logger.Printf("rendezvous listening on %s (udp + tcp/lobby)", udp.LocalAddr())

	buf := make([]byte, 65536)
	go func() {
		<-ctx.Done()
		udp.Close()
	}()
	for {
		n, remote, err := udp.ReadFromUDP(buf)
		if err != nil {
			select {
			case <-ctx.Done():
				logger.Printf("shutting down")
				return nil
			default:
			}
			logger.Printf("udp read: %v", err)
			continue
		}
		data := make([]byte, n)
		copy(data, buf[:n])
		for _, out := range store.HandleDatagram(data, remote) {
			if err := SendUDP(udp, out); err != nil {
				logger.Printf("udp send to %s: %v", out.Addr, err)
			}
		}
		select {
		case <-ctx.Done():
			logger.Printf("shutting down")
			return nil
		default:
		}
	}
}

func resolveListen(v string) *net.UDPAddr {
	host, port, err := net.SplitHostPort(v)
	if err != nil {
		panic(fmt.Sprintf("-listen %q: %v", v, err))
	}
	ip := net.IPv4zero
	if host != "" {
		ip = net.ParseIP(host)
		if ip == nil {
			panic(fmt.Sprintf("-listen %q: bad ip", v))
		}
	}
	p := 0
	fmt.Sscanf(port, "%d", &p)
	if p <= 0 || p > 65535 {
		panic(fmt.Sprintf("-listen %q: bad port", v))
	}
	return &net.UDPAddr{IP: ip, Port: p}
}

// HostString renders an IP for Listen calls, keeping the wildcard empty.
func HostString(ip net.IP) string {
	if ip == nil || ip.IsUnspecified() {
		return ""
	}
	return ip.String()
}

func lobbyHandler(store *Store, logger *log.Logger) http.Handler {
	mux := http.NewServeMux()
	writeError := func(w http.ResponseWriter, status int, msg string) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
	}

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	mux.HandleFunc("/api/v1/matches", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeError(w, http.StatusMethodNotAllowed, "use POST")
			return
		}
		var req CreateRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
			writeError(w, http.StatusBadRequest, "malformed body")
			return
		}
		resp, err := store.CreateMatch(req)
		if err != nil {
			logger.Printf("create: %v", err)
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})

	mux.HandleFunc("/api/v1/matches/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/v1/matches/")
		parts := strings.Split(rest, "/")
		var action string
		var matchID string
		switch len(parts) {
		case 1:
			matchID, action = parts[0], "state"
		case 2:
			matchID, action = parts[0], parts[1]
		default:
			writeError(w, http.StatusNotFound, "bad path")
			return
		}
		if matchID == "" {
			writeError(w, http.StatusNotFound, "bad path")
			return
		}
		switch action {
		case "state":
			token := r.Header.Get("X-BBL-Token")
			resp, err := store.GetMatch(matchID, token)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		case "claim":
			if r.Method != http.MethodPost {
				writeError(w, http.StatusMethodNotAllowed, "use POST")
				return
			}
			var req ClaimRequest
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
				writeError(w, http.StatusBadRequest, "malformed body")
				return
			}
			resp, err := store.ClaimSeat(matchID, req.Token, req.DisplayName, req.Tag, req.DolphinVersion, req.Fingerprint)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		default:
			writeError(w, http.StatusNotFound, "unknown action")
		}
	})
	return mux
}
