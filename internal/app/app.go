package app

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"edge-manager/internal/auth"
	"edge-manager/internal/cloudflare"
	"edge-manager/internal/host"
	"edge-manager/internal/node"
	"edge-manager/internal/store"
)

type App struct {
	auth.Panel
	store   *store.Store
	cf      *cloudflare.Client
	helper  *host.Helper
	routeMu sync.Mutex
	nodeMu  sync.Mutex
	node    *node.Runtime
}

func Run() {
	mode := flag.String("mode", "server", "server, node, or host")
	listen := flag.String("listen", "127.0.0.1:8787", "HTTP address")
	syncListen := flag.String("sync-listen", "", "optional WG-only node sync listener")
	data := flag.String("data", "./data", "data directory")
	socket := flag.String("socket", "/run/edge-manager/helper.sock", "host helper socket")
	demo := flag.Bool("demo", false, "local demonstration, does not contact Cloudflare or host")
	join := flag.String("join", "", "node enrollment file")
	flag.Parse()
	if *mode == "init-origin-network" {
		if os.Geteuid() != 0 {
			log.Fatal("origin network initialization requires root")
		}
		network, err := host.EnsureOriginNetwork(context.Background())
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("Origin network %s (%s)", network.Name, network.Subnet)
		return
	}
	if *mode == "host" {
		if err := host.Serve(*socket, *data); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *mode != "server" && *mode != "node" {
		log.Fatal("invalid mode")
	}
	pw := os.Getenv("EDGE_PASSWORD")
	if !*demo && (len(pw) < 12 || len(pw) > 1024 || strings.TrimSpace(pw) == "") {
		log.Fatal("EDGE_PASSWORD must contain 12–1024 characters; generate a random password with the installer or reset-password.sh")
	}
	if *demo || *mode == "server" {
		if e := auth.ValidatePanelListen(*mode, *listen, "", *demo); e != nil {
			log.Fatal(e)
		}
	}
	st, e := store.Open(filepath.Join(*data, "state.json"))
	if e != nil {
		log.Fatal(e)
	}
	a := &App{Panel: auth.Panel{Mode: *mode, Password: pw, Listen: *listen, Instance: *data + "|" + st.Snapshot().Settings.PublicKey, Demo: *demo}, store: st, cf: cloudflare.New(), helper: host.NewHelper(*socket)}
	ctx := context.Background()
	if *mode == "server" {
		if *demo {
			a.seedDemo()
		}
		go a.scheduler(ctx)
		if *syncListen != "" {
			host, port, err := net.SplitHostPort(*syncListen)
			wgIP, _, parseErr := net.ParseCIDR(st.Snapshot().Settings.WGAddress)
			number, portErr := strconv.Atoi(port)
			if err != nil || parseErr != nil || portErr != nil || number < 1 || number > 65535 || !wgIP.IsPrivate() || !wgIP.Equal(net.ParseIP(host)) {
				log.Fatal("sync listener must use the configured WireGuard IP")
			}
			go func() {
				m := http.NewServeMux()
				m.HandleFunc("/api/node/sync", a.syncNode)
				server := http.Server{Addr: *syncListen, Handler: m, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second, MaxHeaderBytes: 32 << 10}
				if e := server.ListenAndServe(); e != nil {
					log.Print("node sync listener: ", e)
				}
			}()
		}
	} else {
		a.node, e = node.Open(*join, *data, a.helper, *demo)
		if e != nil {
			log.Fatal(e)
		}
		if e := auth.ValidatePanelListen(*mode, *listen, a.node.Join.IP, *demo); e != nil {
			log.Fatal(e)
		}
		if a.node.Join.ID != "" {
			a.Instance = a.node.Join.ID
		}
		go a.node.Run(ctx)
	}
	log.Printf("%s listening on %s", *mode, *listen)
	server := http.Server{Addr: *listen, Handler: a.handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	log.Fatal(server.ListenAndServe())
}
