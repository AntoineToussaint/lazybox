// workspace-actor serves a single pre-provisioned checkout. The bootstrap is
// passed on stdin so neither credentials nor key material enter shell env.
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/substrate"
)

func main() {
	var cfg struct {
		substrate.HelperConfig
		Listen, CertFile, KeyFile string
	}
	if json.NewDecoder(os.Stdin).Decode(&cfg) != nil || cfg.Listen == "" {
		log.Fatal("missing actor configuration")
	}
	h, err := substrate.NewHelper(cfg.HelperConfig)
	if err != nil {
		log.Fatal(err)
	}
	srv := http.Server{Addr: cfg.Listen, Handler: h, ReadTimeout: 10 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 30 * time.Second}
	log.Fatal(srv.ListenAndServeTLS(cfg.CertFile, cfg.KeyFile))
}
