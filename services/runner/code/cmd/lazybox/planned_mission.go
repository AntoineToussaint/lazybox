package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"connectrpc.com/connect"
	pb "github.com/AntoineToussaint/lazybox/services/runner/code/pkg/gen"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const pilotUsage = `Participants inherit their mission ID. Outside a mission, use --mission ID with authorized access.
To launch a project, the owner chooses Factory → New project. Pilot ls and create require owner access.

lazybox mission status|board|findings [--mission ID]
lazybox mission tree MEMBER [DIRECTORY] | file MEMBER PATH
lazybox mission plan put FILE|- | task start|stop|retry TASK | signoff CRITERION --note TEXT
lazybox mission post [--to TASK|coordinator|all] [--reply SEQ] TEXT
lazybox mission report TEXT [--concerns TEXT] [--deviations TEXT] | check CRITERION
lazybox mission respond FINDING accepted|rejected|deferred --note TEXT [--task TASK]
lazybox mission pilot ls | show MISSION | board MISSION [--after SEQUENCE]
lazybox mission pilot create|attach|decide|act|post|check|respond FILE|-
lazybox mission review show --mission MISSION | submit FILE|-

Write commands read a JSON request. Use the same request and operationId when retrying.
create: requestKey, title, goal, profileId, permission, spendCapMicrousd,
        deliverable (local, pull-requests or report), sourceCollectionId or members (optional for report),
        optional consultantProfileId, consultantModel, deliveryReview.
attach: missionId, operationId, expectedGeneration, artifactId, version.
decide: missionId, operationId, expectedGeneration, digest, approve, note, exceptions.
act: missionId, operationId, expectedGeneration, action (start, stop, report, finish,
     candidate, accept, hold, resume, budget, cancel, approve-verifier, review-cycle).
     Use taskId for task actions and subjectId for an existing attempt or candidate.
     For finish and accept include manifestDigest and a sign-off note.
check: missionId, operationId, subjectId, manifestDigest, criterion.
post: missionId, operationId, text, recipient, replyTo.
respond: missionId, operationId, cycle, round, findingId, decision, note, task.
submit: missionId, operationId, cycle, round, digest, verdict, findings, criteria.`

func (c *cli) plannedMission(group string, args []string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		c.out("%s\n", pilotUsage)
		return nil
	}
	verb := args[0]
	args = args[1:]
	if group == "review" && verb != "show" && verb != "submit" {
		return fail(exitUsage, "use mission review show or submit")
	}
	f := c.flags("mission " + group + " " + verb)
	var mission string
	var after uint64
	if verb == "show" || verb == "board" {
		f.StringVar(&mission, "mission", c.getenv("LAZYBOX_V2_MISSION"), "mission ID")
		f.Uint64Var(&after, "after", 0, "board cursor")
	}
	args, err := c.parse(f, args)
	if err != nil {
		return err
	}
	cl, err := c.dial()
	if err != nil {
		return err
	}
	if verb == "ls" {
		if len(args) != 0 {
			return fail(exitUsage, "ls takes no arguments")
		}
		out, err := got(cl.ListPlannedMissions(c.ctx, connect.NewRequest(&pb.ListPlannedMissionsRequest{})))
		if err != nil {
			return err
		}
		return c.printProtoJSON(out)
	}
	if verb == "show" || verb == "board" {
		if mission == "" && len(args) == 1 {
			mission = args[0]
		} else if len(args) > 0 {
			return fail(exitUsage, "give one mission ID")
		}
		if mission == "" {
			return fail(exitUsage, "give the mission ID")
		}
		var out proto.Message
		switch {
		case verb == "board":
			out, err = got(cl.MissionBoardRead(c.ctx, connect.NewRequest(&pb.MissionBoardReadRequest{MissionId: mission, AfterSequence: after})))
		case group == "review":
			out, err = got(cl.MissionReviewView(c.ctx, connect.NewRequest(&pb.MissionReviewViewRequest{MissionId: mission})))
		default:
			out, err = got(cl.GetPlannedMission(c.ctx, connect.NewRequest(&pb.GetPlannedMissionRequest{MissionId: mission})))
		}
		if err != nil {
			return err
		}
		return c.printProtoJSON(out)
	}
	if len(args) != 1 {
		return fail(exitUsage, "give a JSON request file or - to read stdin\n%s", pilotUsage)
	}
	reader := io.Reader(c.stdin)
	if args[0] != "-" {
		f, err := os.Open(args[0])
		if err != nil {
			return err
		}
		defer f.Close()
		reader = f
	}
	raw, err := io.ReadAll(io.LimitReader(reader, (1<<20)+1))
	if err != nil {
		return err
	}
	if len(raw) > 1<<20 {
		return errors.New("request exceeds 1 MiB")
	}
	switch verb {
	case "create":
		return plannedJSON(c, raw, cl.CreatePlannedMission)
	case "attach":
		return plannedJSON(c, raw, cl.AttachMissionPlan)
	case "decide":
		return plannedJSON(c, raw, cl.DecideMissionPlan)
	case "respond":
		return plannedJSON(c, raw, cl.RespondMissionFinding)
	case "post":
		return plannedJSON(c, raw, cl.MissionBoardPost)
	case "act":
		return plannedJSON(c, raw, cl.ActOnPlannedMission)
	case "check":
		return plannedJSON(c, raw, cl.MissionCheck)
	case "submit":
		if group == "review" {
			return plannedJSON(c, raw, cl.MissionReviewSubmit)
		}
	}
	return fail(exitUsage, "unknown %s command %s", group, verb)
}

