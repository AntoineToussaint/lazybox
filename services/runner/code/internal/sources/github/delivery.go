package github

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sdk "github.com/google/go-github/v93/github"
)

// DeliveryEvidence reads the current release tag and latest environment deployment.
// A previous success must not certify a newer failed or rolled-back deployment.
func (c *Client) DeliveryEvidence(ctx context.Context, token, repo, commit, tag, environment string) (string, error) {
	owner, name, err := splitName(repo)
	if err != nil || commit == "" {
		return "", errors.New("expected a repository and merge commit")
	}
	client, err := c.client(token)
	if err != nil {
		return "", err
	}
	var receipts []string
	if tag != "" {
		release, response, err := client.Repositories.GetReleaseByTag(ctx, owner, name, tag)
		if err != nil {
			return "", apiError(err, response)
		}
		if release.GetDraft() || release.GetPrerelease() || release.GetTagName() != tag || release.PublishedAt == nil {
			return "", fmt.Errorf("waiting for published release %s", tag)
		}
		sha, response, err := client.Repositories.GetCommitSHA1(ctx, owner, name, "refs/tags/"+tag, "")
		if err != nil {
			return "", apiError(err, response)
		}
		if sha != commit {
			return "", fmt.Errorf("release %s does not point to %s", tag, commit)
		}
		receipts = append(receipts, "Release "+tag)
	}
	if environment != "" {
		first := sdk.ListOptions{PerPage: 1}
		deployments, response, err := client.Repositories.ListDeployments(ctx, owner, name, &sdk.DeploymentsListOptions{Environment: environment, ListOptions: first})
		if err != nil {
			return "", apiError(err, response)
		}
		if len(deployments) == 0 || deployments[0].GetEnvironment() != environment || deployments[0].GetSHA() != commit || deployments[0].GetID() <= 0 {
			return "", fmt.Errorf("waiting for deployment of %s to %s", commit, environment)
		}
		id := deployments[0].GetID()
		statuses, response, err := client.Repositories.ListDeploymentStatuses(ctx, owner, name, id, &first)
		if err != nil {
			return "", apiError(err, response)
		}
		if len(statuses) == 0 || statuses[0].GetState() != "success" || (statuses[0].GetEnvironment() != "" && statuses[0].GetEnvironment() != environment) {
			return "", fmt.Errorf("deployment %d to %s needs a successful status", id, environment)
		}
		receipts = append(receipts, fmt.Sprintf("Deployed to %s (#%d)", environment, id))
	}
	return strings.Join(receipts, " · "), nil
}
