package github

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

// CommandRunner executes a command and returns its combined output.
// Inject a custom implementation for testing.
type CommandRunner func(name string, args ...string) ([]byte, error)

func defaultCommandRunner(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	return cmd.CombinedOutput()
}

// Client is the GitHub integration interface.
type Client interface {
	GetPR(owner, repo string, number int) (*PRMetadata, error)
	GetPRHealth(owner, repo string, number int, botUsernames []string) (*model.PRHealthSnapshot, error)
	ListUserOpenPRs(owner, repo, username string) ([]PRSummary, error)
	GetUser() (string, error)
	GetReviewThreads(owner, repo string, number int, botUsernames []string) ([]model.ReviewThread, error)
	GetCIJobLogs(owner, repo string, jobID int64) (string, error)
	GetRepoMetadata(owner, repo string) (*RepoMeta, error)
}

// PRMetadata contains the core metadata for a pull request.
type PRMetadata struct {
	Number     int
	Title      string
	HeadBranch string
	BaseBranch string
	State      string // "OPEN", "CLOSED", "MERGED"
	Mergeable  string // "MERGEABLE", "CONFLICTING", "UNKNOWN"
	Author     string
}

// PRSummary is a lightweight PR listing entry.
type PRSummary struct {
	Number     int
	Title      string
	HeadBranch string
	BaseBranch string
}

// RepoMeta contains repository-level metadata.
type RepoMeta struct {
	Owner         string
	Repo          string
	DefaultBranch string
}

// GHError is a typed error returned by gh CLI operations.
type GHError struct {
	Op      string
	Command string
	Stderr  string
	Err     error
}

func (e *GHError) Error() string {
	if e.Stderr != "" {
		return fmt.Sprintf("github %s: %v (stderr: %s)", e.Op, e.Err, e.Stderr)
	}
	return fmt.Sprintf("github %s: %v", e.Op, e.Err)
}

func (e *GHError) Unwrap() error {
	return e.Err
}

type ghClient struct {
	run CommandRunner
}

// NewClient returns a Client backed by the gh CLI.
func NewClient() Client {
	return &ghClient{run: defaultCommandRunner}
}

// NewClientWithRunner returns a Client using the provided CommandRunner.
func NewClientWithRunner(runner CommandRunner) Client {
	return &ghClient{run: runner}
}

func repoFlag(owner, repo string) string {
	return owner + "/" + repo
}

func (c *ghClient) ghError(op, command string, output []byte, err error) error {
	return &GHError{
		Op:      op,
		Command: command,
		Stderr:  strings.TrimSpace(string(output)),
		Err:     err,
	}
}

// GetPR fetches PR metadata via gh pr view.
func (c *ghClient) GetPR(owner, repo string, number int) (*PRMetadata, error) {
	args := []string{
		"pr", "view", strconv.Itoa(number),
		"--repo", repoFlag(owner, repo),
		"--json", "number,title,headRefName,baseRefName,state,mergeable,author",
	}

	out, err := c.run("gh", args...)
	if err != nil {
		return nil, c.ghError("GetPR", "gh "+strings.Join(args, " "), out, err)
	}

	var raw struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		HeadRefName string `json:"headRefName"`
		BaseRefName string `json:"baseRefName"`
		State       string `json:"state"`
		Mergeable   string `json:"mergeable"`
		Author      struct {
			Login string `json:"login"`
		} `json:"author"`
	}

	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, c.ghError("GetPR", "json.Unmarshal", out, err)
	}

	return &PRMetadata{
		Number:     raw.Number,
		Title:      raw.Title,
		HeadBranch: raw.HeadRefName,
		BaseBranch: raw.BaseRefName,
		State:      raw.State,
		Mergeable:  raw.Mergeable,
		Author:     raw.Author.Login,
	}, nil
}

