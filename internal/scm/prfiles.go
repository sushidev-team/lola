package scm

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
)

// The file list and both revisions must come from the same GitHub read.
// A local diff can include uncommitted changes or omit a changed path.
const modifiedFilesQuery = `query($owner:String!,$repo:String!,$number:Int!){repository(owner:$owner,name:$repo){pullRequest(number:$number){number state baseRefOid headRefOid changedFiles files(first:100){totalCount pageInfo{hasNextPage} nodes{path changeType}}}}}`

// PRModifiedFiles returns the complete set of modified paths for a small,
// open PR. Additions, deletions, renames and partial results need a human.
func (c *Client) PRModifiedFiles(ctx context.Context, repo string, number int, base, head string) ([]string, error) {
	if !feedbackRepoRE.MatchString(repo) || number <= 0 || !shaRe.MatchString(base) || !shaRe.MatchString(head) || base == head {
		return nil, errors.New("invalid pull request or revisions")
	}
	owner, name, _ := strings.Cut(repo, "/")
	payload, _ := json.Marshal(map[string]any{"query": modifiedFilesQuery, "variables": map[string]any{"owner": owner, "repo": name, "number": number}})
	out, stderr, err := c.runStdin(ctx, payload, "api", "graphql", "--input", "-")
	if err != nil {
		return nil, ghError("read pull request files", err, stderr)
	}
	var response struct {
		Errors []json.RawMessage
		Data   struct {
			Repository struct {
				PullRequest struct {
					Number, ChangedFiles          int
					State, BaseRefOid, HeadRefOid string
					Files                         struct {
						TotalCount int
						PageInfo   struct{ HasNextPage *bool }
						Nodes      []struct{ Path, ChangeType string }
					}
				}
			}
		}
	}
	if json.Unmarshal(out, &response) != nil || len(response.Errors) > 0 {
		return nil, errors.New("pull request files unavailable")
	}
	pr := response.Data.Repository.PullRequest
	if pr.Number != number || pr.State != "OPEN" || pr.BaseRefOid != base || pr.HeadRefOid != head ||
		pr.ChangedFiles < 1 || pr.ChangedFiles > 100 || pr.ChangedFiles != pr.Files.TotalCount ||
		len(pr.Files.Nodes) != pr.ChangedFiles || pr.Files.PageInfo.HasNextPage == nil || *pr.Files.PageInfo.HasNextPage {
		return nil, errors.New("pull request changed or incomplete file list")
	}
	seen := map[string]bool{}
	files := make([]string, 0, pr.ChangedFiles)
	for _, file := range pr.Files.Nodes {
		if file.ChangeType != "MODIFIED" || file.Path == "" || seen[file.Path] {
			return nil, errors.New("expected modifications to existing files")
		}
		files = append(files, file.Path)
		seen[file.Path] = true
	}
	return files, nil
}