func plannedJSON[I, O any](c *cli, raw []byte, call func(context.Context, *connect.Request[I]) (*connect.Response[O], error)) error {
	req := new(I)
	if err := protojson.Unmarshal(raw, any(req).(proto.Message)); err != nil {
		return fmt.Errorf("invalid request: %s", strings.TrimSpace(err.Error()))
	}
	out, err := got(call(c.ctx, connect.NewRequest(req)))
	if err != nil {
		return err
	}
	return c.printProtoJSON(any(out).(proto.Message))
}

func (c *cli) plannedParticipant(args []string) error {
	verb := args[0]
	f := c.flags("mission " + verb)
	mid := f.String("mission", c.getenv("LAZYBOX_V2_MISSION"), "mission ID")
	key := f.String("key", "", "stable operation ID")
	note := f.String("note", "", "reason for the decision")
	to := f.String("to", "all", "board recipient")
	after := f.Uint64("after", 0, "read after sequence")
	reply := f.Uint64("reply", 0, "reply to board sequence")
	task := f.String("task", c.getenv("LAZYBOX_V2_TASK"), "assigned task")
	subject := f.String("subject", "", "attempt or candidate ID")
	artifact := f.String("artifact", "", "output report artifact ID")
	revision := f.Uint("version", 0, "exact output artifact revision")
	concerns := f.String("concerns", "", "worker concerns")
	deviations := f.String("deviations", "", "deviations from the plan")
	openOnly := f.Bool("open", false, "show findings without a response")
	pos, err := c.parse(f, args[1:])
	if err != nil {
		return err
	}
	if *mid == "" {
		return fail(exitUsage, "give --mission ID outside a mission execution")
	}
	if *key == "" {
		*key = rand.Text()
	}
	cl, err := c.dial()
	if err != nil {
		return err
	}
	if verb == "tree" || verb == "file" {
		if len(pos) < 1 || len(pos) > 2 || verb == "file" && len(pos) != 2 {
			return fail(exitUsage, "use mission tree MEMBER [DIRECTORY] or mission file MEMBER PATH")
		}
		req := &pb.ReadMissionSourceRequest{MissionId: *mid, Member: pos[0], Tree: verb == "tree"}
		if len(pos) == 2 {
			req.Path = pos[1]
		}
		v, err := got(cl.ReadMissionSource(c.ctx, connect.NewRequest(req)))
		if err != nil {
			return err
		}
		return c.printProtoJSON(v)
	}
	if verb == "board" {
		if len(pos) != 0 {
			return fail(exitUsage, "use mission post for a board entry")
		}
		v, err := got(cl.MissionBoardRead(c.ctx, connect.NewRequest(&pb.MissionBoardReadRequest{MissionId: *mid, AfterSequence: *after})))
		if err != nil {
			return err
		}
		return c.printProtoJSON(v)
	}
	if verb == "post" {
		if len(pos) != 1 {
			return fail(exitUsage, "give a quoted board message")
		}
		v, err := got(cl.MissionBoardPost(c.ctx, connect.NewRequest(&pb.MissionBoardPostRequest{MissionId: *mid, OperationId: *key, Text: pos[0], Recipient: *to, ReplyTo: *reply})))
		if err != nil {
			return err
		}
		return c.printProtoJSON(v)
	}
	m, err := got(cl.GetPlannedMission(c.ctx, connect.NewRequest(&pb.GetPlannedMissionRequest{MissionId: *mid})))
	if err != nil {
		return err
	}
	action := &pb.PlannedActionRequest{MissionId: *mid, OperationId: *key, ExpectedGeneration: m.Generation, Note: *note}
	switch verb {
	case "status":
		return c.printProtoJSON(m)
	case "findings":
		for _, r := range m.Reviews {
			for _, finding := range r.Findings {
				resolved := false
				for _, response := range m.Responses {
					if response.Cycle == r.Cycle && response.Round == r.Round && response.FindingId == finding.Id {
						resolved = true
						break
					}
				}
				if !*openOnly || !resolved {
					if err = c.printProtoJSON(finding); err != nil {
						return err
					}
				}
			}
		}
		return nil
	case "respond":
		if len(pos) != 2 || m.Council == nil {
			return fail(exitUsage, "give a finding ID, disposition and --note")
		}
		v, err := got(cl.RespondMissionFinding(c.ctx, connect.NewRequest(&pb.MissionFindingResponse{MissionId: *mid, OperationId: *key, Cycle: m.Council.Cycle, Round: m.Council.Round, FindingId: pos[0], Decision: pos[1], Note: *note, Task: *task})))
		if err != nil {
			return err
		}
		return c.printProtoJSON(v)
	case "plan":
		if len(pos) != 2 || pos[0] != "put" {
			return fail(exitUsage, "use mission plan put FILE|-")
		}
		reader := c.stdin
		if pos[1] != "-" {
			file, err := os.Open(pos[1])
			if err != nil {
				return err
			}
			defer file.Close()
			reader = file
		}
		raw, err := io.ReadAll(io.LimitReader(reader, (1<<20)+1))
		if err != nil {
			return err
		}
		if len(raw) > 1<<20 {
			return errors.New("plan exceeds 1 MiB")
		}
		doc, err := got(cl.PutArtifact(c.ctx, connect.NewRequest(&pb.PutArtifactRequest{CreationKey: *key, CollectionId: m.CoordinatorWorkspace, Title: m.Title, Kind: "plan", Format: "json", Content: string(raw)})))
		if err != nil {
			return err
		}
		v, err := got(cl.AttachMissionPlan(c.ctx, connect.NewRequest(&pb.AttachMissionPlanRequest{MissionId: *mid, OperationId: *key, ExpectedGeneration: m.Generation, ArtifactId: doc.Id, Version: doc.ContentVersion})))
		if err != nil {
			return err
		}
		return c.printProtoJSON(v)
	case "task":
		if len(pos) != 2 || (pos[0] != "retry" && pos[0] != "stop" && pos[0] != "start") {
			return fail(exitUsage, "use mission task start|stop|retry TASK")
		}
		action.Action = pos[0]
		*task = pos[1]
		if action.Action == "retry" {
			action.Action = "start"
		}
	case "report", "check", "signoff":
		if len(pos) != 1 {
			return fail(exitUsage, "give one report or criterion")
		}
		action.Action = verb
		action.Concerns, action.Deviations = *concerns, *deviations
		if verb == "report" {
			action.Note = pos[0]
		} else {
			action.Criterion = pos[0]
		}
	default:
		return fail(exitUsage, "unknown planned mission verb %q", verb)
	}
	action.ArtifactId = *artifact
	action.ArtifactVersion = uint32(*revision)
	action.TaskId = *task
	if *subject == "" && *task == "" && m.Candidate != nil {
		*subject = m.Candidate.Id
	}
	for i := len(m.Attempts) - 1; i >= 0; i-- {
		a := m.Attempts[i]
		if *subject != "" && a.Id == *subject || *subject == "" && a.TaskId == *task {
			action.SubjectId, action.ManifestDigest, action.TaskId = a.Id, a.ManifestDigest, a.TaskId
			break
		}
	}
	if m.Candidate != nil && *subject == m.Candidate.Id {
		action.SubjectId, action.ManifestDigest = m.Candidate.Id, m.Candidate.ManifestDigest
	}
	if verb == "check" {
		v, err := got(cl.MissionCheck(c.ctx, connect.NewRequest(&pb.MissionCheckRequest{MissionId: *mid, OperationId: *key, Criterion: action.Criterion, SubjectId: action.SubjectId, ManifestDigest: action.ManifestDigest})))
		if err != nil {
			return err
		}
		return c.printProtoJSON(v)
	}
	v, err := got(cl.ActOnPlannedMission(c.ctx, connect.NewRequest(action)))
	if err != nil {
		return err
	}
	return c.printProtoJSON(v)
}