// GetPRHealth builds a PRHealthSnapshot by combining CI status, merge state, and review threads.
func (c *ghClient) GetPRHealth(owner, repo string, number int, botUsernames []string) (*model.PRHealthSnapshot, error) {
	args := []string{
		"pr", "view", strconv.Itoa(number),
		"--repo", repoFlag(owner, repo),
		"--json", "mergeable,state,statusCheckRollup",
	}

	out, err := c.run("gh", args...)
	if err != nil {
		return nil, c.ghError("GetPRHealth", "gh "+strings.Join(args, " "), out, err)
	}

	var raw struct {
		Mergeable         string `json:"mergeable"`
		State             string `json:"state"`
		StatusCheckRollup []struct {
			Name       string `json:"name"`
			State      string `json:"state"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"statusCheckRollup"`
	}

	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, c.ghError("GetPRHealth", "json.Unmarshal", out, err)
	}

	snap := &model.PRHealthSnapshot{
		Mergeable: parseMergeable(raw.Mergeable),
		PRState:   parsePRState(raw.State),
	}

	for _, check := range raw.StatusCheckRollup {
		snap.CITotal++
		switch {
		case check.Status == "COMPLETED" && check.Conclusion == "SUCCESS":
			// passed
		case check.Status == "COMPLETED" && check.Conclusion == "NEUTRAL":
			// neutral counts as passed
		case check.Status == "COMPLETED" && check.Conclusion == "SKIPPED":
			// skipped counts as passed
		case check.Status == "COMPLETED":
			snap.CIFailures++
			if check.Name != "" {
				snap.FailingChecks = append(snap.FailingChecks, check.Name)
			}
		default:
			snap.CIPending++
		}
	}

	threads, err := c.GetReviewThreads(owner, repo, number, botUsernames)
	if err != nil {
		return nil, fmt.Errorf("GetPRHealth: fetching review threads: %w", err)
	}

	for _, t := range threads {
		if t.IsResolved {
			continue
		}
		if t.IsBot {
			snap.BotCommentCount++
		} else {
			snap.HumanCommentCount++
		}
	}

	return snap, nil
}

// ListUserOpenPRs lists open PRs authored by the given user.
func (c *ghClient) ListUserOpenPRs(owner, repo, username string) ([]PRSummary, error) {
	args := []string{
		"pr", "list",
		"--author", username,
		"--state", "open",
		"--repo", repoFlag(owner, repo),
		"--json", "number,title,headRefName,baseRefName",
	}

	out, err := c.run("gh", args...)
	if err != nil {
		return nil, c.ghError("ListUserOpenPRs", "gh "+strings.Join(args, " "), out, err)
	}

	var raw []struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		HeadRefName string `json:"headRefName"`
		BaseRefName string `json:"baseRefName"`
	}

	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, c.ghError("ListUserOpenPRs", "json.Unmarshal", out, err)
	}

	result := make([]PRSummary, len(raw))
	for i, r := range raw {
		result[i] = PRSummary{
			Number:     r.Number,
			Title:      r.Title,
			HeadBranch: r.HeadRefName,
			BaseBranch: r.BaseRefName,
		}
	}
	return result, nil
}

// GetUser returns the authenticated GitHub username.
func (c *ghClient) GetUser() (string, error) {
	args := []string{"api", "user", "--jq", ".login"}

	out, err := c.run("gh", args...)
	if err != nil {
		return "", c.ghError("GetUser", "gh "+strings.Join(args, " "), out, err)
	}

	login := strings.TrimSpace(string(out))
	if login == "" {
		return "", c.ghError("GetUser", "gh "+strings.Join(args, " "), out, fmt.Errorf("empty login returned"))
	}
	return login, nil
}

