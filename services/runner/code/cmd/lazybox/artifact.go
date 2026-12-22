package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	"github.com/AntoineToussaint/lazybox/services/runner/code/internal/runner/artifacts"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen/genconnect"
)

// `lazybox artifact` publishes and reads the workspace's artifacts: plans,
// reports and specs an agent writes for the person, kept by the Runner as
// versioned pages (ARTIFACTS.md). An agent's credential reads any of the
// person's artifacts (by ID wherever it is, or a workspace's list), publishes
// only in its own workspace, and retires only the ones agents published.

// artifactAPI is the part of the Runner API the verb uses.
type artifactAPI interface {
	ListArtifacts(context.Context, *connect.Request[pb.ListArtifactsRequest]) (*connect.Response[pb.ListArtifactsResponse], error)
	GetArtifact(context.Context, *connect.Request[pb.GetArtifactRequest]) (*connect.Response[pb.Artifact], error)
	PutArtifact(context.Context, *connect.Request[pb.PutArtifactRequest]) (*connect.Response[pb.Artifact], error)
	RetireArtifact(context.Context, *connect.Request[pb.RetireArtifactRequest]) (*connect.Response[pb.Artifact], error)
}

const artifactUsage = `Usage:
  lazybox artifact template KIND|roadmap|mission-plan|mission-report-plan|delivery-spec|requirements|lessons|pr-walkthrough|incident-timeline|release-checklist
  lazybox artifact put <file|-> --title T [--id ID] [--kind plan|report|spec|notes|todo-list|other] [--format markdown|html|json] [--design ID@VERSION] [--review ID@VERSION] [--supersedes ID[,ID…]]
  lazybox artifact retire ID [--superseded-by ID] [--reason "…"]
  lazybox artifact get ID [--version N]
  lazybox artifact get --title T [--collection WORKSPACE] [--version N]
  lazybox artifact list [--all]

New artifacts with --kind use its JSON schema by default. Use artifact template KIND to get started.
For a source document, pass --format markdown or --format html. Updates retain the existing format.`

// restorable ends what retire and put --supersedes print: nothing was deleted.
const restorable = "Retired artifacts keep every version; the person can restore them in Lazybox → Artifacts."

// retiredLine is the line the conversation's card reads for each artifact
// retired (packages/surfaces/src/tool-lines.ts, retiredArtifacts).
func retiredLine(a *pb.Artifact, by *pb.Artifact) string {
	line := fmt.Sprintf("Retired “%s” (artifact %s)", a.Title, a.Id)
	if by != nil {
		line += fmt.Sprintf(", superseded by “%s” (artifact %s)", by.Title, by.Id)
	}
	return line + "."
}

// splitIDs reads `--supersedes A,B` (spaces allowed), each once.
func splitIDs(value string) []string {
	var ids []string
	for _, id := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' }) {
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	return ids
}

const noWorkspace = "artifacts belong to a workspace; run this from a Lazybox agent working in one, or pass --collection"

func artifactVerb(ctx context.Context, endpointPath string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	address, err := readEndpoint(endpointPath)
	if err != nil {
		return err
	}
	client := genconnect.NewRunnerServiceClient(newHTTPClient(address.Token), address.URL)
	return artifactCommand(ctx, client, os.Getenv("LAZYBOX_V2_COLLECTION_ID"), args, stdin, stdout, stderr)
}

// parseInterleaved parses flags wherever they appear among the positional
// arguments (`put plan.md --title T` as well as `put --title T plan.md`).
// A `--` ends the flags: every word after it is positional, even one that
// looks like a flag, so `send ID -- use -runner=x` sends that text and never
// changes the target.
func parseInterleaved(flags *flag.FlagSet, args []string) ([]string, error) {
	head, tail := args, []string(nil)
	if i := terminatorIndex(flags, args); i >= 0 {
		head, tail = args[:i], args[i+1:]
	}
	var positional []string
	for {
		if err := flags.Parse(head); err != nil {
			return nil, err
		}
		rest := flags.Args()
		if len(rest) == 0 {
			return append(positional, tail...), nil
		}
		positional = append(positional, rest[0])
		head = rest[1:]
	}
}

