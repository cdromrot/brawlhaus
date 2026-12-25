// Command launcher is Brawlback Lite's desktop launcher. It serves a small
// local web UI on 127.0.0.1 (auto-opened) and spawns the unmodified
// Brawlback-Dolphin binary with a generated managed launch ticket.
package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"brawlhaus/internal/gui"
	"brawlhaus/internal/launcher"
	"brawlhaus/internal/rendezvous"
)

//go:embed ui/index.html
var indexHTML []byte

const version = "brawlhaus v1.1.0"

func main() {
	listen := flag.String("listen", "127.0.0.1:0", "local UI address")
	web := flag.Bool("web", false, "serve the classic web UI on localhost instead of the native window")
	dataDir := flag.String("data", "", "config/data directory (default per-OS user config dir)")
	emitTicket := flag.String("emit-ticket", "", "write a dry-run solo netplay ticket to this path and exit")
	showVersion := flag.Bool("version", false, "print version and exit")
	// Child mode: this same binary runs the embedded rendezvous server, so a
	// user can Start/Stop it from the UI without hunting for a second program.
	serveRendezvous := flag.Bool("serve-rendezvous", false, "run as the embedded rendezvous server and exit when stopped")
	rvListen := flag.String("rv-listen", ":7331", "rendezvous bind (child mode)")
	rvPrivateNet := flag.String("rv-private-net", "", "rendezvous private-range override (child mode)")
	rvPublicIP := flag.String("rv-public-ip", "", "rendezvous public-ip override (child mode)")
	flag.Parse()
	if *serveRendezvous {
		logger := log.New(os.Stdout, "rendezvous ", log.LstdFlags|log.Lmsgprefix)
		opts := rendezvous.RunServerOptions{
			Listen:     *rvListen,
			PrivateNet: *rvPrivateNet,
			PublicIP:   *rvPublicIP,
			Log:        logger,
		}
		returnCode := 0
		if err := rendezvous.RunServer(opts); err != nil {
			logger.Printf("rendezvous: %v", err)
			returnCode = 1
		}
		os.Exit(returnCode)
	}
	if *showVersion {
		fmt.Println(version)
		return
	}

	log.SetFlags(log.LstdFlags)

	cfgDir := *dataDir
	if cfgDir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			log.Fatalf("user config dir: %v", err)
		}
		cfgDir = launcher.MigrateLegacyConfigDir(base)
	}
	l, err := launcher.New(filepath.Join(cfgDir, "config.json"))
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if *emitTicket != "" {
		if err := l.EmitTicket(*emitTicket); err != nil {
			log.Fatalf("emit ticket: %v", err)
		}
		fmt.Printf("ticket written: %s\n", *emitTicket)
		return
	}

	if !*web {
		// Native mode serves no HTTP: don't bind a listener that would sit
		// unserved for the process lifetime.
		gui.Run(l, version)
		return
	}
	host, port, err := net.SplitHostPort(*listen)
	if err != nil {
		log.Fatalf("-listen: %v", err)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(host, port))
	if err != nil {
		log.Fatalf("listen: %v", err)
	}

	url := "http://" + ln.Addr().String()

	mux := http.NewServeMux()
	jsonError := func(w http.ResponseWriter, err error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
	}
	writeJSON := func(w http.ResponseWriter, status int, body any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}
	decode := func(r *http.Request, out any) bool {
		return json.NewDecoder(r.Body).Decode(out) == nil
	}

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(indexHTML)
	})
	mux.HandleFunc("GET /api/fs/list", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Query().Get("path")
		hidden := r.URL.Query().Get("hidden") == "1"
		entries, err := launcher.ListPath(path, hidden)
		if err != nil {
			jsonError(w, err)
			return
		}
		home, _ := os.UserHomeDir()
		if path == "" {
			path = home
		}
		if abs, aerr := filepath.Abs(path); aerr == nil {
			path = abs
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"path": path, "parent": filepath.Dir(path), "entries": entries,
		})
	})
	mux.HandleFunc("GET /api/fs/detect", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, launcher.Detect())
	})
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, l.Config())
	})
	mux.HandleFunc("PUT /api/config", func(w http.ResponseWriter, r *http.Request) {
		var cfg launcher.Config
		if !decode(r, &cfg) {
			jsonError(w, fmt.Errorf("malformed config"))
			return
		}
		if err := l.SaveConfig(cfg); err != nil {
			jsonError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, l.Config())
	})
	mux.HandleFunc("POST /api/host", func(w http.ResponseWriter, r *http.Request) {
		code, err := l.Host()
		if err != nil {
			jsonError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"join_code": code})
	})
	mux.HandleFunc("POST /api/join", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Code string `json:"code"`
		}
		if !decode(r, &req) {
			jsonError(w, fmt.Errorf("malformed body"))
			return
		}
		if err := l.Join(req.Code); err != nil {
			jsonError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	})
	mux.HandleFunc("GET /api/match", func(w http.ResponseWriter, r *http.Request) {
		_ = l.Refresh()
		writeJSON(w, http.StatusOK, l.View())
	})
	mux.HandleFunc("POST /api/launch", func(w http.ResponseWriter, r *http.Request) {
		pid, err := l.Launch()
		if err != nil {
			jsonError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]int{"pid": pid})
	})
	mux.HandleFunc("GET /api/rendezvous", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, l.RendezvousStatusView())
	})
	mux.HandleFunc("POST /api/rendezvous/start", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, l.StartRendezvous())
	})
	mux.HandleFunc("POST /api/rendezvous/stop", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Force bool `json:"force"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		writeJSON(w, http.StatusOK, l.StopRendezvous(body.Force))
	})
	mux.HandleFunc("POST /api/cleanup-instances", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"killed": l.CleanupInstances()})
	})
	mux.HandleFunc("POST /api/cancel", func(w http.ResponseWriter, r *http.Request) {
		if err := l.Cancel(); err != nil {
			jsonError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/reset", func(w http.ResponseWriter, r *http.Request) {
		if err := l.Reset(); err != nil {
			jsonError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})

	server := &http.Server{Handler: mux}
	{
		go func() {
			time.Sleep(150 * time.Millisecond)
			if err := launcher.OpenURL(url, cfgDir); err != nil {
				log.Printf("could not open browser: %v (open %s manually)", err, url)
			}
		}()
	}
	log.Printf("launcher serving %s (config: %s)", url, filepath.Join(cfgDir, "config.json"))
	if err := server.Serve(ln); err != nil {
		log.Fatalf("server exited: %v", err)
	}
}
