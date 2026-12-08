package main

import (
	"embed"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
)

//go:embed web
var webFS embed.FS

const version = "1.4.0"

var listenPort int

func main() {
	minimized := flag.Bool("minimized", false, "コンソールを最小化して起動")
	noOpen := flag.Bool("noopen", false, "管理ページを自動で開かない")
	port := flag.Int("port", 0, "待ち受けポート(既定 8765)")
	flag.Parse()

	log.SetFlags(log.Ltime)
	log.SetOutput(io.MultiWriter(os.Stderr, logRing))
	platformInit(*minimized)
	loadConfig()
	go recoverAudioRoute()
	if *port != 0 {
		cfg.Port = *port
	}
	if cfg.Port == 0 {
		cfg.Port = 8765
	}
	newPIN()
	go ensureFFmpeg()

	ln, p := listenFrom(cfg.Port)
	listenPort = p

	sub, _ := fs.Sub(webFS, "web")
	mux := http.NewServeMux()
	registerRoutes(mux, sub)

	printBanner()
	if !*noOpen {
		openBrowser(fmt.Sprintf("http://127.0.0.1:%d/admin", p))
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		log.Println("終了します…")
		shutdown()
		os.Exit(0)
	}()

	if err := http.Serve(ln, mux); err != nil {
		log.Fatal(err)
	}
}

func listenFrom(start int) (net.Listener, int) {
	for p := start; p < start+20; p++ {
		ln, err := net.Listen("tcp", fmt.Sprintf("0.0.0.0:%d", p))
		if err == nil {
			return ln, p
		}
	}
	log.Fatalf("ポート %d〜 が使えません", start)
	return nil, 0
}

func lanIPs() []string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipn, ok := a.(*net.IPNet); ok {
				if ip4 := ipn.IP.To4(); ip4 != nil && !strings.HasPrefix(ip4.String(), "169.254.") {
					out = append(out, ip4.String())
				}
			}
		}
	}
	return out
}

func accessURLs() []string {
	var urls []string
	h, _ := os.Hostname()
	if h != "" {
		urls = append(urls, fmt.Sprintf("http://%s.local:%d/", h, listenPort))
	}
	for _, ip := range lanIPs() {
		urls = append(urls, fmt.Sprintf("http://%s:%d/", ip, listenPort))
	}
	return urls
}

func printBanner() {
	fmt.Println("==============================================")
	fmt.Println(" iPad Remote ホスト  v" + version)
	fmt.Println("==============================================")
	fmt.Println(" iPadのSafariで次のどちらかを開いてください:")
	for _, u := range accessURLs() {
		fmt.Println("   " + u)
	}
	fmt.Println()
	fmt.Println(" 初回のPIN: " + getPIN() + "   (管理ページにも表示されます)")
	fmt.Printf(" 管理ページ: http://127.0.0.1:%d/admin\n", listenPort)
	fmt.Println(" このウィンドウを閉じると終了します。")
	fmt.Println("==============================================")
}

func shutdown() {
	stopSession()
	platformShutdown()
}
