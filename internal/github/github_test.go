package github

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/russellbloxwich/greenkeeper/internal/model"
)

func mockRunner(responses map[string]struct {
	output []byte
	err    error
}) CommandRunner {
	return func(name string, args ...string) ([]byte, error) {
		key := name + " " + strings.Join(args, " ")
		for pattern, resp := range responses {
			if strings.Contains(key, pattern) {
				return resp.output, resp.err
			}
		}
		return nil, fmt.Errorf("unexpected command: %s", key)
	}
}

func orderedRunner(calls []struct {
	output []byte
	err    error
}) CommandRunner {
	idx := 0
	return func(name string, args ...string) ([]byte, error) {
		if idx >= len(calls) {
			return nil, fmt.Errorf("unexpected extra call #%d: %s %s", idx, name, strings.Join(args, " "))
		}
		resp := calls[idx]
		idx++
		return resp.output, resp.err
	}
}

func TestGetPR(t *testing.T) {
	raw := map[string]interface{}{
		"number":      42,
		"title":       "Fix the widget",
		"headRefName": "fix-widget",
		"baseRefName": "main",
		"state":       "OPEN",
		"mergeable":   "MERGEABLE",
		"author":      map[string]string{"login": "alice"},
	}
	jsonBytes, _ := json.Marshal(raw)

	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"pr view": {output: jsonBytes, err: nil},
	}))

	pr, err := client.GetPR("owner", "repo", 42)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if pr.Number != 42 {
		t.Errorf("Number = %d, want 42", pr.Number)
	}
	if pr.Title != "Fix the widget" {
		t.Errorf("Title = %q, want %q", pr.Title, "Fix the widget")
	}
	if pr.HeadBranch != "fix-widget" {
		t.Errorf("HeadBranch = %q, want %q", pr.HeadBranch, "fix-widget")
	}
	if pr.BaseBranch != "main" {
		t.Errorf("BaseBranch = %q, want %q", pr.BaseBranch, "main")
	}
	if pr.State != "OPEN" {
		t.Errorf("State = %q, want %q", pr.State, "OPEN")
	}
	if pr.Mergeable != "MERGEABLE" {
		t.Errorf("Mergeable = %q, want %q", pr.Mergeable, "MERGEABLE")
	}
	if pr.Author != "alice" {
		t.Errorf("Author = %q, want %q", pr.Author, "alice")
	}
}

func TestGetPR_NotFound(t *testing.T) {
	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"pr view": {
			output: []byte("Could not resolve to a PullRequest"),
			err:    fmt.Errorf("exit status 1"),
		},
	}))

	_, err := client.GetPR("owner", "repo", 9999)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	ghErr, ok := err.(*GHError)
	if !ok {
		t.Fatalf("expected *GHError, got %T", err)
	}
	if ghErr.Op != "GetPR" {
		t.Errorf("Op = %q, want %q", ghErr.Op, "GetPR")
	}
	if !strings.Contains(ghErr.Stderr, "Could not resolve") {
		t.Errorf("Stderr = %q, want it to contain 'Could not resolve'", ghErr.Stderr)
	}
}

