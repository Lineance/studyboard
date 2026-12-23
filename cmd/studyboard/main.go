package main

import (
	"studyboard/assets"

	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

func main() {
	vault := flag.String("vault", "", "Path to an existing Vault")
	port := flag.Int("port", 7645, "Listening port")
	mode := flag.String("agent", "herdr", "Agent transport: herdr or off")
	host := flag.String("listen", "127.0.0.1", "Loopback or a specific private IPv4 address")
	cert := flag.String("cert", "", "HTTPS certificate PEM")
	key := flag.String("key", "", "HTTPS private key PEM")
	agentWrite := flag.Bool("agent-write", false, "Enable workspace-write roles in Agent")
	autoOpen := flag.Bool("open", true, "Open the Windows browser when launching without -vault")
	flag.Parse()
	interactive := *vault == ""
	if flag.NArg() > 1 || (!interactive && flag.NArg() > 0) {
		log.Fatal("Specify one Vault directory")
	}
	if flag.NArg() == 1 {
		*vault = flag.Arg(0)
	}
	if *vault == "" {
		bin, e := os.Executable()
		if e != nil {
			log.Fatal(e)
		}
		*vault = filepath.Join(filepath.Dir(bin), "StudyVault")
	}
	ip := net.ParseIP(*host)
	secure := *cert != "" && *key != ""
	if ip == nil || ip.To4() == nil || !(ip.IsLoopback() || ip.IsPrivate()) || (!secure && (!ip.IsLoopback() || *cert != "" || *key != "")) {
		log.Fatal("Use 127.0.0.1 or specify a private IPv4 address with -cert and -key")
	}
	if *port < 0 || *port > 65535 {
		log.Fatal("Invalid port")
	}
	if secure {
		for _, p := range []string{*cert, *key} {
			target, e := filepath.Abs(p)
			if e != nil {
				log.Fatal(e)
			}
			dir, e := filepath.Abs(*vault)
			if e != nil {
				log.Fatal(e)
			}
			if rel, e := filepath.Rel(dir, target); e == nil && filepath.IsLocal(rel) {
				log.Fatal("Keep TLS files outside the Vault")
			}
		}
	}
	root, err := os.OpenRoot(*vault)
	if err != nil {
		log.Fatal(err)
	}
	defer root.Close()
	web, err := fs.Sub(assets.Dist, "web/dist")
	if err != nil {
		log.Fatal(err)
	}
	abs, err := filepath.Abs(*vault)
	if err != nil {
		log.Fatal(err)
	}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(abs)))[:16]
	cache := &scanCache{}
	a := &app{root: root, dir: abs, id: id, cfg: config{mode: *mode, agentWrite: *agentWrite, autoOpen: *autoOpen}}
	mux := http.NewServeMux()
	registerFiles(mux, a, cache)
	registerUpload(mux, a)
	registerNotes(mux, a)
	registerVideos(mux, a)
	registerAgentRoutes(mux, NewAgentManager(abs, a.cfg.agentWrite))
	mux.Handle("GET /", http.FileServerFS(web))
	ln, e := net.Listen("tcp4", fmt.Sprintf("%s:%d", ip.String(), *port))
	if e != nil && interactive && !secure {
		ln, e = net.Listen("tcp4", ip.String()+":0")
	}
	if e != nil {
		log.Fatal(e)
	}
	addr := ln.Addr().String()
	scheme := "http"
	secret := ""
	if secure {
		scheme = "https"
		secret = rand.Text()
	}
	localName := fmt.Sprintf("localhost:%d", ln.Addr().(*net.TCPAddr).Port)
	protect := http.NewCrossOriginProtection().Handler(mux)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Loopback connections (local browser, tailscale serve proxy) skip the
		// Host equality check; DNS rebinding stays blocked by the CSRF layer's
		// cross-site check. Non-loopback listeners keep the strict check.
		localConn := false
		if rip := net.ParseIP(remoteHost(r)); rip != nil {
			localConn = rip.IsLoopback()
		}
		if !localConn && r.Host != addr && !(ip.IsLoopback() && r.Host == localName) {
			http.Error(w, "Invalid host", 403)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; font-src 'self' data:; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; object-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		if secure {
			user, pass, ok := r.BasicAuth()
			if !ok || user != "study" || subtle.ConstantTimeCompare([]byte(pass), []byte(secret)) != 1 {
				w.Header().Set("WWW-Authenticate", `Basic realm="StudyBoard"`)
				http.Error(w, "Sign in to StudyBoard", 401)
				return
			}
		}
		protect.ServeHTTP(w, r)
	})
	url := scheme + "://" + addr
	log.Printf("StudyBoard %s", url)
	log.Printf("Vault %s", abs)
	if secure {
		fmt.Printf("HTTPS login   study   %s\n", secret)
	}
	if runtime.GOOS == "windows" && interactive && a.cfg.autoOpen && !secure {
		exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "rundll32.exe")
		if err := exec.Command(exe, "url.dll,FileProtocolHandler", url).Start(); err != nil {
			log.Print(err)
		}
	}
	s := http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	if secure {
		log.Fatal(s.ServeTLS(ln, *cert, *key))
	}
	log.Fatal(s.Serve(ln))
}

func remoteHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
