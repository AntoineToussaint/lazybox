package serverlike

import "testing"

func TestEndsNamesRunsThatEndWhateverTheyOpen(t *testing.T) {
	for script, want := range map[string]bool{
		"go test ./...": true,
		"GOMAXPROCS=2 go test -count=1 ./internal/...": true,
		"npm test":                    true,
		"npm run test:agent-settings": true,
		"npm run check:client":        true,
		"pnpm run lint":               true,
		"make check":                  true,
		"make check-generated test test-environments":           true,
		"make -j2 test GOFLAGS=-p=2":                            true,
		"node scripts/release-gates.mjs run ui --only settings": true,
		"node --import tsx --test scripts/a.test.ts":            true,
		"python -m pytest -x":                                   true,
		"cargo nextest run":                                     true,
		"playwright test":                                       true,
		"cd web && npm test":                                    true,
		"make fmt-check && npm run typecheck && node scripts/release-gates.mjs run ui": true,
		"lazybox run -- go test ./...": true,
		// A server, or a run that may leave one behind.
		"npm run dev":             false,
		"npm run test:watch":      false,
		"jest --watch":            false,
		"npm test && ./bin/serve": false,
		"npm test && npm start":   false,
		"make test up":            false,
		"make":                    false,
		"node server.js":          false,
		"./bin/api":               false,
		"go run ./cmd/api":        false,
		"python app.py":           false,
		"":                        false,
	} {
		if got, why := Ends(script); got != want {
			t.Errorf("Ends(%q) = %v (%q), want %v", script, got, why, want)
		}
	}
	if got, _ := EndsArgv([]string{"sh", "-c", "cd web && npm run test:e2e"}); !got {
		t.Error("EndsArgv reads the shell's script")
	}
	if got, _ := EndsArgv([]string{"npm", "run", "dev"}); got {
		t.Error("a server does not end")
	}
	if _, why := Ends("cd web && npm test"); why != "npm test" {
		t.Errorf("the reason names the deciding command: %q", why)
	}
}