func TestGetPRHealth(t *testing.T) {
	prViewJSON, _ := json.Marshal(map[string]interface{}{
		"mergeable": "CONFLICTING",
		"state":     "OPEN",
		"statusCheckRollup": []map[string]string{
			{"state": "SUCCESS", "status": "COMPLETED", "conclusion": "SUCCESS"},
			{"state": "FAILURE", "status": "COMPLETED", "conclusion": "FAILURE"},
			{"state": "PENDING", "status": "IN_PROGRESS", "conclusion": ""},
		},
	})

	threadJSON, _ := json.Marshal(map[string]interface{}{
		"data": map[string]interface{}{
			"repository": map[string]interface{}{
				"pullRequest": map[string]interface{}{
					"reviewThreads": map[string]interface{}{
						"nodes": []map[string]interface{}{
							{
								"isResolved": false,
								"comments": map[string]interface{}{
									"nodes": []map[string]interface{}{
										{"author": map[string]string{"login": "cursor[bot]"}, "body": "bug here", "path": "main.go", "line": 10},
									},
								},
							},
							{
								"isResolved": false,
								"comments": map[string]interface{}{
									"nodes": []map[string]interface{}{
										{"author": map[string]string{"login": "alice"}, "body": "please fix", "path": "util.go", "line": 5},
									},
								},
							},
							{
								"isResolved": true,
								"comments": map[string]interface{}{
									"nodes": []map[string]interface{}{
										{"author": map[string]string{"login": "cursor[bot]"}, "body": "resolved", "path": "old.go", "line": 1},
									},
								},
							},
						},
					},
				},
			},
		},
	})

	client := NewClientWithRunner(orderedRunner([]struct {
		output []byte
		err    error
	}{
		{output: prViewJSON, err: nil},
		{output: threadJSON, err: nil},
	}))

	snap, err := client.GetPRHealth("owner", "repo", 42, []string{"cursor"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if snap.Mergeable != model.Conflicting {
		t.Errorf("Mergeable = %q, want %q", snap.Mergeable, model.Conflicting)
	}
	if snap.PRState != model.PROpen {
		t.Errorf("PRState = %q, want %q", snap.PRState, model.PROpen)
	}
	if snap.CITotal != 3 {
		t.Errorf("CITotal = %d, want 3", snap.CITotal)
	}
	if snap.CIFailures != 1 {
		t.Errorf("CIFailures = %d, want 1", snap.CIFailures)
	}
	if snap.CIPending != 1 {
		t.Errorf("CIPending = %d, want 1", snap.CIPending)
	}
	if snap.BotCommentCount != 1 {
		t.Errorf("BotCommentCount = %d, want 1", snap.BotCommentCount)
	}
	if snap.HumanCommentCount != 1 {
		t.Errorf("HumanCommentCount = %d, want 1", snap.HumanCommentCount)
	}
}

func TestListUserOpenPRs(t *testing.T) {
	raw := []map[string]interface{}{
		{"number": 1, "title": "First PR", "headRefName": "feat-1", "baseRefName": "main"},
		{"number": 2, "title": "Second PR", "headRefName": "feat-2", "baseRefName": "develop"},
	}
	jsonBytes, _ := json.Marshal(raw)

	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"pr list": {output: jsonBytes, err: nil},
	}))

	prs, err := client.ListUserOpenPRs("owner", "repo", "alice")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(prs) != 2 {
		t.Fatalf("got %d PRs, want 2", len(prs))
	}

	if prs[0].Number != 1 || prs[0].Title != "First PR" || prs[0].HeadBranch != "feat-1" {
		t.Errorf("PR[0] = %+v, unexpected values", prs[0])
	}
	if prs[1].Number != 2 || prs[1].BaseBranch != "develop" {
		t.Errorf("PR[1] = %+v, unexpected values", prs[1])
	}
}

func TestGetUser(t *testing.T) {
	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"api user": {output: []byte("alice\n"), err: nil},
	}))

	user, err := client.GetUser()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if user != "alice" {
		t.Errorf("user = %q, want %q", user, "alice")
	}
}

func TestGetUser_Empty(t *testing.T) {
	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"api user": {output: []byte("  \n"), err: nil},
	}))

	_, err := client.GetUser()
	if err == nil {
		t.Fatal("expected error for empty login, got nil")
	}
}

func TestGetReviewThreads_BotAndHuman(t *testing.T) {
	resp, _ := json.Marshal(map[string]interface{}{
		"data": map[string]interface{}{
			"repository": map[string]interface{}{
				"pullRequest": map[string]interface{}{
					"reviewThreads": map[string]interface{}{
						"nodes": []map[string]interface{}{
							{
								"id":         "PRRT_thread1",
								"isResolved": false,
								"comments": map[string]interface{}{
									"nodes": []map[string]interface{}{
										{"author": map[string]string{"login": "lint-bot[bot]"}, "body": "lint fail", "path": "a.go", "line": 1},
										{"author": map[string]string{"login": "alice"}, "body": "acknowledged", "path": "a.go", "line": 1},
									},
								},
							},
							{
								"id":         "PRRT_thread2",
								"isResolved": false,
								"comments": map[string]interface{}{
									"nodes": []map[string]interface{}{
										{"author": map[string]string{"login": "bob"}, "body": "nit: rename this", "path": "b.go", "line": 20},
									},
								},
							},
						},
					},
				},
			},
		},
	})

	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"api graphql": {output: resp, err: nil},
	}))

	threads, err := client.GetReviewThreads("owner", "repo", 10, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(threads) != 2 {
		t.Fatalf("got %d threads, want 2", len(threads))
	}

	if !threads[0].IsBot {
		t.Error("thread[0] should be bot")
	}
	if threads[0].ID != "PRRT_thread1" {
		t.Errorf("thread[0].ID = %q, want %q", threads[0].ID, "PRRT_thread1")
	}
	if len(threads[0].Comments) != 2 {
		t.Errorf("thread[0] has %d comments, want 2", len(threads[0].Comments))
	}
	if threads[0].Comments[0].Author != "lint-bot[bot]" {
		t.Errorf("thread[0].Comments[0].Author = %q, want %q", threads[0].Comments[0].Author, "lint-bot[bot]")
	}

	if threads[1].IsBot {
		t.Error("thread[1] should not be bot")
	}
	if threads[1].ID != "PRRT_thread2" {
		t.Errorf("thread[1].ID = %q, want %q", threads[1].ID, "PRRT_thread2")
	}
	if threads[1].Comments[0].Body != "nit: rename this" {
		t.Errorf("thread[1].Comments[0].Body = %q", threads[1].Comments[0].Body)
	}
}

func TestGetCIJobLogs(t *testing.T) {
	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"actions/jobs": {output: []byte("2025-01-01T00:00:00Z Build failed\nError: exit code 1\n"), err: nil},
	}))

	logs, err := client.GetCIJobLogs("owner", "repo", 12345)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(logs, "Build failed") {
		t.Errorf("logs = %q, expected to contain 'Build failed'", logs)
	}
}