// terminatorIndex is the index of the `--` that ends the flags, or -1. It
// reads the words as the flag package does, so a `--` that is a flag's value
// (`--title --`) is not the terminator.
func terminatorIndex(flags *flag.FlagSet, args []string) int {
	for i := 0; i < len(args); i++ {
		word := args[i]
		if word == "--" {
			return i
		}
		if len(word) < 2 || word[0] != '-' {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(word, "-"), "-")
		if strings.Contains(name, "=") {
			continue
		}
		if f := flags.Lookup(name); f != nil {
			if b, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !b.IsBoolFlag() {
				i++ // the next word is this flag's value
			}
		}
	}
	return -1
}

func artifactCommand(ctx context.Context, client artifactAPI, workspace string, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		fmt.Fprintln(stderr, artifactUsage)
		return errors.New("lazybox artifact needs put, retire, get or list")
	}
	verb := args[0]
	flags := flag.NewFlagSet("artifact "+verb, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, artifactUsage); flags.PrintDefaults() }
	collection := flags.String("collection", workspace, "workspace whose artifacts to use (set for agents and workspace terminals)")
	title := flags.String("title", "", "put: title to publish, get: exact title of one active artifact")
	id := flags.String("id", "", "put: publish a new version of this artifact instead of creating one")
	format := flags.String("format", "", "put: markdown, html or json (set at creation)")
	kind := flags.String("kind", "", "put: plan, report, spec, notes, todo-list or other")
	version := flags.Uint("version", 0, "get: this version instead of the latest")
	design := flags.String("design", "", "new roadmap: source design ID@VERSION")
	review := flags.String("review", "", "new roadmap: source review ID@VERSION")
	supersedes := flags.String("supersedes", "", "put: retire these artifacts (comma-separated IDs) as superseded by the one published")
	supersededBy := flags.String("superseded-by", "", "retire: the artifact that replaces it")
	reason := flags.String("reason", "", "retire: one line on why")
	all := flags.Bool("all", false, "list: include retired artifacts")
	positional, err := parseInterleaved(flags, args[1:])
	if err != nil {
		return err
	}
	if verb == "template" {
		if len(positional) != 1 {
			return errors.New("artifact template needs one kind")
		}
		body, err := artifacts.Template(positional[0])
		if err != nil {
			return err
		}
		_, err = io.WriteString(stdout, body)
		return err
	}
	if *collection == "" {
		return errors.New(noWorkspace)
	}
	switch verb {
	case "put":
		if len(positional) != 1 {
			return errors.New("usage: lazybox artifact put <file|-> --title T [--id ID] [--kind plan]")
		}
		if *id == "" && strings.TrimSpace(*title) == "" {
			return errors.New("--title is required to create an artifact (or pass --id ID to publish a new version)")
		}
		var data []byte
		if positional[0] == "-" {
			data, err = io.ReadAll(io.LimitReader(stdin, 1<<20+1))
		} else {
			data, err = os.ReadFile(positional[0])
		}
		if err != nil {
			return err
		}
		previous := uint32(0)
		if *id != "" {
			current, err := client.GetArtifact(ctx, connect.NewRequest(&pb.GetArtifactRequest{CollectionId: *collection, ArtifactId: *id}))
			if err != nil {
				return err
			}
			previous = current.Msg.ContentVersion
		}
		// The artifacts it supersedes, read first for their titles: an unknown ID stops here.
		var replaced []*pb.Artifact
		for _, old := range splitIDs(*supersedes) {
			current, err := client.GetArtifact(ctx, connect.NewRequest(&pb.GetArtifactRequest{CollectionId: *collection, ArtifactId: old}))
			if err != nil {
				return fmt.Errorf("--supersedes %s: %w", old, err)
			}
			replaced = append(replaced, current.Msg)
		}
		request := &pb.PutArtifactRequest{CollectionId: *collection, ArtifactId: *id, Title: *title, Kind: *kind, Format: *format, Content: string(data)}
		if request.ArtifactId == "" && request.Kind != "" && request.Format == "" {
			request.Format = "json"
		}
		for _, input := range []struct{ role, ref string }{{"design", *design}, {"review", *review}} {
			if input.ref == "" {
				continue
			}
			source, rev, ok := strings.Cut(input.ref, "@")
			n, err := strconv.ParseUint(rev, 10, 32)
			if !ok || source == "" || err != nil || n == 0 {
				return fmt.Errorf("--%s needs ID@VERSION", input.role)
			}
			request.Links = append(request.Links, &pb.ArtifactLink{Kind: "artifact", Role: input.role, Id: source, Version: uint32(n)})
		}
		for _, old := range replaced {
			request.Supersedes = append(request.Supersedes, old.Id)
		}
		r, err := client.PutArtifact(ctx, connect.NewRequest(request))
		if err != nil {
			return err
		}
		a := r.Msg
		if previous != 0 && a.ContentVersion == previous {
			_, err = fmt.Fprintf(stdout, "Artifact %s “%s” unchanged at version %d (same content).\n", a.Id, a.Title, a.ContentVersion)
		} else {
			_, err = fmt.Fprintf(stdout, "Published “%s” as artifact %s, version %d (%s). The user sees it in Lazybox → Artifacts. Publish a new version with --id %s.\n", a.Title, a.Id, a.ContentVersion, a.Kind, a.Id)
		}
		if err != nil || len(replaced) == 0 {
			return err
		}
		for _, old := range replaced {
			if _, err = fmt.Fprintln(stdout, retiredLine(old, a)); err != nil {
				return err
			}
		}
		_, err = fmt.Fprintln(stdout, restorable)
		return err
	case "retire":
		if len(positional) != 1 {
			return errors.New(`usage: lazybox artifact retire ID [--superseded-by ID] [--reason "…"]`)
		}
		var by *pb.Artifact
		if *supersededBy != "" {
			current, err := client.GetArtifact(ctx, connect.NewRequest(&pb.GetArtifactRequest{CollectionId: *collection, ArtifactId: *supersededBy}))
			if err != nil {
				return fmt.Errorf("--superseded-by %s: %w", *supersededBy, err)
			}
			by = current.Msg
		}
		r, err := client.RetireArtifact(ctx, connect.NewRequest(&pb.RetireArtifactRequest{CollectionId: *collection, ArtifactId: positional[0], SupersededBy: *supersededBy, Reason: *reason}))
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "%s %s\n", retiredLine(r.Msg, by), restorable)
		return err
	case "get":
		var key string
		switch {
		case len(positional) == 1 && *title == "":
			key = positional[0]
		case len(positional) == 0 && strings.TrimSpace(*title) != "":
			list, err := client.ListArtifacts(ctx, connect.NewRequest(&pb.ListArtifactsRequest{CollectionId: *collection}))
			if err != nil {
				return err
			}
			for _, a := range list.Msg.Artifacts {
				if a.Title != *title || a.Retired != nil {
					continue
				}
				if key != "" {
					return fmt.Errorf("multiple active artifacts named %q, use an artifact ID", *title)
				}
				key = a.Id
			}
			if key == "" {
				return fmt.Errorf("no active artifact named %q in this workspace", *title)
			}
		default:
			return errors.New("usage: lazybox artifact get (ID | --title T) [--version N]")
		}
		r, err := client.GetArtifact(ctx, connect.NewRequest(&pb.GetArtifactRequest{CollectionId: *collection, ArtifactId: key, Version: uint32(*version)}))
		if err != nil {
			return err
		}
		if *title != "" {
			if r.Msg.Title != *title || r.Msg.Retired != nil {
				return errors.New("artifact changed during lookup, refresh the list before continuing")
			}
			fmt.Fprintf(stderr, "Read artifact %s@%d\n", key, r.Msg.ContentVersion)
		}
		content := r.Msg.Content
		if !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
		_, err = io.WriteString(stdout, content)
		return err
	case "list":
		if len(positional) != 0 {
			return errors.New("usage: lazybox artifact list [--all]")
		}
		r, err := client.ListArtifacts(ctx, connect.NewRequest(&pb.ListArtifactsRequest{CollectionId: *collection, IncludeRetired: *all}))
		if err != nil {
			return err
		}
		if len(r.Msg.Artifacts) == 0 {
			_, err = fmt.Fprintln(stdout, "No artifacts in this workspace yet.")
			return err
		}
		for _, a := range r.Msg.Artifacts {
			latest := uint32(0)
			if n := len(a.Versions); n > 0 {
				latest = a.Versions[n-1].Number
			}
			retired := ""
			if r := a.Retired; r != nil {
				retired = "\tretired"
				if r.SupersededBy != "" {
					retired += " (superseded by " + r.SupersededBy + ")"
				}
			}
			if _, err = fmt.Fprintf(stdout, "%s\t%s\tv%d\t%s%s\n", a.Id, a.Kind, latest, a.Title, retired); err != nil {
				return err
			}
		}
		return nil
	}
	fmt.Fprintln(stderr, artifactUsage)
	return fmt.Errorf("unknown artifact command %q", verb)
}
