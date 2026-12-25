// Command rendezvous is the self-hostable discovery server for Brawlback Lite:
// a UDP rendezvous for Brawlback-Dolphin managed launches plus a small TCP
// lobby API for launchers, both bound to the same port number.
//
//	rendezvous -listen :7331
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"brawlhaus/internal/rendezvous"
)

func main() {
	listen := flag.String("listen", ":7331", "UDP rendezvous and TCP lobby API port")
	matchTTL := flag.Duration("match-ttl", 30*time.Minute, "purge matches idle longer than this")
	quiet := flag.Bool("quiet", false, "only log errors")
	// LAN-hosted rendezvous: when the router hairpins (SNATs) LAN traffic back
	// to this server, registers arrive with a private source address and peers
	// would be handed an unpunchable endpoint. With -public-ip set, any
	// register from a private/RFC1918 source is re-recorded as
	// <public-ip>:srcPort — the same mapping the router's outbound masquerade
	// just created, which inbound punch traffic can therefore reach.
	localNet := flag.String("private-net", "", "CIDR whose private-source registers should be rewritten (e.g. 192.168.1.0/24)")
	publicIP := flag.String("public-ip", "", "public IP to substitute for rewritten private sources")
	version := flag.Bool("version", false, "print version and exit")
	flag.Parse()
	if *version {
		fmt.Println("rendezvous (brawlhaus) v1.1.0")
		return
	}
	logger := log.New(os.Stderr, "rendezvous ", log.LstdFlags|log.Lmsgprefix)
	opts := rendezvous.RunServerOptions{
		Listen:     *listen,
		MatchTTL:   *matchTTL,
		PrivateNet: *localNet,
		PublicIP:   *publicIP,
		Quiet:      *quiet,
		Log:        logger,
	}
	if err := rendezvous.RunServer(opts); err != nil {
		logger.Fatalf("rendezvous: %v", err)
	}
}