func TestGetRepoMetadata(t *testing.T) {
	raw, _ := json.Marshal(map[string]interface{}{
		"nameWithOwner":    "myorg/myrepo",
		"defaultBranchRef": map[string]string{"name": "main"},
	})

	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"repo view": {output: raw, err: nil},
	}))

	meta, err := client.GetRepoMetadata("myorg", "myrepo")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if meta.Owner != "myorg" {
		t.Errorf("Owner = %q, want %q", meta.Owner, "myorg")
	}
	if meta.Repo != "myrepo" {
		t.Errorf("Repo = %q, want %q", meta.Repo, "myrepo")
	}
	if meta.DefaultBranch != "main" {
		t.Errorf("DefaultBranch = %q, want %q", meta.DefaultBranch, "main")
	}
}

func TestCommandFailure(t *testing.T) {
	client := NewClientWithRunner(func(name string, args ...string) ([]byte, error) {
		return []byte("network error"), fmt.Errorf("exit status 1")
	})

	_, err := client.GetPR("owner", "repo", 1)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	ghErr, ok := err.(*GHError)
	if !ok {
		t.Fatalf("expected *GHError, got %T", err)
	}
	if ghErr.Op != "GetPR" {
		t.Errorf("Op = %q, want %q", ghErr.Op, "GetPR")
	}
}

func TestMalformedJSON(t *testing.T) {
	client := NewClientWithRunner(func(name string, args ...string) ([]byte, error) {
		return []byte("{not valid json!!!"), nil
	})

	_, err := client.GetPR("owner", "repo", 1)
	if err == nil {
		t.Fatal("expected error for malformed JSON, got nil")
	}

	ghErr, ok := err.(*GHError)
	if !ok {
		t.Fatalf("expected *GHError, got %T", err)
	}
	if ghErr.Op != "GetPR" {
		t.Errorf("Op = %q, want %q", ghErr.Op, "GetPR")
	}
}

func TestGetReviewThreads_GraphQLError(t *testing.T) {
	resp, _ := json.Marshal(map[string]interface{}{
		"data":   nil,
		"errors": []map[string]string{{"message": "rate limited"}},
	})

	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"api graphql": {output: resp, err: nil},
	}))

	_, err := client.GetReviewThreads("owner", "repo", 1, nil)
	if err == nil {
		t.Fatal("expected error for GraphQL errors, got nil")
	}
	if !strings.Contains(err.Error(), "rate limited") {
		t.Errorf("error = %q, expected to contain 'rate limited'", err.Error())
	}
}

func TestIsBotAuthor(t *testing.T) {
	tests := []struct {
		login        string
		botUsernames []string
		want         bool
	}{
		{"lint-bot[bot]", nil, true},
		{"cursor[bot]", nil, true},
		{"reviewer", nil, false},
		{"cursor", []string{"cursor"}, true},
		{"coderabbit", []string{"coderabbit"}, true},
		{"coderabbit[bot]", []string{"coderabbit"}, true},
		{"unrelated", []string{"cursor"}, false},
	}
	for _, tt := range tests {
		got := IsBotAuthor(tt.login, tt.botUsernames)
		if got != tt.want {
			t.Errorf("IsBotAuthor(%q, %v) = %v, want %v", tt.login, tt.botUsernames, got, tt.want)
		}
	}
}

func TestGetReviewThreads_ConfiguredBotUsernames(t *testing.T) {
	resp, _ := json.Marshal(map[string]interface{}{
		"data": map[string]interface{}{
			"repository": map[string]interface{}{
				"pullRequest": map[string]interface{}{
					"reviewThreads": map[string]interface{}{
						"nodes": []map[string]interface{}{
							{
								"id":         "T1",
								"isResolved": false,
								"comments": map[string]interface{}{
									"nodes": []map[string]interface{}{
										{"author": map[string]string{"login": "coderabbit"}, "body": "issue", "path": "a.go", "line": 1},
									},
								},
							},
							{
								"id":         "T2",
								"isResolved": false,
								"comments": map[string]interface{}{
									"nodes": []map[string]interface{}{
										{"author": map[string]string{"login": "human-dev"}, "body": "nit", "path": "b.go", "line": 5},
									},
								},
							},
						},
					},
				},
			},
		},
	})

	client := NewClientWithRunner(mockRunner(map[string]struct {
		output []byte
		err    error
	}{
		"api graphql": {output: resp, err: nil},
	}))

	threads, err := client.GetReviewThreads("o", "r", 1, []string{"coderabbit"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(threads) != 2 {
		t.Fatalf("got %d threads, want 2", len(threads))
	}
	if !threads[0].IsBot {
		t.Error("thread[0] (coderabbit) should be classified as bot via config")
	}
	if threads[1].IsBot {
		t.Error("thread[1] (human-dev) should not be classified as bot")
	}
}
