package collections

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/missionv2"
)

// VerifierMaterial hashes Git entries, including modes and both names of any
// rename. Sorted path/object pairs are comparable across independent worktrees.
func (m *Manager) VerifierMaterial(ctx context.Context, workspace, revision string, check missionv2.Check) (string, map[string]string, error) {
	ws, err := m.Get(workspace)
	if err != nil {
		return "", nil, err
	}
	for _, member := range ws.Members {
		if member.Name != check.Member {
			continue
		}
		var tree bytes.Buffer
		if err = m.gitOutput(ctx, member.Path, &tree, "ls-tree", "-rz", "--full-tree", revision); err != nil {
			return "", nil, err
		}
		entries := map[string]string{}
		for _, entry := range strings.Split(tree.String(), "\x00") {
			if entry == "" {
				continue
			}
			object, file, ok := strings.Cut(entry, "\t")
			if !ok {
				return "", nil, fmt.Errorf("invalid Git tree entry")
			}
			entries[file] = object
		}
		inputs := check.InputsForRecipe()
		if cmd := path.Base(check.Argv[0]); cmd == "make" || cmd == "gmake" {
			// Include paths can reference make variables. If a static include cannot
			// be resolved, conservatively pin every tracked file for this recipe.
			seen := map[string]bool{}
			for i := 0; i < len(inputs); i++ {
				name := inputs[i]
				if seen[name] || entries[name] == "" {
					continue
				}
				seen[name] = true
				if i < len(check.Inputs) && !strings.HasSuffix(name, ".mk") && !strings.Contains(strings.ToLower(name), "makefile") {
					continue
				}
				var makefile boundedObject
				err := m.gitOutput(ctx, member.Path, &makefile, "cat-file", "blob", revision+":"+name)
				content := makefile.String()
				if err != nil {
					return "", nil, err
				}
				for _, line := range strings.Split(content, "\n") {
					fields := strings.Fields(line)
					if len(fields) < 2 || !slices.Contains([]string{"include", "-include", "sinclude"}, fields[0]) {
						continue
					}
					for _, inc := range fields[1:] {
						if strings.HasPrefix(inc, "#") {
							break
						}
						if strings.ContainsAny(inc, "$\\*?[") {
							inc = "**"
						}
						inputs = append(inputs, inc)
					}
				}
			}
		}
		files := map[string]string{}
		for file, object := range entries {
			for _, input := range inputs {
				if missionv2.MatchesInput(input, file) {
					files[file] = object
					break
				}
			}
		}
		keys := make([]string, 0, len(files))
		for file := range files {
			keys = append(keys, file)
		}
		slices.Sort(keys)
		h := sha256.New()
		for _, file := range keys {
			fmt.Fprintf(h, "%s\x00%s\x00", file, files[file])
		}
		return hex.EncodeToString(h.Sum(nil)), files, nil
	}
	return "", nil, fmt.Errorf("missing verifier member %q", check.Member)
}
