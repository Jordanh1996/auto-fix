package action

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/jfrog/jfrog-client-go/utils/log"
)

type gitlabMergeRequest struct {
	WebURL string `json:"web_url"`
}

type gitlabCreateMRRequest struct {
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	Title        string `json:"title"`
	Description  string `json:"description"`
}

func CreateFixMR(ctx context.Context, cfg PRConfig) (string, error) {
	branchName := fixBranchName(cfg.ComponentName, cfg.FixVersion)
	project := gitlabProject(cfg)
	log.Info(fmt.Sprintf("Creating fix MR on branch '%s' in %s (base: %s)",
		branchName, project, cfg.BaseBranch))

	if existingURL, err := findExistingMR(ctx, cfg, branchName); existingURL != "" {
		log.Info(fmt.Sprintf("Merge request already exists for branch '%s': %s — skipping creation.", branchName, existingURL))
		return existingURL, nil
	} else if err != nil {
		return "", fmt.Errorf("failed to check for existing merge request: %w", err)
	}

	if err := gitExec("checkout", "-b", branchName); err != nil {
		return "", fmt.Errorf("failed to create branch '%s': %w", branchName, err)
	}
	if err := gitExec("add", "."); err != nil {
		return "", fmt.Errorf("failed to stage changes: %w", err)
	}
	commitMsg := fmt.Sprintf("fix: update %s from %s to %s", cfg.ComponentName, cfg.AffectedVersion, cfg.FixVersion)
	if err := gitExec("commit", "-m", commitMsg); err != nil {
		return "", fmt.Errorf("failed to commit: %w", err)
	}
	if err := gitExecRedacted("remote", "set-url", "origin", gitlabPushURL(cfg)); err != nil {
		return "", fmt.Errorf("failed to set GitLab push remote: %w", err)
	}
	if err := gitExec("push", "--force", "origin", branchName); err != nil {
		return "", fmt.Errorf("failed to push branch '%s': %w", branchName, err)
	}
	log.Info(fmt.Sprintf("Branch '%s' pushed to origin", branchName))

	title := fmt.Sprintf("[Auto-Fix] Update %s to %s", cfg.ComponentName, cfg.FixVersion)
	body := fmt.Sprintf(
		"This MR was automatically created by the JFrog auto-fix action.\n\n"+
			"**Component:** `%s`\n"+
			"**Affected version:** `%s`\n"+
			"**Fix version:** `%s`\n"+
			"**Scanned commit:** `%s`\n",
		cfg.ComponentName, cfg.AffectedVersion, cfg.FixVersion, cfg.CommitHash,
	)
	mr, err := createGitLabMR(ctx, cfg, gitlabCreateMRRequest{
		SourceBranch: branchName,
		TargetBranch: cfg.BaseBranch,
		Title:        title,
		Description:  body,
	})
	if err != nil {
		return "", err
	}
	return mr.WebURL, nil
}

func findExistingMR(ctx context.Context, cfg PRConfig, branchName string) (string, error) {
	q := url.Values{}
	q.Set("state", "opened")
	q.Set("source_branch", branchName)
	q.Set("target_branch", cfg.BaseBranch)
	var mrs []gitlabMergeRequest
	if err := gitlabJSON(ctx, cfg, http.MethodGet, "/merge_requests?"+q.Encode(), nil, &mrs); err != nil {
		return "", err
	}
	if len(mrs) == 0 {
		return "", nil
	}
	return mrs[0].WebURL, nil
}

func createGitLabMR(ctx context.Context, cfg PRConfig, req gitlabCreateMRRequest) (*gitlabMergeRequest, error) {
	var mr gitlabMergeRequest
	if err := gitlabJSON(ctx, cfg, http.MethodPost, "/merge_requests", req, &mr); err != nil {
		return nil, fmt.Errorf("failed to create merge request: %w", err)
	}
	return &mr, nil
}

func gitlabJSON(ctx context.Context, cfg PRConfig, method, suffix string, body any, dest any) error {
	var rdr io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, gitlabAPIURL(cfg)+suffix, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("PRIVATE-TOKEN", cfg.GitLabToken)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusNotFound && method == http.MethodGet {
		return nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("gitlab API %s %s: %s: %s", method, suffix, resp.Status, strings.TrimSpace(string(payload)))
	}
	if dest == nil || len(payload) == 0 {
		return nil
	}
	return json.Unmarshal(payload, dest)
}

func gitlabProject(cfg PRConfig) string {
	if cfg.GitLabProject != "" {
		return cfg.GitLabProject
	}
	if cfg.Owner == "" {
		return cfg.Repo
	}
	return cfg.Owner + "/" + cfg.Repo
}

func gitlabAPIURL(cfg PRConfig) string {
	return strings.TrimRight(cfg.GitLabHost, "/") + "/api/v4/projects/" + url.PathEscape(gitlabProject(cfg))
}

func gitlabPushURL(cfg PRConfig) string {
	u, err := url.Parse(cfg.GitLabHost)
	if err != nil || u.Host == "" {
		u = &url.URL{Scheme: "https", Host: "gitlab.com"}
	}
	return u.Scheme + "://oauth2:" + cfg.GitLabToken + "@" + u.Host + "/" + gitlabProject(cfg) + ".git"
}
