//go:build darwin || freebsd || netbsd || openbsd || dragonfly

package diagnostics

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
)

// Watch dumps the goroutine stacks into dir each time the Runner receives
// SIGINFO (`kill -INFO <pid>`, or Ctrl+T in its terminal), until ctx ends.
// SIGINFO is the status request of these systems and is ignored by a process
// that does not handle it, so sending it to an older Runner does nothing;
// SIGQUIT and SIGUSR1 would end one.
func Watch(ctx context.Context, dir string) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINFO)
	go func() {
		defer signal.Stop(signals)
		for {
			select {
			case <-ctx.Done():
				return
			case <-signals:
				if path, err := Dump(dir); err != nil {
					log.Printf("diagnostics: could not write goroutine stacks: %v", err)
				} else {
					log.Printf("diagnostics: goroutine stacks written to %s", path)
				}
			}
		}
	}()
}