// GetReviewThreads fetches review threads via the GraphQL API. The
// botUsernames list is used to classify each thread's first author as bot or
// human, matching the same logic used in GetPRHealth.
func (c *ghClient) GetReviewThreads(owner, repo string, number int, botUsernames []string) ([]model.ReviewThread, error) {
	query := `query($owner: String!, $repo: String!, $pr: Int!) {
  repository(owner: $owner, name: $repo) {
    pullRequest(number: $pr) {
      reviewThreads(first: 100) {
        nodes {
          id
          isResolved
          comments(first: 5) {
            nodes {
              author { login }
              body
              path
              line
            }
          }
        }
      }
    }
  }
}`

	args := []string{
		"api", "graphql",
		"-f", "query=" + query,
		"-f", fmt.Sprintf("owner=%s", owner),
		"-f", fmt.Sprintf("repo=%s", repo),
		"-F", fmt.Sprintf("pr=%d", number),
	}

	out, err := c.run("gh", args...)
	if err != nil {
		return nil, c.ghError("GetReviewThreads", "gh api graphql", out, err)
	}

	var resp struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ReviewThreads struct {
					Nodes []struct {
						ID         string `json:"id"`
						IsResolved bool   `json:"isResolved"`
						Comments   struct {
								Nodes []struct {
									Author struct {
										Login string `json:"login"`
									} `json:"author"`
									Body string `json:"body"`
									Path string `json:"path"`
									Line int    `json:"line"`
								} `json:"nodes"`
							} `json:"comments"`
						} `json:"nodes"`
					} `json:"reviewThreads"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}

	if err := json.Unmarshal(out, &resp); err != nil {
		return nil, c.ghError("GetReviewThreads", "json.Unmarshal", out, err)
	}

	if len(resp.Errors) > 0 {
		msgs := make([]string, len(resp.Errors))
		for i, e := range resp.Errors {
			msgs[i] = e.Message
		}
		return nil, c.ghError("GetReviewThreads", "graphql", nil, fmt.Errorf("graphql errors: %s", strings.Join(msgs, "; ")))
	}

	var threads []model.ReviewThread
	for _, node := range resp.Data.Repository.PullRequest.ReviewThreads.Nodes {
		t := model.ReviewThread{
			ID:         node.ID,
			IsResolved: node.IsResolved,
		}

		for i, c := range node.Comments.Nodes {
			t.Comments = append(t.Comments, model.ReviewComment{
				Author: c.Author.Login,
				Body:   c.Body,
				Path:   c.Path,
				Line:   c.Line,
			})
			if i == 0 {
				t.IsBot = IsBotAuthor(c.Author.Login, botUsernames)
			}
		}

		threads = append(threads, t)
	}

	return threads, nil
}

// IsBotAuthor returns true if the login is a known bot: either it ends with
// [bot] or it appears in the configured botUsernames list (with or without
// the [bot] suffix).
func IsBotAuthor(login string, botUsernames []string) bool {
	if strings.HasSuffix(login, "[bot]") {
		return true
	}
	for _, u := range botUsernames {
		if u == login || u == strings.TrimSuffix(login, "[bot]") {
			return true
		}
	}
	return false
}

// GetCIJobLogs fetches the logs for a specific CI job.
func (c *ghClient) GetCIJobLogs(owner, repo string, jobID int64) (string, error) {
	endpoint := fmt.Sprintf("repos/%s/%s/actions/jobs/%d/logs", owner, repo, jobID)
	args := []string{"api", endpoint}

	out, err := c.run("gh", args...)
	if err != nil {
		return "", c.ghError("GetCIJobLogs", "gh "+strings.Join(args, " "), out, err)
	}

	return string(out), nil
}

// GetRepoMetadata fetches repo-level info (owner, name, default branch).
func (c *ghClient) GetRepoMetadata(owner, repo string) (*RepoMeta, error) {
	args := []string{
		"repo", "view",
		"--repo", repoFlag(owner, repo),
		"--json", "nameWithOwner,defaultBranchRef",
	}

	out, err := c.run("gh", args...)
	if err != nil {
		return nil, c.ghError("GetRepoMetadata", "gh "+strings.Join(args, " "), out, err)
	}

	var raw struct {
		NameWithOwner    string `json:"nameWithOwner"`
		DefaultBranchRef struct {
			Name string `json:"name"`
		} `json:"defaultBranchRef"`
	}

	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, c.ghError("GetRepoMetadata", "json.Unmarshal", out, err)
	}

	parts := strings.SplitN(raw.NameWithOwner, "/", 2)
	meta := &RepoMeta{
		DefaultBranch: raw.DefaultBranchRef.Name,
	}
	if len(parts) == 2 {
		meta.Owner = parts[0]
		meta.Repo = parts[1]
	} else {
		meta.Owner = owner
		meta.Repo = repo
	}

	return meta, nil
}

func parseMergeable(s string) model.MergeableStatus {
	switch strings.ToUpper(s) {
	case "MERGEABLE":
		return model.Mergeable
	case "CONFLICTING":
		return model.Conflicting
	default:
		return model.Unknown
	}
}

func parsePRState(s string) model.PRState {
	switch strings.ToUpper(s) {
	case "OPEN":
		return model.PROpen
	case "CLOSED":
		return model.PRClosed
	case "MERGED":
		return model.PRMerged
	default:
		// Treat unrecognized states as open to avoid accidentally
		// cleaning up PRs that GitHub reports with a new/unexpected value.
		return model.PROpen
	}
}
